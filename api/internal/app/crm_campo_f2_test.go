package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CRM de campo, fase 2 (vender mais): sugestão de pedido, metas e ranking com comissão prevista, painel do supervisor.

// vendaCampo grava uma venda que lança financeiro (a que conta nas metas e na comissão) do vendedor e cliente dados.
func (c cenarioRotas) vendaCampo(t *testing.T, h *harness, cliente, vendedor string, numero, dias int, total, item string) {
	t.Helper()
	c.vendaCampoEm(t, h, c.x.lojaA, cliente, vendedor, numero, dias, total, item)
}

// vendaCampoEm é a vendaCampo numa loja à escolha.
func (c cenarioRotas) vendaCampoEm(t *testing.T, h *harness, loja, cliente, vendedor string, numero, dias int, total, item string) {
	t.Helper()
	var id string
	err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO pedidos(id,tenant_id,loja_id,cliente_id,vendedor_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token,created_at)
		SELECT gen_random_uuid(), l.tenant_id, l.id, $2, $3, 'venda', $4,
		       (SELECT id FROM situacoes_pedido WHERE tenant_id = l.tenant_id AND etapa = 'venda' AND lanca_financeiro ORDER BY id LIMIT 1),
		       (now() AT TIME ZONE 'America/Sao_Paulo')::date - $5::int, $6::numeric, $6::numeric, gen_random_uuid()::text, now() - make_interval(days => $5::int)
		FROM lojas l WHERE l.id = $1 RETURNING id::text`, loja, cliente, vendedor, numero, dias, total).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	// uma linha só, com o valor da venda (a comissão do V-06 nasce das linhas)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,valor_unit,subtotal)
		SELECT tenant_id, id, 1, $2, 'produto', 1, $3::numeric, $3::numeric FROM pedidos WHERE id = $1`, id, item, total); err != nil {
		t.Fatal(err)
	}
}

func itemDa(t *testing.T, sug map[string]any, nome string) map[string]any {
	t.Helper()
	for _, i := range sug["itens"].([]any) {
		if m := i.(map[string]any); m["nome"] == nome {
			return m
		}
	}
	t.Fatalf("a sugestão não traz %q: %v", nome, sug["itens"])
	return nil
}

