package app_test

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/shopee"
	"nitrous/api/internal/canais/shopee/shopeefake"
	"nitrous/api/internal/platform/rede"
)

// CV-07: o conector da Shopee ligado ao service dos canais, de ponta a ponta contra a Shopee falsa (assinatura de cada chamada e do push).

type cenarioShopee struct {
	*cenarioPedidos
	sh *shopeefake.Mundo
}

func novoCenarioShopee(t *testing.T, nome string) *cenarioShopee {
	t.Helper()
	x := novoCenarioPedidos(t, nome, comFalsa(&sefazFalsa{}))
	m := shopeefake.NovoMundo()
	t.Cleanup(m.Fechar)
	cn, err := shopee.Novo(shopee.Config{PartnerID: shopeefake.PartnerID, PartnerKey: shopeefake.PartnerKey, PushKey: shopeefake.PushKey, PushURL: shopeefake.PushURL, APIURL: m.URL, AuthURL: m.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	x.h.app.Canais.Registrar(cn)
	return &cenarioShopee{cenarioPedidos: x, sh: m}
}

// retornoShopee chama o retorno público como o navegador do vendedor depois da Shopee: code, shop_id e o state que ela devolveu.
func (x *cenarioShopee) retornoShopee(t *testing.T, state string, extras url.Values) string {
	t.Helper()
	cl := &http.Client{CheckRedirect: rede.SemRedirecionar}
	q := url.Values{"state": {state}}
	for k, v := range extras {
		q[k] = v
	}
	req, _ := http.NewRequest(http.MethodGet, x.h.srv.URL+"/v1/canais/retorno/shopee?"+q.Encode(), nil)
	if n, ok := noncesCanais.Load(state); ok {
		req.AddCookie(&http.Cookie{Name: "nitrous_canais_nonce", Value: n.(string)})
	}
	res, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("o retorno deveria redirecionar (303): %d %s", res.StatusCode, b)
	}
	return res.Header.Get("Location")
}

// iniciarShopee começa a conexão e devolve a URL de autorização e o state (que a Shopee leva dentro do redirect).
func (x *cenarioShopee) iniciarShopee(t *testing.T) (*url.URL, string) {
	t.Helper()
	r := x.c.do("POST", "/v1/canais/contas/iniciar", map[string]any{"canal": "shopee", "loja_id": x.loja, "apelido": "Loja Shopee"})
	expect(t, r, 200)
	u, err := url.Parse(r.M()["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	red, err := url.Parse(u.Query().Get("redirect"))
	if err != nil || red.Query().Get("state") == "" {
		t.Fatalf("o state deveria ir dentro do redirect: %s", r.Body)
	}
	state := red.Query().Get("state")
	for _, c := range (&http.Response{Header: r.Header}).Cookies() {
		if c.Name == "nitrous_canais_nonce" {
			noncesCanais.Store(state, c.Value)
		}
	}
	return u, state
}

func (x *cenarioShopee) conectarShopee(t *testing.T, loja string) uuid.UUID {
	t.Helper()
	x.sh.DefinirLoja(loja, "BR")
	_, state := x.iniciarShopee(t)
	if loc := x.retornoShopee(t, state, url.Values{"code": {shopeefake.CodigoValido}, "shop_id": {loja}}); !strings.Contains(loc, "conexao=ok") {
		t.Fatalf("a conexão deveria dar certo: %s", loc)
	}
	var id uuid.UUID
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM mkt_contas WHERE tenant_id = $1 AND canal = 'shopee' AND ext_conta_id = $2`, x.tenant, loja).Scan(&id); err != nil {
		t.Fatal(err)
	}
	limparJobs(t, x.h)
	return id
}

func (x *cenarioShopee) push(t *testing.T, corpo []byte, cab http.Header) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, x.h.srv.URL+"/v1/canais/avisos/shopee", strings.NewReader(string(corpo)))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range cab {
		req.Header[k] = v
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode
}

// pedidoShopee é um pedido do canal em formato neutro (a Shopee falsa o devolve no formato da Open Platform).
func pedidoShopee(ext, status, anuncio, sku string, qtd int, preco, frete, doc string) conector.PedidoCanal {
	p := pedidoML(ext, status, anuncio, sku, qtd, preco, frete, doc)
	p.ExtEnvioID = "PKG" + ext
	return p
}

// OAuth da Shopee: o state viaja no redirect e volta com code e shop_id; loja ausente, conta principal e região errada são recusadas.
func TestCanaisShopeeConectarPeloOAuth(t *testing.T) {
	x := novoCenarioShopee(t, "Canais Shopee Conectar")
	u, state := x.iniciarShopee(t)
	if !strings.HasSuffix(u.Path, "/api/v2/shop/auth_partner") || u.Query().Get("partner_id") != shopeefake.PartnerID || u.Query().Get("sign") == "" || strings.Contains(u.String(), shopeefake.PartnerKey) {
		t.Fatalf("URL de autorização: %s", u)
	}
	if red, _ := url.Parse(u.Query().Get("redirect")); !strings.HasSuffix(red.Path, "/v1/canais/retorno/shopee") {
		t.Fatalf("redirect: %s", u.Query().Get("redirect"))
	}
	for nome, extras := range map[string]url.Values{
		"sem loja":        {"code": {shopeefake.CodigoValido}},
		"conta principal": {"code": {shopeefake.CodigoValido}, "main_account_id": {"55"}},
		"código recusado": {"code": {"ruim"}, "shop_id": {x.sh.Loja()}},
		"loja de outra":   {"code": {shopeefake.CodigoValido}, "shop_id": {"123"}},
		"negada":          {"error": {"access_denied"}},
	} {
		_, st := x.iniciarShopee(t)
		if loc := x.retornoShopee(t, st, extras); !strings.Contains(loc, "conexao=erro") {
			t.Fatalf("%s deveria ser recusado: %s", nome, loc)
		}
	}
	// o state de uso único não vale de novo, e o adulterado nunca vale
	if loc := x.retornoShopee(t, state[:len(state)-3]+"AAA", url.Values{"code": {shopeefake.CodigoValido}, "shop_id": {x.sh.Loja()}}); !strings.Contains(loc, "conexao=erro") {
		t.Fatalf("state adulterado: %s", loc)
	}
	x.sh.DefinirLoja("7001", "SG")
	_, st := x.iniciarShopee(t)
	if loc := x.retornoShopee(t, st, url.Values{"code": {shopeefake.CodigoValido}, "shop_id": {"7001"}}); !strings.Contains(loc, "conexao=erro") || contaSQL(t, x.h, `SELECT count(*) FROM mkt_contas WHERE tenant_id = $1`, x.tenant) != 0 {
		t.Fatalf("loja fora do Brasil não conecta: %s", loc)
	}
	conta := x.conectarShopee(t, "7001")
	var contas []map[string]any
	x.c.do("GET", "/v1/canais/contas", nil).JSON(&contas)
	if len(contas) != 1 || contas[0]["canal"] != "shopee" || contas[0]["situacao"] != "conectada" || contas[0]["ext_conta_id"] != "7001" || contas[0]["apelido"] != "Loja Shopee" {
		t.Fatalf("contas: %v", contas)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM canais_venda cv JOIN mkt_contas c ON c.canal_venda_id = cv.id WHERE c.id = $1 AND cv.nome = 'Shopee'`, conta) != 1 {
		t.Fatal("a conta liga ao canal de venda «Shopee»")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1 AND encode(access_cifrado, 'escape') NOT LIKE '%shpa-%' AND encode(refresh_cifrado, 'escape') NOT LIKE '%shpr-%'`, conta) != 1 {
		t.Fatal("os tokens não podem ficar legíveis no banco")
	}
	var disp []map[string]any
	expect(t, x.c.do("GET", "/v1/canais/disponiveis", nil), 200)
	x.c.do("GET", "/v1/canais/disponiveis", nil).JSON(&disp)
	achou := false
	for _, d := range disp {
		achou = achou || d["canal"] == "shopee"
	}
	if !achou {
		t.Fatalf("a Shopee deveria estar entre os canais disponíveis: %v", disp)
	}
}

// Renovação: o refresh token da Shopee gira e a loja (shop_id) segue na credencial renovada; renovações juntas viram uma só.
func TestCanaisShopeeRenovacaoSerializada(t *testing.T) {
	x := novoCenarioShopee(t, "Canais Shopee Refresh")
	x.sh.VidaDoAcesso(2 * time.Minute) // nasce perto de vencer (a margem de renovação é de 10 minutos)
	conta := x.conectarShopee(t, "7001")
	x.sh.VidaDoAcesso(time.Hour)
	const n = 6
	var wg sync.WaitGroup
	creds := make([]conector.Credencial, n)
	erros := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			creds[i], erros[i] = x.h.app.Canais.Credencial(context.Background(), x.tenant, conta)
		}()
	}
	wg.Wait()
	for i := range n {
		if erros[i] != nil || creds[i].Acesso != creds[0].Acesso || creds[i].ContaExtID != "7001" {
			t.Fatalf("goroutine %d: %v %v", i, erros[i], creds[i].ContaExtID)
		}
	}
	if got := x.sh.Renovacoes(); got != 1 {
		t.Fatalf("a Shopee deveria receber UMA renovação, recebeu %d", got)
	}
	// o token renovado funciona nas chamadas da loja (a assinatura leva o shop_id)
	x.sh.AdicionarAnuncio(anuncioFake("5001", "SKU-5", "10", 3))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_anuncios WHERE conta_id = $1 AND ext_id = '5001'`, conta) != 1 {
		t.Fatal("o anúncio deveria entrar com o token renovado")
	}
	// refresh recusado: a conta pede reconexão
	x.sh.RevogarTokens()
	x.sh.VencerAcessos()
	x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_credenciais SET expira_em = now() WHERE conta_id = $1`, conta)
	if _, err := x.h.app.Canais.Credencial(context.Background(), x.tenant, conta); err == nil {
		t.Fatal("renovação recusada deveria dar erro")
	}
	if textoSQL(t, x.h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta) != "reconectar" {
		t.Fatal("a conta deveria pedir reconexão")
	}
}

// Push assinado: assinatura inválida não grava nada; o corpo nunca é confiado (o pedido é buscado de novo na Shopee).
func TestCanaisShopeePushAssinadoEBuscaDoPedido(t *testing.T) {
	x := novoCenarioShopee(t, "Canais Shopee Push")
	conta := x.conectarShopee(t, "7001")
	x.sh.SemearPedidos([]conector.PedidoCanal{pedidoShopee("SN2000001", "pago", "5001", "SKU-5", 1, "30", "5", cpfComprador)})

	corpo, cab := shopeefake.Push("7001", "SN2000001", "COMPLETED", time.Now().Unix(), shopeefake.PushKey, shopeefake.PushURL) // o push diz COMPLETED; o pedido real está pago
	for range 3 {
		if st := x.push(t, corpo, cab); st != 200 {
			t.Fatalf("push válido: %d", st)
		}
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta) != 1 {
		t.Fatal("o mesmo push repetido não pode duplicar")
	}
	// inválidos: sem assinatura, chave errada, corpo trocado depois de assinar, lixo
	mudado := []byte(strings.Replace(string(corpo), "SN2000001", "SN2000009", 1))
	ruim, cabRuim := shopeefake.Push("7001", "SN2000001", "X", 1, "outra-chave", shopeefake.PushURL)
	for nome, req := range map[string]struct {
		c []byte
		h http.Header
	}{"sem cabeçalho": {corpo, http.Header{}}, "corpo trocado": {mudado, cab}, "chave errada": {ruim, cabRuim}, "lixo": {[]byte("lixo"), cab}} {
		if st := x.push(t, req.c, req.h); st != 401 {
			t.Fatalf("%s deveria dar 401: %d", nome, st)
		}
	}
	if desconhecido, cabD := shopeefake.Push("9999", "SN2000001", "READY_TO_SHIP", time.Now().Unix(), shopeefake.PushKey, shopeefake.PushURL); x.push(t, desconhecido, cabD) != 200 ||
		contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE ext_conta_id = '9999'`) != 0 {
		t.Fatal("loja desconhecida: 200 e nada gravado")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta) != 1 {
		t.Fatal("nada mais deveria ter sido gravado")
	}
	if x.sh.Chamadas("order-detail") != 0 {
		t.Fatal("o receptor não pode falar com a Shopee")
	}
	rodadasCanais(t, x.h, 4)
	if got := x.sh.Chamadas("order-detail"); got < 1 {
		t.Fatal("o pedido deveria ser buscado na Shopee")
	}
	// importado com o status que a Shopee DIZ ao ser consultada (pago), não com o do corpo do push (entregue)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_pedidos WHERE conta_id = $1 AND ext_pedido_id = 'SN2000001' AND status_canal = 'pago'`, conta) != 1 {
		t.Fatal("o status vem da consulta ao canal, nunca do push")
	}
}

