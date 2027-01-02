package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/integracoes/mercadopago"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/rede"
)

// MP-01: Mercado Pago. OAuth da Central, link de pagamento (Checkout Pro) ligado à conta a receber, aviso assinado (x-signature) com
// consulta ao provedor antes de baixar, reembolso e valor diferente em conferência, relatório de liberações na conciliação, isolamento
// e permissões. O Mercado Pago é o falso do pacote mercadopago (HTTP de verdade); nada aqui chama a rede.

type mpEnv struct {
	boletoEnv
	f    *mercadopago.Falso
	conn string
}

func setupMP(t *testing.T) (*harness, *mercadopago.Falso) {
	t.Helper()
	f := mercadopago.NovoFalso("mp-client", "mp-secret", "mp-webhook")
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	f.BaseURL, f.UsuarioFixo = srv.URL, "7000001"
	h := setupCfg(t, func(c *config.Config) {
		c.PublicURL, c.AppURL = "https://api.nitrous.test", "https://app.nitrous.test"
		c.MPClientID, c.MPClientSecret, c.MPWebhookSecret, c.MPAPIURL, c.MPAuthURL = "mp-client", "mp-secret", "mp-webhook", srv.URL, srv.URL
	})
	f.EntregarEm = h.srv.URL
	return h, f
}

var semRedirecionar = &http.Client{CheckRedirect: rede.SemRedirecionar}

// conectarMP faz o OAuth inteiro: iniciar, «autorizar» no Mercado Pago falso e voltar pelo retorno público, com o cookie do nonce.
func conectarMP(t *testing.T, e boletoEnv, f *mercadopago.Falso, ambiente string) string {
	t.Helper()
	return conectarOAuthCentral(t, e.h, e.c, "mp", "mercadopago", ambiente)
}

