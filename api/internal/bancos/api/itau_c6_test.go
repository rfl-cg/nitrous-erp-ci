package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// F-21: o cliente real do Itaú e do C6 contra um servidor TLS local que exige certificado de cliente (mTLS) e imita o contrato lido nas
// integrações públicas. Nada aqui chama a rede.

type servidorMTLS struct {
	srv    *httptest.Server
	cert   []byte
	chave  []byte
	pool   *x509.CertPool
	tokens atomic.Int32
}

func novoServidorMTLS(t *testing.T, mux *http.ServeMux) *servidorMTLS {
	t.Helper()
	_, _, ca, caKey := parPEM(t, "CA teste", nil, nil, false)
	srvCert, srvKey, _, _ := parPEM(t, "servidor", ca, caKey, true)
	cliCert, cliKey, _, _ := parPEM(t, "cliente", ca, caKey, false)
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	s := &servidorMTLS{cert: cliCert, chave: cliKey, pool: pool}
	s.srv = httptest.NewUnstartedServer(mux)
	par, err := tls.X509KeyPair(srvCert, srvKey)
	if err != nil {
		t.Fatal(err)
	}
	s.srv.TLS = &tls.Config{Certificates: []tls.Certificate{par}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	s.srv.StartTLS()
	t.Cleanup(s.srv.Close)
	return s
}

func lerJSON(r *http.Request) map[string]any {
	var m map[string]any
	b, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(b, &m)
	return m
}

func bearer(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Authorization") != "Bearer tok-itau" && r.Header.Get("Authorization") != "Bearer tok-c6" {
		http.Error(w, `{"mensagem":"token inválido"}`, http.StatusUnauthorized)
		return false
	}
	return true
}

func credItau(s *servidorMTLS, amb string) Credenciais {
	return Credenciais{ClientID: "id-itau", ClientSecret: "segredo", CertPEM: s.cert, ChavePEM: s.chave, Ambiente: amb, Agencia: "1", Conta: "12345-6", Carteira: "109", Cobranca: true, Pix: true, Extrato: true}
}

func servidorItau(t *testing.T, corpoEmissao *atomic.Value) *servidorMTLS {
	var s *servidorMTLS
	mux := http.NewServeMux()
	token := func(w http.ResponseWriter, r *http.Request) {
		s.tokens.Add(1)
		_ = r.ParseForm()
		if r.Form.Get("client_id") != "id-itau" || r.Form.Get("client_secret") != "segredo" || r.Form.Get("grant_type") != "client_credentials" {
			http.Error(w, `{"mensagem":"credenciais inválidas"}`, http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-itau", "expires_in": 300, "token_type": "Bearer"})
	}
	mux.HandleFunc("POST /api/jwt", token)
	mux.HandleFunc("POST /api/oauth/token", token)
	mux.HandleFunc("POST /boletos_pix", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		if r.Header.Get("x-itau-apikey") != "id-itau" || r.Header.Get("x-itau-correlationID") == "" {
			http.Error(w, `{"mensagem":"cabeçalhos do Itaú ausentes"}`, 400)
			return
		}
		b := lerJSON(r)
		corpoEmissao.Store(b)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"dados_qrcode": map[string]any{"emv": "000201", "txid": "tx1"}}})
	})
	const cod = "0001000123456" + "109" + "00000042" // placeholder substituído abaixo
	_ = cod
	mux.HandleFunc("GET /boletos", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		q := r.URL.Query()
		if q.Get("id_beneficiario") != "000100123456" || q.Get("codigo_carteira") != "109" || q.Get("view") != "specific" {
			http.Error(w, `{"mensagem":"consulta inesperada"}`, 400)
			return
		}
		if q.Get("nosso_numero") == "00000042" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id_boleto": "x", "dado_boleto": map[string]any{
				"dados_qrcode": map[string]any{"emv": "000201", "txid": "tx1"},
				"dados_individuais_boleto": []map[string]any{{"situacao_geral_boleto": "paga", "numero_nosso_numero": "00000042", "data_vencimento": "2026-12-20", "texto_seu_numero": "0000000042",
					"codigo_barras": "34191", "numero_linha_digitavel": "34191.0", "valor_titulo": "150.50"}},
				"pagamentos_cobranca": []map[string]any{{"data_inclusao_pagamento": "2026-12-19T10:00:00-03:00", "valor_pago_total_cobranca": "150.50"}}}}}})
			return
		}
		http.Error(w, `{"mensagem":"boleto não encontrado"}`, 404)
	})
	mux.HandleFunc("PATCH /boletos/{id}/baixa", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		if r.PathValue("id") != "00010012345610900000042" {
			http.Error(w, `{"mensagem":"id inesperado"}`, 400)
			return
		}
		w.WriteHeader(204)
	})
	const pix = "/pix_recebimentos_ext_v2/v2"
	mux.HandleFunc("PUT "+pix+"/cob/{txid}", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"txid": r.PathValue("txid"), "status": "ATIVA", "pixCopiaECola": "000201pix", "valor": map[string]any{"original": "10.00"}})
	})
	mux.HandleFunc("PUT "+pix+"/webhook/{chave}", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) || lerJSON(r)["webhookUrl"] != "https://api.exemplo.test/aviso" || r.PathValue("chave") != "chave@nitrous.test" {
			http.Error(w, "x", 400)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET "+pix+"/pix", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"parametros": map[string]any{"paginacao": map[string]any{"quantidadeDePaginas": 1}}, "pix": []map[string]any{
			{"endToEndId": "E1", "valor": "20.00", "horario": "2026-11-20T10:00:00Z", "infoPagador": "teste", "pagador": map[string]any{"cpf": "11144477735", "nome": "Fulano"},
				"devolucoes": []map[string]any{{"id": "d1", "valor": "5.00", "status": "DEVOLVIDO", "horario": "2026-11-21T10:00:00Z"}, {"id": "d2", "valor": "1.00", "status": "NAO_REALIZADO"}}}}})
	})
	s = novoServidorMTLS(t, mux)
	return s
}