// Importação idempotente com push e consulta de reserva chegando juntos; status da Shopee viram o mapa próprio; cancelamento estorna.
func TestCanaisShopeePedidosStatusEConcorrencia(t *testing.T) {
	x := novoCenarioShopee(t, "Canais Shopee Pedidos")
	conta := x.conectarShopee(t, "7001")
	cam := prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "10", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.sh.AdicionarAnuncio(anuncioFake("5001", "CAM-01", "60", 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.empurrar(t)
	if an, _ := x.sh.Anuncio("5001"); an.Qtd != 10 {
		t.Fatalf("o saldo 10 vai à Shopee: %d", an.Qtd)
	}

	x.sh.AdicionarPedido(pedidoShopee("SN1", "pago", "5001", "CAM-01", 2, "60", "15", cpfComprador))
	// push e consulta de reserva ao mesmo tempo, várias vezes
	corpo, cab := shopeefake.Push("7001", "SN1", "READY_TO_SHIP", time.Now().Unix(), shopeefake.PushKey, shopeefake.PushURL)
	expect(t, x.c.do("POST", "/v1/canais/pedidos/importar", map[string]any{"conta_id": conta}), 202)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() { defer wg.Done(); x.push(t, corpo, cab) }()
		go func() {
			defer wg.Done()
			_, _ = x.h.app.Canais.Rodada(context.Background())
		}()
	}
	wg.Wait()
	x.importarPedidos(t, conta)
	p := x.pedido(t, "SN1")
	if p["pedido_id"] == nil || p["situacao"] != "Concretizada" || p["status_canal"] != "pago" {
		t.Fatalf("pedido pago vira venda concretizada: %v", p)
	}
	venda := p["pedido_id"].(string)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_pedidos WHERE conta_id = $1`, conta) != 1 || contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE canal_origem = 'canal'`) != 1 ||
		x.saldo(t, cam) != "8.000" || x.receber(t, venda) != 1 {
		t.Fatalf("corrida entre push e consulta não pode duplicar: pedidos %d, saldo %s", contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE canal_origem = 'canal'`), x.saldo(t, cam))
	}
	if p["bruto"] != "120.00" || p["frete_comprador"] != "15.00" {
		t.Fatalf("valores: %v", p)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos p JOIN formas_pagamento f ON f.tenant_id = p.tenant_id WHERE p.id = $1 AND f.nome = 'Marketplace — Shopee'`, venda) < 1 {
		t.Fatal("a forma de pagamento é «Marketplace — Shopee»")
	}

	// mapa de status: a conta da Shopee mostra os status próprios; processado, enviado, aguardando nota e em cancelamento mantêm a venda concretizada
	var cfg struct {
		StatusMapa []map[string]any `json:"status_mapa"`
	}
	x.c.do("GET", "/v1/canais/contas/"+conta.String()+"/config-pedidos", nil).JSON(&cfg)
	tem := map[string]bool{}
	for _, l := range cfg.StatusMapa {
		tem[l["status_canal"].(string)] = true
	}
	if !tem["em_cancelamento"] || !tem["aguardando_nota"] || !tem["enviado"] || !tem["pago"] {
		t.Fatalf("mapa da Shopee: %v", tem)
	}
	for _, st := range []string{"aguardando_nota", "pronto_envio", "enviado", "em_cancelamento", "entregue"} {
		x.sh.MudarStatus("SN1", st)
		x.importarPedidos(t, conta)
		if x.pedido(t, "SN1")["status_canal"] != st || x.situacaoDaVenda(t, venda) != "Concretizada" || x.saldo(t, cam) != "8.000" || x.receber(t, venda) != 1 {
			t.Fatalf("status %s: situação %s, saldo %s", st, x.situacaoDaVenda(t, venda), x.saldo(t, cam))
		}
	}
	// cancelado na Shopee: estorna estoque e financeiro, e o saldo volta ao canal
	x.sh.MudarStatus("SN1", "cancelado")
	x.importarPedidos(t, conta)
	if x.situacaoDaVenda(t, venda) != "Cancelada" || x.saldo(t, cam) != "10.000" || x.receber(t, venda) != 0 {
		t.Fatalf("o cancelamento estorna: %s, saldo %s", x.situacaoDaVenda(t, venda), x.saldo(t, cam))
	}
	x.empurrar(t)
	if an, _ := x.sh.Anuncio("5001"); an.Qtd != 10 {
		t.Fatalf("o saldo devolvido volta à Shopee: %d", an.Qtd)
	}
	// o intermediador da NF-e é o da Shopee
	if contaSQL(t, x.h, `SELECT count(*) FROM fiscal_intermediadores WHERE tenant_id = $1 AND canal = 'shopee' AND id_cad_int_tran = '7001'`, x.tenant) != 1 {
		t.Fatal("o intermediador da Shopee deveria ser criado")
	}
	// a conta do Mercado Livre NÃO mostra os status que só a Shopee tem
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_contas WHERE canal = 'ml'`) != 0 {
		t.Fatal("cenário sem conta do Mercado Livre")
	}
}

// NF-e da Shopee: o pedido em INVOICE_PENDING recebe o XML autorizado pelo mesmo caminho do canal.
func TestCanaisShopeeNFeEnviadaAoCanal(t *testing.T) {
	x := novoCenarioShopee(t, "Canais Shopee NFe")
	conta := x.conectarShopee(t, "7001")
	x.h.app.Canais.AjustarConfig(func(c *canaisConfig) { c.EsperaNota = time.Millisecond })
	prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "10", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.sh.AdicionarAnuncio(anuncioFake("5001", "CAM-01", "60", 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.sh.AdicionarPedido(pedidoShopee("SN7", "aguardando_nota", "5001", "CAM-01", 1, "60", "0", cnpjComprador))
	x.importarPedidos(t, conta)
	p := x.pedido(t, "SN7")
	if p["pedido_id"] == nil || p["situacao"] != "Concretizada" || p["status_canal"] != "aguardando_nota" {
		t.Fatalf("pedido aguardando nota vira venda concretizada: %v", p)
	}
	r := x.c.do("POST", "/v1/canais/pedidos/nfe", map[string]any{"pedido_ids": []string{p["id"].(string)}})
	expect(t, r, 202)
	lote := esperarLoteNotas(t, x.c, r.M()["lote_id"].(string))
	if contagem(lote, "autorizadas") != 1 {
		t.Fatalf("a nota deveria ser autorizada: %v", lote)
	}
	rodadasCanais(t, x.h, 4)
	chave := textoSQL(t, x.h, `SELECT chave FROM notas_fiscais WHERE pedido_id = $1 AND modelo = 55 AND deleted_at IS NULL`, p["pedido_id"].(string))
	if chave == "" || x.sh.ChaveDaNota("SN7") != chave || x.pedido(t, "SN7")["nfe"] != "enviada" {
		t.Fatalf("a NF-e autorizada deveria chegar à Shopee: %v", x.pedido(t, "SN7"))
	}
	status, xml := notaDoPedido(t, x.cenarioPedidos, p["pedido_id"].(string))
	if status != "autorizada" || !strings.Contains(xml, "<infIntermed><CNPJ>35635824000112</CNPJ><idCadIntTran>7001</idCadIntTran></infIntermed>") {
		t.Fatalf("a nota leva o intermediador da Shopee: %.800s", xml)
	}
}
