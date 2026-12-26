package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// CON-02: o cliente real do Banco do Brasil contra um servidor TLS local (mTLS) que imita o contrato lido nas fontes públicas. O banco de
// verdade nunca é chamado.

const (
	bbConv   = "1234567"
	bbNosso  = "00012345670000000042" // «000» + convênio + 10 últimos dígitos do seuNumero
	bbAppKey = "chave-app-bb"
)

func bbAutorizado(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Authorization") != "Bearer tok-bb" {
		http.Error(w, `{"erros":[{"codigo":"401","mensagem":"token inválido"}]}`, http.StatusUnauthorized)
		return false
	}
	if r.URL.Query().Get("gw-dev-app-key") != bbAppKey {
		http.Error(w, `{"erros":[{"codigo":"403","mensagem":"chave de aplicação inválida"}]}`, http.StatusForbidden)
		return false
	}
	return true
}

func servidorBB(t *testing.T, corpo *atomic.Value, baixou *atomic.Bool, escopo *atomic.Value) *servidorMTLS {
	var s *servidorMTLS
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		s.tokens.Add(1)
		id, seg, ok := r.BasicAuth()
		_ = r.ParseForm()
		if !ok || id != "id-bb" || seg != "segredo" || r.Form.Get("grant_type") != "client_credentials" {
			http.Error(w, `{"error":"invalid_client","error_description":"credenciais inválidas"}`, http.StatusUnauthorized)
			return
		}
		escopo.Store(r.Form.Get("scope"))
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-bb", "expires_in": 600})
	})
	mux.HandleFunc("POST /cobrancas/v2/boletos", func(w http.ResponseWriter, r *http.Request) {
		if !bbAutorizado(w, r) {
			return
		}
		b := lerJSON(r)
		corpo.Store(b)
		if b["numeroTituloCliente"] != bbNosso {
			http.Error(w, `{"erros":[{"codigo":"4","mensagem":"numeroTituloCliente inválido"}]}`, 400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"numero": bbNosso, "linhaDigitavel": "00190.00009 01234.567005 00000.042172 1 99990000015050",
			"codigoBarraNumerico": "00191999900000150500000012345670000000042", "qrCode": map[string]any{"url": "pix.bb/x", "txId": "txbb", "emv": "000201bb"}})
	})
	mux.HandleFunc("GET /cobrancas/v2/boletos/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !bbAutorizado(w, r) {
			return
		}
		if r.URL.Query().Get("numeroConvenio") != bbConv {
			http.Error(w, `{"erros":[{"codigo":"1","mensagem":"numeroConvenio obrigatório"}]}`, 400)
			return
		}
		if r.PathValue("id") != bbNosso {
			http.Error(w, `{"erros":[{"codigo":"404","mensagem":"título não encontrado"}]}`, 404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"codigoEstadoTituloCobranca": 6, "dataVencimentoTituloCobranca": "20.12.2026", "valorOriginalTituloCobranca": 150.5,
			"valorPagoSacadoTituloCobranca": 150.5, "dataRecebimentoTitulo": "19.12.2026", "codigoLinhaDigitavel": "00190.00009 01234.567005 00000.042172 1 99990000015050",
			"textoCodigoBarrasTituloCobranca": "00191999900000150500000012345670000000042", "numeroTituloBeneficiario": "0000000042", "qrCode": map[string]any{"txId": "txbb", "emv": "000201bb"}})
	})
	mux.HandleFunc("POST /cobrancas/v2/boletos/{id}/baixar", func(w http.ResponseWriter, r *http.Request) {
		if !bbAutorizado(w, r) {
			return
		}
		if lerJSON(r)["numeroConvenio"] != float64(1234567) {
			http.Error(w, `{"erros":[{"mensagem":"convênio"}]}`, 400)
			return
		}
		baixou.Store(true)
		_ = json.NewEncoder(w).Encode(map[string]any{"numeroContratoCobranca": 1})
	})
	mux.HandleFunc("PUT /pix/v2/cob/{txid}", func(w http.ResponseWriter, r *http.Request) {
		if !bbAutorizado(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"txid": r.PathValue("txid"), "status": "ATIVA", "pixCopiaECola": "000201bbpix", "valor": map[string]any{"original": "10.00"}})
	})
	mux.HandleFunc("GET /pix/v2/cob/{txid}", func(w http.ResponseWriter, r *http.Request) {
		if !bbAutorizado(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"txid": r.PathValue("txid"), "status": "CONCLUIDA", "pixCopiaECola": "000201bbpix", "valor": map[string]any{"original": "10.00"},
			"pix": []map[string]any{{"endToEndId": "E1", "valor": "10.00", "horario": "2026-12-01T10:00:00Z"}}})
	})
	mux.HandleFunc("PUT /pix/v2/webhook/{chave}", func(w http.ResponseWriter, r *http.Request) {
		if !bbAutorizado(w, r) {
			return
		}
		w.WriteHeader(201)
	})
	s = novoServidorMTLS(t, mux)
	return s
}

