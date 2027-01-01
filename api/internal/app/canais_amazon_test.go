package app_test

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/amazon"
	"nitrous/api/internal/canais/amazon/amazonfake"
	"nitrous/api/internal/canais/conector"
)

// CON-05b: o conector da Amazon ligado ao service dos canais, de ponta a ponta contra a Amazon falsa (OAuth com state e retorno com
// spapi_oauth_code, renovação, pedidos por consulta periódica, importação idempotente, pedido sem pagamento, cancelamento,
// estoque/preço, limite de chamadas e NF-e). Reaproveita o cenário de pedidos do Mercado Livre: o motor dos canais é o mesmo.

const vendedorAmazon = "A2VENDEDOR001"

type cenarioAmazon struct {
	*cenarioPedidos
	az *amazonfake.Mundo
}

func novoCenarioAmazon(t *testing.T, nome string) *cenarioAmazon {
	t.Helper()
	x := novoCenarioPedidos(t, nome, comFalsa(&sefazFalsa{}))
	m := amazonfake.NovoMundo()
	t.Cleanup(m.Fechar)
	cn, err := amazon.Novo(amazon.Config{AppID: amazonfake.AppID, ClientID: amazonfake.ClientID, ClientSecret: amazonfake.ClientSecret, APIURL: m.URL, AuthURL: m.URL, TokenURL: m.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	x.h.app.Canais.Registrar(cn)
	return &cenarioAmazon{cenarioPedidos: x, az: m}
}

func retornoAmazon(state, vendedor string) url.Values {
	return url.Values{"state": {state}, "spapi_oauth_code": {amazonfake.CodigoValido}, "selling_partner_id": {vendedor}}
}

func (x *cenarioAmazon) conectarAmazon(t *testing.T, vendedor string) uuid.UUID {
	t.Helper()
	x.az.DefinirVendedor(vendedor, true)
	_, state := x.iniciarCanal(t, "amazon", "Loja Amazon")
	if loc := x.retornoDe(t, "amazon", retornoAmazon(state, vendedor)); !strings.Contains(loc, "conexao=ok") {
		t.Fatalf("a conexão deveria dar certo: %s", loc)
	}
	var id uuid.UUID
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM mkt_contas WHERE tenant_id = $1 AND canal = 'amazon' AND ext_conta_id = $2`, x.tenant, vendedor).Scan(&id); err != nil {
		t.Fatal(err)
	}
	limparJobs(t, x.h)
	return id
}

// pedidoAmazon: na Amazon o SKU do vendedor é a chave do anúncio, então o anúncio e o SKU do item são o mesmo texto.
func pedidoAmazon(ext, status, sku string, qtd int, preco, frete, doc string) conector.PedidoCanal {
	p := pedidoML(ext, status, sku, sku, qtd, preco, frete, doc)
	p.ExtEnvioID = "S" + ext
	return p
}

// OAuth da Amazon: a URL leva o application_id e o state (nunca o segredo); o retorno traz spapi_oauth_code e selling_partner_id;
// state adulterado, código recusado, negação, falta do vendedor e vendedor sem o Brasil são recusados e nada é gravado.
func TestCanaisAmazonConectarPeloOAuth(t *testing.T) {
	x := novoCenarioAmazon(t, "Canais Amazon Conectar")
	u, state := x.iniciarCanal(t, "amazon", "Loja Amazon")
	if !strings.HasSuffix(u.Path, "/apps/authorize/consent") || u.Query().Get("application_id") != amazonfake.AppID ||
		!strings.HasSuffix(u.Query().Get("redirect_uri"), "/v1/canais/retorno/amazon") || strings.Contains(u.String(), amazonfake.ClientSecret) {
		t.Fatalf("URL de autorização: %s", u)
	}
	erro := func(nome string, q url.Values) {
		t.Helper()
		if loc := x.retornoDe(t, "amazon", q); !strings.Contains(loc, "conexao=erro") {
			t.Fatalf("%s deveria ser recusado: %s", nome, loc)
		}
	}
	erro("state adulterado", retornoAmazon(state[:len(state)-3]+"AAA", vendedorAmazon))
	erro("state de lixo", retornoAmazon("lixo", vendedorAmazon))
	_, st := x.iniciarCanal(t, "amazon", "")
	erro("código recusado", url.Values{"state": {st}, "spapi_oauth_code": {"ruim"}, "selling_partner_id": {vendedorAmazon}})
	_, st = x.iniciarCanal(t, "amazon", "")
	erro("negada", url.Values{"state": {st}, "error": {"access_denied"}})
	_, st = x.iniciarCanal(t, "amazon", "")
	erro("sem o vendedor", url.Values{"state": {st}, "spapi_oauth_code": {amazonfake.CodigoValido}})
	x.az.DefinirVendedor("A2SEMBRASIL01", false)
	_, st = x.iniciarCanal(t, "amazon", "")
	erro("vendedor sem o Brasil", retornoAmazon(st, "A2SEMBRASIL01"))
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_contas WHERE tenant_id = $1`, x.tenant) != 0 {
		t.Fatal("nenhuma conta pode ter sido gravada")
	}
	conta := x.conectarAmazon(t, vendedorAmazon)
	if contaSQL(t, x.h, `SELECT count(*) FROM canais_venda cv JOIN mkt_contas c ON c.canal_venda_id = cv.id WHERE c.id = $1 AND cv.nome = 'Amazon'`, conta) != 1 {
		t.Fatal("a conta liga ao canal de venda «Amazon»")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1 AND encode(access_cifrado, 'escape') NOT LIKE '%Atza%' AND encode(refresh_cifrado, 'escape') NOT LIKE '%Atzr%'`, conta) != 1 {
		t.Fatal("os tokens não podem ficar legíveis no banco")
	}
	var disp []map[string]any
	x.c.do("GET", "/v1/canais/disponiveis", nil).JSON(&disp)
	achou := false
	for _, d := range disp {
		achou = achou || d["canal"] == "amazon"
	}
	if !achou {
		t.Fatalf("a Amazon deveria estar entre os canais disponíveis: %v", disp)
	}
}

// Renovação: renovações simultâneas viram uma só, o vendedor segue na credencial, o refresh token não muda e o token renovado
// funciona; refresh revogado pede reconexão.
func TestCanaisAmazonRenovacaoSerializada(t *testing.T) {
	x := novoCenarioAmazon(t, "Canais Amazon Refresh")
	x.az.VidaDoAcesso(2 * time.Minute) // nasce perto de vencer (a margem de renovação é de 10 minutos)
	conta := x.conectarAmazon(t, vendedorAmazon)
	x.az.VidaDoAcesso(time.Hour)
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
		if erros[i] != nil || creds[i].Acesso != creds[0].Acesso || creds[i].ContaExtID != vendedorAmazon || creds[i].Renovacao != creds[0].Renovacao {
			t.Fatalf("goroutine %d: %v %v", i, erros[i], creds[i].ContaExtID)
		}
	}
	if got := x.az.Renovacoes(); got != 1 {
		t.Fatalf("a Amazon deveria receber UMA renovação, recebeu %d", got)
	}
	x.az.AdicionarAnuncio(conector.Anuncio{ExtID: "REF-5", SKU: "REF-5", Titulo: "Anúncio REF-5", Estado: "ativo", Preco: decimal.RequireFromString("10"), Qtd: 3})
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_anuncios WHERE conta_id = $1 AND ext_id = 'REF-5'`, conta) != 1 {
		t.Fatal("o anúncio deveria entrar com o token renovado")
	}
	x.az.RevogarTokens()
	x.az.VencerAcessos()
	x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_credenciais SET expira_em = now() WHERE conta_id = $1`, conta)
	if _, err := x.h.app.Canais.Credencial(context.Background(), x.tenant, conta); err == nil {
		t.Fatal("renovação recusada deveria dar erro")
	}
	if textoSQL(t, x.h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta) != "reconectar" {
		t.Fatal("a conta deveria pedir reconexão")
	}
}

// A Amazon não chama a API: todo aviso que chegar ao receptor é recusado e nada é gravado.
func TestCanaisAmazonNaoRecebeAvisos(t *testing.T) {
	x := novoCenarioAmazon(t, "Canais Amazon Avisos")
	conta := x.conectarAmazon(t, vendedorAmazon)
	r := x.c.do("POST", "/v1/canais/avisos/amazon", map[string]any{"notificationType": "ORDER_STATUS_CHANGE"})
	if r.Status != 401 || contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta) != 0 {
		t.Fatalf("aviso deveria dar 401 sem gravar: %d", r.Status)
	}
}

// Pedidos por consulta: importação idempotente (a mesma consulta repetida e em corrida não duplica); pedido sem pagamento não baixa
// estoque e, ao ser pago, baixa uma vez; status de envio mantêm a venda; cancelamento estorna; o saldo vai à Amazon; o intermediador
// da NF-e é o da Amazon.
func TestCanaisAmazonPedidosPorConsultaIdempotenteESemPagamento(t *testing.T) {
	x := novoCenarioAmazon(t, "Canais Amazon Pedidos")
	conta := x.conectarAmazon(t, vendedorAmazon)
	cam := prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "10", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.az.AdicionarAnuncio(conector.Anuncio{ExtID: "CAM-01", SKU: "CAM-01", Titulo: "Camiseta", Estado: "ativo", Preco: decimal.RequireFromString("60"), Qtd: 99})
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.empurrar(t)
	if an, _ := x.az.Anuncio("CAM-01"); an.Qtd != 10 {
		t.Fatalf("o saldo 10 vai à Amazon: %d", an.Qtd)
	}

	// pedido sem pagamento: entra como «Em aberto» e não baixa o estoque
	x.az.AdicionarPedido(pedidoAmazon("701-0000001-0000001", "aguardando_pagamento", "CAM-01", 2, "60", "15", cpfComprador))
	x.importarPedidos(t, conta)
	p := x.pedido(t, "701-0000001-0000001")
	if p["pedido_id"] == nil || p["situacao"] != "Em aberto" || p["status_canal"] != "aguardando_pagamento" || x.saldo(t, cam) != "10.000" {
		t.Fatalf("pedido sem pagamento não baixa estoque: %v saldo %s", p, x.saldo(t, cam))
	}
	venda := p["pedido_id"].(string)

	// a Amazon libera o pedido (UNSHIPPED): a mesma venda é concretizada, com a consulta repetida e em corrida
	x.az.MudarStatus("701-0000001-0000001", "pago")
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() { defer wg.Done(); _, _ = x.h.app.Canais.Rodada(context.Background()) }()
		go func() {
			defer wg.Done()
			x.c.do("POST", "/v1/canais/pedidos/importar", map[string]any{"conta_id": conta})
		}()
	}
	wg.Wait()
	x.importarPedidos(t, conta)
	x.importarPedidos(t, conta) // repetir a consulta é seguro
	p = x.pedido(t, "701-0000001-0000001")
	if p["pedido_id"] != venda || p["situacao"] != "Concretizada" || p["status_canal"] != "pago" || x.saldo(t, cam) != "8.000" || x.receber(t, venda) != 1 {
		t.Fatalf("pedido pago vira venda concretizada UMA vez: %v saldo %s", p, x.saldo(t, cam))
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_pedidos WHERE conta_id = $1`, conta) != 1 || contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE canal_origem = 'canal'`) != 1 {
		t.Fatal("a corrida entre consultas não pode duplicar o pedido")
	}
	if p["bruto"] != "120.00" || p["frete_comprador"] != "15.00" {
		t.Fatalf("valores: %v", p)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos p JOIN formas_pagamento f ON f.tenant_id = p.tenant_id WHERE p.id = $1 AND f.nome = 'Marketplace — Amazon'`, venda) < 1 {
		t.Fatal("a forma de pagamento é «Marketplace — Amazon»")
	}
	for _, st := range []string{"enviado", "entregue"} {
		x.az.MudarStatus("701-0000001-0000001", st)
		x.importarPedidos(t, conta)
		if x.pedido(t, "701-0000001-0000001")["status_canal"] != st || x.situacaoDaVenda(t, venda) != "Concretizada" || x.saldo(t, cam) != "8.000" || x.receber(t, venda) != 1 {
			t.Fatalf("status %s: situação %s, saldo %s", st, x.situacaoDaVenda(t, venda), x.saldo(t, cam))
		}
	}
	x.az.MudarStatus("701-0000001-0000001", "cancelado")
	x.importarPedidos(t, conta)
	if x.situacaoDaVenda(t, venda) != "Cancelada" || x.saldo(t, cam) != "10.000" || x.receber(t, venda) != 0 {
		t.Fatalf("o cancelamento estorna: %s, saldo %s", x.situacaoDaVenda(t, venda), x.saldo(t, cam))
	}
	x.empurrar(t)
	if an, _ := x.az.Anuncio("CAM-01"); an.Qtd != 10 {
		t.Fatalf("o saldo devolvido volta à Amazon: %d", an.Qtd)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM fiscal_intermediadores WHERE tenant_id = $1 AND canal = 'amazon' AND id_cad_int_tran = $2`, x.tenant, vendedorAmazon) != 1 {
		t.Fatal("o intermediador da Amazon deveria ser criado")
	}
}

// Limite de chamadas: o 429 da Amazon faz o job esperar o tempo que ela diz, sem gastar tentativa, e depois o pedido entra (uma vez).
func TestCanaisAmazonLimiteDeChamadasComNovaTentativa(t *testing.T) {
	x := novoCenarioAmazon(t, "Canais Amazon Limite")
	conta := x.conectarAmazon(t, vendedorAmazon)
	prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "10", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.az.AdicionarAnuncio(conector.Anuncio{ExtID: "CAM-01", SKU: "CAM-01", Titulo: "Camiseta", Estado: "ativo", Preco: decimal.RequireFromString("60"), Qtd: 99})
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.az.AdicionarPedido(pedidoAmazon("701-0000009-0000009", "pago", "CAM-01", 1, "60", "0", cpfComprador))
	expect(t, x.c.do("POST", "/v1/canais/pedidos/importar", map[string]any{"conta_id": conta}), 202)
	x.az.LimitarProximas(1, 1*time.Second)
	rodadasCanais(t, x.h, 1)
	var quando time.Time
	var tent int
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT proxima_em, tentativas FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'sync' ORDER BY criado_em DESC LIMIT 1`, conta).Scan(&quando, &tent); err != nil {
		t.Fatal(err)
	}
	if tent != 0 || time.Until(quando) < 300*time.Millisecond {
		t.Fatalf("o job deveria esperar o 429 (1s) sem gastar tentativa: tentativas=%d em %v", tent, time.Until(quando))
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_pedidos WHERE conta_id = $1`, conta) != 0 {
		t.Fatal("durante o recuo nenhum pedido entra")
	}
	time.Sleep(1200 * time.Millisecond) // espera:ok o recuo do 429 (1 s) é de tempo real no limitador em memória do canal
	x.importarPedidos(t, conta)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_pedidos WHERE conta_id = $1 AND ext_pedido_id = '701-0000009-0000009'`, conta) != 1 {
		t.Fatal("depois do recuo o pedido entra uma vez")
	}
}

