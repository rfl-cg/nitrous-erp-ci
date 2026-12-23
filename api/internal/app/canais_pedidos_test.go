package app_test

import (
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/ml"
	"nitrous/api/internal/canais/ml/mlfake"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/eventos"
)

// CV-05: pedidos dos canais (Mercado Livre) viram vendas do Nitrous e saem com NF-e (intermediador, indPres 2) de volta ao canal.

const (
	cpfComprador  = "52998224725"
	cnpjComprador = "11222333000181"
)

// cenarioPedidos junta o Mercado Livre falso, a empresa com o fiscal pronto (emissor de teste) e os produtos do cenário.
type cenarioPedidos struct {
	*cenarioML
	fx cenarioFiscal
	b  base
	cc *cenarioCanais // para os helpers de produto
}

func novoCenarioPedidos(t *testing.T, nome string, fab notas.FabricaEmissor) *cenarioPedidos {
	t.Helper()
	h, c, fx := cenarioEmissao(t, nome, fab, false)
	m := mlfake.NovoMundo()
	t.Cleanup(m.Fechar)
	cn, err := ml.Novo(ml.Config{ClientID: mlfake.ClientID, ClientSecret: mlfake.ClientSecret, APIURL: m.URL, AuthURL: m.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.app.Canais.Registrar(cn)
	h.app.Canais.AjustarConfig(func(c *canaisConfig) {
		c.Espera = func(int) time.Duration { return time.Millisecond }
		c.JanelaEstoque = 0
		c.EsperaNota = time.Millisecond
	})
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM lojas WHERE id = $1`, loja).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	x := &cenarioML{h: h, c: c, tenant: tenant, loja: loja, mundo: m}
	return &cenarioPedidos{cenarioML: x, fx: fx, b: carregarBase(t, c), cc: &cenarioCanais{h: h, c: c, tenant: tenant, loja: loja}}
}

func (x *cenarioPedidos) contaPronta(t *testing.T) uuid.UUID {
	t.Helper()
	conta := x.cenarioML.conectar(t, "1001")
	limparJobs(t, x.h)
	return conta
}

// produto cria um produto fiscal (NCM e origem) com saldo, ligado a um anúncio do canal pelo SKU, e importa os anúncios.
func (x *cenarioPedidos) produto(t *testing.T, conta uuid.UUID, nome, sku, saldo, preco string, anuncio string) string {
	t.Helper()
	id := prodCanal(t, x.cc, x.b, nome, sku, saldo, "10", preco, map[string]any{"ncm": "10063021", "origem": 0})
	x.mundo.AdicionarAnuncio(anuncioFake(anuncio, sku, preco, 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	return id
}

func (x *cenarioPedidos) importarPedidos(t *testing.T, conta uuid.UUID) {
	t.Helper()
	expect(t, x.c.do("POST", "/v1/canais/pedidos/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 5)
	x.empurrar(t)
}

// empurrar entrega os eventos de estoque ao consumidor «canais» e roda os envios que eles enfileiraram.
func (x *cenarioPedidos) empurrar(t *testing.T) {
	t.Helper()
	rodadas(t, x.h, 5)
	rodadasCanais(t, x.h, 3)
}

// pedidoML monta um pedido do canal com comprador identificado (CPF ou CNPJ) e endereço.
func pedidoML(ext, status, anuncio, sku string, qtd int, preco, frete, doc string) conector.PedidoCanal {
	tipo, nome := "PF", "Maria Souza"
	if len(doc) == 14 {
		tipo, nome = "PJ", "Comercial Horizonte Ltda"
	}
	total := decimal.RequireFromString(preco).Mul(decimal.RequireFromString(fmt.Sprint(qtd)))
	return conector.PedidoCanal{ExtID: ext, Status: status, CriadoEm: time.Now(), Total: total, Comprador: "COMPRADOR" + ext, Frete: decimal.RequireFromString(frete), PagoEm: time.Now(),
		Comissao: total.Mul(decimal.RequireFromString("0.12")).Round(2), Itens: []conector.ItemPedido{{AnuncioExtID: anuncio, SKU: sku, Qtd: qtd, Preco: decimal.RequireFromString(preco), Titulo: "Item " + sku}},
		Cliente: conector.CompradorCanal{Nome: nome, Documento: doc, Tipo: tipo, Telefone: "11999990000",
			Endereco: conector.EnderecoCanal{CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP"}}}
}

func (x *cenarioPedidos) lista(t *testing.T, query string) (int, []map[string]any) {
	t.Helper()
	r := x.c.do("GET", "/v1/canais/pedidos?"+query, nil)
	expect(t, r, 200)
	var pag struct {
		Total int
		Items []map[string]any
	}
	r.JSON(&pag)
	return pag.Total, pag.Items
}

func (x *cenarioPedidos) pedido(t *testing.T, ext string) map[string]any {
	t.Helper()
	_, itens := x.lista(t, "busca="+ext+"&per_page=50")
	for _, p := range itens {
		if p["ext_pedido_id"] == ext {
			r := x.c.do("GET", "/v1/canais/pedidos/"+p["id"].(string), nil)
			expect(t, r, 200)
			return r.M()
		}
	}
	t.Fatalf("pedido %s não encontrado: %v", ext, itens)
	return nil
}

func (x *cenarioPedidos) saldo(t *testing.T, item string) string {
	t.Helper()
	return textoSQL(t, x.h, `SELECT app_casas(atual, 3)::text FROM item_lojas WHERE item_id = $1 AND loja_id = $2`, item, x.loja)
}

func (x *cenarioPedidos) situacaoDaVenda(t *testing.T, pedido string) string {
	t.Helper()
	return textoSQL(t, x.h, `SELECT s.nome FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.id = $1`, pedido)
}

func (x *cenarioPedidos) situacaoID(t *testing.T, nome string) string {
	t.Helper()
	return textoSQL(t, x.h, `SELECT id::text FROM situacoes_pedido WHERE tenant_id = $1 AND etapa = 'venda' AND nome = $2`, x.tenant, nome)
}

func (x *cenarioPedidos) receber(t *testing.T, venda string) int {
	t.Helper()
	return contaSQL(t, x.h, `SELECT count(*) FROM lancamentos WHERE origem = 'venda' AND origem_id = $1 AND tipo = 'receber' AND deleted_at IS NULL`, venda)
}

func notaDoPedido(t *testing.T, x *cenarioPedidos, venda string) (status, xml string) {
	t.Helper()
	dbtest.Esperar(t, func() bool {
		err := x.h.db.Sys.QueryRow(context.Background(), `SELECT status, coalesce(xml, '') FROM notas_fiscais WHERE pedido_id = $1 AND modelo = 55 AND deleted_at IS NULL ORDER BY created_at DESC LIMIT 1`, venda).Scan(&status, &xml)
		return err == nil && status == "autorizada"
	}, 6*time.Second, func() string { return fmt.Sprintf("a venda %s não ganhou nota autorizada (status %q)", venda, status) })
	return
}

func esperarLoteNotas(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	var out map[string]any
	dbtest.Esperar(t, func() bool {
		r := c.do("GET", "/v1/fiscal/notas-lote/"+id, nil)
		expect(t, r, 200)
		st := r.M()["status"]
		out = r.M()
		return st != "pendente" && st != "executando"
	}, 40*time.Second, func() string { return "o lote não terminou" })
	return out
}

// A venda nasce do pedido do canal: cliente pelo documento, estoque baixado uma vez e enviado ao canal, financeiro previsto,
// frete e tarifas guardados, status do canal mudando a situação, cancelamento estornando, e a importação repetida não duplica nada.
func TestCanaisPedidosImportaVendaClienteEstoqueEFinanceiro(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Pedidos Import", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	cam := x.produto(t, conta, "Camiseta", "CAM-01", "10", "60", "MLB1")
	if an, _ := x.mundo.Anuncio("MLB1"); an.Qtd != 10 {
		t.Fatalf("o saldo 10 vai ao canal antes da venda: %d", an.Qtd)
	}

	x.mundo.AdicionarPedido(pedidoML("2000001", "pago", "MLB1", "CAM-01", 2, "60", "15", cpfComprador))
	x.importarPedidos(t, conta)
	p := x.pedido(t, "2000001")
	if p["pedido_id"] == nil || p["situacao"] != "Concretizada" || p["status_canal"] != "pago" || p["pendencia"] != nil && p["pendencia"] != "" {
		t.Fatalf("o pedido pago vira venda concretizada: %v", p)
	}
	if p["bruto"] != "120.00" || p["frete_comprador"] != "15.00" || p["comissao"] != "14.40" || p["liquido"] != "120.60" || p["nfe"] != "sem_nota" {
		t.Fatalf("valores do pedido: %v", p)
	}
	venda := p["pedido_id"].(string)
	if textoSQL(t, x.h, `SELECT canal_origem FROM pedidos WHERE id = $1`, venda) != "canal" || textoSQL(t, x.h, `SELECT total::text FROM pedidos WHERE id = $1`, venda) != "135.00" {
		t.Fatal("a venda é de origem canal e soma mercadorias e frete")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos p JOIN mkt_contas c ON c.canal_venda_id = p.canal_id WHERE p.id = $1 AND c.id = $2`, venda, conta) != 1 {
		t.Fatal("a venda aponta para o canal de venda da conta")
	}
	if x.saldo(t, cam) != "8.000" {
		t.Fatalf("o estoque baixa uma vez (2 unidades): %s", x.saldo(t, cam))
	}
	if x.receber(t, venda) != 1 || contaSQL(t, x.h, `SELECT count(*) FROM pedido_parcelas pp JOIN formas_pagamento f ON f.id = pp.forma_id WHERE pp.pedido_id = $1 AND f.nome = 'Marketplace — Mercado Livre'`, venda) != 1 {
		t.Fatal("a conta a receber nasce da situação, na forma «Marketplace — Mercado Livre»")
	}
	// cliente criado pelo CPF, com o endereço de entrega; só o necessário
	if contaSQL(t, x.h, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente' AND documento = $2 AND nome = 'Maria Souza'`, x.tenant, cpfComprador) != 1 ||
		contaSQL(t, x.h, `SELECT count(*) FROM pessoa_enderecos e JOIN pessoas p ON p.id = e.pessoa_id WHERE p.documento = $1 AND e.cidade = 'São Paulo' AND e.cep = '01310100'`, cpfComprador) != 1 {
		t.Fatal("o comprador vira cliente pelo CPF, com o endereço")
	}
	// o estoque enviado ao canal é o saldo depois da venda, uma vez só (nunca 6)
	x.empurrar(t)
	if an, _ := x.mundo.Anuncio("MLB1"); an.Qtd != 8 {
		t.Fatalf("o canal recebe o saldo depois da baixa (8): %d", an.Qtd)
	}

	// a mesma importação de novo, e um aviso do mesmo pedido: nada duplica
	x.importarPedidos(t, conta)
	corpo, _ := x.mundo.Aviso("1001", "pedidos", "2000001", "n-1")
	x.aviso(t, corpo)
	rodadasCanais(t, x.h, 4)
	if n, _ := x.lista(t, ""); n != 1 || contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE canal_origem = 'canal'`) != 1 || x.saldo(t, cam) != "8.000" || x.receber(t, venda) != 1 {
		t.Fatalf("a importação é idempotente: pedidos %d, saldo %s", contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE canal_origem = 'canal'`), x.saldo(t, cam))
	}
	// o mesmo comprador (CPF) em outro pedido: o mesmo cliente
	x.mundo.AdicionarPedido(pedidoML("2000002", "pago", "MLB1", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	if contaSQL(t, x.h, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND documento = $2`, x.tenant, cpfComprador) != 1 || x.saldo(t, cam) != "7.000" {
		t.Fatal("o cliente é achado pelo documento e o estoque baixa a segunda venda")
	}
	if textoSQL(t, x.h, `SELECT count(DISTINCT cliente_id)::text FROM pedidos WHERE canal_origem = 'canal'`) != "1" {
		t.Fatal("as duas vendas são do mesmo cliente")
	}

	// mapa de status: «confirmado» (padrão: Em aberto) vai para «Em andamento» e não baixa estoque; quando paga, concretiza
	r := x.c.do("GET", "/v1/canais/contas/"+conta.String()+"/config-pedidos", nil)
	expect(t, r, 200)
	var cfg struct {
		StatusMapa []map[string]any `json:"status_mapa"`
		Fiscal     map[string]any
	}
	r.JSON(&cfg)
	achou := map[string]string{}
	for _, l := range cfg.StatusMapa {
		achou[l["status_canal"].(string)], _ = l["situacao_nome"].(string)
	}
	if achou["pago"] != "Concretizada" || achou["cancelado"] != "Cancelada" || achou["confirmado"] != "Em aberto" || cfg.Fiscal["emissao_automatica"] != false || cfg.Fiscal["enviar_nfe_ao_canal"] != true || cfg.Fiscal["informar_intermediador"] != true {
		t.Fatalf("padrões do mapa e do fiscal: %v %v", achou, cfg.Fiscal)
	}
	andamento := x.situacaoID(t, "Em andamento")
	r = x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config-pedidos", map[string]any{"status_mapa": []map[string]any{{"status_canal": "confirmado", "situacao_id": andamento}}, "fiscal": cfg.Fiscal})
	expect(t, r, 200)
	expect(t, x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config-pedidos", map[string]any{"status_mapa": []map[string]any{{"status_canal": "confirmado", "situacao_id": uuid.NewString()}}, "fiscal": cfg.Fiscal}), 422)
	x.mundo.AdicionarPedido(pedidoML("2000003", "confirmado", "MLB1", "CAM-01", 1, "60", "10", cpfComprador))
	x.importarPedidos(t, conta)
	p3 := x.pedido(t, "2000003")
	v3 := p3["pedido_id"].(string)
	if x.situacaoDaVenda(t, v3) != "Em andamento" || x.saldo(t, cam) != "7.000" || x.receber(t, v3) != 0 {
		t.Fatalf("status mapeado: %s, saldo %s", x.situacaoDaVenda(t, v3), x.saldo(t, cam))
	}
	x.mundo.AdicionarPedido(pedidoML("2000003", "pago", "MLB1", "CAM-01", 1, "60", "10", cpfComprador))
	x.importarPedidos(t, conta)
	if x.situacaoDaVenda(t, v3) != "Concretizada" || x.saldo(t, cam) != "6.000" || x.receber(t, v3) != 1 {
		t.Fatalf("o pagamento concretiza e baixa o estoque: %s, saldo %s", x.situacaoDaVenda(t, v3), x.saldo(t, cam))
	}

	// cancelamento no canal: situação Cancelada, estoque e conta a receber estornados
	cancelado := pedidoML("2000001", "cancelado", "MLB1", "CAM-01", 2, "60", "15", cpfComprador)
	cancelado.MotivoCancel = "Comprador desistiu"
	x.mundo.AdicionarPedido(cancelado)
	x.importarPedidos(t, conta)
	p = x.pedido(t, "2000001")
	if x.situacaoDaVenda(t, venda) != "Cancelada" || x.saldo(t, cam) != "8.000" || x.receber(t, venda) != 0 || p["cancelado_em"] == nil || p["status_canal"] != "cancelado" {
		t.Fatalf("o cancelamento estorna estoque e financeiro: %s, saldo %s, %v", x.situacaoDaVenda(t, venda), x.saldo(t, cam), p)
	}
	if n, _ := x.lista(t, "filtro=cancelados"); n != 1 {
		t.Fatalf("filtro de cancelados: %d", n)
	}
	x.empurrar(t)
	if an, _ := x.mundo.Anuncio("MLB1"); an.Qtd != 8 {
		t.Fatalf("o estoque devolvido volta ao canal: %d", an.Qtd)
	}
	// pedido que chega já cancelado nunca vira venda
	x.mundo.AdicionarPedido(pedidoML("2000004", "cancelado", "MLB1", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	if p4 := x.pedido(t, "2000004"); p4["pedido_id"] != nil || p4["cancelado_em"] == nil || contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE canal_origem = 'canal'`) != 3 {
		t.Fatalf("cancelado antes de entrar: %v", p4)
	}
	// a linha do tempo conta a história do pedido
	var textos []string
	for _, e := range x.pedido(t, "2000001")["linha_do_tempo"].([]any) {
		textos = append(textos, e.(map[string]any)["mensagem"].(string))
	}
	if all := strings.Join(textos, "|"); !strings.Contains(all, "importado como venda") || !strings.Contains(all, "cancelado") {
		t.Fatalf("linha do tempo: %v", textos)
	}
}

// Pendências: item sem vínculo, comprador sem documento e estoque insuficiente não perdem o pedido.
func TestCanaisPedidosPendencias(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Pedidos Pendencias", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	cam := x.produto(t, conta, "Camiseta", "CAM-01", "10", "60", "MLB1")
	x.mundo.AdicionarAnuncio(anuncioFake("MLB-NOVO", "BONE-01", "40", 5))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)

	// item sem vínculo: o pedido fica guardado com a pendência, sem venda e sem estoque mexido
	x.mundo.AdicionarPedido(pedidoML("2100001", "pago", "MLB-NOVO", "BONE-01", 1, "40", "0", cpfComprador))
	x.importarPedidos(t, conta)
	p := x.pedido(t, "2100001")
	if p["pedido_id"] != nil || p["pendencia_codigo"] != "item_sem_vinculo" || !strings.Contains(p["pendencia"].(string), "MLB-NOVO") || p["bruto"] != "40.00" {
		t.Fatalf("item sem vínculo: %v", p)
	}
	if n, _ := x.lista(t, "filtro=pendentes"); n != 1 || contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE canal_origem = 'canal'`) != 0 {
		t.Fatal("o pedido pendente aparece em «pendentes» e não vira venda")
	}
	if len(p["itens"].([]any)) != 1 {
		t.Fatalf("os itens ficam guardados: %v", p["itens"])
	}
	// ligar o anúncio ao produto refaz a importação (sem esperar a próxima consulta)
	bone := prodCanal(t, x.cc, x.b, "Boné", "BONE-X", "4", "10", "40", map[string]any{"ncm": "10063021", "origem": 0})
	var pag struct{ Items []map[string]any }
	x.c.do("GET", "/v1/canais/anuncios?busca=MLB-NOVO", nil).JSON(&pag)
	expect(t, x.c.do("PUT", "/v1/canais/anuncios/"+pag.Items[0]["id"].(string)+"/vinculo", map[string]any{"item_id": bone}), 200)
	rodadasCanais(t, x.h, 5)
	p = x.pedido(t, "2100001")
	if p["pedido_id"] == nil || p["pendencia"] != nil && p["pendencia"] != "" || x.saldo(t, bone) != "3.000" {
		t.Fatalf("depois do vínculo, o pedido vira venda e baixa o estoque: %v saldo %s", p, x.saldo(t, bone))
	}

	// comprador sem CPF/CNPJ: vira «Consumidor final» e avisa (a nota precisa do documento)
	sem := pedidoML("2100002", "pago", "MLB1", "CAM-01", 1, "60", "0", "")
	sem.Cliente.Nome = ""
	x.mundo.AdicionarPedido(sem)
	x.importarPedidos(t, conta)
	p = x.pedido(t, "2100002")
	if p["pedido_id"] == nil || p["pendencia_codigo"] != "cliente" || p["cliente_nome"] != "Consumidor final (Mercado Livre)" || x.saldo(t, cam) != "9.000" {
		t.Fatalf("sem documento: %v", p)
	}
	x.mundo.AdicionarPedido(pedidoML("2100003", "pago", "MLB1", "CAM-01", 1, "60", "0", ""))
	x.importarPedidos(t, conta)
	if contaSQL(t, x.h, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND nome = 'Consumidor final (Mercado Livre)'`, x.tenant) != 1 {
		t.Fatal("o cliente «Consumidor final» é um só")
	}
	// documento com dígitos errados não cadastra cliente: cai no consumidor, com o aviso
	x.mundo.AdicionarPedido(pedidoML("2100004", "pago", "MLB1", "CAM-01", 1, "60", "0", "12345678900"))
	x.importarPedidos(t, conta)
	if p := x.pedido(t, "2100004"); p["pedido_id"] == nil || p["pendencia_codigo"] != "cliente" {
		t.Fatalf("CPF inválido: %v", p)
	}

	// estoque insuficiente (com a venda sem saldo bloqueada): a venda entra «Em aberto», sem baixar, e a pendência avisa
	var vcfg map[string]any
	x.c.do("GET", "/v1/vendas-config", nil).JSON(&vcfg)
	vcfg["vender_sem_estoque"] = false
	expect(t, x.c.do("PUT", "/v1/vendas-config", vcfg), 200)
	x.mundo.AdicionarPedido(pedidoML("2100005", "pago", "MLB1", "CAM-01", 50, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	p = x.pedido(t, "2100005")
	if p["pedido_id"] == nil || p["pendencia_codigo"] != "estoque" || p["situacao"] != "Em aberto" || x.saldo(t, cam) != "7.000" {
		t.Fatalf("estoque insuficiente: %v saldo %s", p, x.saldo(t, cam))
	}
	// o estoque voltou: a nova tentativa concretiza a venda
	h := x.h
	h.db.Sys.Exec(context.Background(), `UPDATE item_lojas SET atual = 100 WHERE item_id = $1 AND loja_id = $2`, cam, x.loja)
	x.importarPedidos(t, conta)
	p = x.pedido(t, "2100005")
	if p["situacao"] != "Concretizada" || p["pendencia"] != nil && p["pendencia"] != "" || x.saldo(t, cam) != "50.000" {
		t.Fatalf("com saldo, a pendência de estoque se resolve: %v saldo %s", p, x.saldo(t, cam))
	}
	// pedido sem itens no canal
	x.mundo.AdicionarPedido(conector.PedidoCanal{ExtID: "2100006", Status: "pago", CriadoEm: time.Now(), Total: decimal.RequireFromString("10"), Comprador: "X"})
	x.importarPedidos(t, conta)
	if p := x.pedido(t, "2100006"); p["pedido_id"] != nil || p["pendencia_codigo"] != "sem_itens" {
		t.Fatalf("sem itens: %v", p)
	}
}

// NF-e do pedido do canal: lote (YT-07) com indPres 2 e o intermediador do canal, envio ao canal, erro visível, repetição e a
// emissão automática desligada por padrão.
func TestCanaisPedidosNFeEmLoteEEnvioAoCanal(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Pedidos NFe", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	cam := x.produto(t, conta, "Camiseta", "CAM-01", "30", "60", "MLB1")
	_ = cam
	x.mundo.AdicionarPedido(pedidoML("2200001", "pago", "MLB1", "CAM-01", 1, "60", "10", cnpjComprador))
	x.mundo.AdicionarPedido(pedidoML("2200002", "pago", "MLB1", "CAM-01", 2, "60", "0", cnpjComprador))
	x.mundo.SemEnvio("2200002") // sem Mercado Envios: o canal não aceita a nota pela API
	x.importarPedidos(t, conta)
	p1, p2 := x.pedido(t, "2200001"), x.pedido(t, "2200002")
	v1, v2 := p1["pedido_id"].(string), p2["pedido_id"].(string)
	if contaSQL(t, x.h, `SELECT count(*) FROM notas_fiscais WHERE pedido_id IN ($1, $2)`, v1, v2) != 0 {
		t.Fatal("a emissão automática vem desligada: importar não emite nota")
	}
	// o intermediador do canal nasce sozinho na primeira importação
	if contaSQL(t, x.h, `SELECT count(*) FROM fiscal_intermediadores i JOIN mkt_contas c ON c.intermediador_id = i.id WHERE c.id = $1 AND i.cnpj = '03007331000141' AND i.id_cad_int_tran = '1001' AND i.canal = 'ml'`, conta) != 1 {
		t.Fatal("o intermediador «Mercado Livre» (CNPJ oficial, id do vendedor) é criado e ligado à conta")
	}

	// emitir o lote: os dois pedidos entram; o canal só recebe a nota do que tem envio
	r := x.c.do("POST", "/v1/canais/pedidos/nfe", map[string]any{"pedido_ids": []string{p1["id"].(string), p2["id"].(string)}})
	expect(t, r, 202)
	if r.M()["pedidos"].(float64) != 2 || r.M()["enviando_ao_canal"].(float64) != 2 {
		t.Fatalf("faturar: %s", r.Body)
	}
	lote := esperarLoteNotas(t, x.c, r.M()["lote_id"].(string))
	if contagem(lote, "autorizadas") != 2 {
		t.Fatalf("as duas notas deveriam ser autorizadas: %v", lote)
	}
	status, xml := notaDoPedido(t, x, v1)
	if status != "autorizada" || !strings.Contains(xml, "<indPres>2</indPres><indIntermed>1</indIntermed>") ||
		!strings.Contains(xml, "<infIntermed><CNPJ>03007331000141</CNPJ><idCadIntTran>1001</idCadIntTran></infIntermed>") {
		t.Fatalf("a NF-e do canal leva indPres 2, indIntermed 1 e o intermediador: %.1500s", xml)
	}
	rodadasCanais(t, x.h, 4)
	p1, p2 = x.pedido(t, "2200001"), x.pedido(t, "2200002")
	chave := textoSQL(t, x.h, `SELECT chave FROM notas_fiscais WHERE pedido_id = $1 AND modelo = 55 AND deleted_at IS NULL`, v1)
	if p1["nfe"] != "enviada" || p1["nfe_enviada_em"] == nil || x.mundo.ChaveDaNota("2200001") != chave {
		t.Fatalf("a nota autorizada foi enviada ao canal: %v (chave no canal %q, nossa %q)", p1, x.mundo.ChaveDaNota("2200001"), chave)
	}
	if p2["nfe"] != "erro" || !strings.Contains(p2["nfe_erro"].(string), "Mercado Envios") || x.mundo.ChaveDaNota("2200002") != "" {
		t.Fatalf("o canal recusou a nota do pedido sem envio: %v", p2)
	}
	if n, _ := x.lista(t, "filtro=enviados"); n != 1 {
		t.Fatalf("filtro de enviados: %d", n)
	}
	if n, _ := x.lista(t, "filtro=com_erro"); n != 1 {
		t.Fatalf("filtro com erro: %d", n)
	}
	if n, _ := x.lista(t, "filtro=sem_nota"); n != 0 {
		t.Fatalf("todos têm nota: %d", n)
	}
	// «Tentar de novo»: limpa o erro e enfileira; sem envio no canal, volta o mesmo erro; o pedido já enviado recusa
	expect(t, x.c.do("POST", "/v1/canais/pedidos/"+p2["id"].(string)+"/enviar-nfe", nil), 202)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_jobs WHERE tipo = 'nfe_canal' AND alvo = $1 AND estado = 'pendente'`, p2["id"].(string)) != 1 {
		t.Fatal("o envio entra na fila")
	}
	rodadasCanais(t, x.h, 3)
	if p2 = x.pedido(t, "2200002"); p2["nfe"] != "erro" {
		t.Fatalf("o erro volta enquanto o canal não aceitar: %v", p2)
	}
	expect(t, x.c.do("POST", "/v1/canais/pedidos/"+p1["id"].(string)+"/enviar-nfe", nil), 409)
	// um pedido cancelado ou sem venda é pulado
	x.mundo.AdicionarPedido(pedidoML("2200003", "cancelado", "MLB1", "CAM-01", 1, "60", "0", cnpjComprador))
	x.importarPedidos(t, conta)
	p3 := x.pedido(t, "2200003")
	r = x.c.do("POST", "/v1/canais/pedidos/nfe", map[string]any{"pedido_ids": []string{p3["id"].(string)}})
	expect(t, r, 422)

	// emissão automática ligada: o pedido pago sai com nota e vai ao canal sem ninguém clicar
	var cfg map[string]any
	x.c.do("GET", "/v1/canais/contas/"+conta.String()+"/config-pedidos", nil).JSON(&cfg)
	cfg["fiscal"].(map[string]any)["emissao_automatica"] = true
	expect(t, x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config-pedidos", cfg), 200)
	x.mundo.AdicionarPedido(pedidoML("2200004", "pago", "MLB1", "CAM-01", 1, "60", "0", cnpjComprador))
	x.importarPedidos(t, conta)
	v4 := x.pedido(t, "2200004")["pedido_id"].(string)
	if st, _ := notaDoPedido(t, x, v4); st != "autorizada" {
		t.Fatal("a emissão automática emite a nota do pedido pago")
	}
	rodadasCanais(t, x.h, 4)
	if p4 := x.pedido(t, "2200004"); p4["nfe"] != "enviada" {
		t.Fatalf("a nota automática também vai ao canal: %v", p4)
	}
	// sem enviar ao canal: a opção da conta vale
	cfg["fiscal"].(map[string]any)["enviar_nfe_ao_canal"] = false
	expect(t, x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config-pedidos", cfg), 200)
	x.mundo.AdicionarPedido(pedidoML("2200005", "pago", "MLB1", "CAM-01", 1, "60", "0", cnpjComprador))
	x.importarPedidos(t, conta)
	v5 := x.pedido(t, "2200005")["pedido_id"].(string)
	notaDoPedido(t, x, v5)
	rodadasCanais(t, x.h, 4)
	if p5 := x.pedido(t, "2200005"); p5["nfe"] != "autorizada" || x.mundo.ChaveDaNota("2200005") != "" {
		t.Fatalf("com «enviar ao canal» desligado a nota fica só autorizada: %v", p5)
	}
}

// Com o motor real (XSD oficial da NF-e) a nota do pedido do canal sai com indPres 2, indIntermed 1 e infIntermed.
func TestCanaisPedidosNFeXMLOficial(t *testing.T) {
	var ultimo atomicXML
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		corpo := string(b)
		res := ""
		if strings.Contains(corpo, "<enviNFe") {
			ultimo.set(corpo)
			m := reChaveNoXML.FindStringSubmatch(corpo)
			if m == nil {
				t.Errorf("lote sem a chave: %s", corpo)
				return
			}
			res = fmt.Sprintf(`<retEnviNFe xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><cStat>104</cStat><xMotivo>Lote processado</xMotivo><protNFe versao="4.00"><infProt><tpAmb>2</tpAmb><cStat>100</cStat><xMotivo>Autorizado</xMotivo><chNFe>%s</chNFe><dhRecbto>%s</dhRecbto><nProt>135260000000001</nProt></infProt></protNFe></retEnviNFe>`, m[1], time.Now().Add(-5*time.Second).Format("2006-01-02T15:04:05-07:00"))
		}
		w.Header().Set("Content-Type", "application/soap+xml")
		fmt.Fprintf(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body>%s</s:Body></s:Envelope>`, res)
	}))
	defer srv.Close()
	schemas, err := filepath.Abs("../fiscal/sefaz/schemas")
	if err != nil {
		t.Fatal(err)
	}
	schemasMinimos(t) // pula sem xmllint (a CI exige)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	fab := func(sc sefaz.Config) (fiscal.Emissor, error) {
		sc.DiretorioSchemas = schemas
		sc.Raizes = roots
		sc.URLs = map[string]string{}
		for _, s := range []string{"Autorizacao", "RetAutorizacao", "Consulta", "Evento", "Inutilizacao", "Status"} {
			sc.URLs[s] = srv.URL
		}
		return sefaz.Novo(sc)
	}
	x := novoCenarioPedidos(t, "Canais Pedidos XSD", fab)
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "30", "60", "MLB1")
	x.mundo.AdicionarPedido(pedidoML("2300001", "pago", "MLB1", "CAM-01", 1, "60", "0", cnpjComprador))
	x.importarPedidos(t, conta)
	p := x.pedido(t, "2300001")
	v := p["pedido_id"].(string)
	r := x.c.do("POST", "/v1/canais/pedidos/nfe", map[string]any{"pedido_ids": []string{p["id"].(string)}})
	expect(t, r, 202)
	lote := esperarLoteNotas(t, x.c, r.M()["lote_id"].(string))
	if contagem(lote, "autorizadas") != 1 {
		t.Fatalf("o XSD oficial reprovou ou a nota não foi autorizada: %v", lote)
	}
	xml := ultimo.get()
	if !strings.Contains(xml, "<indPres>2</indPres><indIntermed>1</indIntermed>") ||
		!strings.Contains(xml, "<infIntermed><CNPJ>03007331000141</CNPJ><idCadIntTran>1001</idCadIntTran></infIntermed>") {
		t.Fatalf("XML da nota do canal: %.800s", xml)
	}
	// o envio ao canal pega a nota autorizada e leva a mesma chave
	rodadasCanais(t, x.h, 4)
	chave := textoSQL(t, x.h, `SELECT chave FROM notas_fiscais WHERE pedido_id = $1 AND modelo = 55 AND deleted_at IS NULL`, v)
	if p = x.pedido(t, "2300001"); p["nfe"] != "enviada" || x.mundo.ChaveDaNota("2300001") != chave {
		t.Fatalf("a nota autorizada foi enviada ao canal: %v", p)
	}
}