func TestCRMSugestaoDePedido(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Sugestao")
	p := c.produtos(t, "Arroz Sug", "Feijão Sug", "Café Sug", "Óleo Sug")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE item_precos SET valor = 10 WHERE item_id = ANY($1::uuid[])`, p); err != nil {
		t.Fatal(err)
	}
	cli := c.clientes[0]
	// arroz toda semana (ciclo de 7 dias; a última há 6 dias: está na hora); feijão e café em 2 pedidos mas fora do último
	c.venda(t, h, cli, 801, 27, "20.00", p[0])
	c.venda(t, h, cli, 802, 20, "60.00", p[0], p[1], p[2])
	c.venda(t, h, cli, 803, 13, "60.00", p[0], p[1], p[2])
	c.venda(t, h, cli, 804, 6, "20.00", p[0])
	// saldo da loja: arroz zerado, feijão com 1, café com folga
	for item, atual := range map[string]string{p[0]: "0", p[1]: "1", p[2]: "8"} {
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE item_lojas SET atual = $2::numeric WHERE item_id = $1 AND loja_id = $3`, item, atual, c.x.lojaA); err != nil {
			t.Fatal(err)
		}
	}
	r := c.vend.do("GET", "/v1/crm-campo/clientes/"+cli+"/sugestao-pedido", nil)
	expect(t, r, 200)
	sug := r.M()
	arroz, feijao, cafe := itemDa(t, sug, "Arroz Sug"), itemDa(t, sug, "Feijão Sug"), itemDa(t, sug, "Café Sug")
	if arroz["origem"] != "costuma_levar" || arroz["sem_estoque"] != true || arroz["quantidade"] != "0" {
		t.Fatalf("arroz: %v", arroz)
	}
	if g, ok := feijao["grupo_id"]; !ok || g != nil {
		t.Fatalf("campo-54: a sugestão leva o grupo do produto (vazio aqui): %v", feijao)
	}
	if feijao["origem"] != "faltou" || feijao["limitado_pelo_estoque"] != true || feijao["quantidade"] != "1" {
		t.Fatalf("feijão: %v", feijao)
	}
	if cafe["origem"] != "faltou" || cafe["quantidade"] != "2" || cafe["preco"] != "10.00" || cafe["saldo"] != "8" {
		t.Fatalf("café: %v", cafe)
	}
	for _, i := range sug["itens"].([]any) {
		if i.(map[string]any)["nome"] == "Óleo Sug" {
			t.Fatalf("o óleo nunca foi comprado: %v", i)
		}
	}
	tot := sug["totais"].(map[string]any)
	if tot["costuma_levar"] != float64(1) || tot["faltou"] != float64(2) || tot["todas"] != float64(3) || sug["compras"] != float64(4) {
		t.Fatalf("totais: %v", sug)
	}
	if sug["total_sugerido"] != "30.00" { // só o que vem marcado: feijão 1 × 10 + café 2 × 10
		t.Fatalf("total sugerido: %v", sug["total_sugerido"])
	}
	// o filtro por origem
	r = c.vend.do("GET", "/v1/crm-campo/clientes/"+cli+"/sugestao-pedido?origem=faltou", nil)
	expect(t, r, 200)
	if len(r.M()["itens"].([]any)) != 2 || r.M()["totais"].(map[string]any)["todas"] != float64(3) {
		t.Fatalf("filtro: %s", r.Body)
	}
	expect(t, c.vend.do("GET", "/v1/crm-campo/clientes/"+cli+"/sugestao-pedido?origem=xis", nil), 422)

	// clientes parecidos (mesma cidade) com compra recente levam o óleo; este cliente nunca levou
	for i := 0; i < 5; i++ {
		n := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": fmt.Sprintf("Parecido %d", i), "vendedor_id": c.vendID,
			"enderecos": []map[string]any{{"principal": true, "logradouro": "Rua P", "numero": "1", "bairro": "Centro", "cidade": "Salvador", "uf": "BA"}}})
		expect(t, n, 201)
		c.venda(t, h, n.M()["id"].(string), 810+i, 3+i, "20.00", p[3])
	}
	r = c.vend.do("GET", "/v1/crm-campo/clientes/"+cli+"/sugestao-pedido?origem=parecidos", nil)
	expect(t, r, 200)
	oleo := itemDa(t, r.M(), "Óleo Sug")
	if oleo["origem"] != "parecidos" || !strings.Contains(oleo["motivo"].(string), "5 de 5") || r.M()["parecidos"] != float64(5) {
		t.Fatalf("parecidos: %s", r.Body)
	}

	// permissões: o vendedor só vê cliente da própria carteira; o gestor vê qualquer um; sem permissão de rotas, nada
	outro, _ := funcionarioComAcesso(t, h, c.x.admin, "Outro Sugestao", []string{"rotas.visitar"}, []string{c.x.lojaA})
	expect(t, outro.do("GET", "/v1/crm-campo/clientes/"+cli+"/sugestao-pedido", nil), 404)
	expect(t, c.soVer.do("GET", "/v1/crm-campo/clientes/"+cli+"/sugestao-pedido", nil), 200)
	expect(t, c.x.soA.do("GET", "/v1/crm-campo/clientes/"+cli+"/sugestao-pedido", nil), 403)
	expect(t, c.vend.do("GET", "/v1/crm-campo/clientes/"+uuid.NewString()+"/sugestao-pedido", nil), 404)
	// outra empresa não enxerga
	b := novoCenarioRotas(t, h, "CRM Sugestao B")
	expect(t, b.ger.do("GET", "/v1/crm-campo/clientes/"+cli+"/sugestao-pedido", nil), 404)
}

