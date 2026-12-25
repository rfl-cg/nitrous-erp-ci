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

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/nuvemshop"
	"nitrous/api/internal/canais/nuvemshop/nuvemshopfake"
	"nitrous/api/internal/platform/br"
)

// CON-04: o conector da Nuvemshop ligado ao service dos canais, de ponta a ponta contra a Nuvemshop falsa (OAuth, webhooks assinados,
// pedidos, estoque e NF-e em lote). Nenhuma chamada real.

type cenarioNuvem struct {
	*cenarioPedidos
	ns *nuvemshopfake.Mundo
}

func registrarNuvemshop(t *testing.T, x *cenarioPedidos, m *nuvemshopfake.Mundo) {
	t.Helper()
	cn, err := nuvemshop.Novo(nuvemshop.Config{AppID: nuvemshopfake.AppID, ClientSecret: nuvemshopfake.ClientSecret, AvisosURL: nuvemshopfake.AvisosURL,
		APIURL: m.URL + "/" + nuvemshopfake.Versao, SiteURL: m.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	x.h.app.Canais.Registrar(cn)
}

func novoCenarioNuvem(t *testing.T, nome string) *cenarioNuvem {
	t.Helper()
	x := novoCenarioPedidos(t, nome, comFalsa(&sefazFalsa{}))
	m := nuvemshopfake.NovoMundo()
	t.Cleanup(m.Fechar)
	registrarNuvemshop(t, x, m)
	return &cenarioNuvem{cenarioPedidos: x, ns: m}
}

// iniciarNuvem começa a conexão e devolve a URL de autorização e o state (a Nuvemshop o devolve junto do code).
func iniciarNuvem(t *testing.T, c *client, loja string) (*url.URL, string) {
	t.Helper()
	r := c.do("POST", "/v1/canais/contas/iniciar", map[string]any{"canal": "nuvemshop", "loja_id": loja, "apelido": "Loja Nuvemshop"})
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

// retornoNuvem chama o retorno público como o navegador do lojista depois da Nuvemshop: só code e state.
func retornoNuvem(t *testing.T, h *harness, state string, extras url.Values) string {
	t.Helper()
	return retornoCanal(t, h, "nuvemshop", state, extras)
}

func (x *cenarioNuvem) conectarNuvem(t *testing.T, loja string) uuid.UUID {
	t.Helper()
	x.ns.DefinirLoja(loja, "")
	_, state := iniciarNuvem(t, x.c, x.loja)
	if loc := retornoNuvem(t, x.h, state, url.Values{"code": {nuvemshopfake.CodigoValido}}); !strings.Contains(loc, "conexao=ok") {
		t.Fatalf("a conexão deveria dar certo: %s", loc)
	}
	var id uuid.UUID
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM mkt_contas WHERE tenant_id = $1 AND canal = 'nuvemshop' AND ext_conta_id = $2`, x.tenant, loja).Scan(&id); err != nil {
		t.Fatal(err)
	}
	limparJobs(t, x.h)
	return id
}

func postWebhook(t *testing.T, h *harness, corpo []byte, cab http.Header) int {
	t.Helper()
	return postAvisoCanal(t, h, "nuvemshop", corpo, cab)
}

// pedidoLojaPropria é um pedido em formato neutro (a Nuvemshop falsa o devolve no formato da API) com o rastreio do envio.
func pedidoLojaPropria(ext, status, anuncio, sku string, qtd int, preco, frete, doc string) conector.PedidoCanal {
	p := pedidoML(ext, status, anuncio, sku, qtd, preco, frete, doc)
	p.Cliente.Email = "comprador" + ext + "@nitrous.test"
	p.ExtEnvioID = "BR" + ext
	return p
}

// OAuth: o state vai na URL, volta com code, as permissões faltando e o código recusado não conectam, e o webhook de cada evento é
// cadastrado na loja. O token fica cifrado e a conta aparece entre os canais disponíveis; desconectar apaga a credencial.
func TestCanaisNuvemshopConectarPeloOAuth(t *testing.T) {
	x := novoCenarioNuvem(t, "Canais Nuvemshop Conectar")
	u, state := iniciarNuvem(t, x.c, x.loja)
	if !strings.HasSuffix(u.Path, "/apps/"+nuvemshopfake.AppID+"/authorize") || strings.Contains(u.String(), nuvemshopfake.ClientSecret) {
		t.Fatalf("URL de autorização: %s", u)
	}
	for nome, extras := range map[string]url.Values{
		"código recusado": {"code": {"ruim"}},
		"negada":          {"error": {"access_denied"}},
		"sem código":      {},
	} {
		_, st := iniciarNuvem(t, x.c, x.loja)
		if loc := retornoNuvem(t, x.h, st, extras); !strings.Contains(loc, "conexao=erro") {
			t.Fatalf("%s deveria ser recusado: %s", nome, loc)
		}
	}
	x.ns.DefinirEscopos("read_orders")
	_, st := iniciarNuvem(t, x.c, x.loja)
	if loc := retornoNuvem(t, x.h, st, url.Values{"code": {nuvemshopfake.CodigoValido}}); !strings.Contains(loc, "conexao=erro") || !strings.Contains(loc, "permiss") {
		t.Fatalf("faltando permissão não conecta e explica: %s", loc)
	}
	x.ns.DefinirEscopos("read_orders,read_products,write_products")
	// o state adulterado nunca vale
	if loc := retornoNuvem(t, x.h, state[:len(state)-3]+"AAA", url.Values{"code": {nuvemshopfake.CodigoValido}}); !strings.Contains(loc, "conexao=erro") || contaSQL(t, x.h, `SELECT count(*) FROM mkt_contas WHERE tenant_id = $1`, x.tenant) != 0 {
		t.Fatalf("state adulterado: %s", loc)
	}
	conta := x.conectarNuvem(t, "7001")
	var contas []map[string]any
	x.c.do("GET", "/v1/canais/contas", nil).JSON(&contas)
	if len(contas) != 1 || contas[0]["canal"] != "nuvemshop" || contas[0]["situacao"] != "conectada" || contas[0]["ext_conta_id"] != "7001" || contas[0]["apelido"] != "Loja Nuvemshop" {
		t.Fatalf("contas: %v", contas)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM canais_venda cv JOIN mkt_contas c ON c.canal_venda_id = cv.id WHERE c.id = $1 AND cv.nome = 'Nuvemshop'`, conta) != 1 {
		t.Fatal("a conta liga ao canal de venda «Nuvemshop»")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1 AND encode(access_cifrado, 'escape') NOT LIKE '%nsa-%'`, conta) != 1 {
		t.Fatal("o token não pode ficar legível no banco")
	}
	if got := len(x.ns.Webhooks()); got != 7 {
		t.Fatalf("os webhooks de pedido deveriam ser cadastrados na loja: %v", x.ns.Webhooks())
	}
	var disp []map[string]any
	x.c.do("GET", "/v1/canais/disponiveis", nil).JSON(&disp)
	achou := false
	for _, d := range disp {
		achou = achou || d["canal"] == "nuvemshop"
	}
	if !achou {
		t.Fatalf("a Nuvemshop deveria estar entre os canais disponíveis: %v", disp)
	}
	// um 401 da loja (aplicativo desinstalado) pede reconexão: a Nuvemshop não renova o token
	x.ns.RevogarTokens()
	expect(t, x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/sincronizar", nil), 202)
	rodadasCanais(t, x.h, 4)
	if textoSQL(t, x.h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta) != "reconectar" {
		t.Fatal("o acesso revogado deveria pedir reconexão")
	}
	// desconectar apaga a credencial e libera a loja
	expect(t, x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/desconectar", nil), 204)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1`, conta) != 0 || textoSQL(t, x.h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta) != "desconectada" {
		t.Fatal("desconectar apaga as credenciais")
	}
}

// Webhook assinado: assinatura inválida não grava nada; o corpo nunca é confiado (o pedido é buscado de novo na Nuvemshop, que é quem
// diz o status). Repetição do mesmo aviso não duplica, e a corrida entre webhook e consulta periódica importa o pedido uma vez só.
func TestCanaisNuvemshopWebhookEImportacaoIdempotente(t *testing.T) {
	x := novoCenarioNuvem(t, "Canais Nuvemshop Webhook")
	conta := x.conectarNuvem(t, "7001")
	cam := prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "10", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.ns.AdicionarAnuncio(anuncioFake("5001", "CAM-01", "60", 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.empurrar(t)
	if an, _ := x.ns.Anuncio("5001"); an.Qtd != 10 {
		t.Fatalf("o saldo 10 vai à Nuvemshop: %d", an.Qtd)
	}

	x.ns.AdicionarPedido(pedidoLojaPropria("1001", "pago", "5001", "CAM-01", 2, "60", "15", cpfComprador))
	corpo, cab := nuvemshopfake.Aviso("7001", "order/paid", "1001", nuvemshopfake.ClientSecret)
	for range 3 {
		if st := postWebhook(t, x.h, corpo, cab); st != 200 {
			t.Fatalf("webhook válido: %d", st)
		}
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta) != 1 {
		t.Fatal("o mesmo webhook repetido não pode duplicar")
	}
	ruim, cabRuim := nuvemshopfake.Aviso("7001", "order/paid", "1001", "outro-segredo")
	mudado := []byte(strings.Replace(string(corpo), "1001", "1009", 1))
	for nome, req := range map[string]struct {
		c []byte
		h http.Header
	}{"sem cabeçalho": {corpo, http.Header{}}, "corpo trocado": {mudado, cab}, "segredo errado": {ruim, cabRuim}, "lixo": {[]byte("lixo"), cab}} {
		if st := postWebhook(t, x.h, req.c, req.h); st != 401 {
			t.Fatalf("%s deveria dar 401: %d", nome, st)
		}
	}
	if desc, cabD := nuvemshopfake.Aviso("9999", "order/paid", "1001", nuvemshopfake.ClientSecret); postWebhook(t, x.h, desc, cabD) != 200 ||
		contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE ext_conta_id = '9999'`) != 0 {
		t.Fatal("loja desconhecida: 200 e nada gravado")
	}
	// aviso de outro recurso é aceito e ignorado (os de privacidade, como store/redact, viram aviso próprio: TestCanaisNuvemshopPrivacidadeLGPD)
	if outro, cabO := nuvemshopfake.Aviso("7001", "product/created", "7001", nuvemshopfake.ClientSecret); postWebhook(t, x.h, outro, cabO) != 200 || contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta) != 1 {
		t.Fatal("aviso de outro recurso é aceito (200) e não vira pedido")
	}
	if x.ns.Chamadas("pedido") != 0 {
		t.Fatal("o receptor não pode falar com a Nuvemshop")
	}
	// webhook e consulta periódica ao mesmo tempo
	expect(t, x.c.do("POST", "/v1/canais/pedidos/importar", map[string]any{"conta_id": conta}), 202)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() { defer wg.Done(); postWebhook(t, x.h, corpo, cab) }()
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
		t.Fatalf("corrida entre webhook e consulta não pode duplicar: saldo %s", x.saldo(t, cam))
	}
	// o cliente nasce do comprador (documento, e-mail e endereço) e a forma de pagamento é a do canal
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos p JOIN pessoas c ON c.id = p.cliente_id WHERE p.id = $1 AND c.documento = $2`, venda, cpfComprador) != 1 {
		t.Fatal("o cliente deveria ser criado com o CPF do comprador")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos p JOIN formas_pagamento f ON f.tenant_id = p.tenant_id WHERE p.id = $1 AND f.nome = 'Marketplace — Nuvemshop'`, venda) < 1 {
		t.Fatal("a forma de pagamento é «Marketplace — Nuvemshop»")
	}
	// o status acompanha a Nuvemshop (enviado, entregue) e o cancelamento estorna estoque e financeiro, devolvendo o saldo à loja virtual
	for _, st := range []string{"pronto_envio", "enviado", "entregue"} {
		x.ns.MudarStatus("1001", st)
		x.importarPedidos(t, conta)
		if x.pedido(t, "1001")["status_canal"] != st || x.situacaoDaVenda(t, venda) != "Concretizada" || x.saldo(t, cam) != "8.000" {
			t.Fatalf("status %s: situação %s, saldo %s", st, x.situacaoDaVenda(t, venda), x.saldo(t, cam))
		}
	}
	x.ns.MudarStatus("1001", "cancelado")
	x.importarPedidos(t, conta)
	if x.situacaoDaVenda(t, venda) != "Cancelada" || x.saldo(t, cam) != "10.000" || x.receber(t, venda) != 0 {
		t.Fatalf("o cancelamento estorna: %s, saldo %s", x.situacaoDaVenda(t, venda), x.saldo(t, cam))
	}
	x.empurrar(t)
	if an, _ := x.ns.Anuncio("5001"); an.Qtd != 10 {
		t.Fatalf("o saldo devolvido volta à Nuvemshop: %d", an.Qtd)
	}
	// sem intermediador: a Nuvemshop é a loja do próprio vendedor
	if contaSQL(t, x.h, `SELECT count(*) FROM fiscal_intermediadores WHERE tenant_id = $1 AND canal = 'nuvemshop'`, x.tenant) != 0 {
		t.Fatal("a Nuvemshop não tem intermediador na NF-e")
	}
	if x.ns.SemUserAgent() != 0 {
		t.Fatal("toda chamada à Nuvemshop leva User-Agent")
	}
}

// Estoque e preço: o saldo do Nitrous vai à variação certa, com a reserva de segurança; o preço respeita ajuste e arredondamento.
func TestCanaisNuvemshopEstoqueEPreco(t *testing.T) {
	x := novoCenarioNuvem(t, "Canais Nuvemshop Estoque")
	conta := x.conectarNuvem(t, "7001")
	prodCanal(t, x.cc, x.b, "Camiseta P", "CAM-P", "10", "10", "100", nil)
	prodCanal(t, x.cc, x.b, "Camiseta M", "CAM-M", "6", "10", "100", nil)
	x.ns.AdicionarAnuncio(conector.Anuncio{ExtID: "5002", Titulo: "Camiseta", Estado: "ativo", Preco: decimal.RequireFromString("100"),
		Variacoes: []conector.Variacao{{ExtID: "50021", SKU: "CAM-P", Qtd: 99}, {ExtID: "50022", SKU: "CAM-M", Qtd: 99}}})
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.empurrar(t)
	a, _ := x.ns.Anuncio("5002")
	if a.Variacoes[0].Qtd != 10 || a.Variacoes[1].Qtd != 6 {
		t.Fatalf("cada variação recebe o saldo do seu produto: %+v", a.Variacoes)
	}
	// reserva de segurança 2 e preço +8% arredondado para ,90
	expect(t, x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config", map[string]any{
		"preco":   map[string]any{"ajuste_pct": "8", "arredondar_90": true, "margem_minima_pct": "0", "enviar_automatico": false},
		"estoque": map[string]any{"regra": "compartilhado", "reserva_seguranca": 2, "pausar_a_zero": false}}), 200)
	id := x.cc.anuncio(t, "5002")["id"].(string)
	expect(t, x.c.do("PUT", "/v1/canais/anuncios/"+id+"/regras", map[string]any{"envia_estoque": true, "envia_preco": true}), 200)
	expect(t, x.c.do("POST", "/v1/canais/anuncios/"+id+"/reenviar", map[string]any{"estoque": true, "preco": true}), 202)
	rodadasCanais(t, x.h, 3)
	a, _ = x.ns.Anuncio("5002")
	if a.Variacoes[0].Qtd != 8 || a.Variacoes[1].Qtd != 4 || !a.Preco.Equal(decimal.RequireFromString("108.90")) {
		t.Fatalf("reserva de 2 e preço 108,90: %+v preço %s", a.Variacoes, a.Preco)
	}
}

// NF-e em lote: a nota do pedido sai pelo faturamento de sempre, sem intermediador (indPres 2, indIntermed fora) e sem tentar enviar a
// nota à Nuvemshop, que não a recebe.
func TestCanaisNuvemshopNFeEmLoteSemEnvioAoCanal(t *testing.T) {
	x := novoCenarioNuvem(t, "Canais Nuvemshop NFe")
	conta := x.conectarNuvem(t, "7001")
	prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "10", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.ns.AdicionarAnuncio(anuncioFake("5001", "CAM-01", "60", 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.ns.AdicionarPedido(pedidoLojaPropria("1101", "pago", "5001", "CAM-01", 1, "60", "0", cnpjComprador))
	x.ns.AdicionarPedido(pedidoLojaPropria("1102", "pago", "5001", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	p1, p2 := x.pedido(t, "1101"), x.pedido(t, "1102")
	r := x.c.do("POST", "/v1/canais/pedidos/nfe", map[string]any{"pedido_ids": []string{p1["id"].(string), p2["id"].(string)}})
	expect(t, r, 202)
	if r.M()["pedidos"].(float64) != 2 || r.M()["enviando_ao_canal"].(float64) != 0 {
		t.Fatalf("faturar em lote não envia a nota à Nuvemshop: %s", r.Body)
	}
	lote := esperarLoteNotas(t, x.c, r.M()["lote_id"].(string))
	if contagem(lote, "autorizadas") != 2 {
		t.Fatalf("as duas notas deveriam ser autorizadas: %v", lote)
	}
	status, xml := notaDoPedido(t, x.cenarioPedidos, p1["pedido_id"].(string))
	if status != "autorizada" || !strings.Contains(xml, "<indPres>2</indPres>") || strings.Contains(xml, "infIntermed") {
		t.Fatalf("a nota da loja própria leva indPres 2 e nenhum intermediador: %.1500s", xml)
	}
	rodadasCanais(t, x.h, 3)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_jobs WHERE tipo = 'nfe_canal'`) != 0 {
		t.Fatal("nenhum envio de nota ao canal deveria ser enfileirado")
	}
	expect(t, x.c.do("POST", "/v1/canais/pedidos/"+p1["id"].(string)+"/enviar-nfe", nil), 409)
}

// Isolamento: o webhook de uma loja só chega à empresa dona dela; outra empresa não conecta a mesma loja nem enxerga o pedido.
func TestCanaisNuvemshopIsolamentoEntreEmpresas(t *testing.T) {
	a := novoCenarioNuvem(t, "Canais Nuvemshop Iso A")
	contaA := a.conectarNuvem(t, "7001")
	cB, emailB := a.h.empresa("Canais Nuvemshop Iso B")
	var me map[string]any
	cB.do("GET", "/v1/auth/me", nil).JSON(&me)
	lojaB := me["loja_atual"].(map[string]any)["id"].(string)
	a.ns.AdicionarPedido(pedidoLojaPropria("1201", "pago", "5001", "CAM-01", 1, "60", "0", cpfComprador))
	corpo, cab := nuvemshopfake.Aviso("7001", "order/created", "1201", nuvemshopfake.ClientSecret)
	if postWebhook(t, a.h, corpo, cab) != 200 {
		t.Fatal("webhook válido")
	}
	if contaSQL(t, a.h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, contaA) != 1 || contaSQL(t, a.h, `SELECT count(*) FROM mkt_avisos WHERE tenant_id = $1`, tenantDe(t, a.h, emailB)) != 0 {
		t.Fatal("o aviso só chega à empresa dona da loja")
	}
	// a outra empresa tenta conectar a MESMA loja: recusado, sem dizer de quem é
	_, state := iniciarNuvem(t, cB, lojaB)
	if loc := retornoNuvem(t, a.h, state, url.Values{"code": {nuvemshopfake.CodigoValido}}); !strings.Contains(loc, "conexao=erro") || strings.Contains(loc, "Iso+A") {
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

func postBruto(t *testing.T, h *harness, corpo string) int {
	t.Helper()
	b := []byte(corpo)
	return postWebhook(t, h, b, nuvemshopfake.AvisoCorpo(b, nuvemshopfake.ClientSecret))
}

// LGPD: customers/redact anonimiza o que não é fiscal e deixa a NF-e intacta; customers/data_request gera a exportação e avisa no sino;
// app/uninstalled desconecta na hora; store/redact (com a conta já desconectada) apaga os dados da loja sem tocar nas notas.
func TestCanaisNuvemshopPrivacidadeLGPD(t *testing.T) {
	x := novoCenarioNuvem(t, "Canais Nuvemshop LGPD")
	conta := x.conectarNuvem(t, "7001")
	prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "30", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.ns.AdicionarAnuncio(anuncioFake("5001", "CAM-01", "60", 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	// dois pedidos da mesma compradora (cliente criado só pela importação) e um de outra pessoa
	x.ns.AdicionarPedido(pedidoLojaPropria("2001", "pago", "5001", "CAM-01", 1, "60", "0", cpfComprador))
	x.ns.AdicionarPedido(pedidoLojaPropria("2002", "pago", "5001", "CAM-01", 1, "60", "0", cpfComprador))
	x.ns.AdicionarPedido(pedidoLojaPropria("2003", "pago", "5001", "CAM-01", 1, "60", "0", cnpjComprador))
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
	sino := func() int {
		return contaSQL(t, x.h, `SELECT count(*) FROM notificacoes WHERE tenant_id = $1 AND aviso = 'canal_privacidade'`, x.tenant)
	}

	// customers/redact só do pedido 2001: a compradora ainda tem o 2002, então o cadastro continua; o apelido e o endereço do 2001 saem
	redact := func(ids string) {
		if st := postBruto(t, x.h, `{"store_id":7001,"event":"customers/redact","customer":{"id":55,"email":"maria@nitrous.test","phone":"11999990000","identification":"`+cpfComprador+`"},"orders_to_redact":[`+ids+`]}`); st != 200 {
			t.Fatalf("customers/redact: %d", st)
		}
		rodadasCanais(t, x.h, 4)
	}
	redact("2001")
	if textoSQL(t, x.h, `SELECT comprador_apelido FROM mkt_pedidos WHERE conta_id = $1 AND ext_pedido_id = '2001'`, conta) != "" || textoSQL(t, x.h, `SELECT comprador_apelido FROM mkt_pedidos WHERE conta_id = $1 AND ext_pedido_id = '2002'`, conta) == "" {
		t.Fatal("só o pedido citado perde o apelido do comprador")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE id = $1 AND endereco_entrega IS NULL`, v1) != 1 {
		t.Fatal("o endereço de entrega do pedido citado é anonimizado")
	}
	if textoSQL(t, x.h, `SELECT coalesce(documento, '') FROM pessoas WHERE id = $1`, cliente) != cpfComprador {
		t.Fatal("o cadastro fica enquanto a cliente tem pedido que o canal não mandou anonimizar")
	}
	redact("2001, 2002")
	if textoSQL(t, x.h, `SELECT nome FROM pessoas WHERE id = $1`, cliente) != "Cliente anonimizado (LGPD)" || textoSQL(t, x.h, `SELECT coalesce(documento, '') || coalesce(email, '') || coalesce(celular, '') FROM pessoas WHERE id = $1`, cliente) != "" ||
		contaSQL(t, x.h, `SELECT count(*) FROM pessoa_enderecos WHERE pessoa_id = $1`, cliente) != 0 {
		t.Fatal("com todos os pedidos citados, o cadastro criado só pelo canal é anonimizado")
	}
	if textoSQL(t, x.h, `SELECT nome FROM pessoas WHERE id = $1`, outro) == "Cliente anonimizado (LGPD)" || contaSQL(t, x.h, `SELECT count(*) FROM pessoa_enderecos WHERE pessoa_id = $1`, outro) == 0 {
		t.Fatal("outro consumidor não é tocado")
	}
	// a NF-e já emitida segue igual (5 anos): mesmo XML, mesma chave, mesmo CPF dentro
	_, xmlDepois := notaDoPedido(t, x.cenarioPedidos, v1)
	if xmlDepois != xmlAntes || textoSQL(t, x.h, `SELECT chave FROM notas_fiscais WHERE pedido_id = $1 AND modelo = 55 AND deleted_at IS NULL`, v1) != chave {
		t.Fatal("a nota fiscal não pode mudar")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE id = $1`, v1) != 1 || x.receber(t, v1) != 1 {
		t.Fatal("o pedido de venda e o financeiro seguem (histórico contábil)")
	}

	// customers/data_request: a exportação nasce uma vez, o sino avisa quem administra, e a empresa a baixa e marca como entregue
	pedir := `{"store_id":7001,"event":"customers/data_request","customer":{"id":77,"email":"cnpj@nitrous.test","identification":"` + cnpjComprador + `"},"orders_requested":[2003],"data_request":{"id":900}}`
	for range 3 {
		if st := postBruto(t, x.h, pedir); st != 200 {
			t.Fatalf("customers/data_request: %d", st)
		}
	}
	rodadasCanais(t, x.h, 4)
	rodadas(t, x.h, 5)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_privacidade WHERE conta_id = $1`, conta) != 1 || sino() < 1 {
		t.Fatalf("uma exportação só e um aviso no sino: %d, sino %d", contaSQL(t, x.h, `SELECT count(*) FROM mkt_privacidade WHERE conta_id = $1`, conta), sino())
	}
	var lista []map[string]any
	x.c.do("GET", "/v1/canais/privacidade", nil).JSON(&lista)
	if len(lista) != 1 || lista[0]["entregue_em"] != nil {
		t.Fatalf("lista: %v", lista)
	}
	// o prazo da LGPD (15 dias da chegada) vem do servidor, e o aviso do sino leva à tela dos pedidos
	chegou, err := time.Parse(time.RFC3339Nano, lista[0]["criado_em"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if lista[0]["prazo_em"] != br.DataEm(chegou.AddDate(0, 0, cadastros.PrazoTitularDias)) || lista[0]["no_prazo"] != true {
		t.Fatalf("prazo: %v", lista[0])
	}
	if link := textoSQL(t, x.h, `SELECT link FROM notificacoes WHERE tenant_id = $1 AND aviso = 'canal_privacidade' LIMIT 1`, x.tenant); link != "/canais/privacidade" {
		t.Fatalf("o aviso leva à tela: %q", link)
	}
	det := x.c.do("GET", "/v1/canais/privacidade/"+lista[0]["id"].(string), nil)
	expect(t, det, 200)
	if !strings.Contains(string(det.Body), "2003") || !strings.Contains(string(det.Body), "Comercial Horizonte Ltda") {
		t.Fatalf("a exportação traz o pedido e o cadastro: %.600s", string(det.Body))
	}
	expect(t, x.c.do("POST", "/v1/canais/privacidade/"+lista[0]["id"].(string)+"/entregue", nil), 204)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_privacidade WHERE conta_id = $1 AND entregue_em IS NOT NULL`, conta) != 1 {
		t.Fatal("entregue fica registrado")
	}

	// app/uninstalled desconecta na hora; os avisos de privacidade seguem tratados mesmo com a conta desconectada (store/redact)
	if st := postBruto(t, x.h, `{"store_id":7001,"event":"app/uninstalled"}`); st != 200 {
		t.Fatalf("app/uninstalled: %d", st)
	}
	rodadasCanais(t, x.h, 3)
	if textoSQL(t, x.h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta) != "desconectada" || contaSQL(t, x.h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1`, conta) != 0 {
		t.Fatal("a desinstalação desconecta a conta e apaga o token")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_anuncios WHERE conta_id = $1`, conta) == 0 {
		t.Fatal("antes do store/redact os anúncios ainda existem")
	}
	if st := postBruto(t, x.h, `{"store_id":7001,"event":"store/redact"}`); st != 200 {
		t.Fatalf("store/redact: %d", st)
	}
	rodadasCanais(t, x.h, 4)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_anuncios WHERE conta_id = $1`, conta) != 0 || contaSQL(t, x.h, `SELECT count(*) FROM mkt_privacidade WHERE conta_id = $1`, conta) != 0 ||
		contaSQL(t, x.h, `SELECT count(*) FROM mkt_pedidos WHERE conta_id = $1 AND comprador_apelido <> ''`, conta) != 0 {
		t.Fatal("store/redact apaga anúncios e pedidos de dados e esvazia o comprador dos pedidos do canal")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_pedidos WHERE conta_id = $1`, conta) != 3 || contaSQL(t, x.h, `SELECT count(*) FROM notas_fiscais WHERE pedido_id IN ($1, $2) AND modelo = 55`, v1, v3) < 1 {
		t.Fatal("pedidos do canal e notas fiscais ficam (histórico fiscal)")
	}
	// loja desconhecida: 200 e nada gravado
	if st := postBruto(t, x.h, `{"store_id":9999,"event":"store/redact"}`); st != 200 || contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE ext_conta_id = '9999'`) != 0 {
		t.Fatal("loja desconhecida: 200 e nada gravado")
	}
}