func credBB(s *servidorMTLS) Credenciais {
	return Credenciais{ClientID: "id-bb", ClientSecret: "segredo", CertPEM: s.cert, ChavePEM: s.chave, Ambiente: Sandbox, Convenio: bbConv, Carteira: "17", Variacao: "35", AppKey: bbAppKey,
		Cobranca: true, Pix: true, Extrato: true}
}

func TestBBEmiteConsultaBuscaCancelaEPix(t *testing.T) {
	var corpo, escopo atomic.Value
	var baixou atomic.Bool
	s := servidorBB(t, &corpo, &baixou, &escopo)
	cred := credBB(s)
	b, err := NovoBB(cred, Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: s.pool})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := b.Testar(ctx); err != nil {
		t.Fatal(err)
	}
	if e, _ := escopo.Load().(string); !strings.Contains(e, "cobrancas.boletos-requisicao") || !strings.Contains(e, "cob.write") {
		t.Fatalf("escopos: %q", e)
	}
	cod, err := b.EmitirCobranca(ctx, CobrancaPedido{SeuNumero: "000000000000042", Valor: decimal.RequireFromString("150.50"), Vencimento: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		Emissao:  time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Pagador:  Pagador{Nome: "Fulano de Tal", Documento: "11144477735", Endereco: "Rua das Flores, 123", Bairro: "Centro", Cidade: "Recife", UF: "pe", CEP: "50000-000"},
		MultaPct: decimal.NewFromInt(2), MoraMensalPc: decimal.NewFromInt(1), Mensagens: []string{"Não receber após 30 dias"}})
	if err != nil || cod != bbNosso {
		t.Fatalf("emitir: %q %v", cod, err)
	}
	m := corpo.Load().(map[string]any)
	pg := m["pagador"].(map[string]any)
	if m["numeroConvenio"] != float64(1234567) || m["numeroCarteira"] != float64(17) || m["numeroVariacaoCarteira"] != float64(35) || m["dataVencimento"] != "20.12.2026" ||
		m["dataEmissao"] != "01.12.2026" || m["valorOriginal"] != 150.5 || m["indicadorPix"] != "S" || m["numeroTituloBeneficiario"] != "0000000042" ||
		pg["tipoInscricao"] != float64(1) || pg["numeroInscricao"] != float64(11144477735) || pg["uf"] != "PE" || pg["cep"] != float64(50000000) ||
		m["multa"].(map[string]any)["tipo"] != float64(2) || m["jurosMora"].(map[string]any)["porcentagem"] != float64(1) || m["mensagemBloquetoOcorrencia"] != "Não receber após 30 dias" {
		t.Fatalf("corpo: %v", m)
	}
	c, err := b.ConsultarCobranca(ctx, cod)
	if err != nil || c.Situacao != CobRecebida || !c.ValorRecebido.Equal(decimal.RequireFromString("150.5")) || c.SeuNumero != "0000000042" || c.PixCopiaECola != "000201bb" ||
		c.RecebidoEm.Format("2006-01-02") != "2026-12-19" || c.Vencimento.Format("2006-01-02") != "2026-12-20" || c.TxID != "txbb" {
		t.Fatalf("consulta: %+v %v", c, err)
	}
	// o código é conhecido antes da emissão: a busca é uma consulta (404 = não registrado)
	if id, err := b.BuscarCobranca(ctx, "000000000000042", time.Time{}, time.Time{}); err != nil || id != bbNosso {
		t.Fatalf("buscar: %q %v", id, err)
	}
	if id, err := b.BuscarCobranca(ctx, "000000000000099", time.Time{}, time.Time{}); err != nil || id != "" {
		t.Fatalf("buscar inexistente: %q %v", id, err)
	}
	if err := b.CancelarCobranca(ctx, cod, "x"); err != nil || !baixou.Load() {
		t.Fatalf("baixar: %v", err)
	}
	p, err := b.CriarPix(ctx, PixPedido{TxID: "abcdefghijklmnopqrstuvwxyz0123", Valor: decimal.NewFromInt(10), Chave: "c"})
	if err != nil || p.CopiaECola != "000201bbpix" {
		t.Fatalf("pix: %+v %v", p, err)
	}
	if p, err := b.ConsultarPix(ctx, "abcdefghijklmnopqrstuvwxyz0123"); err != nil || p.Status != "concluida" || !p.ValorPago.Equal(decimal.NewFromInt(10)) {
		t.Fatalf("consulta pix: %+v %v", p, err)
	}
	if err := b.RegistrarWebhook(ctx, "https://x.test/aviso", "chave"); err != nil {
		t.Fatal(err)
	}
	if err := b.RegistrarWebhook(ctx, "https://x.test/aviso", ""); err == nil {
		t.Fatal("sem chave Pix não registra")
	}
	if _, err := b.PDFCobranca(ctx, cod); err == nil {
		t.Fatal("o BB não tem PDF pela API")
	}
}

