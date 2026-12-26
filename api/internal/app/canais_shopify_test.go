package app_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/shopify"
	"nitrous/api/internal/canais/shopify/shopifyfake"
)

// CON-04b: o conector da Shopify ligado ao service dos canais, de ponta a ponta contra a Shopify falsa (instalação por OAuth com a loja
// informada, retorno assinado, webhooks assinados, pedidos, estoque, privacidade e desinstalação). Nenhuma chamada real.

const lojaShopify = "loja-teste.myshopify.com"

type cenarioShopify struct {
	*cenarioPedidos
	sf *shopifyfake.Mundo
}

func novoCenarioShopify(t *testing.T, nome string) *cenarioShopify {
	t.Helper()
	x := novoCenarioPedidos(t, nome, comFalsa(&sefazFalsa{}))
	m := shopifyfake.NovoMundo()
	t.Cleanup(m.Fechar)
	cn, err := shopify.Novo(shopify.Config{ClientID: shopifyfake.ClientID, ClientSecret: shopifyfake.ClientSecret, AvisosURL: shopifyfake.AvisosURL, BaseURL: m.URL, SiteURL: m.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	x.h.app.Canais.Registrar(cn)
	return &cenarioShopify{cenarioPedidos: x, sf: m}
}

// iniciarShopify começa a conexão informando o endereço da loja e devolve a URL de autorização e o state.
func iniciarShopify(t *testing.T, c *client, loja, dominio string) (*url.URL, string) {
	t.Helper()
	r := c.do("POST", "/v1/canais/contas/iniciar", map[string]any{"canal": "shopify", "loja_id": loja, "apelido": "Loja Shopify", "dominio": dominio})
	expect(t, r, 200)
	u, err := url.Parse(r.M()["url"].(string))
	if err != nil || u.Query().Get("state") == "" {
		t.Fatalf("a URL de autorização precisa levar o state: %s", r.Body)
	}
	state := u.Query().Get("state")
	for _, ck := range (&http.Response{Header: r.Header}).Cookies() {
		if ck.Name == "nitrous_canais_nonce" {
			noncesCanais.Store(state, ck.Value)
		}
	}
	return u, state
}

// retornoShopify chama o retorno público como o navegador do lojista depois da Shopify: code, host, shop, state, timestamp e hmac.
func retornoShopify(t *testing.T, h *harness, state, loja, code, segredo string) string {
	t.Helper()
	assinada, _ := url.Parse(shopifyfake.Retorno("https://x/r", loja, code, state, segredo))
	return retornoCanal(t, h, "shopify", state, assinada.Query())
}

func (x *cenarioShopify) conectarShopify(t *testing.T, dominio string) uuid.UUID {
	t.Helper()
	x.sf.DefinirLoja(dominio)
	_, state := iniciarShopify(t, x.c, x.loja, dominio)
	if loc := retornoShopify(t, x.h, state, dominio, shopifyfake.CodigoValido, shopifyfake.ClientSecret); !strings.Contains(loc, "conexao=ok") {
		t.Fatalf("a conexão deveria dar certo: %s", loc)
	}
	var id uuid.UUID
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM mkt_contas WHERE tenant_id = $1 AND canal = 'shopify' AND ext_conta_id = $2`, x.tenant, dominio).Scan(&id); err != nil {
		t.Fatal(err)
	}
	limparJobs(t, x.h)
	return id
}

func postShopify(t *testing.T, h *harness, corpo []byte, cab http.Header) int {
	t.Helper()
	return postAvisoCanal(t, h, "shopify", corpo, cab)
}

// postShopifyBruto entrega um aviso de corpo livre (privacidade, desinstalação) assinado como a Shopify assina.
func postShopifyBruto(t *testing.T, h *harness, topico, corpo string) int {
	t.Helper()
	b := []byte(corpo)
	return postShopify(t, h, b, shopifyfake.AvisoCabecalhos(lojaShopify, topico, b, shopifyfake.ClientSecret))
}

// OAuth: o endereço da loja é obrigatório e vai ao state; a URL é a da loja; retorno sem hmac, com hmac de outro segredo, de outra loja ou
// com código recusado não conecta; a conexão guarda o token cifrado, cadastra os avisos e a renovação gira o refresh token; token
// revogado pede reconexão e desconectar apaga a credencial.
func TestCanaisShopifyConectarPeloOAuth(t *testing.T) {
	x := novoCenarioShopify(t, "Canais Shopify Conectar")
	for nome, dom := range map[string]string{"sem loja": "", "fora do myshopify": "evil.com", "com sufixo": "loja.myshopify.com.evil.com"} {
		expect(t, x.c.do("POST", "/v1/canais/contas/iniciar", map[string]any{"canal": "shopify", "loja_id": x.loja, "dominio": dom}), 422)
		_ = nome
	}
	u, state := iniciarShopify(t, x.c, x.loja, "Loja-Teste")
	if u.Path != "/"+lojaShopify+"/admin/oauth/authorize" || u.Query().Get("client_id") != shopifyfake.ClientID || strings.Contains(u.String(), shopifyfake.ClientSecret) ||
		!strings.HasSuffix(u.Query().Get("redirect_uri"), "/v1/canais/retorno/shopify") || !strings.Contains(u.Query().Get("scope"), "write_inventory") {
		t.Fatalf("URL de autorização: %s", u)
	}
	x.sf.DefinirLoja(lojaShopify)
	cenarios := map[string]func(st string) string{
		"código recusado": func(st string) string {
			return retornoShopify(t, x.h, st, lojaShopify, "ruim", shopifyfake.ClientSecret)
		},
		"hmac de outro segredo": func(st string) string {
			return retornoShopify(t, x.h, st, lojaShopify, shopifyfake.CodigoValido, "outro-segredo")
		},
		"outra loja": func(st string) string {
			x.sf.DefinirLoja("invasora.myshopify.com")
			defer x.sf.DefinirLoja(lojaShopify)
			return retornoShopify(t, x.h, st, "invasora.myshopify.com", shopifyfake.CodigoValido, shopifyfake.ClientSecret)
		},
		"sem hmac": func(st string) string {
			return retornoCanal(t, x.h, "shopify", st, url.Values{"code": {shopifyfake.CodigoValido}, "shop": {lojaShopify}, "timestamp": {"1"}})
		},
		"negada": func(st string) string {
			return retornoCanal(t, x.h, "shopify", st, url.Values{"error": {"access_denied"}})
		},
	}
	for nome, f := range cenarios {
		_, st := iniciarShopify(t, x.c, x.loja, lojaShopify)
		if loc := f(st); !strings.Contains(loc, "conexao=erro") {
			t.Fatalf("%s deveria ser recusado: %s", nome, loc)
		}
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_contas WHERE tenant_id = $1`, x.tenant) != 0 {
		t.Fatal("nenhuma tentativa recusada pode criar conta")
	}
	x.sf.DefinirEscopos("read_orders")
	_, st := iniciarShopify(t, x.c, x.loja, lojaShopify)
	if loc := retornoShopify(t, x.h, st, lojaShopify, shopifyfake.CodigoValido, shopifyfake.ClientSecret); !strings.Contains(loc, "conexao=erro") || !strings.Contains(loc, "permiss") {
		t.Fatalf("faltando permissão não conecta e explica: %s", loc)
	}
	x.sf.DefinirEscopos("read_orders,write_products,write_inventory,read_locations")
	// o state adulterado nunca vale; o state de uso único não serve duas vezes
	if loc := retornoShopify(t, x.h, state[:len(state)-3]+"AAA", lojaShopify, shopifyfake.CodigoValido, shopifyfake.ClientSecret); !strings.Contains(loc, "conexao=erro") {
		t.Fatalf("state adulterado: %s", loc)
	}
	if loc := retornoShopify(t, x.h, state, lojaShopify, shopifyfake.CodigoValido, shopifyfake.ClientSecret); !strings.Contains(loc, "conexao=ok") {
		t.Fatalf("o state válido conecta: %s", loc)
	}
	if loc := retornoShopify(t, x.h, state, lojaShopify, shopifyfake.CodigoValido, shopifyfake.ClientSecret); !strings.Contains(loc, "conexao=erro") {
		t.Fatalf("state já usado: %s", loc)
	}
	conta := x.conectarShopify(t, lojaShopify)
	var contas []map[string]any
	x.c.do("GET", "/v1/canais/contas", nil).JSON(&contas)
	if len(contas) != 1 || contas[0]["canal"] != "shopify" || contas[0]["situacao"] != "conectada" || contas[0]["ext_conta_id"] != lojaShopify || contas[0]["apelido"] != "Loja Shopify" {
		t.Fatalf("contas: %v", contas)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM canais_venda cv JOIN mkt_contas c ON c.canal_venda_id = cv.id WHERE c.id = $1 AND cv.nome = 'Shopify'`, conta) != 1 {
		t.Fatal("a conta liga ao canal de venda «Shopify»")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1 AND encode(access_cifrado, 'escape') NOT LIKE '%shpat_%' AND encode(refresh_cifrado, 'escape') NOT LIKE '%shprt_%'`, conta) != 1 {
		t.Fatal("os tokens não podem ficar legíveis no banco")
	}
	if got := len(x.sf.Avisos()); got != 7 {
		t.Fatalf("os webhooks deveriam ser cadastrados na loja: %v", x.sf.Avisos())
	}
	var disp []map[string]any
	x.c.do("GET", "/v1/canais/disponiveis", nil).JSON(&disp)
	achou := false
	for _, d := range disp {
		achou = achou || d["canal"] == "shopify"
	}
	if !achou {
		t.Fatalf("a Shopify deveria estar entre os canais disponíveis: %v", disp)
	}
	// o token expira em 1 h: com o relógio adiante o service renova (o refresh token gira) e a conta segue conectada
	versao := contaSQL(t, x.h, `SELECT versao FROM mkt_credenciais WHERE conta_id = $1`, conta)
	x.h.app.Canais.DefinirRelogio(func() time.Time { return time.Now().Add(2 * time.Hour) })
	expect(t, x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/sincronizar", nil), 202)
	vencerJobs(t, x.h, conta)
	rodadasCanais(t, x.h, 4)
	x.h.app.Canais.DefinirRelogio(time.Now)
	if contaSQL(t, x.h, `SELECT versao FROM mkt_credenciais WHERE conta_id = $1`, conta) <= versao || textoSQL(t, x.h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta) != "conectada" {
		t.Fatal("o token vencido deveria ser renovado e a conta continuar conectada")
	}
	// aplicativo desinstalado na loja (token e refresh revogados): reconectar
	x.sf.RevogarTokens()
	expect(t, x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/sincronizar", nil), 202)
	rodadasCanais(t, x.h, 4)
	if textoSQL(t, x.h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta) != "reconectar" {
		t.Fatal("o acesso revogado deveria pedir reconexão")
	}
	expect(t, x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/desconectar", nil), 204)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1`, conta) != 0 || textoSQL(t, x.h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta) != "desconectada" {
		t.Fatal("desconectar apaga as credenciais")
	}
}

// Webhook assinado: assinatura inválida não grava nada; o corpo nunca é confiado (o pedido é buscado de novo na Shopify, que diz o
// status). Repetição da mesma entrega não duplica e a corrida entre webhook e consulta periódica importa o pedido uma vez só; o
// cancelamento estorna estoque e financeiro.
func TestCanaisShopifyWebhookEImportacaoIdempotente(t *testing.T) {
	x := novoCenarioShopify(t, "Canais Shopify Webhook")
	conta := x.conectarShopify(t, lojaShopify)
	cam := prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "10", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.sf.AdicionarAnuncio(anuncioFake("5001", "CAM-01", "60", 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.empurrar(t)
	if an, _ := x.sf.Anuncio("5001"); an.Qtd != 10 {
		t.Fatalf("o saldo 10 vai à Shopify: %d", an.Qtd)
	}
	x.sf.AdicionarPedido(pedidoLojaPropria("1001", "pago", "5001", "CAM-01", 2, "60", "15", cpfComprador))
	corpo, cab := shopifyfake.Aviso(lojaShopify, "orders/paid", "1001", shopifyfake.ClientSecret)
	for range 3 { // a mesma entrega repetida traz o mesmo X-Shopify-Webhook-Id
		if st := postShopify(t, x.h, corpo, cab); st != 200 {
			t.Fatalf("webhook válido: %d", st)
		}
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta) != 1 {
		t.Fatal("a mesma entrega repetida não pode duplicar")
	}
	ruim, cabRuim := shopifyfake.Aviso(lojaShopify, "orders/paid", "1001", "outro-segredo")
	mudado := []byte(strings.Replace(string(corpo), "1001", "1009", 1))
	for nome, req := range map[string]struct {
		c []byte
		h http.Header
	}{"sem cabeçalho": {corpo, http.Header{}}, "corpo trocado": {mudado, cab}, "segredo errado": {ruim, cabRuim}, "lixo": {[]byte("lixo"), cab}} {
		if st := postShopify(t, x.h, req.c, req.h); st != 401 {
			t.Fatalf("%s deveria dar 401: %d", nome, st)
		}
	}
	if desc, cabD := shopifyfake.Aviso("desconhecida.myshopify.com", "orders/paid", "1001", shopifyfake.ClientSecret); postShopify(t, x.h, desc, cabD) != 200 ||
		contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE ext_conta_id = 'desconhecida.myshopify.com'`) != 0 {
		t.Fatal("loja desconhecida: 200 e nada gravado")
	}
	if x.sf.Chamadas("Pedido") != 0 {
		t.Fatal("o receptor não pode falar com a Shopify")
	}
	expect(t, x.c.do("POST", "/v1/canais/pedidos/importar", map[string]any{"conta_id": conta}), 202)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() { defer wg.Done(); postShopify(t, x.h, corpo, cab) }()
		go func() { defer wg.Done(); _, _ = x.h.app.Canais.Rodada(context.Background()) }()
	}
	wg.Wait()
	x.importarPedidos(t, conta)
	p := x.pedido(t, "1001")
	if p["pedido_id"] == nil || p["situacao"] != "Concretizada" || p["status_canal"] != "pago" || p["bruto"] != "120.00" || p["frete_comprador"] != "15.00" {
		t.Fatalf("pedido pago vira venda concretizada com os valores do canal: %v", p)
	}
	venda := p["pedido_id"].(string)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_pedidos WHERE conta_id = $1`, conta) != 1 || contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE canal_origem = 'canal'`) != 1 ||
		x.saldo(t, cam) != "8.000" || x.receber(t, venda) != 1 {
		t.Fatalf("pedido repetido não pode duplicar: saldo %s", x.saldo(t, cam))
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos p JOIN pessoas c ON c.id = p.cliente_id WHERE p.id = $1 AND c.documento = $2`, venda, cpfComprador) != 1 {
		t.Fatal("o cliente deveria ser criado com o CPF do comprador")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos p JOIN formas_pagamento f ON f.tenant_id = p.tenant_id WHERE p.id = $1 AND f.nome = 'Marketplace — Shopify'`, venda) < 1 {
		t.Fatal("a forma de pagamento é «Marketplace — Shopify»")
	}
	for _, st := range []string{"pronto_envio", "enviado"} {
		x.sf.MudarStatus("1001", st)
		x.importarPedidos(t, conta)
		if x.pedido(t, "1001")["status_canal"] != st || x.situacaoDaVenda(t, venda) != "Concretizada" || x.saldo(t, cam) != "8.000" {
			t.Fatalf("status %s: situação %s, saldo %s", st, x.situacaoDaVenda(t, venda), x.saldo(t, cam))
		}
	}
	x.sf.MudarStatus("1001", "cancelado")
	x.importarPedidos(t, conta)
	if x.situacaoDaVenda(t, venda) != "Cancelada" || x.saldo(t, cam) != "10.000" || x.receber(t, venda) != 0 {
		t.Fatalf("o cancelamento estorna: %s, saldo %s", x.situacaoDaVenda(t, venda), x.saldo(t, cam))
	}
	x.empurrar(t)
	if an, _ := x.sf.Anuncio("5001"); an.Qtd != 10 {
		t.Fatalf("o saldo devolvido volta à Shopify: %d", an.Qtd)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM fiscal_intermediadores WHERE tenant_id = $1 AND canal = 'shopify'`, x.tenant) != 0 {
		t.Fatal("a Shopify não tem intermediador na NF-e")
	}
}

// Estoque e preço: o saldo do Nitrous vai à variação certa, com a reserva de segurança; o preço respeita ajuste e arredondamento. A
// NF-e sai em lote sem tentar enviar a nota ao canal (a loja própria não a recebe).
func TestCanaisShopifyEstoquePrecoENFeEmLote(t *testing.T) {
	x := novoCenarioShopify(t, "Canais Shopify Estoque")
	conta := x.conectarShopify(t, lojaShopify)
	prodCanal(t, x.cc, x.b, "Camiseta P", "CAM-P", "10", "10", "100", map[string]any{"ncm": "10063021", "origem": 0})
	prodCanal(t, x.cc, x.b, "Camiseta M", "CAM-M", "6", "10", "100", map[string]any{"ncm": "10063021", "origem": 0})
	x.sf.AdicionarAnuncio(conector.Anuncio{ExtID: "5002", Titulo: "Camiseta", Estado: "ativo", Preco: decimal.RequireFromString("100"),
		Variacoes: []conector.Variacao{{ExtID: "50021", SKU: "CAM-P", Qtd: 99}, {ExtID: "50022", SKU: "CAM-M", Qtd: 99}}})
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.empurrar(t)
	a, _ := x.sf.Anuncio("5002")
	if a.Variacoes[0].Qtd != 10 || a.Variacoes[1].Qtd != 6 {
		t.Fatalf("cada variação recebe o saldo do seu produto: %+v", a.Variacoes)
	}
	if len(x.sf.ChavesIdempotencia()) < 2 {
		t.Fatal("toda atualização de estoque leva a chave de idempotência")
	}
	expect(t, x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config", map[string]any{
		"preco":   map[string]any{"ajuste_pct": "8", "arredondar_90": true, "margem_minima_pct": "0", "enviar_automatico": false},
		"estoque": map[string]any{"regra": "compartilhado", "reserva_seguranca": 2, "pausar_a_zero": false}}), 200)
	id := x.cc.anuncio(t, "5002")["id"].(string)
	expect(t, x.c.do("PUT", "/v1/canais/anuncios/"+id+"/regras", map[string]any{"envia_estoque": true, "envia_preco": true}), 200)
	expect(t, x.c.do("POST", "/v1/canais/anuncios/"+id+"/reenviar", map[string]any{"estoque": true, "preco": true}), 202)
	rodadasCanais(t, x.h, 3)
	a, _ = x.sf.Anuncio("5002")
	if a.Variacoes[0].Qtd != 8 || a.Variacoes[1].Qtd != 4 || !a.Preco.Equal(decimal.RequireFromString("108.90")) {
		t.Fatalf("reserva de 2 e preço 108,90: %+v preço %s", a.Variacoes, a.Preco)
	}
	x.sf.AdicionarPedido(pedidoLojaPropria("1101", "pago", "5002", "CAM-P", 1, "100", "0", cnpjComprador))
	x.importarPedidos(t, conta)
	p := x.pedido(t, "1101")
	r := x.c.do("POST", "/v1/canais/pedidos/nfe", map[string]any{"pedido_ids": []string{p["id"].(string)}})
	expect(t, r, 202)
	if r.M()["enviando_ao_canal"].(float64) != 0 {
		t.Fatalf("faturar em lote não envia a nota à Shopify: %s", r.Body)
	}
	if lote := esperarLoteNotas(t, x.c, r.M()["lote_id"].(string)); contagem(lote, "autorizadas") != 1 {
		t.Fatalf("a nota deveria ser autorizada: %v", lote)
	}
	status, xml := notaDoPedido(t, x.cenarioPedidos, p["pedido_id"].(string))
	if status != "autorizada" || !strings.Contains(xml, "<indPres>2</indPres>") || strings.Contains(xml, "infIntermed") {
		t.Fatalf("a nota da loja própria leva indPres 2 e nenhum intermediador: %.1500s", xml)
	}
	rodadasCanais(t, x.h, 3)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_jobs WHERE tipo = 'nfe_canal'`) != 0 {
		t.Fatal("nenhum envio de nota ao canal deveria ser enfileirado")
	}
	expect(t, x.c.do("POST", "/v1/canais/pedidos/"+p["id"].(string)+"/enviar-nfe", nil), 409)
}

// Isolamento: o webhook de uma loja só chega à empresa dona dela; outra empresa não conecta a mesma loja nem enxerga a conta.
func TestCanaisShopifyIsolamentoEntreEmpresas(t *testing.T) {
	a := novoCenarioShopify(t, "Canais Shopify Iso A")
	contaA := a.conectarShopify(t, lojaShopify)
	cB, emailB := a.h.empresa("Canais Shopify Iso B")
	var me map[string]any
	cB.do("GET", "/v1/auth/me", nil).JSON(&me)
	lojaB := me["loja_atual"].(map[string]any)["id"].(string)
	a.sf.AdicionarPedido(pedidoLojaPropria("1201", "pago", "5001", "CAM-01", 1, "60", "0", cpfComprador))
	corpo, cab := shopifyfake.Aviso(lojaShopify, "orders/create", "1201", shopifyfake.ClientSecret)
	if postShopify(t, a.h, corpo, cab) != 200 {
		t.Fatal("webhook válido")
	}
	if contaSQL(t, a.h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, contaA) != 1 || contaSQL(t, a.h, `SELECT count(*) FROM mkt_avisos WHERE tenant_id = $1`, tenantDe(t, a.h, emailB)) != 0 {
		t.Fatal("o aviso só chega à empresa dona da loja")
	}
	_, state := iniciarShopify(t, cB, lojaB, lojaShopify)
	if loc := retornoShopify(t, a.h, state, lojaShopify, shopifyfake.CodigoValido, shopifyfake.ClientSecret); !strings.Contains(loc, "conexao=erro") || strings.Contains(loc, "Iso+A") {
		t.Fatalf("a mesma loja não conecta em duas empresas: %s", loc)
	}
	var contas []map[string]any
	cB.do("GET", "/v1/canais/contas", nil).JSON(&contas)
	if len(contas) != 0 {
		t.Fatalf("a outra empresa viu conta alheia: %v", contas)
	}
	expect(t, cB.do("GET", "/v1/canais/contas/"+contaA.String(), nil), 404)
	expect(t, cB.do("POST", "/v1/canais/contas/"+contaA.String()+"/desconectar", nil), 404)
}

// Webhooks obrigatórios de privacidade da Shopify: customers/redact anonimiza o que não é fiscal e deixa a NF-e intacta;
// customers/data_request gera a exportação e avisa no sino; app/uninstalled desconecta e apaga o token na hora; shop/redact (com a
// conta já desconectada) apaga os dados da loja sem tocar nas notas. Assinatura errada: 401 e nada acontece.
func TestCanaisShopifyPrivacidadeEDesinstalacao(t *testing.T) {
	x := novoCenarioShopify(t, "Canais Shopify LGPD")
	conta := x.conectarShopify(t, lojaShopify)
	prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "30", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.sf.AdicionarAnuncio(anuncioFake("5001", "CAM-01", "60", 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.sf.AdicionarPedido(pedidoLojaPropria("2001", "pago", "5001", "CAM-01", 1, "60", "0", cpfComprador))
	x.sf.AdicionarPedido(pedidoLojaPropria("2002", "pago", "5001", "CAM-01", 1, "60", "0", cpfComprador))
	x.sf.AdicionarPedido(pedidoLojaPropria("2003", "pago", "5001", "CAM-01", 1, "60", "0", cnpjComprador))
	x.importarPedidos(t, conta)
	v1 := x.pedido(t, "2001")["pedido_id"].(string)
	v3 := x.pedido(t, "2003")["pedido_id"].(string)
	cliente := textoSQL(t, x.h, `SELECT cliente_id::text FROM pedidos WHERE id = $1`, v1)
	outro := textoSQL(t, x.h, `SELECT cliente_id::text FROM pedidos WHERE id = $1`, v3)
	if cliente == outro {
		t.Fatal("pessoas diferentes são clientes diferentes")
	}
	r := x.c.do("POST", "/v1/canais/pedidos/nfe", map[string]any{"pedido_ids": []string{x.pedido(t, "2001")["id"].(string)}})
	expect(t, r, 202)
	esperarLoteNotas(t, x.c, r.M()["lote_id"].(string))
	_, xmlAntes := notaDoPedido(t, x.cenarioPedidos, v1)
	chave := textoSQL(t, x.h, `SELECT chave FROM notas_fiscais WHERE pedido_id = $1 AND modelo = 55 AND deleted_at IS NULL`, v1)
	if !strings.Contains(xmlAntes, cpfComprador) || chave == "" {
		t.Fatal("a nota emitida traz o CPF da compradora")
	}
	redact := func(ids string) {
		corpo := `{"shop_id":954889,"shop_domain":"` + lojaShopify + `","customer":{"id":191167,"email":"maria@nitrous.test","phone":"11999990000"},"orders_to_redact":[` + ids + `]}`
		if st := postShopifyBruto(t, x.h, "customers/redact", corpo); st != 200 {
			t.Fatalf("customers/redact: %d", st)
		}
		rodadasCanais(t, x.h, 4)
	}
	// assinatura errada: 401 e nada muda
	b := []byte(`{"shop_id":1,"shop_domain":"` + lojaShopify + `","customer":{"id":1},"orders_to_redact":[2001]}`)
	if st := postShopify(t, x.h, b, shopifyfake.AvisoCabecalhos(lojaShopify, "customers/redact", b, "outro-segredo")); st != 401 {
		t.Fatalf("assinatura errada deveria dar 401: %d", st)
	}
	redact("2001")
	if textoSQL(t, x.h, `SELECT comprador_apelido FROM mkt_pedidos WHERE conta_id = $1 AND ext_pedido_id = '2001'`, conta) != "" || textoSQL(t, x.h, `SELECT comprador_apelido FROM mkt_pedidos WHERE conta_id = $1 AND ext_pedido_id = '2002'`, conta) == "" {
		t.Fatal("só o pedido citado perde o apelido do comprador")
	}
	if textoSQL(t, x.h, `SELECT coalesce(documento, '') FROM pessoas WHERE id = $1`, cliente) != cpfComprador {
		t.Fatal("o cadastro fica enquanto a cliente tem pedido que o canal não mandou anonimizar")
	}
	redact("2001, 2002")
	if textoSQL(t, x.h, `SELECT nome FROM pessoas WHERE id = $1`, cliente) != "Cliente anonimizado (LGPD)" || textoSQL(t, x.h, `SELECT coalesce(documento, '') || coalesce(email, '') || coalesce(celular, '') FROM pessoas WHERE id = $1`, cliente) != "" {
		t.Fatal("com todos os pedidos citados, o cadastro criado só pelo canal é anonimizado")
	}
	if textoSQL(t, x.h, `SELECT nome FROM pessoas WHERE id = $1`, outro) == "Cliente anonimizado (LGPD)" {
		t.Fatal("outro consumidor não é tocado")
	}
	_, xmlDepois := notaDoPedido(t, x.cenarioPedidos, v1)
	if xmlDepois != xmlAntes || textoSQL(t, x.h, `SELECT chave FROM notas_fiscais WHERE pedido_id = $1 AND modelo = 55 AND deleted_at IS NULL`, v1) != chave || x.receber(t, v1) != 1 {
		t.Fatal("a nota fiscal e o financeiro não podem mudar (histórico fiscal de 5 anos)")
	}
	// customers/data_request: uma exportação só (a entrega repetida não duplica) e aviso no sino
	pedir := `{"shop_id":954889,"shop_domain":"` + lojaShopify + `","orders_requested":[2003],"customer":{"id":77,"email":"cnpj@nitrous.test"},"data_request":{"id":900}}`
	for range 3 {
		if st := postShopifyBruto(t, x.h, "customers/data_request", pedir); st != 200 {
			t.Fatalf("customers/data_request: %d", st)
		}
	}
	rodadasCanais(t, x.h, 4)
	rodadas(t, x.h, 5)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_privacidade WHERE conta_id = $1`, conta) != 1 || contaSQL(t, x.h, `SELECT count(*) FROM notificacoes WHERE tenant_id = $1 AND aviso = 'canal_privacidade'`, x.tenant) < 1 {
		t.Fatal("uma exportação só e um aviso no sino")
	}
	// app/uninstalled desconecta na hora e apaga o token; shop/redact apaga os dados da loja sem tocar nas notas
	if st := postShopifyBruto(t, x.h, "app/uninstalled", `{"id":954889,"name":"Loja","domain":"`+lojaShopify+`"}`); st != 200 {
		t.Fatalf("app/uninstalled: %d", st)
	}
	rodadasCanais(t, x.h, 3)
	if textoSQL(t, x.h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta) != "desconectada" || contaSQL(t, x.h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1`, conta) != 0 {
		t.Fatal("a desinstalação desconecta a conta e apaga o token")
	}
	if st := postShopifyBruto(t, x.h, "shop/redact", `{"shop_id":954889,"shop_domain":"`+lojaShopify+`"}`); st != 200 {
		t.Fatalf("shop/redact: %d", st)
	}
	rodadasCanais(t, x.h, 4)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_anuncios WHERE conta_id = $1`, conta) != 0 || contaSQL(t, x.h, `SELECT count(*) FROM mkt_privacidade WHERE conta_id = $1`, conta) != 0 ||
		contaSQL(t, x.h, `SELECT count(*) FROM mkt_pedidos WHERE conta_id = $1 AND comprador_apelido <> ''`, conta) != 0 {
		t.Fatal("shop/redact apaga anúncios e pedidos de dados e esvazia o comprador dos pedidos do canal")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_pedidos WHERE conta_id = $1`, conta) != 3 || contaSQL(t, x.h, `SELECT count(*) FROM notas_fiscais WHERE pedido_id IN ($1, $2) AND modelo = 55`, v1, v3) < 1 {
		t.Fatal("pedidos do canal e notas fiscais ficam (histórico fiscal)")
	}
	if st := postShopifyBruto(t, x.h, "shop/redact", `{"shop_id":1,"shop_domain":"desconhecida.myshopify.com"}`); st != 200 || contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE ext_conta_id = 'desconhecida.myshopify.com'`) != 0 {
		t.Fatal("loja desconhecida: 200 e nada gravado")
	}
}
