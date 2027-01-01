package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// CON-02d: o cliente real do Sicredi contra um servidor TLS local (sem mTLS: a API do Sicredi não usa certificado de cliente) que imita o
// contrato da documentação pública. O banco de verdade nunca é chamado.

const sicrediTok = "tok-sicredi"

type sicrediCapturas struct{ emissao, consulta, baixa, token, cab atomic.Value }

type servidorSicredi struct {
	srv    *httptest.Server
	pool   *x509.CertPool
	tokens atomic.Int32
}

func servidorSicrediDe(t *testing.T, cap *sicrediCapturas, consulta map[string]any, status422 bool) *servidorSicredi {
	s := &servidorSicredi{}
	mux := http.NewServeMux()
	autorizado := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer "+sicrediTok || r.Header.Get("x-api-key") != "chave-app" {
			http.Error(w, `{"message":"token inválido"}`, http.StatusUnauthorized)
			return false
		}
		cap.cab.Store(map[string]string{"cooperativa": r.Header.Get("cooperativa"), "posto": r.Header.Get("posto"), "benef": r.Header.Get("codigoBeneficiario")})
		return true
	}
	mux.HandleFunc("POST /auth/openapi/token", func(w http.ResponseWriter, r *http.Request) {
		s.tokens.Add(1)
		_ = r.ParseForm()
		cap.token.Store(map[string]string{"grant": r.Form.Get("grant_type"), "user": r.Form.Get("username"), "scope": r.Form.Get("scope"), "ctx": r.Header.Get("context"), "key": r.Header.Get("x-api-key")})
		if r.Form.Get("username") != "123456789" || r.Form.Get("password") != "acesso-sicredi" || r.Form.Get("grant_type") != "password" || r.Header.Get("x-api-key") != "chave-app" {
			http.Error(w, `{"error":"invalid_grant","error_description":"credenciais inválidas"}`, http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"` + sicrediTok + `","token_type":"Bearer","expires_in":300,"refresh_token":"r","refresh_expires_in":1800,"scope":"cobranca"}`))
	})
	mux.HandleFunc("POST /cobranca/boleto/v1/boletos", func(w http.ResponseWriter, r *http.Request) {
		if !autorizado(w, r) {
			return
		}
		b := lerJSON(r)
		cap.emissao.Store(b)
		if status422 {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"message":"Pagador com CPF inválido"}`))
			return
		}
		_, _ = w.Write([]byte(`{"txid":"TX1","qrCode":"00020126SICREDI","linhaDigitavel":"74891.12345 67890.123456 78901.234567 1 91110000015050","codigoBarras":"74891911100000150501234567890123456789012345","cooperativa":"6789","posto":"03","nossoNumero":"221000017"}`))
	})
	mux.HandleFunc("GET /cobranca/boleto/v1/boletos", func(w http.ResponseWriter, r *http.Request) {
		if !autorizado(w, r) {
			return
		}
		cap.consulta.Store(map[string]string{"benef": r.URL.Query().Get("codigoBeneficiario"), "nosso": r.URL.Query().Get("nossoNumero")})
		if r.URL.Query().Get("nossoNumero") == "999999999" {
			http.Error(w, `{"message":"Boleto não encontrado"}`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(consulta)
	})
	mux.HandleFunc("PATCH /cobranca/boleto/v1/boletos/{nosso}/baixa", func(w http.ResponseWriter, r *http.Request) {
		if !autorizado(w, r) {
			return
		}
		cap.baixa.Store(r.PathValue("nosso"))
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"statusComando":"MOVIMENTO_ENVIADO"}`))
	})
	_, _, ca, caKey := parPEM(t, "CA teste", nil, nil, false)
	srvCert, srvKey, _, _ := parPEM(t, "servidor", ca, caKey, true)
	s.pool = x509.NewCertPool()
	s.pool.AddCert(ca)
	par, err := tls.X509KeyPair(srvCert, srvKey)
	if err != nil {
		t.Fatal(err)
	}
	s.srv = httptest.NewUnstartedServer(mux)
	s.srv.TLS = &tls.Config{Certificates: []tls.Certificate{par}} // sem exigir certificado de cliente
	s.srv.StartTLS()
	t.Cleanup(s.srv.Close)
	return s
}

func credSicredi() Credenciais {
	return Credenciais{ClientID: "chave-app", ClientSecret: "acesso-sicredi", Ambiente: Producao, Convenio: "12345", Carteira: "3", Agencia: "6789", Conta: "12345-6", Cobranca: true}
}

func opSicredi(s *servidorSicredi) Opcoes {
	return Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: s.pool}
}

func pedidoSicredi() CobrancaPedido {
	return CobrancaPedido{SeuNumero: "000000000000042", Valor: decimal.RequireFromString("150.50"), Vencimento: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		Pagador:  Pagador{Nome: "Fulano de Tal", Documento: "11144477735", Endereco: "Rua das Flores, 123", Cidade: "Recife", UF: "pe", CEP: "50000-000"},
		MultaPct: decimal.NewFromInt(2), MoraMensalPc: decimal.NewFromInt(1), Mensagens: []string{"Obrigado"}}
}

func TestSicrediEmiteConsultaLiquidaEBaixaSemCertificado(t *testing.T) {
	var cap sicrediCapturas
	s := servidorSicrediDe(t, &cap, map[string]any{"situacao": "LIQUIDADO PIX", "nossoNumero": "221000017", "seuNumero": "0000000042", "valorNominal": 150.5, "dataVencimento": "2026-12-20",
		"linhaDigitavel": "7489.1", "txId": "TX1", "codigoQrCode": "00020126SICREDI", "dadosLiquidacao": map[string]any{"data": "2026-12-19T22:01:43-03:00", "valor": 150.5}}, false)
	b, err := NovoSicredi(credSicredi(), opSicredi(s)) // sem CertPEM nem ChavePEM
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := b.Testar(ctx); err != nil {
		t.Fatal(err)
	}
	if tk := cap.token.Load().(map[string]string); tk["grant"] != "password" || tk["user"] != "123456789" || tk["scope"] != "cobranca" || tk["ctx"] != "COBRANCA" || tk["key"] != "chave-app" {
		t.Fatalf("token: %v", tk)
	}
	cod, err := b.EmitirCobranca(ctx, pedidoSicredi())
	if err != nil || cod != "221000017" {
		t.Fatalf("emitir: %q %v", cod, err)
	}
	m := cap.emissao.Load().(map[string]any)
	pg := m["pagador"].(map[string]any)
	if m["tipoCobranca"] != "HIBRIDO" || m["codigoBeneficiario"] != "12345" || m["seuNumero"] != "0000000042" || m["dataVencimento"] != "2026-12-20" || m["valor"] != 150.5 ||
		m["especieDocumento"] != "DUPLICATA_MERCANTIL_INDICACAO" || m["tipoMulta"] != "B - PERCENTUAL" || m["multa"] != float64(2) || m["tipoJuros"] != "B - PERCENTUAL" || m["tipoJurosPercentual"] != "MENSAL" ||
		m["juros"] != float64(1) || m["dataInicioJuros"] != nil || m["dataInicioMulta"] != nil || pg["tipoPessoa"] != "PESSOA_FISICA" || pg["documento"] != "11144477735" || pg["uf"] != "PE" || pg["cep"] != "50000000" {
		t.Fatalf("corpo: %v", m)
	}
	if cab := cap.cab.Load().(map[string]string); cab["cooperativa"] != "6789" || cab["posto"] != "03" {
		t.Fatalf("cabeçalhos: %v", cab)
	}
	c, err := b.ConsultarCobranca(ctx, cod)
	if err != nil || c.Situacao != CobRecebida || !c.ValorRecebido.Equal(decimal.RequireFromString("150.5")) || c.RecebidoEm.Format("2006-01-02") != "2026-12-19" || c.OrigemRecebimento != "PIX" ||
		c.Vencimento.Format("2006-01-02") != "2026-12-20" || c.PixCopiaECola != "00020126SICREDI" || c.TxID != "TX1" {
		t.Fatalf("consulta: %+v %v", c, err)
	}
	if k := cap.consulta.Load().(map[string]string); k["benef"] != "12345" || k["nosso"] != cod {
		t.Fatalf("consulta: %v", k)
	}
	if err := b.CancelarCobranca(ctx, cod, "x"); err != nil {
		t.Fatal(err)
	}
	if cap.baixa.Load() != cod || cap.cab.Load().(map[string]string)["benef"] != "12345" {
		t.Fatalf("baixa: %v %v", cap.baixa.Load(), cap.cab.Load())
	}
	if id, err := b.BuscarCobranca(ctx, "000000000000042", time.Time{}, time.Time{}); err != nil || id != "" {
		t.Fatalf("buscar: %q %v", id, err)
	}
	if _, err := b.ConsultarCobranca(ctx, "999999999"); !errors.Is(err, ErrNaoEncontrado) {
		t.Fatalf("inexistente: %v", err)
	}
	if n := s.tokens.Load(); n > 2 { // o token fica em cache entre as chamadas
		t.Fatalf("pediu o token %d vezes", n)
	}
}

func TestSicrediPagoSemValorOuForaDeEscalaNaoBaixaEAbertoNaoPaga(t *testing.T) {
	for nome, tc := range map[string]struct {
		x    map[string]any
		quer string
	}{
		"liquidado sem valor":     {map[string]any{"situacao": "LIQUIDADO", "valorNominal": 150.5}, CobMarcada},
		"valor em centavos":       {map[string]any{"situacao": "LIQUIDADO", "valorNominal": 150.5, "dadosLiquidacao": map[string]any{"valor": 15050}}, CobMarcada},
		"valor plausível":         {map[string]any{"situacao": "LIQUIDADO REDE", "valorNominal": 150.5, "dadosLiquidacao": map[string]any{"valor": 150.6, "data": "2026-12-19"}}, CobRecebida},
		"em carteira":             {map[string]any{"situacao": "EM CARTEIRA PIX", "valorNominal": 150.5, "dataVencimento": "2099-01-01"}, CobAReceber},
		"vencido":                 {map[string]any{"situacao": "VENCIDO"}, CobAtrasada},
		"baixado":                 {map[string]any{"situacao": "BAIXADO POR SOLICITACAO"}, CobCancelada},
		"em cartório":             {map[string]any{"situacao": "EM CARTORIO"}, CobProtesto},
		"em carteira já vencido":  {map[string]any{"situacao": "EM CARTEIRA", "dataVencimento": "2020-01-01"}, CobAtrasada},
		"situação ainda sem nome": {map[string]any{"valorNominal": 1}, CobEmitindo},
	} {
		s := servidorSicrediDe(t, new(sicrediCapturas), tc.x, false)
		b, _ := NovoSicredi(credSicredi(), opSicredi(s))
		c, err := b.ConsultarCobranca(context.Background(), "221000017")
		if err != nil || c.Situacao != tc.quer {
			t.Fatalf("%s: %+v %v", nome, c, err)
		}
		if c.Situacao != CobRecebida && c.ValorRecebido.IsPositive() {
			t.Fatalf("%s: valor recebido sem estar recebida", nome)
		}
	}
}

func TestSicrediRecusaDoBancoViraErroComOMotivoEJamaisVazaSegredo(t *testing.T) {
	s := servidorSicrediDe(t, new(sicrediCapturas), map[string]any{}, true)
	b, _ := NovoSicredi(credSicredi(), opSicredi(s))
	if _, err := b.EmitirCobranca(context.Background(), pedidoSicredi()); err == nil || !strings.Contains(err.Error(), "CPF inválido") {
		t.Fatalf("422: %v", err)
	}
	for nome, mut := range map[string]func(*Credenciais){
		"código de acesso errado": func(c *Credenciais) { c.ClientSecret = "errado-acesso" },
		"chave da aplicação":      func(c *Credenciais) { c.ClientID = "outra-chave" },
		"beneficiário":            func(c *Credenciais) { c.Convenio = "54321" },
	} {
		c := credSicredi()
		mut(&c)
		ruim, _ := NovoSicredi(c, opSicredi(s))
		err := ruim.Testar(context.Background())
		if !errors.Is(err, ErrNaoAutorizado) || strings.Contains(err.Error(), "errado-acesso") {
			t.Fatalf("%s: %v", nome, err)
		}
	}
}

func TestSicrediExigeChaveAcessoBeneficiarioCooperativaEPosto(t *testing.T) {
	s := servidorSicrediDe(t, new(sicrediCapturas), map[string]any{}, false)
	for nome, mut := range map[string]func(*Credenciais){
		"chave vazia": func(c *Credenciais) { c.ClientID = "" }, "acesso vazio": func(c *Credenciais) { c.ClientSecret = "" },
		"beneficiário vazio": func(c *Credenciais) { c.Convenio = "" }, "beneficiário curto": func(c *Credenciais) { c.Convenio = "1234" }, "beneficiário zero": func(c *Credenciais) { c.Convenio = "00000" },
		"cooperativa": func(c *Credenciais) { c.Agencia = "679" }, "conta": func(c *Credenciais) { c.Conta = "" }, "posto": func(c *Credenciais) { c.Carteira = "" }, "posto longo": func(c *Credenciais) { c.Carteira = "123" },
	} {
		c := credSicredi()
		mut(&c)
		if _, err := NovoSicredi(c, opSicredi(s)); err == nil {
			t.Fatalf("%s: deveria recusar", nome)
		}
	}
	// o simulado e a validação do service não pedem certificado, mas conferem o resto
	c := credSicredi()
	if _, err := NovoSimuladoDe(BancoSicredi, c); err != nil {
		t.Fatalf("simulado sem certificado: %v", err)
	}
	c.Convenio = "1"
	if _, err := NovoSimuladoDe(BancoSicredi, c); err == nil {
		t.Fatal("simulado deveria recusar o beneficiário")
	}
	if err := ValidarCredenciais(BancoSicredi, c); err == nil {
		t.Fatal("ValidarCredenciais deveria recusar")
	}
	if err := ValidarConta(BancoSicredi, "6789", "12345-6", "3"); err != nil {
		t.Fatal(err)
	}
	if i, ok := InfoDe(BancoSicredi); !ok || !i.GravaConvenio || !i.SemCertificado || !i.SemPix || !i.SoCobrancaInicial || !i.SemBusca || !i.DesligadoPorPadrao || !i.ExigeConta || i.ComVariacao || i.SeuNumeroMax != 10 {
		t.Fatalf("info: %+v", i)
	}
	if SeuNumeroDoBanco(BancoSicredi, "000000000000042") != "0000000042" {
		t.Fatal("seuNumero cortado errado")
	}
	b, _ := NovoSicredi(credSicredi(), opSicredi(s))
	ctx := context.Background()
	if _, err := b.CriarPix(ctx, PixPedido{}); err == nil {
		t.Fatal("sem Pix avulso")
	}
	if _, err := b.Extrato(ctx, time.Time{}, time.Time{}); err == nil {
		t.Fatal("sem extrato")
	}
	if _, err := b.PDFCobranca(ctx, "x"); err == nil {
		t.Fatal("sem PDF")
	}
}

func TestSicrediLeDatasComFusoESituacoes(t *testing.T) {
	if got := lerDataSicredi("2026-11-16T22:01:43-03:00").Format("2006-01-02 15:04"); got != "2026-11-16 22:01" {
		t.Fatalf("data com fuso: %s", got)
	}
	if got := lerDataSicredi("2026-11-16").Format("2006-01-02"); got != "2026-11-16" || !lerDataSicredi("lixo").IsZero() {
		t.Fatalf("data simples: %s", got)
	}
	for sit, quer := range map[string]string{"LIQUIDADO CARTORIO": CobRecebida, "LIQUIDADO COMPE": CobRecebida, "REJEITADO": CobFalha, "NEGATIVADO": CobAReceber, "PROTESTADO": CobProtesto} {
		if got := situacaoSicredi(sit); got != quer {
			t.Fatalf("%s: %s", sit, got)
		}
	}
}