// NF-e: o XML autorizado vai ao envio do pedido quando a Amazon pede a nota, com o intermediador da Amazon na nota.
func TestCanaisAmazonNFeEnviadaAoCanal(t *testing.T) {
	x := novoCenarioAmazon(t, "Canais Amazon NFe")
	conta := x.conectarAmazon(t, vendedorAmazon)
	x.h.app.Canais.AjustarConfig(func(c *canaisConfig) { c.EsperaNota = time.Millisecond })
	prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "10", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.az.AdicionarAnuncio(conector.Anuncio{ExtID: "CAM-01", SKU: "CAM-01", Titulo: "Camiseta", Estado: "ativo", Preco: decimal.RequireFromString("60"), Qtd: 99})
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.az.AdicionarPedido(pedidoAmazon("701-0000007-0000007", "pago", "CAM-01", 1, "60", "0", cnpjComprador))
	x.importarPedidos(t, conta)
	p := x.pedido(t, "701-0000007-0000007")
	if p["pedido_id"] == nil || p["situacao"] != "Concretizada" {
		t.Fatalf("pedido pago vira venda concretizada: %v", p)
	}
	r := x.c.do("POST", "/v1/canais/pedidos/nfe", map[string]any{"pedido_ids": []string{p["id"].(string)}})
	expect(t, r, 202)
	lote := esperarLoteNotas(t, x.c, r.M()["lote_id"].(string))
	if contagem(lote, "autorizadas") != 1 {
		t.Fatalf("a nota deveria ser autorizada: %v", lote)
	}
	rodadasCanais(t, x.h, 4)
	chave := textoSQL(t, x.h, `SELECT chave FROM notas_fiscais WHERE pedido_id = $1 AND modelo = 55 AND deleted_at IS NULL`, p["pedido_id"].(string))
	if chave == "" || x.az.ChaveDaNota("701-0000007-0000007") != chave || x.pedido(t, "701-0000007-0000007")["nfe"] != "enviada" {
		t.Fatalf("a NF-e autorizada deveria chegar à Amazon: %v", x.pedido(t, "701-0000007-0000007"))
	}
	status, xml := notaDoPedido(t, x.cenarioPedidos, p["pedido_id"].(string))
	if status != "autorizada" || !strings.Contains(xml, "<infIntermed><CNPJ>15436940000103</CNPJ><idCadIntTran>"+vendedorAmazon+"</idCadIntTran></infIntermed>") {
		t.Fatalf("a nota leva o intermediador da Amazon: %.800s", xml)
	}
}