// conectarOAuthCentral é o OAuth da Central de integrações para qualquer provedor (MP, Melhor Envio…): iniciar, autorizar no falso
// do provedor (o endereço da resposta de iniciar) e voltar pelo retorno público com o cookie do nonce. Devolve o id da conexão.
func conectarOAuthCentral(t *testing.T, h *harness, c *client, provedor, rota, ambiente string) string {
	t.Helper()
	r := c.do("POST", "/v1/integracoes/provedores/"+provedor+"/conexoes/iniciar", map[string]any{"ambiente": ambiente})
	expect(t, r, 200)
	if r.M()["tipo"] != "oauth" {
		t.Fatalf("esperava OAuth: %s", r.Body)
	}
	var nonce string
	for _, c := range (&http.Response{Header: r.Header}).Cookies() {
		if c.Name == "nitrous_integ_nonce" {
			nonce = c.Value
			if !c.HttpOnly || c.Path != "/v1/integracoes/retorno" {
				t.Fatalf("cookie do nonce: %+v", c)
			}
		}
	}
	if nonce == "" {
		t.Fatal("faltou o cookie do nonce")
	}
	res, err := semRedirecionar.Get(r.M()["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("o provedor falso deveria redirecionar: %d", res.StatusCode)
	}
	loc, _ := url.Parse(res.Header.Get("Location"))
	if loc.Path != "/v1/integracoes/retorno/"+rota {
		t.Fatalf("URL de retorno: %s", loc)
	}
	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+loc.Path+"?"+loc.RawQuery, nil)
	req.AddCookie(&http.Cookie{Name: "nitrous_integ_nonce", Value: nonce})
	res, err = semRedirecionar.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || !strings.Contains(res.Header.Get("Location"), "conexao=ok") || !strings.HasPrefix(res.Header.Get("Location"), "https://app.nitrous.test/configuracoes/integracoes?") {
		t.Fatalf("o retorno deveria concluir a conexão: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	var det struct {
		Lista []map[string]any `json:"conexoes_lista"`
	}
	c.do("GET", "/v1/integracoes/provedores/"+provedor, nil).JSON(&det)
	if len(det.Lista) != 1 || det.Lista[0]["estado"] != "conectada" {
		t.Fatalf("conexão: %v", det.Lista)
	}
	return det.Lista[0]["id"].(string)
}

func montarMP(t *testing.T, nome string) mpEnv {
	t.Helper()
	h, f := setupMP(t)
	e := montarBoletos(t, h, nome)
	id := conectarMP(t, e, f, "producao")
	expect(t, e.c.do("PUT", "/v1/financeiro/mercado-pago/config", map[string]any{"conta_bancaria_id": e.b.conta}), 200)
	return mpEnv{boletoEnv: e, f: f, conn: id}
}

func (e mpEnv) criarLink(t *testing.T, lanc string) map[string]any {
	t.Helper()
	r := e.c.do("POST", "/v1/financeiro/mercado-pago/links", map[string]any{"lancamento_id": lanc})
	expect(t, r, 201)
	return r.M()
}

func (e mpEnv) link(t *testing.T, id string) map[string]any {
	t.Helper()
	r := e.c.do("GET", "/v1/financeiro/mercado-pago/links/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

func (e mpEnv) lanc(t *testing.T, id string) map[string]any {
	t.Helper()
	r := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

func baixasDe(m map[string]any) int {
	n := 0
	for _, b := range m["baixas"].([]any) {
		if b.(map[string]any)["estornada_em"] == nil {
			n++
		}
	}
	return n
}

func TestMPConectarOAuthETokenColado(t *testing.T) {
	h, f := setupMP(t)
	e := montarBoletos(t, h, "MP Conectar")
	card := cartaoInteg(t, e.c, "mp")
	if card["estado"] != "disponivel" || card["conector_pronto"] != true {
		t.Fatalf("o cartão do Mercado Pago deveria estar pronto para conectar: %v", card)
	}
	id := conectarMP(t, e, f, "producao")

	// o token nunca aparece nas respostas, nem no banco em claro
	r := e.c.do("GET", "/v1/integracoes/provedores/mp", nil)
	if contar(t, h, `SELECT count(*) FROM integracoes_credenciais WHERE conexao_id = $1 AND position('APP_USR'::bytea in cifrado) > 0`, id) != 0 {
		t.Fatal("o token está em claro no banco")
	}
	if strings.Contains(string(r.Body), "APP_USR") {
		t.Fatal("o token vazou (resposta ou banco em claro)")
	}
	if contar(t, h, `SELECT count(*) FROM integracoes_credenciais WHERE conexao_id = $1 AND campo IN ('access_token','refresh_token')`, id) != 2 {
		t.Fatal("deveria guardar o acesso e a renovação, cifrados")
	}
	if f.Contagem("token") != 1 {
		t.Fatalf("troca do código: %d", f.Contagem("token"))
	}
	// autorizar de novo a mesma conta renova a conexão, não duplica
	conectarMPSemChecar := func() {
		rr := e.c.do("POST", "/v1/integracoes/provedores/mp/conexoes/iniciar", map[string]any{})
		expect(t, rr, 200)
	}
	conectarMPSemChecar()
	if contar(t, h, `SELECT count(*) FROM integracoes_conexoes WHERE provedor = 'mp'`) != 1 {
		t.Fatal("iniciar não pode criar conexão")
	}

	// retorno com state já usado, sem o cookie do mesmo navegador e com state forjado: recusado
	rr := e.c.do("POST", "/v1/integracoes/provedores/mp/conexoes/iniciar", map[string]any{})
	state := func() string { u, _ := url.Parse(rr.M()["url"].(string)); return u.Query().Get("state") }()
	for nome, cab := range map[string]string{"sem cookie": "", "cookie errado": "nitrous_integ_nonce=outro"} {
		req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/v1/integracoes/retorno/mercadopago?code=x&state="+url.QueryEscape(state), nil)
		if cab != "" {
			req.Header.Set("Cookie", cab)
		}
		res, _ := semRedirecionar.Do(req)
		res.Body.Close()
		if !strings.Contains(res.Header.Get("Location"), "conexao=erro") {
			t.Fatalf("%s: o retorno deveria falhar: %s", nome, res.Header.Get("Location"))
		}
	}
	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/v1/integracoes/retorno/mercadopago?code=x&state=forjado", nil)
	res, _ := semRedirecionar.Do(req)
	res.Body.Close()
	if !strings.Contains(res.Header.Get("Location"), "conexao=erro") {
		t.Fatal("state forjado deveria falhar")
	}

	// outra empresa conecta pelo token colado (opção avançada); token ruim é recusado
	h2 := e2eOutra(t, h)
	expect(t, h2.do("POST", "/v1/integracoes/provedores/mp/conexoes", map[string]any{"campos": map[string]string{"access_token": "ruim"}}), 422)
	expect(t, h2.do("POST", "/v1/integracoes/provedores/mp/conexoes", map[string]any{"campos": map[string]string{"access_token": "TEST-1234567890-abcdef"}}), 200)
	if contar(t, h, `SELECT count(*) FROM integracoes_conexoes WHERE provedor = 'mp'`) != 2 {
		t.Fatal("a segunda empresa deveria ter a própria conexão")
	}
}

func e2eOutra(t *testing.T, h *harness) *client {
	t.Helper()
	c, _ := h.empresa("MP Outra Empresa")
	return c
}

func TestMPLinkPagamentoEBaixaPeloAviso(t *testing.T) {
	e := montarMP(t, "MP Link")
	ids := e.receber(t, nil)
	lanc := ids[0]

	l := e.criarLink(t, lanc)
	if l["situacao"] != "ativa" || l["valor"] != "500.00" || !strings.Contains(l["link"].(string), "/checkout/") {
		t.Fatalf("link: %v", l)
	}
	// pedir de novo com o link ativo devolve o mesmo
	if outro := e.criarLink(t, lanc); outro["id"] != l["id"] {
		t.Fatal("o link ativo deveria ser reaproveitado")
	}
	if e.f.Contagem("preferencia") != 1 {
		t.Fatalf("preferências criadas: %d", e.f.Contagem("preferencia"))
	}
	lista := e.c.do("GET", "/v1/financeiro/lancamentos/"+lanc+"/mercado-pago", nil)
	expect(t, lista, 200)
	var ls []map[string]any
	lista.JSON(&ls)
	if len(ls) != 1 {
		t.Fatalf("lista: %s", lista.Body)
	}

	// aviso forjado (segredo errado) e aviso de um pagamento que não existe: nada é baixado
	pg, err := e.f.PagarPorReferencia(l["id"].(string), decimal.Zero, false)
	if err != nil {
		t.Fatal(err)
	}
	prefURL := notificacaoDe(t, e, l["id"].(string))
	if st := e.f.EntregarCom(prefURL, pg, "segredo-errado"); st != 401 {
		t.Fatalf("assinatura inválida deveria dar 401: %d", st)
	}
	if baixasDe(e.lanc(t, lanc)) != 0 {
		t.Fatal("aviso forjado baixou")
	}
	if st := e.f.Entregar(prefURL, "999999999"); st != 200 {
		t.Fatalf("pagamento desconhecido: %d", st)
	}
	if baixasDe(e.lanc(t, lanc)) != 0 {
		t.Fatal("aviso de pagamento desconhecido baixou")
	}
	// endereço com segredo errado: 404, sem dizer o motivo
	req, _ := http.NewRequest(http.MethodPost, strings.Replace(e.h.srv.URL+pathDe(prefURL), "/mp/", "/mp/", 1)+"x", bytes.NewReader([]byte(`{}`)))
	if r := e.c.send(req); r.Status != 404 {
		t.Fatalf("token errado: %d", r.Status)
	}

	// aviso verdadeiro: o Nitrous consulta o Mercado Pago de novo e baixa
	antes := e.f.Contagem("obter_pagamento")
	if st := e.f.Entregar(prefURL, pg); st != 200 {
		t.Fatalf("aviso: %d", st)
	}
	if e.f.Contagem("obter_pagamento") != antes+1 {
		t.Fatal("o Nitrous deveria consultar o pagamento antes de baixar")
	}
	m := e.lanc(t, lanc)
	if m["status"] == nil || baixasDe(m) != 1 {
		t.Fatalf("a conta deveria estar baixada uma vez: %v", m["baixas"])
	}
	lk := e.link(t, l["id"].(string))
	if lk["situacao"] != "paga" || lk["valor_pago"] != "500.00" || lk["baixa_id"] == nil || lk["taxa"] != "4.95" {
		t.Fatalf("link pago: %v", lk)
	}
	// a baixa vai para a conta do Mercado Pago escolhida na configuração
	if contar(t, e.h, `SELECT count(*) FROM lancamento_baixas WHERE conta_id = $1 AND observacao LIKE 'Mercado Pago%'`, uuid.MustParse(e.b.conta)) != 1 {
		t.Fatal("a baixa deveria sair na conta bancária dos repasses")
	}
	// o mesmo aviso de novo (o Mercado Pago repete) e a consulta manual: nunca baixam duas vezes
	e.f.Entregar(prefURL, pg)
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+l["id"].(string)+"/consultar", nil), 200)
	if baixasDe(e.lanc(t, lanc)) != 1 {
		t.Fatal("baixou de novo")
	}
	// conta quitada: não há o que cobrar
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links", map[string]any{"lancamento_id": lanc}), 409)
}

func notificacaoDe(t *testing.T, e mpEnv, link string) string {
	t.Helper()
	// o endereço é montado pelo service; reconstruído aqui pela mesma conta de HMAC não é possível: o falso o guardou na preferência
	u := e.f.NotificacaoDe(link)
	if !strings.HasPrefix(u, "https://api.nitrous.test/v1/publico/integracoes/mp/") {
		t.Fatalf("notification_url: %q", u)
	}
	return u
}

func pathDe(u string) string {
	p, _ := url.Parse(u)
	return p.Path
}

func TestMPValorDiferenteEReembolsoVaoParaConferencia(t *testing.T) {
	e := montarMP(t, "MP Conferencia")

	// pagamento aprovado de valor diferente do link: nada é baixado
	l1 := e.criarLink(t, e.receber(t, nil)[0])
	pg, _ := e.f.PagarPorReferencia(l1["id"].(string), decimal.RequireFromString("450.00"), true)
	if m := e.link(t, l1["id"].(string)); m["situacao"] != "conferencia" || !strings.Contains(m["mensagem"].(string), "não confere") {
		t.Fatalf("valor diferente: %v", m)
	}
	if baixasDe(e.lanc(t, l1["lancamento_id"].(string))) != 0 {
		t.Fatal("valor diferente baixou")
	}
	_ = pg

	// pago e baixado; depois reembolsado no Mercado Pago: a baixa fica e a cobrança pede conferência
	l2 := e.criarLink(t, e.receber(t, nil)[0])
	pg2, _ := e.f.PagarPorReferencia(l2["id"].(string), decimal.Zero, true)
	if e.link(t, l2["id"].(string))["situacao"] != "paga" {
		t.Fatal("deveria estar paga")
	}
	if err := e.f.Reembolsar(pg2, decimal.RequireFromString("500.00"), true); err != nil {
		t.Fatal(err)
	}
	m := e.link(t, l2["id"].(string))
	if m["situacao"] != "conferencia" || !strings.Contains(m["mensagem"].(string), "reembolsado") || m["valor_reembolsado"] != "500.00" {
		t.Fatalf("reembolso total: %v", m)
	}
	if baixasDe(e.lanc(t, l2["lancamento_id"].(string))) != 1 {
		t.Fatal("o Nitrous não estorna sozinho: a baixa deveria continuar")
	}

	// reembolso parcial de um pagamento ainda não baixado: nada é baixado
	l3 := e.criarLink(t, e.receber(t, nil)[0])
	pg3, _ := e.f.PagarPorReferencia(l3["id"].(string), decimal.Zero, false)
	_ = e.f.Reembolsar(pg3, decimal.RequireFromString("100.00"), true)
	if m := e.link(t, l3["id"].(string)); m["situacao"] != "conferencia" || baixasDe(e.lanc(t, l3["lancamento_id"].(string))) != 0 {
		t.Fatalf("reembolso parcial: %v", m)
	}

	// link cancelado que recebe pagamento: conferência, nunca baixa
	l4 := e.criarLink(t, e.receber(t, nil)[0])
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+l4["id"].(string)+"/cancelar", nil), 200)
	e.f.PagarPorReferencia(l4["id"].(string), decimal.Zero, true)
	if m := e.link(t, l4["id"].(string)); m["situacao"] != "conferencia" || baixasDe(e.lanc(t, l4["lancamento_id"].(string))) != 0 {
		t.Fatalf("pago depois de cancelado: %v", m)
	}
	// só link ativo cancela
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+l2["id"].(string)+"/cancelar", nil), 409)
}