// Permissões, loja, isolamento entre empresas, rotas e ferramentas MCP dos pedidos dos canais.
func TestCanaisPedidosPermissoesIsolamentoEMCP(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Pedidos Perm", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "30", "60", "MLB1")
	x.mundo.AdicionarPedido(pedidoML("2400001", "pago", "MLB1", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	p := x.pedido(t, "2400001")
	id := p["id"].(string)
	h := x.h

	sem, _ := usuarioNoGrupo(t, h, x.c, "Sem pedidos canais", []string{})
	ver, _ := usuarioNoGrupo(t, h, x.c, "Ver pedidos canais", []string{"canais.ver", "canais.pedidos.ver"})
	fat, _ := usuarioNoGrupo(t, h, x.c, "Faturar pedidos canais", []string{"canais.ver", "canais.pedidos.ver", "canais.pedidos.faturar"})
	syn, _ := usuarioNoGrupo(t, h, x.c, "Importar pedidos canais", []string{"canais.sincronizar"})
	cfg, _ := usuarioNoGrupo(t, h, x.c, "Configurar pedidos canais", []string{"canais.ver", "canais.configurar"})
	corpoFat := map[string]any{"pedido_ids": []string{id}}
	for nome, rq := range map[string]resp{
		"listar":      sem.do("GET", "/v1/canais/pedidos", nil),
		"obter":       sem.do("GET", "/v1/canais/pedidos/"+id, nil),
		"ver-sem-ver": syn.do("GET", "/v1/canais/pedidos", nil),
		"importar":    ver.do("POST", "/v1/canais/pedidos/importar", map[string]any{"conta_id": conta}),
		"faturar":     ver.do("POST", "/v1/canais/pedidos/nfe", corpoFat),
		"enviar":      ver.do("POST", "/v1/canais/pedidos/"+id+"/enviar-nfe", nil),
		"cfg-obter":   sem.do("GET", "/v1/canais/contas/"+conta.String()+"/config-pedidos", nil),
		"cfg-salvar":  ver.do("PUT", "/v1/canais/contas/"+conta.String()+"/config-pedidos", map[string]any{"status_mapa": []any{}, "fiscal": map[string]any{"informar_intermediador": true, "emissao_automatica": false, "enviar_nfe_ao_canal": true}}),
	} {
		if rq.Status != 403 {
			t.Fatalf("%s deveria dar 403: %d %s", nome, rq.Status, rq.Body)
		}
	}
	expect(t, ver.do("GET", "/v1/canais/pedidos", nil), 200)
	expect(t, ver.do("GET", "/v1/canais/pedidos/"+id, nil), 200)
	expect(t, syn.do("POST", "/v1/canais/pedidos/importar", map[string]any{"conta_id": conta}), 202)
	expect(t, cfg.do("GET", "/v1/canais/contas/"+conta.String()+"/config-pedidos", nil), 200)
	// faturar exige também as permissões fiscais do lote, e a recusa vem antes de gravar o intermediador da conta (SEG-53)
	h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET intermediador_id = NULL WHERE id = $1`, conta)
	expect(t, fat.do("POST", "/v1/canais/pedidos/nfe", corpoFat), 403)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_contas WHERE id = $1 AND intermediador_id IS NOT NULL`, conta) != 0 {
		t.Fatal("quem não pode emitir nota não grava o intermediador da conta")
	}
	// ordem e filtro inválidos
	expect(t, x.c.do("GET", "/v1/canais/pedidos?ordem=x", nil), 422)
	expect(t, x.c.do("GET", "/v1/canais/pedidos?filtro=x", nil), 422)
	expect(t, x.c.do("GET", "/v1/canais/pedidos/"+uuid.NewString(), nil), 404)

	// loja sem acesso: quem só tem a loja A não vê o pedido de uma conta da loja B
	r := x.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Pedidos"})
	expect(t, r, 201)
	h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET loja_id = $2 WHERE id = $1`, conta, r.M()["id"])
	if n, _ := (&cenarioPedidos{cenarioML: &cenarioML{c: ver}}).lista(t, ""); n != 0 {
		t.Fatalf("quem não acessa a loja não vê o pedido: %d", n)
	}
	expect(t, ver.do("GET", "/v1/canais/pedidos/"+id, nil), 403)
	expect(t, ver.do("GET", "/v1/canais/contas/"+conta.String()+"/config-pedidos", nil), 403)
	h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET loja_id = $2 WHERE id = $1`, conta, x.loja)

	// outra empresa: nem enxerga, nem mexe
	outra := h.outraEmpresaCanais(t, "Canais Pedidos Outra", nil)
	expect(t, outra.c.do("GET", "/v1/canais/pedidos/"+id, nil), 404)
	expect(t, outra.c.do("POST", "/v1/canais/pedidos/"+id+"/enviar-nfe", nil), 404)
	expect(t, outra.c.do("POST", "/v1/canais/pedidos/nfe", corpoFat), 404)
	expect(t, outra.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config-pedidos", map[string]any{"status_mapa": []any{}, "fiscal": map[string]any{"informar_intermediador": true, "emissao_automatica": false, "enviar_nfe_ao_canal": true}}), 404)
	if outro := (&cenarioPedidos{cenarioML: &cenarioML{c: outra.c}}); func() bool { n, _ := outro.lista(t, ""); return n != 0 }() {
		t.Fatal("a outra empresa não vê pedidos")
	}

	// MCP: listar (leitura) e a recusa das ferramentas que gravam com a chave só de leitura
	leit := x.c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Leitura pedidos", "escopos": []string{"mcp:read"}})
	expect(t, leit, 201)
	ctx := context.Background()
	sl, err := mcpSession(t, h, leit.M()["chave"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer sl.Close()
	res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "listar_pedidos_canais", Arguments: map[string]any{"filtro": "sem_nota"}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "2400001") {
		t.Fatalf("listar_pedidos_canais: %v %+v", err, res)
	}
	for _, nome := range []string{"faturar_pedido_canal", "importar_pedidos_canais", "enviar_nfe_ao_canal"} {
		if res, _ = sl.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: map[string]any{"pedido_ids": []string{id}, "conta_id": conta.String(), "pedido_id": id}}); res != nil && !res.IsError {
			t.Fatalf("%s não pode rodar com a chave só de leitura", nome)
		}
	}
}