// Promoção sem o valor do desconto: o total líquido não se confirma, então o pedido vira pendência «total» (sem venda, sem baixa de
// estoque e sem nota); com o desconto informado e a soma fechando, o preço líquido entra e a venda é criada.
func TestCanaisAmazonDescontoSemValorViraPendencia(t *testing.T) {
	x := novoCenarioAmazon(t, "Canais Amazon Desconto")
	conta := x.conectarAmazon(t, vendedorAmazon)
	cam := prodCanal(t, x.cc, x.b, "Camiseta", "CAM-02", "10", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.az.AdicionarAnuncio(conector.Anuncio{ExtID: "CAM-02", SKU: "CAM-02", Titulo: "Camiseta", Estado: "ativo", Preco: decimal.RequireFromString("60"), Qtd: 99})
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)

	x.az.AdicionarPedido(pedidoAmazon("701-0000021-0000021", "pago", "CAM-02", 2, "60", "0", cpfComprador))
	x.az.PromocaoSemValor("701-0000021-0000021")
	x.importarPedidos(t, conta)
	p := x.pedido(t, "701-0000021-0000021")
	if p["pedido_id"] != nil || p["pendencia_codigo"] != "total" || x.saldo(t, cam) != "10.000" {
		t.Fatalf("promoção sem valor deveria ser pendência «total», sem venda nem baixa: %v saldo %s", p, x.saldo(t, cam))
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE canal_origem = 'canal'`) != 0 {
		t.Fatal("nenhuma venda (e, portanto, nenhuma nota) pode nascer de um total incerto")
	}

	x.az.AdicionarPedido(pedidoAmazon("701-0000022-0000022", "pago", "CAM-02", 2, "60", "0", cpfComprador))
	x.az.DescontoNoPedido("701-0000022-0000022", decimal.RequireFromString("20"))
	x.importarPedidos(t, conta)
	p = x.pedido(t, "701-0000022-0000022")
	if p["pedido_id"] == nil || p["bruto"] != "100.00" || x.saldo(t, cam) != "8.000" {
		t.Fatalf("com o desconto informado o preço líquido entra: %v saldo %s", p, x.saldo(t, cam))
	}
}