func TestCRMMetasRankingEComissaoPrevista(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Metas")
	colega, colegaID := funcionarioComAcesso(t, h, c.x.admin, "Colega Metas", []string{"rotas.visitar"}, []string{c.x.lojaA})
	gestor, _ := funcionarioComAcesso(t, h, c.x.admin, "Gestor Metas", []string{"rotas.ver", "rotas.editar", "vendas.metas.ver", "vendas.metas.editar", "vendas.comissoes.todos"}, []string{c.x.lojaA})
	semComissao, _ := funcionarioComAcesso(t, h, c.x.admin, "Gestor Sem Comissao", []string{"rotas.ver"}, []string{c.x.lojaA})
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE funcionarios SET comissao_pct = 5, comissao_liberacao = 'integral' WHERE id = ANY($1::uuid[])`, []string{c.vendID, colegaID}); err != nil {
		t.Fatal(err)
	}
	mes := diaRelogio(0)[:7]

	// só quem edita metas define; o vendedor não
	def := map[string]any{"mes": mes, "valor": "1000,00", "positivacao_pct": 50, "mix_linhas": 2, "clientes_novos": 1, "bonus_mix": "100,00", "bonus_meta": "200,00"}
	expect(t, c.vend.do("PUT", "/v1/crm-campo/metas/"+c.vendID, def), 403)
	expect(t, c.ger.do("PUT", "/v1/crm-campo/metas/"+c.vendID, def), 403)
	bad := map[string]any{"mes": "2026-13", "valor": "1000,00"}
	expect(t, gestor.do("PUT", "/v1/crm-campo/metas/"+c.vendID, bad), 422)
	expect(t, gestor.do("PUT", "/v1/crm-campo/metas/"+c.vendID, map[string]any{"mes": mes, "positivacao_pct": 101}), 422)
	expect(t, gestor.do("PUT", "/v1/crm-campo/metas/"+uuid.NewString(), def), 422)
	r := gestor.do("PUT", "/v1/crm-campo/metas/"+c.vendID, def)
	expect(t, r, 200)
	m := r.M()
	if m["valor"] != "1000.00" || m["positivacao_pct"] != float64(50) || m["bonus_meta"] != "200.00" {
		t.Fatalf("metas salvas: %s", r.Body)
	}
	expect(t, gestor.do("PUT", "/v1/crm-campo/metas/"+colegaID, map[string]any{"mes": mes, "valor": "2000,00"}), 200)
	// é a mesma meta de Vendas › Metas
	var metas []map[string]any
	gestor.do("GET", "/v1/metas-venda?mes="+mes, nil).JSON(&metas)
	achou := false
	for _, x := range metas {
		if x["vendedor_id"] == c.vendID && x["valor"] == "1000.00" {
			achou = true
		}
	}
	if !achou {
		t.Fatalf("a meta de valor não apareceu em Vendas › Metas: %v", metas)
	}

	// vendas do mês: o vendedor vende 600 a dois clientes (60% da meta); o colega, 500 (25%)
	it := c.produtos(t, "Item Metas")[0]
	c.vendaCampo(t, h, c.clientes[0], c.vendID, 901, 0, "400.00", it)
	c.vendaCampo(t, h, c.clientes[1], c.vendID, 902, 0, "200.00", it)
	c.vendaCampo(t, h, c.clientes[2], colegaID, 903, 0, "500.00", it)

	// o vendedor: os próprios números e a comissão prevista; dos colegas, só a posição e o percentual
	r = c.vend.do("GET", "/v1/crm-campo/metas", nil)
	expect(t, r, 200)
	var rk struct {
		Mes     string
		Gestor  bool
		Equipe  any
		Ranking []struct {
			Posicao   int
			Nome      string
			Voce      bool
			PctVendas *int `json:"pct_vendas"`
			Detalhe   map[string]any
		}
	}
	r.JSON(&rk)
	if rk.Gestor || rk.Equipe != nil || rk.Mes != mes || len(rk.Ranking) != 2 {
		t.Fatalf("ranking do vendedor: %s", r.Body)
	}
	eu, ele := rk.Ranking[0], rk.Ranking[1]
	if !eu.Voce || eu.Posicao != 1 || eu.PctVendas == nil || *eu.PctVendas != 60 || eu.Detalhe == nil {
		t.Fatalf("a linha do vendedor: %+v", eu)
	}
	if ele.Voce || ele.Posicao != 2 || ele.PctVendas == nil || *ele.PctVendas != 25 || ele.Detalhe != nil {
		t.Fatalf("o colega só mostra posição e percentual: %+v", ele)
	}
	if strings.Contains(string(r.Body), "500.00") || strings.Contains(string(r.Body), "2000.00") {
		t.Fatalf("o vendedor viu o valor do colega: %s", r.Body)
	}
	d := eu.Detalhe
	if d["valor"] != "600.00" || d["comissao_prevista"] != "30.00" || d["comissao_se_bater"] != "350.00" || d["carteira"] != float64(3) {
		t.Fatalf("detalhe do vendedor: %v", d)
	}
	pos := d["metas"].([]any)[1].(map[string]any) // positivação: 50% de 3 clientes = 2; 2 compraram
	if pos["tipo"] != "positivacao" || pos["meta"] != "2" || pos["realizado"] != "2" || pos["situacao"] != "atingida" {
		t.Fatalf("positivação: %v", pos)
	}
	// o colega vê a posição dele e a do outro sem valores
	r = colega.do("GET", "/v1/crm-campo/metas", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "600.00") {
		t.Fatalf("o colega viu o valor do vendedor: %s", r.Body)
	}
	// sem permissão de rotas: nada
	expect(t, c.x.soA.do("GET", "/v1/crm-campo/metas", nil), 403)
	expect(t, c.vend.do("GET", "/v1/crm-campo/metas?mes=xx", nil), 422)

	// o gestor vê tudo, e a equipe; sem «comissões de todos», sem a comissão dos outros
	r = gestor.do("GET", "/v1/crm-campo/metas", nil)
	expect(t, r, 200)
	r.JSON(&rk)
	if !rk.Gestor || rk.Equipe == nil || len(rk.Ranking) != 2 || rk.Ranking[0].Detalhe == nil || rk.Ranking[1].Detalhe == nil {
		t.Fatalf("ranking do gestor: %s", r.Body)
	}
	if rk.Ranking[1].Detalhe["comissao_prevista"] != "25.00" || rk.Equipe.(map[string]any)["realizado"] != "1100.00" {
		t.Fatalf("comissões do gestor: %s", r.Body)
	}
	r = semComissao.do("GET", "/v1/crm-campo/metas", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "comissao_prevista\":\"") {
		t.Fatalf("o gestor sem «comissões de todos» viu comissão: %s", r.Body)
	}

	// sugestão pelo histórico: uma venda de 1.000 entre os meses anteriores sugere 1.100
	c.vendaCampo(t, h, c.clientes[0], c.vendID, 904, 35, "1000.00", it)
	r = gestor.do("GET", "/v1/crm-campo/metas/"+c.vendID+"?mes="+mes, nil)
	expect(t, r, 200)
	sg := r.M()["sugestao"].(map[string]any)
	if sg["meses_base"] != float64(1) || sg["valor"] != "1100.00" {
		t.Fatalf("sugestão: %v", sg)
	}
	expect(t, c.vend.do("GET", "/v1/crm-campo/metas/"+c.vendID, nil), 403)

	// copiar para o mês seguinte (o que já existe fica como está)
	h0 := relogioFixo(t)
	prox := time.Date(h0.Year(), h0.Month()+1, 1, 12, 0, 0, 0, h0.Location()).Format("2006-01")
	r = gestor.do("POST", "/v1/crm-campo/metas/copiar", map[string]any{"de": mes, "para": prox})
	expect(t, r, 200)
	if r.M()["copiadas"] != float64(2) {
		t.Fatalf("copiadas: %s", r.Body)
	}
	r = gestor.do("GET", "/v1/crm-campo/metas/"+c.vendID+"?mes="+prox, nil)
	if r.M()["valor"] != "1000.00" || r.M()["bonus_mix"] != "100.00" {
		t.Fatalf("meta copiada: %s", r.Body)
	}
	expect(t, gestor.do("POST", "/v1/crm-campo/metas/copiar", map[string]any{"de": mes, "para": mes}), 422)
	// valor omitido mantém a meta de valor (as outras metas, omitidas, são limpas)
	expect(t, gestor.do("PUT", "/v1/crm-campo/metas/"+c.vendID, map[string]any{"mes": prox}), 200)
	if r = gestor.do("GET", "/v1/crm-campo/metas/"+c.vendID+"?mes="+prox, nil); r.M()["valor"] != "1000.00" || r.M()["positivacao_pct"] != nil {
		t.Fatalf("valor omitido deveria manter a meta de valor: %s", r.Body)
	}
	// o gestor só enxerga e mexe nas lojas dele: a meta do vendedor na loja B fica fora da leitura e da exclusão
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO metas_venda(id, tenant_id, loja_id, vendedor_id, mes, valor)
		SELECT gen_random_uuid(), tenant_id, $1, $2, ($3 || '-01')::date, 777 FROM lojas WHERE id = $1`, c.x.lojaB, c.vendID, prox); err != nil {
		t.Fatal(err)
	}
	if r = gestor.do("GET", "/v1/crm-campo/metas/"+c.vendID+"?mes="+prox, nil); r.M()["valor"] != "1000.00" {
		t.Fatalf("a meta da loja B não pode somar na leitura: %s", r.Body)
	}
	// limpar_valor (ou zero explícito) apaga, e audita
	expect(t, gestor.do("PUT", "/v1/crm-campo/metas/"+c.vendID, map[string]any{"mes": prox, "limpar_valor": true}), 200)
	if r = gestor.do("GET", "/v1/crm-campo/metas/"+c.vendID+"?mes="+prox, nil); r.M()["valor"] != nil {
		t.Fatalf("limpar_valor deveria apagar a meta de valor da loja A: %s", r.Body)
	}
	var restou, auditado int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM metas_venda WHERE vendedor_id = $1 AND loja_id = $2`, c.vendID, c.x.lojaB).Scan(&restou)
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade = 'meta_venda' AND acao = 'excluido' AND entidade_id = $1`, c.vendID).Scan(&auditado)
	if restou != 1 || auditado != 1 {
		t.Fatalf("a meta da loja B deveria ficar (%d) e a exclusão ser auditada (%d)", restou, auditado)
	}
	expect(t, gestor.do("PUT", "/v1/crm-campo/metas/"+c.vendID, map[string]any{"mes": prox, "valor": "0"}), 200)

	// outra empresa não vê nem mexe
	b := novoCenarioRotas(t, h, "CRM Metas B")
	expect(t, b.ger.do("GET", "/v1/crm-campo/metas/"+c.vendID, nil), 422)
	rb := b.ger.do("GET", "/v1/crm-campo/metas", nil)
	expect(t, rb, 200)
	if strings.Contains(string(rb.Body), "Colega Metas") || strings.Contains(string(rb.Body), c.vendID) {
		t.Fatalf("B viu o ranking da A: %s", rb.Body)
	}
}