func TestItauEmiteConsultaCancelaComMTLSECodigoComposto(t *testing.T) {
	var corpo atomic.Value
	s := servidorItau(t, &corpo)
	b, err := NovoItau(credItau(s, Sandbox), Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: s.pool})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := b.Testar(ctx); err != nil {
		t.Fatalf("token: %v", err)
	}
	cod, err := b.EmitirCobranca(ctx, CobrancaPedido{SeuNumero: "000000000000042", Valor: decimal.RequireFromString("150.50"), Vencimento: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		Pagador:  Pagador{Nome: "Fulano", Documento: "11144477735", Endereco: "Rua A, 1", Bairro: "Centro", Cidade: "São Paulo", UF: "SP", CEP: "01001-000"},
		MultaPct: decimal.NewFromInt(2), MoraMensalPc: decimal.NewFromInt(1), ChavePix: "chave@nitrous.test"})
	if err != nil {
		t.Fatal(err)
	}
	if cod != "00010012345610900000042" {
		t.Fatalf("código composto (beneficiário 12 + carteira 3 + nosso número 8): %q", cod)
	}
	m := corpo.Load().(map[string]any)
	dado := m["dado_boleto"].(map[string]any)
	ind := dado["dados_individuais_boleto"].([]any)[0].(map[string]any)
	if m["etapa_processo_boleto"] != "simulacao" || m["beneficiario"].(map[string]any)["id_beneficiario"] != "000100123456" || m["dados_qrcode"].(map[string]any)["chave"] != "chave@nitrous.test" ||
		dado["valor_total_titulo"] != "00000000000015050" || ind["numero_nosso_numero"] != "00000042" || ind["texto_seu_numero"] != "0000000042" || ind["valor_titulo"] != "00000000000015050" ||
		dado["multa"].(map[string]any)["percentual_multa"] != "000000200000" || dado["juros"].(map[string]any)["percentual_juros"] != "000000100000" {
		t.Fatalf("corpo da emissão: %v", m)
	}
	c, err := b.ConsultarCobranca(ctx, cod)
	if err != nil {
		t.Fatal(err)
	}
	if c.Situacao != CobRecebida || !c.ValorRecebido.Equal(decimal.RequireFromString("150.50")) || c.SeuNumero != "0000000042" || c.LinhaDigitavel != "34191.0" || c.PixCopiaECola != "000201" || c.RecebidoEm.IsZero() {
		t.Fatalf("consulta: %+v", c)
	}
	// o seuNumero é determinístico: a busca acha o título sem o código; um título desconhecido (404) devolve vazio
	if achou, err := b.BuscarCobranca(ctx, "000000000000042", time.Time{}, time.Time{}); err != nil || achou != cod {
		t.Fatalf("buscar: %q %v", achou, err)
	}
	if achou, err := b.BuscarCobranca(ctx, "000000000000043", time.Time{}, time.Time{}); err != nil || achou != "" {
		t.Fatalf("buscar inexistente: %q %v", achou, err)
	}
	if err := b.CancelarCobranca(ctx, cod, ""); err != nil {
		t.Fatal(err)
	}
	// código de outra conta ou carteira não passa
	if _, err := b.ConsultarCobranca(ctx, "99990012345610900000042"); err == nil || ErroEhNaoEncontrado(err) {
		t.Fatalf("código alheio deve ser recusado e não contar como «não encontrado»: %v", err)
	}
	if err := b.CancelarCobranca(ctx, "00019999999910900000042", ""); err == nil {
		t.Fatal("cancelou código de outra conta")
	}
	if _, err := b.PDFCobranca(ctx, cod); err == nil {
		t.Fatal("o Itaú não tem PDF pela API")
	}
	// sem chave Pix a emissão é recusada antes de chamar o banco
	if _, err := b.EmitirCobranca(ctx, CobrancaPedido{SeuNumero: "1", Valor: decimal.NewFromInt(1)}); err == nil || !strings.Contains(err.Error(), "chave Pix") {
		t.Fatalf("sem chave Pix: %v", err)
	}
}

