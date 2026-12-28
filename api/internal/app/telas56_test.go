package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/platform/br"
)

// telas-56, item 2: a cópia leva a forma de pagamento e a conta do plano de cada parcela, com os vencimentos recontados de hoje.
func TestTelas56CopiaLevaAsParcelas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Copia Parcelas")
	x := montarVendas(t, c)
	b := montarFin(t, c)

	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "condicao": "parcelado",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "100,00"}},
		"parcelas": []map[string]any{
			{"vencimento": "2026-12-08", "valor": "60,00", "forma_id": b.boleto, "plano_conta_id": b.receita},
			{"vencimento": "2027-01-07", "valor": "40,00", "forma_id": b.din},
		}})
	expect(t, r, 201)
	id := r.M()["id"].(string)

	copiar := func() map[string]any {
		t.Helper()
		r := c.do("POST", "/v1/vendas/"+id+"/copia", nil)
		expect(t, r, 201)
		return r.M()
	}
	emDias := func(n int) string { return br.HojeData().AddDate(0, 0, n).Format("2006-01-02") }
	parcela := func(p map[string]any, i int) map[string]any { return p["parcelas"].([]any)[i].(map[string]any) }

	p := copiar()
	if p["condicao"] != "parcelado" || len(p["parcelas"].([]any)) != 2 {
		t.Fatalf("condição da cópia: %v %v", p["condicao"], p["parcelas"])
	}
	um, dois := parcela(p, 0), parcela(p, 1)
	if um["vencimento"] != emDias(30) || um["valor"] != "60.00" || um["forma_id"] != b.boleto || um["plano_conta_id"] != b.receita {
		t.Fatalf("1ª parcela: %v", um)
	}
	if dois["vencimento"] != emDias(60) || dois["valor"] != "40.00" || dois["forma_id"] != b.din || dois["plano_conta_id"] != nil {
		t.Fatalf("2ª parcela: %v", dois)
	}

	// forma desligada não vai para a cópia; o resto vai
	if _, err := h.db.Sys.Exec(t.Context(), `UPDATE formas_pagamento SET ativo = false WHERE id = $1`, b.boleto); err != nil {
		t.Fatal(err)
	}
	um = parcela(copiar(), 0)
	if um["forma_id"] != nil || um["plano_conta_id"] != b.receita || um["vencimento"] != emDias(30) {
		t.Fatalf("forma desligada: %v", um)
	}

	// parcela que hoje seria recusada (valor zero): a cópia sai como sempre saiu, à vista numa parcela só
	if _, err := h.db.Sys.Exec(t.Context(), `UPDATE pedido_parcelas SET valor = CASE WHEN numero = 1 THEN 0 ELSE 100 END WHERE pedido_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	p = copiar()
	um = parcela(p, 0)
	if p["condicao"] != "avista" || len(p["parcelas"].([]any)) != 1 || um["valor"] != "100.00" || um["forma_id"] != nil || um["vencimento"] != emDias(0) {
		t.Fatalf("volta ao jeito antigo: %v %v", p["condicao"], p["parcelas"])
	}
}

// telas-56, item 3: no arquivo (CSV e XLSX), a data fixa dos relatórios sai DD/MM/AAAA; na tela e na API segue AAAA-MM-DD.
func TestTelas56DatasNoArquivo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Datas Arquivo")
	x := montarVendas(t, c)
	b := montarFin(t, c)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(nil)), 201) // vence em 2026-12-10
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}), 201)

	base := "/v1/relatorios/contas-a-receber?de=2026-12-01&ate=2026-12-31&colunas=descricao,vencimento"
	if g := gerarRel(t, c, base); g.Total != 1 || g.linhas()[0][1] != "2026-12-10" {
		t.Fatalf("tela e API: %v", g.linhas())
	}
	r := c.do("GET", "/v1/relatorios/contas-a-receber/exportar?formato=csv&de=2026-12-01&ate=2026-12-31&colunas=descricao,vencimento", nil)
	expect(t, r, 200)
	if corpo := string(r.Body); !strings.Contains(corpo, "10/12/2026") || strings.Contains(corpo, "2026-12-10") {
		t.Fatalf("csv: %s", corpo)
	}

	def := defVendas(map[string]any{"colunas": []string{"cliente", "data"}})
	r = c.do("POST", "/v1/relatorios-personalizados/exportar?formato=csv", entradaPers("Datas", "eu", def))
	expect(t, r, 200)
	if corpo := string(r.Body); !strings.Contains(corpo, "08/11/2026") || strings.Contains(corpo, "2026-11-08") {
		t.Fatalf("csv do personalizado: %s", corpo)
	}
}

// Item 5: o local de embarque (grupo exporta) nasce desligado, só entra na saída para o exterior e não muda as outras notas.
func TestTelas56LocalDeEmbarque(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Mercado Embarque", comFalsa(&sefazFalsa{}), false)
	grupo := map[string]any{"uf_saida": "sp", "local_embarque": " Porto de Santos ", "local_despacho": ""}
	corpo := func(destino int, exportacao map[string]any) map[string]any {
		b := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
		b["destino"] = destino
		if exportacao != nil {
			b["exportacao"] = exportacao
		}
		return b
	}
	ligar := func(v bool) {
		t.Helper()
		expect(t, c.do("PUT", "/v1/fiscal/recursos-nfe", map[string]any{"transporte_retencoes": false, "regras_ncm": false, "local_embarque": v}), 200)
	}
	type nota struct {
		ID         string
		Exportacao map[string]any
	}

	r := c.do("POST", "/v1/fiscal/nfe", corpo(3, grupo))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "desativado") {
		t.Fatalf("recusa sem explicar: %s", r.Body)
	}
	ligar(true)
	// aba aberta antes da atualização: salvar sem o campo não desliga a chave
	r = c.do("PUT", "/v1/fiscal/recursos-nfe", map[string]any{"transporte_retencoes": false, "regras_ncm": false})
	expect(t, r, 200)
	if r.M()["local_embarque"] != true {
		t.Fatalf("a chave desligou sozinha: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfe", corpo(1, grupo))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "destino no exterior") {
		t.Fatalf("operação interna: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe", corpo(3, map[string]any{"uf_saida": "EX", "local_embarque": ""})), 422)

	r = c.do("POST", "/v1/fiscal/nfe", corpo(3, grupo))
	expect(t, r, 201)
	var n nota
	r.JSON(&n)
	if n.Exportacao["uf_saida"] != "SP" || n.Exportacao["local_embarque"] != "Porto de Santos" {
		t.Fatalf("nota gravada: %s", r.Body)
	}
	var copia nota
	r = c.do("POST", "/v1/fiscal/nfe/"+n.ID+"/duplicar", nil)
	expect(t, r, 201)
	r.JSON(&copia)
	if copia.Exportacao["local_embarque"] != "Porto de Santos" {
		t.Fatalf("cópia com a chave ligada: %s", r.Body)
	}
	// Editar mudando o destino sem tirar o grupo é recusado; sem o grupo, ele sai da nota.
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+n.ID, corpo(1, grupo)), 422)
	r = c.do("PUT", "/v1/fiscal/nfe/"+n.ID, corpo(1, nil))
	expect(t, r, 200)
	if strings.Contains(string(r.Body), `"exportacao"`) {
		t.Fatalf("o grupo deveria ter saído: %s", r.Body)
	}

	// Desligada depois: a cópia sai sem o grupo, em vez de ser recusada.
	ligar(false)
	var sem nota
	r = c.do("POST", "/v1/fiscal/nfe/"+copia.ID+"/duplicar", nil)
	expect(t, r, 201)
	r.JSON(&sem)
	if sem.Exportacao != nil {
		t.Fatalf("cópia com a chave desligada: %s", r.Body)
	}
}

// Item 6: a coluna CFOPs do relatório de produtos mostra a regra que vale (a do produto; sem ela, a do grupo) e diz de onde veio.
func TestTelas56CFOPDaRegraQueVale(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado CFOP")
	b := carregarBase(t, c)
	regra := func(interno, inter string) []map[string]any {
		return []map[string]any{{"grupo_tributacao": "Tributado", "cfop_interno": interno, "cfop_interestadual": inter}}
	}
	r := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Bebidas", "regras_fiscais": regra("5405", "6404")})
	expect(t, r, 201)
	grupo := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Herdado do grupo", map[string]any{"grupo_id": grupo})), 201)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Regra própria", map[string]any{"grupo_id": grupo, "regras_fiscais": regra("5102", "6102")})), 201)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Sem regra nenhuma", nil)), 201)
	r = c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Sem CFOP", "regras_fiscais": []map[string]any{{"grupo_tributacao": "Tributado"}}})
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Regra sem CFOP", map[string]any{"grupo_id": r.M()["id"]})), 201)

	rel := gerarRel(t, c, "/v1/relatorios/produtos?loja_id=todas")
	linha := func(nome string) string {
		t.Helper()
		for _, l := range rel.linhas() {
			if texto := "|" + strings.Join(l, "|") + "|"; strings.Contains(texto, "|"+nome+"|") {
				return texto
			}
		}
		t.Fatalf("sem a linha de %s: %v", nome, rel.linhas())
		return ""
	}
	if l := linha("Herdado do grupo"); !strings.Contains(l, "|5405, 6404 (do grupo)|") {
		t.Fatalf("regra do grupo: %s", l)
	}
	if l := linha("Regra própria"); !strings.Contains(l, "|5102, 6102|") {
		t.Fatalf("regra própria: %s", l)
	}
	if l := linha("Sem regra nenhuma"); strings.Contains(l, "(do") || strings.Contains(l, "5405") {
		t.Fatalf("sem regra: %s", l)
	}
	if l := linha("Regra sem CFOP"); strings.Contains(l, "(do") {
		t.Fatalf("regra sem CFOP devia deixar a coluna em branco: %s", l)
	}
}

// O aviso de crédito do formulário do computador diz o que «Salvar» vai consumir: é a mesma gravação, desfeita. No orçamento o limite
// por item só avisa (o app de campo reservaria); na venda entra o teto mensal.
func TestTelas56AvisoDeCreditoIgualAoSalvar(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Telas56 Credito")
	x.ligar()
	vc := x.vendedor
	expect(t, x.conceder(x.k.dono, "50", nil), 201)

	salvar := func(etapa, rota string, corpo map[string]any) int {
		t.Helper()
		antes := x.usado()
		previa := vc.do("POST", "/v1/campo/conferir?etapa="+etapa, corpo)
		expect(t, previa, 200)
		if x.usado() != antes {
			t.Fatalf("a conferência gravou uso: %d → %d", antes, x.usado())
		}
		expect(t, vc.do("POST", rota, corpo), 201)
		gasto := x.usado() - antes
		esperado := ""
		if gasto > 0 {
			esperado = fmt.Sprintf("%d.%02d", gasto/100, gasto%100)
		}
		if dito, _ := previa.M()["credito_usado"].(string); dito != esperado {
			t.Fatalf("%s: o aviso disse %q e salvar consumiu %q", etapa, dito, esperado)
		}
		return gasto
	}

	item := x.pedido("5", "12", nil)
	if r := vc.do("POST", "/v1/campo/conferir", item); r.M()["credito_usado"] != "5.46" {
		t.Fatalf("o app de campo continua reservando pelo item: %s", r.Body)
	}
	if g := salvar("orcamento", "/v1/orcamentos", item); g != 0 {
		t.Fatalf("o orçamento do computador reservou %d pelo limite do item", g)
	}
	if g := salvar("venda", "/v1/vendas", item); g != 546 {
		t.Fatalf("venda acima do limite do item: %d", g)
	}

	// desconto no pedido e teto mensal: 7,80 de desconto passam 3,90 do pedido e 6,80 do mês (R$ 1,00 livre)
	gv := ""
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT grupo_id::text FROM users WHERE id = $1`, x.vendedorID).Scan(&gv); err != nil {
		t.Fatal(err)
	}
	x.limites(linha8("vendas.desconto_item_pct", "valor", "100", ""), linha8("vendas.desconto_mensal_valor", "valor", "1", "1000"))
	expect(t, limites8(x.k.dono, "grupo", gv, linha8("vendas.desconto_pedido_pct", "valor", "5", "30")), 200)
	mes := x.pedido("5", "", map[string]any{"desconto": "10", "desconto_tipo": "percentual"})
	if g := salvar("venda", "/v1/vendas", mes); g != 680 {
		t.Fatalf("venda que passa do teto do mês: %d", g)
	}
}