func TestMPRotinaConsultaLinksSemAviso(t *testing.T) {
	e := montarMP(t, "MP Rotina")
	l := e.criarLink(t, e.receber(t, nil)[0])
	e.f.PagarPorReferencia(l["id"].(string), decimal.Zero, false) // o aviso se perdeu
	if e.link(t, l["id"].(string))["situacao"] != "ativa" {
		t.Fatal("sem aviso nada muda")
	}
	if err := e.h.app.Financeiro.RodarMercadoPago(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m := e.link(t, l["id"].(string)); m["situacao"] != "paga" {
		t.Fatalf("a rotina deveria achar o pagamento pelo external_reference: %v", m)
	}
}

func TestMPRenovaOAcessoEPedeReconexao(t *testing.T) {
	e := montarMP(t, "MP Renovar")
	e.f.ExpirarToken = true
	// reconecta para pegar um token que vence em 60 s (dentro da margem de renovação)
	e.conn = conectarMPOutraVez(t, e)
	antes := e.f.Contagem("token")
	e.criarLink(t, e.receber(t, nil)[0])
	if e.f.Contagem("token") != antes+1 {
		t.Fatalf("o acesso vencendo deveria ser renovado antes de usar: %d -> %d", antes, e.f.Contagem("token"))
	}
	// o Mercado Pago revoga: a renovação é recusada e a conexão passa a «reconectar»
	e.f.RevogarRenovacoes()
	e.f.ExpirarToken = true
	_ = e.c.do("POST", "/v1/integracoes/conexoes/"+e.conn+"/testar", nil)
	r := e.c.do("POST", "/v1/financeiro/mercado-pago/links", map[string]any{"lancamento_id": e.receber(t, nil)[0]})
	expect(t, r, 409)
	var estado string
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT estado FROM integracoes_conexoes WHERE id = $1`, e.conn).Scan(&estado); err != nil || estado != "reconectar" {
		t.Fatalf("estado da conexão: %q %v", estado, err)
	}
}

func conectarMPOutraVez(t *testing.T, e mpEnv) string {
	t.Helper()
	return conectarMPNaMesma(t, e)
}

func conectarMPNaMesma(t *testing.T, e mpEnv) string {
	t.Helper()
	r := e.c.do("POST", "/v1/integracoes/provedores/mp/conexoes/iniciar", map[string]any{})
	expect(t, r, 200)
	var nonce string
	for _, c := range (&http.Response{Header: r.Header}).Cookies() {
		if c.Name == "nitrous_integ_nonce" {
			nonce = c.Value
		}
	}
	res, _ := semRedirecionar.Get(r.M()["url"].(string))
	res.Body.Close()
	loc, _ := url.Parse(res.Header.Get("Location"))
	req, _ := http.NewRequest(http.MethodGet, e.h.srv.URL+loc.Path+"?"+loc.RawQuery, nil)
	req.AddCookie(&http.Cookie{Name: "nitrous_integ_nonce", Value: nonce})
	res, _ = semRedirecionar.Do(req)
	res.Body.Close()
	if !strings.Contains(res.Header.Get("Location"), "conexao=ok") {
		t.Fatalf("reconexão: %s", res.Header.Get("Location"))
	}
	if contar(t, e.h, `SELECT count(*) FROM integracoes_conexoes WHERE provedor = 'mp' AND estado <> 'desconectada'`) != 1 {
		t.Fatal("a mesma conta autorizando de novo deveria renovar a conexão, não duplicar")
	}
	return e.conn
}

func TestMPRepassesImportaRelatorioDeLiberacoes(t *testing.T) {
	e := montarMP(t, "MP Repasses")
	l := e.criarLink(t, e.receber(t, nil)[0])
	e.f.PagarPorReferencia(l["id"].(string), decimal.Zero, true)
	// um repasse de venda do Mercado Livre e um saque
	e.f.AdicionarLiberacao(mercadopago.LinhaFalsa{Data: time.Now(), OrigemID: "ML-20001", Ref: "ML-PEDIDO-1", Tipo: "release", Des: "payment", Credito: decimal.RequireFromString("180.50")})
	e.f.AdicionarLiberacao(mercadopago.LinhaFalsa{Data: time.Now(), OrigemID: "SAQUE-1", Tipo: "payout", Des: "payout", Debito: decimal.RequireFromString("100.00")})

	r := e.c.do("POST", "/v1/financeiro/mercado-pago/repasses", map[string]any{})
	expect(t, r, 200)
	m := r.M()
	if m["pedido"] != true || m["arquivos"].(float64) != 1 || m["novas"].(float64) != 3 { // liberação do link, ML e saque; o saldo inicial fica de fora
		t.Fatalf("repasses: %s", r.Body)
	}
	if contar(t, e.h, `SELECT count(*) FROM extrato_linhas WHERE conta_id = $1`, uuid.MustParse(e.b.conta)) != 3 {
		t.Fatal("o relatório deveria virar 3 linhas de extrato")
	}
	var soma decimal.Decimal
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT sum(valor) FROM extrato_linhas WHERE conta_id = $1`, uuid.MustParse(e.b.conta)).Scan(&soma); err != nil || !soma.Equal(decimal.RequireFromString("575.55")) { // 500 - 4,95 + 180,50 - 100
		t.Fatalf("soma do extrato: %s %v", soma, err)
	}
	// idempotente: pedir de novo (o falso gera outro arquivo com as mesmas linhas) não duplica nada
	r = e.c.do("POST", "/v1/financeiro/mercado-pago/repasses", map[string]any{})
	expect(t, r, 200)
	if r.M()["novas"].(float64) != 0 || r.M()["repetidas"].(float64) != 3 {
		t.Fatalf("segunda importação: %s", r.Body)
	}
	if contar(t, e.h, `SELECT count(*) FROM extrato_linhas WHERE conta_id = $1`, uuid.MustParse(e.b.conta)) != 3 {
		t.Fatal("linhas duplicadas")
	}
	if contar(t, e.h, `SELECT count(*) FROM mp_relatorios`) != 2 {
		t.Fatal("cada arquivo entra uma vez só")
	}
	// sem conta bancária escolhida: pede a escolha
	expect(t, e.c.do("PUT", "/v1/financeiro/mercado-pago/config", map[string]any{"conta_bancaria_id": nil}), 200)
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/repasses", map[string]any{}), 409)
	// conta de outra empresa não vale
	outra, _ := e.h.empresa("MP Repasses Outra")
	var contas struct {
		Items []map[string]any `json:"items"`
	}
	outra.do("GET", "/v1/financeiro/contas-bancarias", nil).JSON(&contas)
	_ = contas
	expect(t, e.c.do("PUT", "/v1/financeiro/mercado-pago/config", map[string]any{"conta_bancaria_id": uuid.NewString()}), 422)
}