func TestCRMPainelDoSupervisor(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Painel")
	c.ancora(t, c.clientes[0], pontoBase)
	c.ancora(t, c.clientes[1], pontoBase)
	c.ancora(t, c.clientes[2], aoNorte(pontoBase, 1500))
	c.montar(t, diaRelogio(0), c.clientes[0], c.clientes[1], c.clientes[2])
	perto, longe := aoNorte(pontoBase, 10), aoNorte(pontoBase, 900)
	// 1ª visita: check-in perto e check-out na hora (curta); 2ª: check-in longe (contestada), ainda em andamento; a 3ª fica pendente
	v1 := visitaIn(c.clientes[0], &perto, 10, map[string]any{"resultado": "em_andamento"})
	expect(t, c.vend.do("POST", "/v1/campo/visitas", v1), 200)
	expect(t, c.vend.do("POST", "/v1/campo/visitas/"+v1["id"].(string)+"/checkout", map[string]any{"checkout_em": time.Now().UTC().Format(time.RFC3339), "resultado": "sem_pedido", "motivo_sem_pedido": "Preço"}), 200)
	v2 := visitaIn(c.clientes[1], &longe, 10, map[string]any{"resultado": "em_andamento"})
	expect(t, c.vend.do("POST", "/v1/campo/visitas", v2), 200)
	c.vendaCampo(t, h, c.clientes[0], c.vendID, 950, 0, "300.00", c.produtos(t, "Item Painel")[0])

	r := c.ger.do("GET", "/v1/crm-campo/painel", nil)
	expect(t, r, 200)
	var p struct {
		Data       string
		Kpis       map[string]any
		Vendedores []struct {
			Vendedor   map[string]any
			Planejadas int
			Feitas     int
			EmVisita   *string `json:"em_visita"`
			Pedidos    int
		}
		Pontos      []map[string]any
		Alertas     []map[string]any
		Pedidos     []map[string]any
		Positivacao map[string]any
		Ranking     map[string]any
	}
	r.JSON(&p)
	if p.Data != diaRelogio(0) || p.Kpis["visitas_feitas"] != float64(1) || p.Kpis["visitas_planejadas"] != float64(3) || p.Kpis["em_andamento"] != float64(1) ||
		p.Kpis["contestadas"] != float64(1) || p.Kpis["curtas"] != float64(1) || p.Kpis["pedidos"] != float64(1) || p.Kpis["pedidos_valor"] != "300.00" {
		t.Fatalf("kpis: %s", r.Body)
	}
	if len(p.Vendedores) != 1 || p.Vendedores[0].Planejadas != 3 || p.Vendedores[0].Feitas != 1 || p.Vendedores[0].EmVisita == nil || p.Vendedores[0].Pedidos != 1 {
		t.Fatalf("vendedores: %s", r.Body)
	}
	estados := map[string]int{}
	for _, pt := range p.Pontos {
		estados[pt["estado"].(string)]++
	}
	if len(p.Pontos) != 3 || estados["feita"] != 1 || estados["contestada"] != 1 || estados["pendente"] != 1 {
		t.Fatalf("pontos: %v", p.Pontos)
	}
	tipos := map[string]bool{}
	for _, a := range p.Alertas {
		tipos[a["tipo"].(string)] = true
	}
	if !tipos["contestada"] || !tipos["curta"] || len(p.Alertas) != 2 || len(p.Pedidos) != 1 || p.Positivacao == nil || p.Ranking["mes"] == nil {
		t.Fatalf("alertas e pedidos: %s", r.Body)
	}

	// só quem vê as rotas abre o painel
	expect(t, c.soVer.do("GET", "/v1/crm-campo/painel", nil), 200)
	expect(t, c.vend.do("GET", "/v1/crm-campo/painel", nil), 403)
	expect(t, c.x.soA.do("GET", "/v1/crm-campo/painel", nil), 403)
	expect(t, c.ger.do("GET", "/v1/crm-campo/painel?data=2026-13-01", nil), 422)
	// outro dia, sem nada
	r = c.ger.do("GET", "/v1/crm-campo/painel?data="+c.dias(-40), nil)
	expect(t, r, 200)
	if r.M()["kpis"].(map[string]any)["visitas_feitas"] != float64(0) || len(r.M()["pontos"].([]any)) != 0 {
		t.Fatalf("dia sem visitas: %s", r.Body)
	}
	// outra empresa não vê nada da A
	b := novoCenarioRotas(t, h, "CRM Painel B")
	rb := b.ger.do("GET", "/v1/crm-campo/painel", nil)
	expect(t, rb, 200)
	if len(rb.M()["pontos"].([]any)) != 0 || len(rb.M()["alertas"].([]any)) != 0 || len(rb.M()["pedidos"].([]any)) != 0 {
		t.Fatalf("B viu o painel da A: %s", rb.Body)
	}
}