func TestBBErrosViramErroDeDominio(t *testing.T) {
	var corpo, escopo atomic.Value
	var baixou atomic.Bool
	s := servidorBB(t, &corpo, &baixou, &escopo)
	cred := credBB(s)
	op := Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: s.pool}
	ctx := context.Background()
	b, _ := NovoBB(cred, op)
	// recusa clara (400) traz a mensagem do banco, no formato «erros»
	if _, err := b.EmitirCobranca(ctx, CobrancaPedido{SeuNumero: "000000000000043", Valor: decimal.NewFromInt(1)}); err == nil || !strings.Contains(err.Error(), "numeroTituloCliente inválido") {
		t.Fatalf("recusa: %v", err)
	}
	// chave de aplicação errada: 403 do gateway vira «não autorizado»
	cred.AppKey = "outra"
	ruim, _ := NovoBB(cred, op)
	if _, err := ruim.ConsultarCobranca(ctx, bbNosso); !errors.Is(err, ErrNaoAutorizado) {
		t.Fatalf("chave errada: %v", err)
	}
	// credencial errada no token
	cred = credBB(s)
	cred.ClientSecret = "errado"
	ruim, _ = NovoBB(cred, op)
	if err := ruim.Testar(ctx); !errors.Is(err, ErrNaoAutorizado) {
		t.Fatalf("credencial errada: %v", err)
	}
	if _, err := b.ConsultarCobranca(ctx, "outro"); !ErroEhNaoEncontrado(err) {
		t.Fatalf("404: %v", err)
	}
}

func TestBBExigeConvenioCarteiraVariacaoEChave(t *testing.T) {
	s := servidorBB(t, new(atomic.Value), new(atomic.Bool), new(atomic.Value))
	op := Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: s.pool}
	for nome, mut := range map[string]func(*Credenciais){
		"convenio": func(c *Credenciais) { c.Convenio = "123" }, "carteira": func(c *Credenciais) { c.Carteira = "" },
		"variacao": func(c *Credenciais) { c.Variacao = "" }, "carteira letras": func(c *Credenciais) { c.Carteira = "1x" }, "variacao letras": func(c *Credenciais) { c.Variacao = "3a" }, "chave": func(c *Credenciais) { c.AppKey = " " },
	} {
		c := credBB(s)
		mut(&c)
		if _, err := NovoBB(c, op); err == nil {
			t.Fatalf("%s: deveria recusar", nome)
		}
		if _, err := NovoSimuladoDe(BancoBB, c); err == nil {
			t.Fatalf("simulado %s: deveria recusar", nome)
		}
	}
	if i, ok := InfoDe(BancoBB); !ok || !i.ComVariacao || i.PDF || i.SemBusca || i.SeuNumeroMax != 10 {
		t.Fatalf("info: %+v", i)
	}
}

func TestBBEscopoNaoHabilitadoTemMensagemClara(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"invalid_scope","error_description":"scope inválido"}`, http.StatusBadRequest)
	})
	s := novoServidorMTLS(t, mux)
	cred := credBB(s)
	cred.Extrato = false
	b, _ := NovoBB(cred, Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: s.pool})
	err := b.Testar(context.Background())
	var eb *ErroBanco
	if !errors.As(err, &eb) || !strings.Contains(eb.Mensagem, "não tem o escopo") || !strings.Contains(eb.Mensagem, "cob.write") || strings.Contains(eb.Mensagem, "webhook") {
		t.Fatalf("escopo: %v", err)
	}
}

func TestBBPixURLTrocaSoOServidorPix(t *testing.T) {
	var corpo, escopo atomic.Value
	var baixou atomic.Bool
	cob := servidorBB(t, &corpo, &baixou, &escopo)
	pix := servidorBB(t, &corpo, &baixou, &escopo)
	b, _ := NovoBB(credBB(cob), Opcoes{PixURL: pix.srv.URL, PermitirLocal: true, ConfiarEm: cob.pool})
	// sem BaseURL o token iria ao servidor oficial: aqui só conferimos o destino escolhido
	if got := b.(*bb).alvo(bbPixSandbox); got != pix.srv.URL {
		t.Fatalf("destino Pix: %s", got)
	}
	if got := b.(*bb).alvo(bbCobSandbox); got != bbCobSandbox {
		t.Fatalf("a Cobrança não muda: %s", got)
	}
}

func TestBBTituloInexistente(t *testing.T) {
	for _, c := range []struct {
		err  error
		quer bool
	}{{&ErroBanco{Status: 404}, true}, {&ErroBanco{Status: 400, Mensagem: "Título não encontrado"}, true}, {&ErroBanco{Status: 400, Mensagem: "numeroConvenio inválido"}, false},
		{&ErroBanco{Status: 500, Mensagem: "não encontrado"}, false}} {
		if tituloInexistente(c.err) != c.quer {
			t.Fatalf("%v", c.err)
		}
	}
}

func TestBBSituacoes(t *testing.T) {
	for cod, esperado := range map[int]string{1: CobAReceber, 3: CobAReceber, 5: CobProtesto, 6: CobRecebida, 7: CobCancelada, 12: CobRecebida} {
		if got := situacaoBB(cod); got != esperado {
			t.Fatalf("estado %d: %s != %s", cod, got, esperado)
		}
	}
}
