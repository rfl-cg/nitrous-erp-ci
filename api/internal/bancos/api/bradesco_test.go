package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// CON-02c: o cliente real do Bradesco contra um servidor TLS local que exige certificado de cliente (mTLS) e imita o contrato lido nas
// fontes públicas (ACBr). O banco de verdade nunca é chamado.

const (
	bradescoTok  = "tok-bradesco"
	bradescoCNPJ = "11222333000181"
)

type bradescoCapturas struct{ emissao, consulta, baixa, token atomic.Value }

// servidorBradesco responde o contrato lido nas fontes públicas; situacao e extras controlam a resposta da consulta.
func servidorBradesco(t *testing.T, cap *bradescoCapturas, consulta map[string]any, status207 bool) *servidorMTLS {
	var s *servidorMTLS
	mux := http.NewServeMux()
	autorizado := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer "+bradescoTok {
			http.Error(w, `{"code":"401","message":"token inválido"}`, http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("POST /auth/server-mtls/v2/token", func(w http.ResponseWriter, r *http.Request) {
		s.tokens.Add(1)
		_ = r.ParseForm()
		cap.token.Store(map[string]string{"grant": r.Form.Get("grant_type"), "id": r.Form.Get("client_id"), "scope": r.Form.Get("scope")})
		if r.Form.Get("client_id") != "id-bradesco" || r.Form.Get("client_secret") != "segredo-bradesco" || r.Form.Get("grant_type") != "client_credentials" {
			http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"` + bradescoTok + `","expires_in":300}`))
	})
	mux.HandleFunc("POST /boleto-hibrido/cobranca-registro/v1/gerarBoleto", func(w http.ResponseWriter, r *http.Request) {
		if !autorizado(w, r) {
			return
		}
		b := lerJSON(r)
		cap.emissao.Store(b)
		if status207 {
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`{"code":"207","message":"erro","details":[{"name":"nroCpfCnpjSacdo","value":"CPF/CNPJ do pagador inválido"}]}`))
			return
		}
		if b["nroCpfCnpjBenef"] != "11222333" || b["filCpfCnpjBenef"] != "0001" || b["digCpfCnpjBenef"] != "81" {
			http.Error(w, `{"code":"400","message":"beneficiário inválido"}`, 400)
			return
		}
		_, _ = w.Write([]byte(`{"ctitloCobrCdent":"` + b["ctitloCobrCdent"].(string) + `","linhaDig10":"23793.38128 60000.000003 00000.000401 1 91110000015050","codBarras10":"23791911000000150503812860000000000000000401","iconcPgtoSpi":"TX1","wqrcdPdraoMercd":"00020126BRADESCO"}`))
	})
	mux.HandleFunc("POST /boleto/cobranca-registro/v1/titulo-consultar", func(w http.ResponseWriter, r *http.Request) {
		if !autorizado(w, r) {
			return
		}
		b := lerJSON(r)
		cap.consulta.Store(b)
		if b["nossoNumero"] == "00000000999" {
			http.Error(w, `{"codigo":"404","mensagem":"Título não encontrado"}`, http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(consulta)
	})
	mux.HandleFunc("POST /boleto/cobranca-registro/v1/titulo-baixar", func(w http.ResponseWriter, r *http.Request) {
		if !autorizado(w, r) {
			return
		}
		cap.baixa.Store(lerJSON(r))
		_, _ = w.Write([]byte(`{"codigo":"200"}`))
	})
	s = novoServidorMTLS(t, mux)
	return s
}

func credBradesco(s *servidorMTLS) Credenciais {
	return Credenciais{ClientID: "id-bradesco", ClientSecret: "segredo-bradesco", CertPEM: s.cert, ChavePEM: s.chave, Ambiente: Producao, Convenio: bradescoCNPJ, Carteira: "9",
		Agencia: "1234", Conta: "123456-7", Cobranca: true}
}

func opBradesco(s *servidorMTLS) Opcoes {
	return Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: s.pool}
}

func pedidoBradesco() CobrancaPedido {
	return CobrancaPedido{SeuNumero: "000000000000042", Valor: decimal.RequireFromString("150.50"), Vencimento: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Emissao: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Pagador:  Pagador{Nome: "Fulano de Tal", Documento: "11144477735", Endereco: "Rua das Flores, 123", Bairro: "Centro", Cidade: "Recife", UF: "pe", CEP: "50000-000"},
		MultaPct: decimal.NewFromInt(2), MoraMensalPc: decimal.NewFromInt(1)}
}

func TestBradescoEmiteConsultaLiquidaEBaixa(t *testing.T) {
	var cap bradescoCapturas
	s := servidorBradesco(t, &cap, map[string]any{"situacao": "Liquidado", "nossoNumero": "42", "seuNumero": "00000000042", "valorNominal": 150.5, "valorTotalRecebimento": 150.5,
		"dataHoraSituacao": "2026-12-19", "dataVencimento": "20122026", "linhaDigitavel": "2379.3381", "codigoBarras": "2379"}, false)
	b, err := NovoBradesco(credBradesco(s), opBradesco(s))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := b.Testar(ctx); err != nil {
		t.Fatal(err)
	}
	if tk := cap.token.Load().(map[string]string); tk["grant"] != "client_credentials" || tk["id"] != "id-bradesco" || tk["scope"] != "" {
		t.Fatalf("token: %v", tk)
	}
	cod, err := b.EmitirCobranca(ctx, pedidoBradesco())
	if err != nil || cod != "00000000042" {
		t.Fatalf("emitir: %q %v", cod, err)
	}
	m := cap.emissao.Load().(map[string]any)
	// valores em centavos, datas dd.mm.aaaa, negociação = agência + conta sem dígito (18), nosso número com o dígito, boleto híbrido
	if m["vnmnalTitloCobr"] != float64(15050) || m["dvctoTitloCobr"] != "20.12.2026" || m["demisTitloCobr"] != "01.12.2026" || m["cnegocCobr"] != "123400000000123456" ||
		m["cidtfdProdCobr"] != "9" || m["cindcdCobrMisto"] != "S" || m["codigoBanco"] != float64(237) || m["ctitloCliCdent"] != "00000000042" || m["csglUfSacdo"] != "PE" ||
		m["ccepSacdoTitlo"] != "50000" || m["ccomplCepSacdo"] != "000" || m["nroCpfCnpjSacdo"] != "11144477735" || m["indCpfCnpjSacdo"] != "1" ||
		m["pmultaAplicVcto"] != float64(2) || m["ptxJuroVcto"] != float64(1) || !strings.HasPrefix(m["ctitloCobrCdent"].(string), "00000000042") || len(m["ctitloCobrCdent"].(string)) != 12 {
		t.Fatalf("corpo: %v", m)
	}
	c, err := b.ConsultarCobranca(ctx, cod)
	if err != nil || c.Situacao != CobRecebida || !c.ValorRecebido.Equal(decimal.RequireFromString("150.5")) || c.RecebidoEm.Format("2006-01-02") != "2026-12-19" ||
		c.Vencimento.Format("2006-01-02") != "2026-12-20" || c.LinhaDigitavel != "23793381" {
		t.Fatalf("consulta: %+v %v", c, err)
	}
	k := cap.consulta.Load().(map[string]any)
	cnpj := k["cpfCnpj"].(map[string]any)
	if k["negociacao"] != "12340123456" || k["produto"] != "9" || k["nossoNumero"] != cod || cnpj["cpfCnpj"] != "11222333" || cnpj["filial"] != "0001" || cnpj["controle"] != "81" {
		t.Fatalf("chave da consulta: %v", k)
	}
	if err := b.CancelarCobranca(ctx, cod, "x"); err != nil {
		t.Fatal(err)
	}
	if bx := cap.baixa.Load().(map[string]any); bx["codigoBaixa"] != "57" || bx["nossoNumero"] != cod {
		t.Fatalf("baixa: %v", bx)
	}
	// busca de uma emissão sem resposta: é uma consulta do código conhecido; título inexistente vira vazio
	if id, err := b.BuscarCobranca(ctx, "000000000000042", time.Time{}, time.Time{}); err != nil || id != cod {
		t.Fatalf("buscar: %q %v", id, err)
	}
	if id, err := b.BuscarCobranca(ctx, "000000000000999", time.Time{}, time.Time{}); err != nil || id != "" {
		t.Fatalf("buscar inexistente: %q %v", id, err)
	}
	// o token fica em cache entre as chamadas
	if n := s.tokens.Load(); n > 2 {
		t.Fatalf("pediu o token %d vezes", n)
	}
}

func TestBradescoPagoSemValorNaoBaixaEAbertoNaoPaga(t *testing.T) {
	for nome, tc := range map[string]struct {
		x    map[string]any
		quer string
	}{
		"liquidado sem valor": {map[string]any{"situacao": "Liquidado", "valorNominal": 150.5}, CobMarcada},
		"em aberto":           {map[string]any{"situacao": "EM ABERTO", "valorNominal": 150.5, "valorTotalRecebimento": 150.5, "dataVencimento": "2099-01-01"}, CobAReceber},
		"vencido":             {map[string]any{"situacao": "Vencido"}, CobAtrasada},
		"baixado":             {map[string]any{"situacao": "BAIXADO"}, CobCancelada},
	} {
		s := servidorBradesco(t, new(bradescoCapturas), tc.x, false)
		b, _ := NovoBradesco(credBradesco(s), opBradesco(s))
		c, err := b.ConsultarCobranca(context.Background(), "00000000042")
		if err != nil || c.Situacao != tc.quer {
			t.Fatalf("%s: %+v %v", nome, c, err)
		}
		if c.Situacao != CobRecebida && c.ValorRecebido.IsPositive() {
			t.Fatalf("%s: valor recebido sem estar recebida", nome)
		}
	}
}

func TestBradescoRecusaDoBancoViraErroComOMotivoEJamaisVazaSegredo(t *testing.T) {
	s := servidorBradesco(t, new(bradescoCapturas), map[string]any{}, true)
	b, _ := NovoBradesco(credBradesco(s), opBradesco(s))
	_, err := b.EmitirCobranca(context.Background(), pedidoBradesco())
	if err == nil || !strings.Contains(err.Error(), "CPF/CNPJ do pagador inválido") {
		t.Fatalf("207: %v", err)
	}
	c := credBradesco(s)
	c.ClientSecret = "errado-segredo"
	ruim, _ := NovoBradesco(c, opBradesco(s))
	err = ruim.Testar(context.Background())
	if !errors.Is(err, ErrNaoAutorizado) || strings.Contains(err.Error(), "errado-segredo") {
		t.Fatalf("credencial errada: %v", err)
	}
}

func TestBradescoExigeBeneficiarioProdutoAgenciaEConta(t *testing.T) {
	s := servidorBradesco(t, new(bradescoCapturas), map[string]any{}, false)
	for nome, mut := range map[string]func(*Credenciais){
		"cnpj vazio": func(c *Credenciais) { c.Convenio = "" }, "cnpj dígito errado": func(c *Credenciais) { c.Convenio = "11222333000180" }, "cnpj curto": func(c *Credenciais) { c.Convenio = "1122233300018" },
		"produto": func(c *Credenciais) { c.Carteira = "" }, "produto zero": func(c *Credenciais) { c.Carteira = "0" }, "agência": func(c *Credenciais) { c.Agencia = "" },
		"agência longa": func(c *Credenciais) { c.Agencia = "12345" }, "conta": func(c *Credenciais) { c.Conta = "" }, "conta longa": func(c *Credenciais) { c.Conta = "12345678-9" },
	} {
		c := credBradesco(s)
		mut(&c)
		if _, err := NovoBradesco(c, opBradesco(s)); err == nil {
			t.Fatalf("%s: deveria recusar", nome)
		}
		if _, err := NovoSimuladoDe(BancoBradesco, c); err == nil {
			t.Fatalf("simulado %s: deveria recusar", nome)
		}
		if err := ValidarCredenciais(BancoBradesco, c); err == nil {
			t.Fatalf("ValidarCredenciais %s: deveria recusar", nome)
		}
	}
	if err := ValidarConta(BancoBradesco, "1234", "123456-7", "9"); err != nil {
		t.Fatal(err)
	}
	if i, ok := InfoDe(BancoBradesco); !ok || !i.GravaConvenio || i.ComVariacao || !i.SemPix || !i.SoCobrancaInicial || !i.DesligadoPorPadrao || !i.ExigeConta || i.SemBusca || i.SeuNumeroMax != 11 {
		t.Fatalf("info: %+v", i)
	}
	if SeuNumeroDoBanco(BancoBradesco, "000000000000042") != "00000000042" {
		t.Fatal("seuNumero cortado errado")
	}
}

func TestBradescoCertificadoInvalidoOuRecusadoPeloBancoAvisaComClareza(t *testing.T) {
	s := servidorBradesco(t, new(bradescoCapturas), map[string]any{}, false)
	c := credBradesco(s)
	c.ChavePEM = []byte("-----BEGIN PRIVATE KEY-----\nlixo\n-----END PRIVATE KEY-----")
	if _, err := NovoBradesco(c, opBradesco(s)); err == nil || !strings.Contains(err.Error(), "não formam um par válido") {
		t.Fatalf("par inválido: %v", err)
	}
	outro := novoServidorMTLS(t, http.NewServeMux()) // par de outra CA: o banco rejeita no aperto de mão
	c = credBradesco(s)
	c.CertPEM, c.ChavePEM = outro.cert, outro.chave
	b, err := NovoBradesco(c, opBradesco(s))
	if err != nil {
		t.Fatal(err)
	}
	err = b.Testar(context.Background())
	if !errors.Is(err, ErrNaoAutorizado) || errors.Is(err, ErrIndisponivel) || !strings.Contains(err.Error(), "certificado") {
		t.Fatalf("certificado recusado: %v", err)
	}
}

func TestBradescoSoBoletoComPixEDVDoNossoNumero(t *testing.T) {
	s := servidorBradesco(t, new(bradescoCapturas), map[string]any{}, false)
	b, _ := NovoBradesco(credBradesco(s), opBradesco(s))
	ctx := context.Background()
	if _, err := b.CriarPix(ctx, PixPedido{}); err == nil {
		t.Fatal("sem Pix avulso")
	}
	if _, err := b.ConsultarPix(ctx, "x"); err == nil {
		t.Fatal("sem Pix avulso")
	}
	if _, err := b.Extrato(ctx, time.Time{}, time.Time{}); err == nil {
		t.Fatal("sem extrato")
	}
	if _, err := b.PDFCobranca(ctx, "x"); err == nil {
		t.Fatal("sem PDF")
	}
	if err := b.RegistrarWebhook(ctx, "https://x.test/aviso", "chave"); err != nil {
		t.Fatal(err)
	}
	// dígito: módulo 11, pesos 2 a 7, carteira 09 + nosso número de 11 posições (exemplo conferido à mão: 09 + 00000000019 → soma 84, resto 7, dígito 4)
	if dv := bradescoDV("9", "00000000019"); dv != "4" {
		t.Fatalf("dv: %s", dv)
	}
	if dv := bradescoDV("9", "00000000000"); dv != "3" { // soma 63, resto 8
		t.Fatalf("dv base: %s", dv)
	}
	for _, d := range []string{"20122026", "20.12.2026", "2026-12-20", "2026-12-20T10:00:00"} {
		if got := lerDataBradesco(d).Format("2006-01-02"); got != "2026-12-20" {
			t.Fatalf("data %q: %s", d, got)
		}
	}
	if !lerDataBradesco("lixo").IsZero() {
		t.Fatal("data inválida")
	}
}

func TestBradescoValorPagoEmEscalaImplausivelFicaParaConferencia(t *testing.T) {
	casos := map[string]struct {
		x    map[string]any
		quer string
	}{
		"reais nos dois":            {map[string]any{"situacao": "Liquidado", "valorNominal": 150.5, "valorTotalRecebimento": 150.5}, CobRecebida},
		"centavos no pago":          {map[string]any{"situacao": "Liquidado", "valorNominal": 150.5, "valorTotalRecebimento": 15050}, CobMarcada},
		"centavos no nominal":       {map[string]any{"situacao": "Liquidado", "valorNominal": 15050, "valorTotalRecebimento": 150.5}, CobMarcada},
		"pago com juros plausível":  {map[string]any{"situacao": "Liquidado", "valorNominal": 150.5, "valorTotalRecebimento": 153.2}, CobRecebida},
		"sem nominal, sem conferir": {map[string]any{"situacao": "Liquidado", "valorTotalRecebimento": 150.5}, CobRecebida},
	}
	for nome, tc := range casos {
		s := servidorBradesco(t, new(bradescoCapturas), tc.x, false)
		b, _ := NovoBradesco(credBradesco(s), opBradesco(s))
		c, err := b.ConsultarCobranca(context.Background(), "00000000042")
		if err != nil || c.Situacao != tc.quer || (c.Situacao == CobMarcada && c.ValorRecebido.IsPositive()) {
			t.Fatalf("%s: %+v %v", nome, c, err)
		}
	}
}

func TestBradescoMultaEMoraNoFormatoEscolhido(t *testing.T) {
	var cap bradescoCapturas
	s := servidorBradesco(t, &cap, map[string]any{}, false)
	b, _ := NovoBradesco(credBradesco(s), opBradesco(s))
	p := pedidoBradesco()
	p.MultaPct, p.MoraMensalPc = decimal.RequireFromString("2.5"), decimal.RequireFromString("0.33")
	if _, err := b.EmitirCobranca(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	m := cap.emissao.Load().(map[string]any)
	// escolha (confirmar a escala no sandbox): percentual com ponto decimal e 2 casas, não multiplicado por 100; início 1 dia após o vencimento
	if m["pmultaAplicVcto"] != 2.5 || m["ptxJuroVcto"] != 0.33 || m["qdiaInicMulta"] != float64(1) || m["qdiaInicJuro"] != float64(1) || m["vmultaAtrsoPgto"] != float64(0) || m["vdiaJuroMora"] != float64(0) {
		t.Fatalf("multa e mora: %v", m)
	}
	p.MultaPct, p.MoraMensalPc = decimal.Zero, decimal.Zero
	_, _ = b.EmitirCobranca(context.Background(), p)
	if m = cap.emissao.Load().(map[string]any); m["pmultaAplicVcto"] != float64(0) || m["qdiaInicMulta"] != float64(0) || m["ptxJuroVcto"] != float64(0) {
		t.Fatalf("sem multa e mora: %v", m)
	}
}

func TestBradescoNossoNumeroCarregaODigitoInclusoP(t *testing.T) {
	// resto 1 vira «P», resto 0 vira «0»; procura um nosso número de cada caso (pesos 2 a 7, carteira 09)
	var achouP, achou0 string
	for n := 0; n < 200 && (achouP == "" || achou0 == ""); n++ {
		nosso := padEsq(strconv.Itoa(n), 11)
		switch bradescoDV("9", nosso) {
		case "P":
			achouP = nosso
		case "0":
			achou0 = nosso
		}
	}
	if achouP == "" || achou0 == "" {
		t.Fatalf("sem exemplos: P=%q 0=%q", achouP, achou0)
	}
	s := servidorBradesco(t, new(bradescoCapturas), map[string]any{"situacao": "EM ABERTO", "dataVencimento": "2099-01-01"}, false)
	b, _ := NovoBradesco(credBradesco(s), opBradesco(s))
	c, err := b.ConsultarCobranca(context.Background(), achouP)
	if err != nil || c.NossoNumero != achouP+"P" || c.Codigo != achouP {
		t.Fatalf("nosso número com dígito: %+v %v", c, err)
	}
}

func TestErroDeUsaDetailsSoSemMensagem(t *testing.T) {
	if e := erroDe(400, []byte(`{"message":"geral","details":[{"name":"x","value":"motivo"}]}`), 0).(*ErroBanco); e.Mensagem != "geral" {
		t.Fatalf("com message: %q", e.Mensagem)
	}
	if e := erroDe(400, []byte(`{"details":[{"name":"x","value":"motivo"}]}`), 0).(*ErroBanco); e.Mensagem != "motivo" {
		t.Fatalf("sem message: %q", e.Mensagem)
	}
}