func TestItauPixWebhookExtratoEExigenciasDaConta(t *testing.T) {
	var corpo atomic.Value
	s := servidorItau(t, &corpo)
	b, err := NovoItau(credItau(s, Sandbox), Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: s.pool})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p, err := b.CriarPix(ctx, PixPedido{TxID: "abcdefghijklmnopqrstuvwxyz0123", Valor: decimal.NewFromInt(10), Chave: "chave@nitrous.test"})
	if err != nil || p.Status != "ativa" || p.CopiaECola != "000201pix" {
		t.Fatalf("pix: %+v %v", p, err)
	}
	if err := b.RegistrarWebhook(ctx, "https://api.exemplo.test/aviso", "chave@nitrous.test"); err != nil {
		t.Fatalf("webhook: %v", err)
	}
	ex, err := b.Extrato(ctx, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC))
	if err != nil || len(ex.Lancamentos) != 2 {
		t.Fatalf("extrato: %+v %v", ex, err)
	}
	if l := ex.Lancamentos[0]; l.ID != "E1" || !l.Valor.Equal(decimal.NewFromInt(20)) || l.Documento != "11144477735" {
		t.Fatalf("crédito: %+v", l)
	}
	if l := ex.Lancamentos[1]; l.ID != "E1-Dd1" || !l.Valor.Equal(decimal.NewFromInt(-5)) {
		t.Fatalf("devolução (a não realizada fica de fora): %+v", l)
	}
	// agência, conta com dígito e carteira são obrigatórios; certificado sem par falha antes de chamar
	for _, c := range []Credenciais{{Agencia: "", Conta: "12345-6", Carteira: "109"}, {Agencia: "1", Conta: "12345", Carteira: "109"}, {Agencia: "1", Conta: "12345-6", Carteira: ""}, {Agencia: "1", Conta: "12345-6", Carteira: "1090"}} {
		c.CertPEM, c.ChavePEM = s.cert, s.chave
		if _, err := NovoItau(c, Opcoes{}); err == nil {
			t.Fatalf("aceitou conta incompleta: %+v", c)
		}
	}
	if _, err := NovoItau(Credenciais{Agencia: "1", Conta: "12345-6", Carteira: "109", CertPEM: []byte("x"), ChavePEM: []byte("y")}, Opcoes{}); err == nil {
		t.Fatal("aceitou certificado inválido")
	}
	// conta sem hífen: o último dígito é o verificador
	if id, err := itauBeneficiario("0123", "12345678"); err != nil || id != "012312345678" {
		t.Fatalf("beneficiário: %q %v", id, err)
	}
	// sem mTLS o servidor recusa (o cliente sem certificado não entra)
	sem := Credenciais{ClientID: "id-itau", ClientSecret: "segredo", Ambiente: Sandbox, Agencia: "1", Conta: "12345-6", Carteira: "109"}
	sem.CertPEM, sem.ChavePEM = s.cert, s.chave
	outroPool := x509.NewCertPool()
	semConfiar, _ := NovoItau(sem, Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: outroPool})
	if err := semConfiar.Testar(ctx); err == nil || !errors.Is(err, ErrIndisponivel) {
		t.Fatalf("servidor não confiável deveria falhar a conexão: %v", err)
	}
}

