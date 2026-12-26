package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
)

// NOT-02 e LOT-01: novos avisos do sino, pela rotina diária de eventos por tempo (e o do limite de crédito, pela venda).

// prefsSino é a resposta das preferências, só com o que estes testes leem.
type prefsSino struct {
	Avisos []struct {
		Chave string `json:"chave"`
		Sino  bool   `json:"sino"`
	} `json:"avisos"`
}

// tenantDaLoja é a empresa dona da loja (o cenário de lojas não devolve o e-mail do administrador).
func tenantDaLoja(t *testing.T, h *harness, loja string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM lojas WHERE id = $1`, loja).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func ligarAviso(t *testing.T, c *client, aviso string) {
	t.Helper()
	expect(t, c.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": aviso, "sino": true}}}), 200)
}

func avisosDoTipo(t *testing.T, c *client, aviso string) []string {
	t.Helper()
	var out []string
	for _, i := range notifs(t, c, "?per_page=100").Items {
		if i.Aviso == aviso {
			out = append(out, i.Titulo+" | "+i.Texto+" | "+i.Link)
		}
	}
	return out
}

func tituloContem(xs []string, trechos ...string) bool {
	for _, x := range xs {
		ok := true
		for _, tr := range trechos {
			ok = ok && strings.Contains(x, tr)
		}
		if ok {
			return true
		}
	}
	return false
}

// LOT-01: 30, 15 e 7 dias antes (uma vez por marco), vencido com saldo (uma vez); sem saldo ou sem validade não avisa; só a permissão
// de lotes e as lojas da pessoa.
func TestAvisoLoteVencendoEVencido(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Aviso Lote")
	v := montarVendas(t, x.admin)
	tid := tenantDaLoja(t, h, x.lojaA)
	preparaTempo(t, h)
	semPerm := usuarioComLojas(t, h, x.admin, "Sem Lotes", []string{"cadastros.clientes.ver"}, []string{x.lojaA, x.lojaB})
	_ = semPerm

	item := produtoLote(t, x.admin, v.b, "Leite UHT", "0", nil)
	for cod, d := range map[string]int{"L7": 5, "L20": 20, "L45": 45, "LVENC": 10, "LZERO": 5, "LANTIGO": 10} {
		expect(t, entradaLote(x.admin, item, "10", cod, diaEm(d)), 201)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE item_lotes SET validade = $2::date WHERE codigo = 'LVENC' AND item_id = $1`, item, diaEm(-3))
	exec(`UPDATE item_lotes SET validade = $2::date WHERE codigo = 'LANTIGO' AND item_id = $1`, item, diaEm(-90)) // fora da janela de 30 dias
	exec(`UPDATE item_lote_lojas SET atual = 0 WHERE lote_id = (SELECT id FROM item_lotes WHERE codigo = 'LZERO' AND item_id = $1)`, item)
	var lojaDoLote string
	if err := h.db.Sys.QueryRow(ctx, `SELECT loja_id::text FROM item_lote_lojas WHERE lote_id = (SELECT id FROM item_lotes WHERE codigo = 'L7' AND item_id = $1)`, item).Scan(&lojaDoLote); err != nil {
		t.Fatal(err)
	}
	outra := x.lojaA
	if outra == lojaDoLote {
		outra = x.lojaB
	}
	soOutra := usuarioComLojas(t, h, x.admin, "So Outra Loja", gruposAmplos, []string{outra})
	soLoja := usuarioComLojas(t, h, x.admin, "So Loja Lote", gruposAmplos, []string{lojaDoLote})

	agora := relogioFixo(t)
	r := rodaTempo(t, h, agora)
	if r.LoteVencendo != 2 || r.LoteVencido != 1 {
		t.Fatalf("primeira rodada: %+v", r)
	}
	loteDe := func(cod string) uuid.UUID {
		var id uuid.UUID
		if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM item_lotes WHERE codigo = $1 AND item_id = $2`, cod, item).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	venc := eventosDe(t, h, tid, eventos.LoteVencendo)
	if len(venc) != 2 || !tem(t, venc, loteDe("L7")) || !tem(t, venc, loteDe("L20")) {
		t.Fatalf("lotes vencendo: %+v", venc)
	}
	if e := eventosDe(t, h, tid, eventos.LoteVencido); len(e) != 1 || !tem(t, e, loteDe("LVENC")) {
		t.Fatalf("lote vencido: %+v", e)
	}
	// repetir a rodada e avançar dentro do mesmo marco não repete; passar para o marco seguinte avisa de novo, só uma vez
	novaRodada(t, h)
	rodaTempo(t, h, agora)
	rodaTempo(t, h, agora.AddDate(0, 0, 2)) // L7: 3 dias (marco 7); L20: 18 dias (marco 30)
	if n := len(eventosDe(t, h, tid, eventos.LoteVencendo)); n != 2 {
		t.Fatalf("a mesma janela publicou de novo: %d", n)
	}
	rodaTempo(t, h, agora.AddDate(0, 0, 6)) // L20: 14 dias (marco 15)
	rodaTempo(t, h, agora.AddDate(0, 0, 7)) // L7 vence amanhã... mesmo marco
	if n := len(eventosDe(t, h, tid, eventos.LoteVencendo)); n != 3 {
		t.Fatalf("o marco de 15 dias do L20 deveria avisar uma vez: %d", n)
	}

	entregaTudo(t, h)
	av := avisosDoTipo(t, x.admin, "lote_vencendo")
	if len(av) != 3 || !tituloContem(av, "Lote L7 de Leite UHT vence em 5 dias", "Saldo 10", "/estoque/lotes?situacao=vence_logo&loja_id="+lojaDoLote) {
		t.Fatalf("avisos de lote vencendo: %v", av)
	}
	vv := avisosDoTipo(t, x.admin, "lote_vencido")
	if len(vv) != 2 || !tituloContem(vv, "Lote LVENC de Leite UHT venceu há 3 dias", "situacao=vencido") || !tituloContem(vv, "Lote L7 de Leite UHT venceu há 1 dia") {
		t.Fatalf("avisos de lote vencido (o LVENC e o L7, que venceu durante as rodadas): %v", vv)
	}
	if n := len(avisosDoTipo(t, soLoja, "lote_vencendo")); n != 3 {
		t.Fatalf("quem tem a loja do lote recebe: %d", n)
	}
	if n := len(avisosDoTipo(t, soOutra, "lote_vencendo")) + len(avisosDoTipo(t, soOutra, "lote_vencido")); n != 0 {
		t.Fatalf("quem só tem a outra loja não recebe: %d", n)
	}
	if n := len(avisosDoTipo(t, semPerm, "lote_vencendo")); n != 0 {
		t.Fatalf("sem a permissão de lotes não recebe: %d", n)
	}
}

// NOT-02: venda aprovada parada, meta em risco e crédito estourado. Os três vêm desligados no sino até a pessoa ligar.
func TestAvisoPedidoParadoEPadraoDesligado(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Aviso Pedido Parado")
	v := montarVendas(t, c)
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	r := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Aprovada", "cor": "azul", "lanca_estoque": true})
	expect(t, r, 201)
	aprovada := r.M()["id"].(string)
	venda := func(sit string, diasAtras int) uuid.UUID {
		t.Helper()
		r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": v.cliente, "data": br.Hoje(), "situacao_id": sit,
			"itens":    []map[string]any{{"item_id": v.arroz, "quantidade": "1", "valor_unit": "60"}},
			"parcelas": []map[string]any{{"vencimento": "2099-01-01", "valor": "60", "forma_id": v.formaDinheiro}}})
		expect(t, r, 201)
		id := uuid.MustParse(r.M()["id"].(string))
		if _, err := h.db.Sys.Exec(ctx, `UPDATE pedidos SET data_venda = $2::date WHERE id = $1`, id, diaEm(-diasAtras)); err != nil {
			t.Fatal(err)
		}
		return id
	}
	parada := venda(aprovada, 5)
	recente := venda(aprovada, 2)
	faturada := venda(v.sitVen["Concretizada"], 5)
	emAberto := venda(v.sitVen["Em aberto"], 9)

	// padrão desligado: ninguém recebe até ligar nas preferências
	var p prefsSino
	rr := c.do("GET", "/v1/notificacoes/preferencias", nil)
	expect(t, rr, 200)
	rr.JSON(&p)
	for _, a := range p.Avisos {
		desligado := a.Chave == "pedido_parado" || a.Chave == "meta_em_risco" || a.Chave == "credito_estourado" || a.Chave == "custo_subiu"
		if desligado == a.Sino && (desligado || a.Chave == "lote_vencendo") {
			t.Fatalf("padrão do sino de %s: %+v", a.Chave, a)
		}
	}
	agora := relogioFixo(t)
	if r := rodaTempo(t, h, agora); r.PedidoParado != 1 {
		t.Fatalf("só a venda aprovada há mais de 3 dias avisa: %+v", r)
	}
	got := eventosDe(t, h, tid, eventos.PedidoParado)
	if len(got) != 1 || !tem(t, got, parada) || tem(t, got, recente) || tem(t, got, faturada) || tem(t, got, emAberto) {
		t.Fatalf("pedidos parados: %+v", got)
	}
	entregaTudo(t, h)
	if n := len(avisosDoTipo(t, c, "pedido_parado")); n != 0 {
		t.Fatalf("o aviso vem desligado: %d", n)
	}
	// ligado, o aviso vem uma vez; o dia seguinte e a rodada repetida não repetem
	ligarAviso(t, c, "pedido_parado")
	novaRodada(t, h)
	rodaTempo(t, h, agora)
	rodaTempo(t, h, agora.AddDate(0, 0, 1)) // a venda de 2 dias passa a ter 3: ainda não passa de 3
	rodaTempo(t, h, agora.AddDate(0, 0, 2)) // a de 2 dias agora tem 4: entra
	if n := len(eventosDe(t, h, tid, eventos.PedidoParado)); n != 2 {
		t.Fatalf("a venda de 2 dias deveria avisar quando passar do prazo: %d", n)
	}
	// o evento da primeira rodada já foi entregue ao sino enquanto estava desligado; o do dia 2 chega agora
	entregaTudo(t, h)
	av := avisosDoTipo(t, c, "pedido_parado")
	if len(av) != 1 || !tituloContem(av, "aprovada e parada há 4 dias", "Mercado Serra", "R$ 60,00", "/vendas/"+recente.String()) {
		t.Fatalf("aviso de pedido parado: %v", av)
	}

	// prazo da empresa: 0 desliga
	var cfg map[string]any
	c.do("GET", "/v1/vendas-config", nil).JSON(&cfg)
	if cfg["pedido_parado_dias"] != float64(3) {
		t.Fatalf("prazo padrão: %v", cfg["pedido_parado_dias"])
	}
	cfg["pedido_parado_dias"] = 0
	expect(t, c.do("PUT", "/v1/vendas-config", cfg), 200)
	venda(aprovada, 20)
	rodaTempo(t, h, agora.AddDate(0, 0, 3))
	if n := len(eventosDe(t, h, tid, eventos.PedidoParado)); n != 2 {
		t.Fatalf("com o prazo em 0 nada avisa: %d", n)
	}
}

// A meta da loja cujo ritmo projeta menos de 80% avisa uma vez por semana; o ritmo bom e a meta de vendedor não avisam.
func TestAvisoMetaEmRisco(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Aviso Meta Risco")
	v := montarVendas(t, c)
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	mes := br.Hoje()[:7]
	meta := func(valor string) string {
		t.Helper()
		r := c.do("POST", "/v1/metas-venda", map[string]any{"mes": mes, "loja_id": v.b.loja, "valor": valor})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	// vendas do mês (tudo antes do dia 15): R$ 60
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": v.cliente, "data": br.Hoje(),
		"itens":    []map[string]any{{"item_id": v.arroz, "quantidade": "1", "valor_unit": "60"}},
		"parcelas": []map[string]any{{"vencimento": "2099-01-01", "valor": "60", "forma_id": v.formaDinheiro}}})
	expect(t, r, 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET data_venda = $1::date WHERE id = $2`, mes+"-01", r.M()["id"]); err != nil {
		t.Fatal(err)
	}
	id := meta("100000")
	ini, _ := time.ParseInLocation("2006-01", mes, br.Fuso)
	dia20 := ini.AddDate(0, 0, 19).Add(10 * time.Hour)
	ligarAviso(t, c, "meta_em_risco")

	// antes de 7 dias fechados não avisa
	if r := rodaTempo(t, h, ini.AddDate(0, 0, 5).Add(10*time.Hour)); r.MetaEmRisco != 0 {
		t.Fatalf("poucos dias fechados: %+v", r)
	}
	preparaTempo(t, h) // recomeça a fila de dias para a rodada do dia 20 olhar só o dia 20
	if r := rodaTempo(t, h, dia20); r.MetaEmRisco != 1 {
		t.Fatalf("meta de 100.000 com R$ 60 vendidos: %+v", r)
	}
	novaRodada(t, h)
	rodaTempo(t, h, dia20)
	rodaTempo(t, h, dia20.AddDate(0, 0, 1)) // mesma semana ISO? só se não cruzar a segunda
	semana := func(d time.Time) string { a, b := d.ISOWeek(); return string(rune(a)) + string(rune(b)) }
	esperado := 1
	if semana(dia20.AddDate(0, 0, 1)) != semana(dia20) {
		esperado = 2
	}
	if n := len(eventosDe(t, h, tid, eventos.MetaEmRisco)); n != esperado {
		t.Fatalf("uma vez por semana: %d (esperava %d)", n, esperado)
	}
	rodaTempo(t, h, dia20.AddDate(0, 0, 7))
	// o aviso é de uma vez por semana ISO: sete dias depois só gera outro se aquela semana ainda não tinha aviso (dia 20 num domingo:
	// o dia 21 já é a semana seguinte, e o dia 27 cai nela)
	depois := esperado
	if s := semana(dia20.AddDate(0, 0, 7)); s != semana(dia20) && s != semana(dia20.AddDate(0, 0, 1)) {
		depois++
	}
	if n := len(eventosDe(t, h, tid, eventos.MetaEmRisco)); n != depois {
		t.Fatalf("a semana seguinte avisa de novo: %d (esperava %d)", n, depois)
	}
	got := eventosDe(t, h, tid, eventos.MetaEmRisco)
	if got[0].Agregado.String() != id || got[0].Carga["meta"] != "100000.00" || got[0].Loja == nil || got[0].Carga["mes"] != mes {
		t.Fatalf("carga: %+v", got[0])
	}
	entregaTudo(t, h)
	av := avisosDoTipo(t, c, "meta_em_risco")
	if len(av) != depois || !tituloContem(av, "em risco", "Ritmo atual projeta", "da meta de R$ 100.000,00", "/vendas/auxiliares") {
		t.Fatalf("avisos de meta: %v", av)
	}
	// meta que o ritmo cumpre não avisa (R$ 10: os dias de dezembro que a varredura recupera até 3/1 projetam bem menos que no dia 20)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE metas_venda SET valor = 10 WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	antes := len(eventosDe(t, h, tid, eventos.MetaEmRisco))
	rodaTempo(t, h, dia20.AddDate(0, 0, 14))
	if n := len(eventosDe(t, h, tid, eventos.MetaEmRisco)); n != antes {
		t.Fatalf("ritmo bom não avisa: %d", n)
	}
}