// A conta a receber do pedido do canal está no nome do comprador, mas quem paga é o canal (repasse): a régua de cobrança nunca
// manda e-mail de atraso ao comprador por ela.
func TestCanaisPedidosForaDaReguaDeCobranca(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Pedidos Regua", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "10", "60", "MLB1")
	x.mundo.AdicionarPedido(pedidoML("3000001", "pago", "MLB1", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	venda := x.pedido(t, "3000001")["pedido_id"].(string)
	if x.receber(t, venda) != 1 {
		t.Fatal("a conta a receber nasce com a venda concretizada")
	}
	preparaTempo(t, x.h)
	var loja string
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM lojas WHERE tenant_id = $1 ORDER BY created_at LIMIT 1`, x.tenant).Scan(&loja); err != nil {
		t.Fatal(err)
	}
	expect(t, x.c.do("PUT", "/v1/financeiro/cobranca/lojas/"+loja, corpoLoja(map[string]any{"regua_ativa": true})), 200)
	expect(t, x.c.do("PUT", "/v1/financeiro/cobranca/passos", map[string]any{"passos": []map[string]any{passoT(1, "Venceu {numero}", "Oi {cliente}")}}), 200)
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET vencimento = $2::date WHERE origem = 'venda' AND origem_id = $1`, venda, diaRelogio(-5)); err != nil {
		t.Fatal(err)
	}
	if res := rodaTempo(t, x.h, relogioFixo(t)); res.Cobranca != 0 || len(eventosDe(t, x.h, x.tenant, eventos.CobrancaPasso)) != 0 {
		t.Fatalf("a régua cobrou o comprador de um pedido de canal: %+v", res)
	}
}

// ROB-28: a reserva de um pedido novo ainda sendo importado (reservarImportacao grava a linha antes dos itens, do status e dos
// valores) não aparece vazia na lista, na contagem, nos filtros nem nas etiquetas; a reimportação de um pedido que já existe continua
// visível; a reserva vencida (processo caiu no meio) volta a aparecer e é refeita na próxima importação.
func TestCanaisPedidosReservaDeImportacaoNaoAparece(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Pedidos Reserva", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "30", "60", "MLB1")
	x.mundo.AdicionarPedido(pedidoML("3100001", "pago", "MLB1", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	ctx := context.Background()

	// a linha que reservarImportacao deixa para um pedido novo: sem status, sem itens, sem valores, reservada por 2 minutos
	reserva := uuid.New()
	if _, err := x.h.db.Sys.Exec(ctx, `INSERT INTO mkt_pedidos (id, tenant_id, conta_id, ext_pedido_id, ext_envio_id, comprador_apelido, criado_canal_em, importando_ate)
		VALUES ($1, $2, $3, '3100002', 'S3100002', 'COMPRADOR3100002', now(), now() + interval '2 minutes')`, reserva, x.tenant, conta); err != nil {
		t.Fatal(err)
	}
	visivel := func(rotulo, ext string, quer bool) {
		t.Helper()
		_, itens := x.lista(t, "per_page=200")
		total, _ := x.lista(t, "")
		_, filtrados := x.lista(t, "busca="+ext)
		_, etq := x.etiquetas(t, "per_page=200")
		totalEtq, _ := x.etiquetas(t, "")
		tem := func(l []map[string]any) bool {
			for _, p := range l {
				if p["ext_pedido_id"] == ext {
					return true
				}
			}
			return false
		}
		if tem(itens) != quer || tem(filtrados) != quer || tem(etq) != quer {
			t.Fatalf("%s: %s visível=%v (lista %v, busca %v, etiquetas %v)", rotulo, ext, quer, tem(itens), tem(filtrados), tem(etq))
		}
		if total != len(itens) || totalEtq != len(etq) {
			t.Fatalf("%s: a contagem segue a lista (pedidos %d/%d, etiquetas %d/%d)", rotulo, total, len(itens), totalEtq, len(etq))
		}
	}
	visivel("reserva de pedido novo", "3100002", false)
	visivel("pedido já importado", "3100001", true)
	if n, _ := x.lista(t, ""); n != 1 {
		t.Fatalf("só o pedido importado conta: %d", n)
	}
	for _, f := range []string{"pendentes", "sem_nota", "nota_autorizada", "enviados", "com_erro", "cancelados"} {
		if _, l := x.lista(t, "filtro="+f+"&per_page=200"); func() bool {
			for _, p := range l {
				if p["ext_pedido_id"] == "3100002" {
					return true
				}
			}
			return false
		}() {
			t.Fatalf("filtro %s mostrou a reserva", f)
		}
	}
	if n, _ := x.etiquetas(t, "situacao=a_imprimir&busca=3100002"); n != 0 {
		t.Fatal("a reserva não entra nas etiquetas a imprimir")
	}

	// reimportação de um pedido que já existe: a reserva não o esconde (já tem status)
	if _, err := x.h.db.Sys.Exec(ctx, `UPDATE mkt_pedidos SET importando_ate = now() + interval '2 minutes' WHERE conta_id = $1 AND ext_pedido_id = '3100001'`, conta); err != nil {
		t.Fatal(err)
	}
	visivel("reimportação em andamento", "3100001", true)
	if _, err := x.h.db.Sys.Exec(ctx, `UPDATE mkt_pedidos SET importando_ate = NULL WHERE conta_id = $1 AND ext_pedido_id = '3100001'`, conta); err != nil {
		t.Fatal(err)
	}

	// reserva vencida (o processo caiu no meio): volta a aparecer como hoje e é refeita na próxima importação
	if _, err := x.h.db.Sys.Exec(ctx, `UPDATE mkt_pedidos SET importando_ate = now() - interval '1 second' WHERE id = $1`, reserva); err != nil {
		t.Fatal(err)
	}
	visivel("reserva vencida", "3100002", true)
	x.mundo.AdicionarPedido(pedidoML("3100002", "pago", "MLB1", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	visivel("pedido importado", "3100002", true)
	p := x.pedido(t, "3100002")
	if p["id"] != reserva.String() || p["status_canal"] == "" || p["pedido_id"] == nil || len(p["itens"].([]any)) != 1 {
		t.Fatalf("a reserva vira o pedido completo: %v", p)
	}
}