func TestItauTokenRecusadoVira401(t *testing.T) {
	var corpo atomic.Value
	s := servidorItau(t, &corpo)
	c := credItau(s, Producao) // produção usa /api/oauth/token
	c.ClientSecret = "errado"
	b, _ := NovoItau(c, Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: s.pool})
	err := b.Testar(context.Background())
	if !errors.Is(err, ErrNaoAutorizado) {
		t.Fatalf("esperava credencial recusada: %v", err)
	}
	c.ClientSecret = "segredo"
	b, _ = NovoItau(c, Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: s.pool})
	if err := b.Testar(context.Background()); err != nil {
		t.Fatalf("token de produção: %v", err)
	}
}

func servidorC6(t *testing.T, corpo *atomic.Value, cancelou *atomic.Bool) *servidorMTLS {
	var s *servidorMTLS
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/auth", func(w http.ResponseWriter, r *http.Request) {
		s.tokens.Add(1)
		_ = r.ParseForm()
		if r.Form.Get("client_id") != "id-c6" || r.Form.Get("client_secret") != "segredo" {
			http.Error(w, `{"title":"Unauthorized","status":401}`, http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-c6", "expires_in": 300})
	})
	mux.HandleFunc("POST /v1/bank_slips/", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) || r.Header.Get("partner-software-name") == "" {
			http.Error(w, "x", 400)
			return
		}
		b := lerJSON(r)
		corpo.Store(b)
		if b["external_reference_id"] != "0000000042" {
			http.Error(w, `{"title":"Bad Request","status":400,"detail":"external_reference_id inválido"}`, 400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "slip-1", "our_number": "123", "bar_code": "336", "digitable_line": "33.6"})
	})
	mux.HandleFunc("GET /v1/bank_slips/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		if r.PathValue("id") != "slip-1" {
			http.Error(w, `{"title":"Not Found","status":404}`, 404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "slip-1", "external_reference_id": "0000000042", "status": "PAID", "our_number": "123", "bar_code": "336.1", "digitable_line": "33.6 1",
			"due_date": "2026-12-20", "amount": 150.5, "payments": []map[string]any{{"date": "2026-12-19", "amount": 150.5}}})
	})
	mux.HandleFunc("PUT /v1/bank_slips/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		cancelou.Store(true)
		w.WriteHeader(204)
	})
	mux.HandleFunc("PUT /v2/pix/cob/{txid}", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"txid": r.PathValue("txid"), "status": "ATIVA", "pixCopiaECola": "000201c6", "valor": map[string]any{"original": "10.00"}})
	})
	mux.HandleFunc("PUT /v2/pix/webhook/{chave}", func(w http.ResponseWriter, r *http.Request) {
		if !bearer(w, r) {
			return
		}
		w.WriteHeader(204)
	})
	s = novoServidorMTLS(t, mux)
	return s
}