// Credito estourado: a venda liberada (cliente que pode exceder) avisa uma vez; a venda barrada não; não leva o que o cliente deve.
func TestAvisoCreditoEstourado(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Aviso Credito")
	v := montarVendas(t, c)
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	r := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "A receber", "cor": "azul", "lanca_financeiro": true})
	expect(t, r, 201)
	areceber := r.M()["id"].(string)
	ficha := c.do("GET", "/v1/clientes/"+v.cliente, nil).M()
	for _, campo := range []string{"id", "codigo", "papel", "criado_em", "criado_por", "atualizado_em", "documento_formatado", "situacao", "limite_em_uso", "em_aberto", "comprado_12_meses", "limite_comprometido"} {
		delete(ficha, campo)
	}
	ficha["limite_credito"], ficha["permite_exceder_limite"] = "100", false
	expect(t, c.do("PUT", "/v1/clientes/"+v.cliente, ficha), 200)
	venda := func(valor string) string {
		t.Helper()
		r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": v.cliente, "data": br.Hoje(), "situacao_id": v.sitVen["Em aberto"],
			"itens":    []map[string]any{{"item_id": v.arroz, "quantidade": "1", "valor_unit": valor}},
			"parcelas": []map[string]any{{"vencimento": "2099-01-01", "valor": valor, "forma_id": v.formaDinheiro}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	ligarAviso(t, c, "credito_estourado")
	dentro, estoura := venda("60"), venda("150")
	expect(t, c.do("PUT", "/v1/vendas/"+dentro+"/situacao", map[string]any{"situacao_id": areceber}), 200)
	// barrada: não passa, não avisa
	expect(t, c.do("PUT", "/v1/vendas/"+estoura+"/situacao", map[string]any{"situacao_id": areceber}), 409)
	entregaTudo(t, h)
	if n := len(eventosDe(t, h, tid, eventos.CreditoEstourado)); n != 0 {
		t.Fatalf("venda dentro do limite ou barrada não avisa: %d", n)
	}
	// o cliente passa a poder exceder: a venda sai e o aviso nasce uma vez
	ficha["permite_exceder_limite"] = true
	expect(t, c.do("PUT", "/v1/clientes/"+v.cliente, ficha), 200)
	expect(t, c.do("PUT", "/v1/vendas/"+estoura+"/situacao", map[string]any{"situacao_id": areceber}), 200)
	got := eventosDe(t, h, tid, eventos.CreditoEstourado)
	if len(got) != 1 || got[0].Agregado.String() != v.cliente || got[0].Carga["pedido_id"] != estoura || got[0].Carga["limite"] != "100.00" ||
		got[0].Carga["esta_venda"] != "150.00" || got[0].Loja == nil {
		t.Fatalf("evento do limite: %+v", got)
	}
	if _, achou := got[0].Carga["em_uso"]; achou {
		t.Fatal("a carga não pode levar o que o cliente deve")
	}
	// refazer o financeiro da mesma venda não avisa de novo
	expect(t, c.do("PUT", "/v1/vendas/"+estoura+"/situacao", map[string]any{"situacao_id": v.sitVen["Em aberto"]}), 200)
	expect(t, c.do("PUT", "/v1/vendas/"+estoura+"/situacao", map[string]any{"situacao_id": areceber}), 200)
	if n := len(eventosDe(t, h, tid, eventos.CreditoEstourado)); n != 1 {
		t.Fatalf("o aviso é uma vez por venda: %d", n)
	}
	entregaTudo(t, h)
	av := avisosDoTipo(t, c, "credito_estourado")
	if len(av) != 1 || !tituloContem(av, "Cliente acima do limite de crédito: Mercado Serra", "R$ 150,00", "limite de R$ 100,00", "/cadastros/clientes/"+v.cliente) {
		t.Fatalf("aviso de crédito: %v", av)
	}
}

// NOT-03: «custo que subiu». Compras do dia anterior com o custo ≥ 5% acima do custo registrado da loja avisam uma vez por loja e
// dia; vem desligado no sino; só quem tem relatorios.custos.ver e a loja recebe.
func TestAvisoCustoSubiu(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Aviso Custo")
	c, cb := x.admin, x.adminB
	b := carregarBase(t, c)
	tid := tenantDaLoja(t, h, x.lojaA)
	preparaTempo(t, h)
	forn := fornecedor(t, c, "04221987000125", "Distribuidora")
	novo := func(nome string, extra map[string]any) string {
		r := c.do("POST", "/v1/produtos", produto(b, nome, extra)) // custo cadastrado 12,00
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	detergente, estavel, caixa := novo("Detergente", nil), novo("Sabão", nil), novo("Refrigerante", map[string]any{"fator_compra": "12"})
	naB := novo("Só na B", map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "0"}, {"loja_id": x.lojaB, "minimo": "0", "maximo": "0", "atual": "5"}}})
	comprar := func(cli *client, item, qtd, custo string, emb bool) string {
		t.Helper()
		l := map[string]any{"item_id": item, "quantidade": qtd, "custo_unit": custo}
		if emb {
			l["em_embalagem"] = true
		}
		r := cli.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": br.Hoje(), "itens": []map[string]any{l}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	comprar(c, detergente, "10", "15,00", false) // +25%
	comprar(c, caixa, "2", "168,00", true)       // 24 un a 14,00: +16,67%
	comprar(c, estavel, "10", "12,50", false)    // +4,17%: abaixo dos 5%
	comprar(cb, naB, "5", "18,00", false)        // loja B: +50%

	soCustoA := usuarioComLojas(t, h, c, "Custo So A", []string{"relatorios.custos.ver"}, []string{x.lojaA})
	soCustoB := usuarioComLojas(t, h, c, "Custo So B", []string{"relatorios.custos.ver"}, []string{x.lojaB})
	semCusto := usuarioComLojas(t, h, c, "Sem Custo", gruposAmplos, []string{x.lojaA, x.lojaB})

	// vem desligado: quem não ligou não recebe; sem a permissão de custos nem dá para ligar
	expect(t, semCusto.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "custo_subiu", "sino": true}}}), 403)
	for _, u := range []*client{c, soCustoA, soCustoB} {
		ligarAviso(t, u, "custo_subiu")
	}
	agora := relogioFixo(t).AddDate(0, 0, 1) // a rotina de amanhã olha as compras de hoje
	if r := rodaTempo(t, h, agora); r.CustoSubiu != 2 {
		t.Fatalf("uma por loja com compra que subiu o custo: %+v", r)
	}
	ev := eventosDe(t, h, tid, eventos.CustoSubiu)
	if len(ev) != 2 {
		t.Fatalf("eventos: %+v", ev)
	}
	lojaA := uuid.MustParse(x.lojaA)
	if !tem(t, ev, lojaA) || !tem(t, ev, uuid.MustParse(x.lojaB)) {
		t.Fatalf("um evento por loja: %+v", ev)
	}
	for _, e := range ev {
		if e.Agregado != lojaA {
			continue
		}
		if e.Carga["produtos"] != float64(2) || e.Carga["produto"] != "Detergente" || e.Carga["alta_pct"] != "25.0" {
			t.Fatalf("carga da loja A (Detergente +25%% é o maior, Refrigerante +16,67%%; o Sabão +4,17%% não conta): %v", e.Carga)
		}
	}
	novaRodada(t, h)
	rodaTempo(t, h, agora)
	if n := len(eventosDe(t, h, tid, eventos.CustoSubiu)); n != 2 {
		t.Fatalf("repetir a rodada do mesmo dia não duplica: %d", n)
	}

	entregaTudo(t, h)
	if a := avisosDoTipo(t, soCustoA, "custo_subiu"); len(a) != 1 || !tituloContem(a, "Custo subiu em 2 produtos", "Maior alta: Detergente (+25,0%)", "/relatorios/estoque/custo-que-subiu") {
		t.Fatalf("quem tem a loja A: %v", a)
	}
	if a := avisosDoTipo(t, soCustoB, "custo_subiu"); len(a) != 1 || !tituloContem(a, "Custo subiu em 1 produto", "Maior alta: Só na B (+50,0%)") {
		t.Fatalf("quem tem a loja B: %v", a)
	}
	if n := len(avisosDoTipo(t, c, "custo_subiu")); n != 2 {
		t.Fatalf("o administrador (todas as lojas) recebe os dois: %d", n)
	}
	if n := len(avisosDoTipo(t, semCusto, "custo_subiu")); n != 0 {
		t.Fatalf("sem relatorios.custos.ver não recebe: %d", n)
	}
	// nenhuma compra no dia seguinte: nada novo
	rodaTempo(t, h, agora.AddDate(0, 0, 1))
	if n := len(eventosDe(t, h, tid, eventos.CustoSubiu)); n != 2 {
		t.Fatalf("sem compra nova nada avisa: %d", n)
	}
}