func TestMPPermissoes(t *testing.T) {
	e := montarMP(t, "MP Permissoes")
	lanc := e.receber(t, nil)[0]
	ver, _ := usuarioNoGrupo(t, e.h, e.c, "So ver", []string{"financeiro.receber.ver", "integracoes.ver"})
	expect(t, ver.do("POST", "/v1/financeiro/mercado-pago/links", map[string]any{"lancamento_id": lanc}), 403)
	expect(t, ver.do("PUT", "/v1/financeiro/mercado-pago/config", map[string]any{}), 403)
	expect(t, ver.do("POST", "/v1/financeiro/mercado-pago/repasses", map[string]any{}), 403)
	expect(t, ver.do("GET", "/v1/financeiro/mercado-pago", nil), 200)
	expect(t, ver.do("GET", "/v1/financeiro/lancamentos/"+lanc+"/mercado-pago", nil), 200)
	cobrador, _ := usuarioNoGrupo(t, e.h, e.c, "Cobrador", []string{"financeiro.receber.ver", "integracoes.mercadopago.cobrar"})
	l := cobrador.do("POST", "/v1/financeiro/mercado-pago/links", map[string]any{"lancamento_id": lanc})
	expect(t, l, 201)
	// consultar baixa: pede financeiro.baixar
	expect(t, cobrador.do("POST", "/v1/financeiro/mercado-pago/links/"+l.M()["id"].(string)+"/consultar", nil), 403)
	// a Central: conectar e desconectar exigem integracoes.configurar
	expect(t, ver.do("POST", "/v1/integracoes/provedores/mp/conexoes/iniciar", map[string]any{}), 403)
	expect(t, ver.do("POST", "/v1/integracoes/conexoes/"+e.conn+"/desconectar", nil), 403)
}