func TestCRMFase2MCP(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM F2 MCP")
	c.ancora(t, c.clientes[0], pontoBase)
	p := c.produtos(t, "Item MCP F2")
	c.venda(t, h, c.clientes[0], 960, 20, "20.00", p[0])
	c.venda(t, h, c.clientes[0], 961, 13, "20.00", p[0])
	c.venda(t, h, c.clientes[0], 962, 6, "20.00")
	perto := aoNorte(pontoBase, 10)
	expect(t, c.vend.do("POST", "/v1/campo/visitas", visitaIn(c.clientes[0], &perto, 10, map[string]any{"resultado": "em_andamento"})), 200)
	mes := diaRelogio(0)[:7]

	s := h.sessaoMCPNome(t, c.x.admin, "Agente CRM F2", "mcp:read", "mcp:write")
	ctx := context.Background()
	chama := func(nome string, args map[string]any) (string, bool) {
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		return textoMCP(res), res.IsError
	}
	txt, erro := chama("sugestao_pedido_cliente", map[string]any{"cliente_id": c.clientes[0]})
	if erro || !strings.Contains(txt, "Item MCP F2") || !strings.Contains(txt, "faltou") {
		t.Fatalf("sugestao_pedido_cliente: %v %s", erro, txt)
	}
	if _, erro = chama("sugestao_pedido_cliente", map[string]any{"cliente_id": "xx"}); !erro {
		t.Fatal("cliente inválido deveria falhar")
	}
	txt, erro = chama("definir_metas_vendedor", map[string]any{"vendedor_id": c.vendID, "mes": mes, "valor": "5000,00", "positivacao_pct": 80})
	// gravar metas é ação de risco médio: vai para a fila de aprovação e só a pessoa aprova (a mesma regra de «criar_meta_venda»)
	var pedido struct {
		Aguardando bool   `json:"aguardando_aprovacao"`
		PedidoID   string `json:"pedido_id"`
	}
	if err := json.Unmarshal([]byte(txt), &pedido); erro || err != nil || !pedido.Aguardando || pedido.PedidoID == "" {
		t.Fatalf("definir_metas_vendedor deveria esperar a aprovação: %v %s", erro, txt)
	}
	ap := c.x.admin.do("POST", "/v1/aprovacoes-mcp/"+pedido.PedidoID+"/aprovar", map[string]any{})
	expect(t, ap, 200)
	if !strings.Contains(string(ap.Body), "5000.00") {
		t.Fatalf("definir_metas_vendedor aprovada: %s", ap.Body)
	}
	txt, erro = chama("ver_metas_ranking", map[string]any{"mes": mes})
	if erro || !strings.Contains(txt, "Vendedor") && !strings.Contains(txt, c.vendID) {
		t.Fatalf("ver_metas_ranking: %v %s", erro, txt)
	}
	txt, erro = chama("painel_supervisor", map[string]any{})
	if erro || !strings.Contains(txt, "visitas_planejadas") {
		t.Fatalf("painel_supervisor: %v %s", erro, txt)
	}
	if strings.Contains(txt, fmt.Sprint(pontoBase.Lat)) {
		t.Fatalf("o painel pelo MCP não pode trazer coordenadas: %s", txt)
	}
	// a chave só de leitura não define metas
	s2 := h.sessaoMCPNome(t, c.x.admin, "Leitura CRM F2", "mcp:read")
	res, _ := s2.CallTool(ctx, &mcp.CallToolParams{Name: "definir_metas_vendedor", Arguments: map[string]any{"vendedor_id": c.vendID, "mes": mes, "valor": "1,00"}})
	if res == nil || !res.IsError {
		t.Fatal("a chave só de leitura definiu metas")
	}
}

func TestIsolamentoMetasCampo(t *testing.T) {
	h := setup(t)
	a := novoCenarioRotas(t, h, "CRM Metas Iso A")
	b := novoCenarioRotas(t, h, "CRM Metas Iso B")
	mes := diaRelogio(0)[:7]
	expect(t, a.x.admin.do("PUT", "/v1/crm-campo/metas/"+a.vendID, map[string]any{"mes": mes, "positivacao_pct": 70}), 200)
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM metas_campo`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("metas_campo sem empresa: %d %v", n, err)
	}
	// a empresa B não enxerga nem grava metas do vendedor da A
	expect(t, b.x.admin.do("PUT", "/v1/crm-campo/metas/"+a.vendID, map[string]any{"mes": mes, "positivacao_pct": 10}), 422)
	// e a FK composta amarra a meta à empresa do vendedor
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO metas_campo(tenant_id, vendedor_id, mes, positivacao_pct)
		SELECT t.id, $1, date_trunc('month', now())::date, 10 FROM tenants t WHERE t.id <> (SELECT tenant_id FROM funcionarios WHERE id = $1) LIMIT 1`, a.vendID); err == nil {
		t.Fatal("a meta de um vendedor da A foi gravada na empresa B")
	}
}