func TestC6EmiteConsultaCancelaEPix(t *testing.T) {
	var corpo atomic.Value
	var cancelou atomic.Bool
	s := servidorC6(t, &corpo, &cancelou)
	cred := Credenciais{ClientID: "id-c6", ClientSecret: "segredo", CertPEM: s.cert, ChavePEM: s.chave, Ambiente: Sandbox, Cobranca: true, Pix: true, Extrato: true}
	b, err := NovoC6(cred, Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: s.pool})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := b.Testar(ctx); err != nil {
		t.Fatal(err)
	}
	cod, err := b.EmitirCobranca(ctx, CobrancaPedido{SeuNumero: "000000000000042", Valor: decimal.RequireFromString("150.50"), Vencimento: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		Pagador:  Pagador{Nome: "Fulano de Tal com um nome muito comprido que passa de trinta e três", Documento: "11144477735", Endereco: "Rua das Flores, 123", Cidade: "Recife", UF: "pe", CEP: "50000-000"},
		MultaPct: decimal.NewFromInt(2), MoraMensalPc: decimal.NewFromInt(1), Mensagens: []string{"Não receber após 30 dias"}})
	if err != nil || cod != "slip-1" {
		t.Fatalf("emitir: %q %v", cod, err)
	}
	m := corpo.Load().(map[string]any)
	pg := m["payer"].(map[string]any)
	end := pg["address"].(map[string]any)
	if m["amount"] != 150.5 || m["due_date"] != "2026-12-20" || len(pg["name"].(string)) > 33 || pg["tax_id"] != "11144477735" || end["number"] != float64(123) || end["state"] != "PE" || end["zip_code"] != "50000000" ||
		m["fine"].(map[string]any)["type"] != "P" || m["interest"].(map[string]any)["value"] != float64(1) || m["instructions"].([]any)[0] != "Não receber após 30 dias" {
		t.Fatalf("corpo: %v", m)
	}
	c, err := b.ConsultarCobranca(ctx, cod)
	if err != nil || c.Situacao != CobRecebida || !c.ValorRecebido.Equal(decimal.RequireFromString("150.5")) || c.NossoNumero != "123" || c.SeuNumero != "0000000042" || c.LinhaDigitavel != "3361" {
		t.Fatalf("consulta: %+v %v", c, err)
	}
	if _, err := b.ConsultarCobranca(ctx, "outro"); !ErroEhNaoEncontrado(err) {
		t.Fatalf("404: %v", err)
	}
	if err := b.CancelarCobranca(ctx, cod, "x"); err != nil || !cancelou.Load() {
		t.Fatalf("cancelar: %v", err)
	}
	if p, err := b.CriarPix(ctx, PixPedido{TxID: "abcdefghijklmnopqrstuvwxyz0123", Valor: decimal.NewFromInt(10), Chave: "c"}); err != nil || p.CopiaECola != "000201c6" {
		t.Fatalf("pix: %+v %v", p, err)
	}
	if err := b.RegistrarWebhook(ctx, "https://x.test/aviso", "chave"); err != nil {
		t.Fatal(err)
	}
	// recusa clara (400) traz a mensagem do banco; credencial errada vira «não autorizado»
	if _, err := b.EmitirCobranca(ctx, CobrancaPedido{SeuNumero: "000000000000043", Valor: decimal.NewFromInt(1)}); err == nil || !strings.Contains(err.Error(), "external_reference_id inválido") {
		t.Fatalf("recusa: %v", err)
	}
	cred.ClientSecret = "errado"
	ruim, _ := NovoC6(cred, Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: s.pool})
	if err := ruim.Testar(ctx); !errors.Is(err, ErrNaoAutorizado) {
		t.Fatalf("credencial errada: %v", err)
	}
	if _, err := b.PDFCobranca(ctx, cod); err == nil {
		t.Fatal("o C6 não tem PDF pela API")
	}
	if id, err := b.BuscarCobranca(ctx, "x", time.Time{}, time.Time{}); id != "" || err != nil {
		t.Fatalf("buscar: %q %v", id, err)
	}
}

func TestSeuNumeroDoBancoEInfos(t *testing.T) {
	if SeuNumeroDoBanco(BancoInter, "000000000000042") != "000000000000042" || SeuNumeroDoBanco(BancoItau, "000000000000042") != "0000000042" || SeuNumeroDoBanco(BancoC6, "123") != "123" {
		t.Fatal("seuNumero cortado errado")
	}
	if got := strings.Join(Codigos(), ","); got != "001,077,237,336,341,748,756" {
		t.Fatalf("bancos: %s", got)
	}
	if i, ok := InfoDe(BancoItau); !ok || !i.ExigeConta || i.PDF {
		t.Fatalf("info Itaú: %+v", i)
	}
}