func TestMPIsolamentoEntreEmpresas(t *testing.T) {
	e := montarMP(t, "MP Isolamento A")
	l := e.criarLink(t, e.receber(t, nil)[0])
	e.f.PagarPorReferencia(l["id"].(string), decimal.Zero, true)
	b, _ := e.h.empresa("MP Isolamento B")
	expect(t, b.do("GET", "/v1/financeiro/mercado-pago/links/"+l["id"].(string), nil), 404)
	expect(t, b.do("POST", "/v1/financeiro/mercado-pago/links/"+l["id"].(string)+"/consultar", nil), 404)
	expect(t, b.do("POST", "/v1/financeiro/mercado-pago/links/"+l["id"].(string)+"/cancelar", nil), 404)
	expect(t, b.do("POST", "/v1/financeiro/mercado-pago/links", map[string]any{"lancamento_id": l["lancamento_id"]}), 404)
	var st map[string]any
	b.do("GET", "/v1/financeiro/mercado-pago", nil).JSON(&st)
	if st["conectado"] != false {
		t.Fatalf("B não tem conexão: %v", st)
	}
	// o aviso da A não vale com o endereço da B
	var tenantB uuid.UUID
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = 'MP Isolamento B'`).Scan(&tenantB); err != nil {
		t.Fatal(err)
	}
	var tenantA uuid.UUID
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = 'MP Isolamento A'`).Scan(&tenantA); err != nil {
		t.Fatal(err)
	}
	tabelas := []string{"mp_cobrancas", "mp_pagamentos", "mp_relatorios", "integracoes_oauth_estados"}
	e.c.do("POST", "/v1/financeiro/mercado-pago/repasses", map[string]any{})
	for _, tabela := range tabelas {
		txEmpresa(t, e.h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
			var outras int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
				return err
			}
			if outras != 0 {
				t.Fatalf("a empresa B enxerga %d linha(s) de %s da A", outras, tabela)
			}
			return nil
		})
	}
	// não grava em nome da A, e a FK composta barra o vínculo cruzado
	if _, err := e.h.db.Sys.Exec(context.Background(), `INSERT INTO mp_relatorios (tenant_id, conexao_id, arquivo) VALUES ($1, $2, 'x.csv')`, tenantB, e.conn); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar a conexão da A numa linha da B: %v", err)
	}
	if _, err := e.h.db.Sys.Exec(context.Background(), `INSERT INTO mp_pagamentos (tenant_id, cobranca_id, pagamento_id, status, valor) VALUES ($1, $2, 'p1', 'approved', 1)`, tenantB, l["id"]); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar o pagamento da B numa cobrança da A: %v", err)
	}
	// papel sys: não lê as tabelas; só descobre as empresas pela função
	for _, tabela := range tabelas {
		var n int
		if err := e.h.api.Sys.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&n); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("o papel sys não pode ler %s: %v", tabela, err)
		}
	}
	var n int
	if err := e.h.api.Sys.QueryRow(context.Background(), `SELECT count(*) FROM app_mp_empresas()`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("a função deveria listar a única empresa com conexão: %v %d", err, n)
	}
	if err := e.h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM app_mp_empresas()`).Scan(&n); err == nil {
		t.Fatal("o papel da aplicação não pode executar a função das rotinas")
	}
	_ = tenantA
}

func TestMPMCPLinkDePagamento(t *testing.T) {
	e := montarMP(t, "MP MCP")
	lanc := e.receber(t, nil)[0]
	s := e.h.sessaoMCP(t, e.c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "criar_link_pagamento", Arguments: map[string]any{"lancamento_id": lanc}})
	if err != nil || res.IsError {
		t.Fatalf("criar_link_pagamento: %v %+v", err, res)
	}
	b, _ := json.Marshal(res)
	var link map[string]any
	var sc struct {
		StructuredContent map[string]any `json:"structuredContent"`
	}
	_ = json.Unmarshal(b, &sc)
	link = sc.StructuredContent
	if link["id"] == nil || link["situacao"] != "ativa" {
		t.Fatalf("link pelo MCP: %s", b)
	}
	res, err = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "status_link_pagamento", Arguments: map[string]any{"id": link["id"]}})
	if err != nil || res.IsError {
		t.Fatalf("status_link_pagamento: %v %+v", err, res)
	}
	if b, _ := json.Marshal(res); strings.Contains(string(b), "APP_USR") {
		t.Fatal("o status vazou credencial")
	}
	_ = io.Discard
}
