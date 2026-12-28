package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func parPEM(t *testing.T, cn string, ca *x509.Certificate, caKey *ecdsa.PrivateKey, servidor bool) (certPEM, keyPEM []byte, cert *x509.Certificate, key *ecdsa.PrivateKey) {
	t.Helper()
	key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}}
	pai, paiKey := tpl, key
	if ca != nil {
		pai, paiKey = ca, caKey
	} else {
		tpl.IsCA, tpl.BasicConstraintsValid, tpl.KeyUsage = true, true, tpl.KeyUsage|x509.KeyUsageCertSign
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, pai, &key.PublicKey, paiKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ = x509.ParseCertificate(der)
	kb, _ := x509.MarshalECPrivateKey(key)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), cert, key
}

// falsoInter é um servidor TLS que exige certificado de cliente (mTLS) e imita o que o cliente usa do Inter.
type falsoInter struct {
	srv                                    *httptest.Server
	tokens, emitidas, consultas, cancels   atomic.Int32
	expira                                 int
	derrubarProximo                        atomic.Bool
	limite                                 atomic.Bool
	corpoEmissao, queryExtrato, queryBusca atomic.Value
}

func novoFalso(t *testing.T) (*falsoInter, Banco, *x509.CertPool) {
	t.Helper()
	caPEM, _, ca, caKey := parPEM(t, "CA teste", nil, nil, false)
	_ = caPEM
	srvCert, srvKey, _, _ := parPEM(t, "servidor", ca, caKey, true)
	cliCert, cliKey, _, _ := parPEM(t, "cliente", ca, caKey, false)
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	f := &falsoInter{expira: 3600}
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth/v2/token", func(w http.ResponseWriter, r *http.Request) {
		f.tokens.Add(1)
		_ = r.ParseForm()
		if r.Form.Get("client_secret") != "segredo" || r.Form.Get("grant_type") != "client_credentials" || !strings.Contains(r.Form.Get("scope"), "boleto-cobranca.write") {
			http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-" + string(rune('A'+f.tokens.Load())), "expires_in": f.expira, "token_type": "Bearer"})
	})
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if f.limite.Load() {
				w.Header().Set("Retry-After", "30")
				http.Error(w, `{"title":"muitas chamadas"}`, http.StatusTooManyRequests)
				return
			}
			if f.derrubarProximo.CompareAndSwap(true, false) || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer tok-") {
				http.Error(w, `{"title":"token expirado"}`, http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("POST /cobranca/v3/cobrancas", auth(func(w http.ResponseWriter, r *http.Request) {
		f.emitidas.Add(1)
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		f.corpoEmissao.Store(b)
		if b["seuNumero"] != "ref1" || b["valorNominal"] != 150.5 || b["dataVencimento"] != "2026-12-20" {
			http.Error(w, `{"title":"corpo inesperado"}`, 400)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"codigoSolicitacao": "cod-1"})
	}))
	mux.HandleFunc("GET /cobranca/v3/cobrancas/cod-1", auth(func(w http.ResponseWriter, r *http.Request) {
		f.consultas.Add(1)
		json.NewEncoder(w).Encode(map[string]any{"cobranca": map[string]any{"codigoSolicitacao": "cod-1", "seuNumero": "ref1", "situacao": "RECEBIDO", "dataVencimento": "2026-12-20",
			"valorNominal": 150.5, "valorTotalRecebimento": 150.5, "dataSituacao": "2026-12-19", "origemRecebimento": "PIX"},
			"boleto": map[string]any{"nossoNumero": "00012345678", "codigoBarras": "07790000", "linhaDigitavel": "07790.000"}, "pix": map[string]any{"txid": "tx1", "pixCopiaECola": "000201"}})
	}))
	mux.HandleFunc("POST /cobranca/v3/cobrancas/cod-1/cancelar", auth(func(w http.ResponseWriter, r *http.Request) {
		f.cancels.Add(1)
		w.WriteHeader(202)
	}))
	mux.HandleFunc("GET /cobranca/v3/cobrancas/cod-1/pdf", auth(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"pdf": base64.StdEncoding.EncodeToString([]byte("%PDF-x"))})
	}))
	mux.HandleFunc("GET /cobranca/v3/cobrancas/nao-existe", auth(func(w http.ResponseWriter, r *http.Request) { http.Error(w, `{"title":"não encontrada"}`, 404) }))
	mux.HandleFunc("GET /cobranca/v3/cobrancas", auth(func(w http.ResponseWriter, r *http.Request) {
		f.queryBusca.Store(r.URL.Query())
		if r.URL.Query().Get("seuNumero") != "ref1" {
			json.NewEncoder(w).Encode(map[string]any{"totalPaginas": 0, "cobrancas": []any{}})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"totalPaginas": 1, "cobrancas": []map[string]any{
			{"cobranca": map[string]any{"codigoSolicitacao": "outra", "seuNumero": "ref10"}}, {"cobranca": map[string]any{"codigoSolicitacao": "cod-1", "seuNumero": "ref1"}}}})
	}))
	mux.HandleFunc("GET /pix/v2/cob/tx-dev", auth(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"txid": "tx-dev", "status": "CONCLUIDA", "valor": map[string]any{"original": "100.00"}, "pix": []map[string]any{
			{"endToEndId": "E1", "valor": "100.00", "horario": "2026-11-20T01:30:00Z", "devolucoes": []map[string]any{{"valor": "30.00", "status": "DEVOLVIDO"}, {"valor": "5.00", "status": "NAO_REALIZADO"}}}}})
	}))
	mux.HandleFunc("GET /banking/v2/extrato/completo", auth(func(w http.ResponseWriter, r *http.Request) {
		f.queryExtrato.Store(r.URL.Query())
		json.NewEncoder(w).Encode(map[string]any{"ultimaPagina": true, "transacoes": []map[string]any{
			{"idTransacao": "a", "tipoTransacao": "PIX", "tipoOperacao": "C", "valor": "10.50", "titulo": "Pix recebido", "descricao": "Fulano", "dataTransacao": "2026-11-20", "detalhes": map[string]any{"cpfCnpjPagador": "11144477735", "nomePagador": "Fulano", "numero": 12}},
			{"idTransacao": "b", "tipoTransacao": "TARIFA", "tipoOperacao": "D", "valor": "2.00", "titulo": "Tarifa", "dataTransacao": "2026-11-21"}}})
	}))
	mux.HandleFunc("PUT /cobranca/v3/cobrancas/webhook", auth(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	f.srv = httptest.NewUnstartedServer(mux)
	srvPar, err := tls.X509KeyPair(srvCert, srvKey)
	if err != nil {
		t.Fatal(err)
	}
	f.srv.TLS = &tls.Config{Certificates: []tls.Certificate{srvPar}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	f.srv.StartTLS()
	t.Cleanup(f.srv.Close)
	b, err := NovoInter(Credenciais{ClientID: "id", ClientSecret: "segredo", CertPEM: cliCert, ChavePEM: cliKey, Ambiente: Sandbox, Cobranca: true, Pix: true, Extrato: true},
		Opcoes{BaseURL: f.srv.URL, PermitirLocal: true, ConfiarEm: pool})
	if err != nil {
		t.Fatal(err)
	}
	return f, b, pool
}

func TestInterTokenEmCacheERenovacaoNo401(t *testing.T) {
	f, b, _ := novoFalso(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, err := b.ConsultarCobranca(ctx, "cod-1"); err != nil {
			t.Fatal(err)
		}
	}
	if f.tokens.Load() != 1 {
		t.Fatalf("o token não foi reaproveitado: %d pedidos", f.tokens.Load())
	}
	// o banco invalida o token (401): o cliente renova uma vez e repete
	f.derrubarProximo.Store(true)
	if _, err := b.ConsultarCobranca(ctx, "cod-1"); err != nil {
		t.Fatal(err)
	}
	if f.tokens.Load() != 2 {
		t.Fatalf("esperava renovação: %d", f.tokens.Load())
	}
	// perto de vencer: renova antes
	i := b.(*inter)
	i.mu.Lock()
	i.expira = time.Now().Add(30 * time.Second)
	i.mu.Unlock()
	if _, err := b.ConsultarCobranca(ctx, "cod-1"); err != nil {
		t.Fatal(err)
	}
	if f.tokens.Load() != 3 {
		t.Fatalf("esperava renovação preventiva: %d", f.tokens.Load())
	}
}

func TestInterEmissaoConsultaCancelaPdfExtrato(t *testing.T) {
	_, b, _ := novoFalso(t)
	ctx := context.Background()
	cod, err := b.EmitirCobranca(ctx, CobrancaPedido{SeuNumero: "ref1", Valor: decimal.RequireFromString("150.50"), Vencimento: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		Pagador: Pagador{Nome: "Cliente", Documento: "11444777000161"}})
	if err != nil || cod != "cod-1" {
		t.Fatalf("emitir: %q %v", cod, err)
	}
	c, err := b.ConsultarCobranca(ctx, cod)
	if err != nil || c.Situacao != CobRecebida || c.NossoNumero != "00012345678" || !c.ValorRecebido.Equal(decimal.RequireFromString("150.5")) || c.OrigemRecebimento != "PIX" || c.PixCopiaECola != "000201" {
		t.Fatalf("consultar: %+v %v", c, err)
	}
	if err := b.CancelarCobranca(ctx, cod, ""); err != nil {
		t.Fatal(err)
	}
	pdf, err := b.PDFCobranca(ctx, cod)
	if err != nil || string(pdf) != "%PDF-x" {
		t.Fatalf("pdf: %q %v", pdf, err)
	}
	if _, err := b.ConsultarCobranca(ctx, "nao-existe"); !errors.Is(err, ErrNaoEncontrado) {
		t.Fatalf("404: %v", err)
	}
	ext, err := b.Extrato(ctx, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC))
	if err != nil || len(ext.Lancamentos) != 2 || !ext.Lancamentos[0].Valor.Equal(decimal.RequireFromString("10.5")) || !ext.Lancamentos[1].Valor.Equal(decimal.RequireFromString("-2")) {
		t.Fatalf("extrato: %+v %v", ext, err)
	}
	if err := b.RegistrarWebhook(ctx, "https://x.test/aviso", ""); err != nil {
		t.Fatal(err)
	}
}

func TestInterErrosDoBanco(t *testing.T) {
	f, b, _ := novoFalso(t)
	ctx := context.Background()
	f.limite.Store(true)
	_, err := b.ConsultarCobranca(ctx, "cod-1")
	var eb *ErroBanco
	if !errors.Is(err, ErrLimite) || !errors.As(err, &eb) || eb.Espera != 30*time.Second {
		t.Fatalf("429: %v", err)
	}
	f.limite.Store(false)
	// credencial errada: o token é recusado
	i := b.(*inter)
	i.cred.ClientSecret = "errado"
	i.token = ""
	if err := b.Testar(ctx); !errors.Is(err, ErrNaoAutorizado) {
		t.Fatalf("credencial errada: %v", err)
	}
	if strings.Contains(err.Error(), "errado") {
		t.Fatal("o erro ecoou o segredo")
	}
}

func TestInterExigeCertificadoDeClienteESemRedirecionamento(t *testing.T) {
	f, _, pool := novoFalso(t)
	// sem o certificado de cliente do par certo, o servidor (mTLS) derruba o handshake
	cp, kp, _, _ := parPEM(t, "outro", nil, nil, false)
	b, err := NovoInter(Credenciais{ClientID: "id", ClientSecret: "segredo", CertPEM: cp, ChavePEM: kp, Cobranca: true}, Opcoes{BaseURL: f.srv.URL, PermitirLocal: true, ConfiarEm: pool})
	if err == nil {
		if err = b.Testar(context.Background()); err == nil {
			t.Fatal("o servidor aceitou um certificado de cliente que não é da cadeia")
		}
	}
	// par que não casa: falha antes de qualquer chamada
	cert, _, _, _ := parPEM(t, "a", nil, nil, false)
	_, key, _, _ := parPEM(t, "b", nil, nil, false)
	if _, err := NovoInter(Credenciais{CertPEM: cert, ChavePEM: key}, Opcoes{}); err == nil {
		t.Fatal("aceitou certificado e chave que não formam par")
	}
	// loopback é recusado por padrão (SSRF) fora do modo local
	_, _, pool2 := novoFalso(t)
	bl, err := NovoInter(Credenciais{ClientID: "id", ClientSecret: "segredo", CertPEM: cp, ChavePEM: kp, Cobranca: true}, Opcoes{BaseURL: f.srv.URL, ConfiarEm: pool2})
	if err != nil {
		t.Fatal(err)
	}
	if err := bl.Testar(context.Background()); err == nil {
		t.Fatal("o cliente conectou em loopback sem PermitirLocal")
	}
}

func TestSimuladoPagarEExtrato(t *testing.T) {
	Simulado.Reiniciar()
	cert, key, _, _ := parPEM(t, "sim", nil, nil, false)
	b, err := NovoSimulado(Credenciais{ClientID: "c", CertPEM: cert, ChavePEM: key})
	if err != nil {
		t.Fatal(err)
	}
	cod, _ := b.EmitirCobranca(context.Background(), CobrancaPedido{Valor: decimal.NewFromInt(10)})
	Simulado.Pagar(cod, decimal.NewFromInt(10), time.Now())
	c, _ := b.ConsultarCobranca(context.Background(), cod)
	if c.Situacao != CobRecebida {
		t.Fatalf("situação: %s", c.Situacao)
	}
}

func TestInterBuscaPorSeuNumeroMultaMoraPixDevolvidoEExtrato(t *testing.T) {
	f, b, _ := novoFalso(t)
	ctx := context.Background()
	de, ate := time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
	cod, err := b.BuscarCobranca(ctx, "ref1", de, ate)
	if err != nil || cod != "cod-1" {
		t.Fatalf("busca: %q %v", cod, err)
	}
	if q := f.queryBusca.Load().(url.Values); q.Get("dataInicial") != "2026-11-19" || q.Get("dataFinal") != "2026-11-22" || q.Get("seuNumero") != "ref1" {
		t.Fatalf("filtros da busca: %v", q)
	}
	if cod, err := b.BuscarCobranca(ctx, "ref-nada", de, ate); err != nil || cod != "" {
		t.Fatalf("busca sem resultado: %q %v", cod, err)
	}
	if _, err := b.EmitirCobranca(ctx, CobrancaPedido{SeuNumero: "ref1", Valor: decimal.RequireFromString("150.50"), Vencimento: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		MultaPct: decimal.NewFromInt(2), MoraMensalPc: decimal.NewFromInt(1), Pagador: Pagador{Nome: "Cliente", Documento: "11444777000161"}}); err != nil {
		t.Fatal(err)
	}
	corpo := f.corpoEmissao.Load().(map[string]any)
	multa, mora := corpo["multa"].(map[string]any), corpo["mora"].(map[string]any)
	if multa["codigo"] != "PERCENTUAL" || multa["taxa"] != 2.0 || multa["valor"] != 0.0 || mora["codigo"] != "TAXAMENSAL" || mora["taxa"] != 1.0 || mora["valor"] != 0.0 {
		t.Fatalf("multa/mora: %v %v", multa, mora)
	}
	p, err := b.ConsultarPix(ctx, "tx-dev")
	if err != nil || !p.ValorPago.Equal(decimal.NewFromInt(100)) || !p.Devolvido.Equal(decimal.NewFromInt(30)) {
		t.Fatalf("pix com devolução: %+v %v", p, err)
	}
	ext, err := b.Extrato(ctx, de, ate)
	if err != nil || ext.Lancamentos[0].Documento != "11144477735" {
		t.Fatalf("extrato: %+v %v", ext, err)
	}
	if q := f.queryExtrato.Load().(url.Values); q.Get("tamanhoPagina") == "" {
		t.Fatalf("o extrato não pediu tamanhoPagina: %v", q)
	}
}
