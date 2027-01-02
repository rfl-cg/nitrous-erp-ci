package app_test

import (
	"context"
	"encoding/json"
	"github.com/shopspring/decimal"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// LX-02: alíquotas da loja, relatório "Sobra por pedido" e "Conta da venda".

type contaVendaResp struct {
	Numero int64    `json:"numero"`
	Selos  []string `json:"selos"`
	Aviso  string   `json:"aviso"`
	Etapas []struct {
		ID, Valor, Pct string
	} `json:"etapas"`
	Aliquotas []struct{ Nome, Percentual, Base, Valor string } `json:"aliquotas"`
	Formas    []struct {
		Forma, Valor string
		Parcelas     int
	} `json:"formas"`
	Itens []struct {
		Ordem                                                  int
		Nome, Receita, Custo, Impostos, Comissao, Taxas, Sobra string
		MinimoSemPrej                                          string   `json:"minimo_sem_prejuizo"`
		Selos                                                  []string `json:"selos"`
	} `json:"itens"`
}

func lerConta(t *testing.T, c *client, id string) (contaVendaResp, map[string]any) {
	t.Helper()
	r := c.do("GET", "/v1/vendas/"+id+"/conta", nil)
	expect(t, r, 200)
	var out contaVendaResp
	r.JSON(&out)
	var m map[string]any
	r.JSON(&m)
	return out, m
}

func TestSobraPorPedidoEContaDaVenda(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "LX02")
	v := montarVendas(t, x.admin)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	forma := formasPorTipo(t, x.admin)

	// Alíquotas da loja A: ICMS 10% sobre o preço; PIS/COFINS 5% só sobre o valor agregado (preço menos custo).
	al := map[string]any{"itens": []map[string]any{{"nome": "ICMS", "percentual": "10", "base": "preco"}, {"nome": "PIS/COFINS", "percentual": "5", "base": "agregado"}}}
	for _, ruim := range []map[string]any{
		{"itens": []map[string]any{{"nome": "A", "percentual": "61"}}},
		{"itens": []map[string]any{{"nome": "A", "percentual": "50"}, {"nome": "B", "percentual": "40"}}},
		{"itens": []map[string]any{{"nome": "", "percentual": "5"}}},
		{"itens": []map[string]any{{"nome": "A", "percentual": "-1"}}},
		{"itens": []map[string]any{{"nome": "A", "percentual": "1", "base": "xis"}}},
		{"itens": []map[string]any{{"nome": "1", "percentual": "1"}, {"nome": "2", "percentual": "1"}, {"nome": "3", "percentual": "1"}, {"nome": "4", "percentual": "1"}, {"nome": "5", "percentual": "1"}, {"nome": "6", "percentual": "1"}, {"nome": "7", "percentual": "1"}}},
	} {
		if r := x.admin.do("PUT", "/v1/lojas/"+x.lojaA+"/aliquotas", ruim); r.Status != 422 {
			t.Fatalf("alíquota inválida devia dar 422: %d %s", r.Status, r.Body)
		}
	}
	expect(t, x.admin.do("PUT", "/v1/lojas/"+x.lojaA+"/aliquotas", al), 200)
	var got struct {
		Itens []map[string]string `json:"itens"`
		Total string              `json:"total"`
	}
	r := x.admin.do("GET", "/v1/lojas/"+x.lojaA+"/aliquotas", nil)
	expect(t, r, 200)
	r.JSON(&got)
	if len(got.Itens) != 2 || got.Total != "15.00" || got.Itens[1]["base"] != "agregado" {
		t.Fatalf("alíquotas: %+v", got)
	}
	// Histórico com antes e depois.
	var antes, depois int
	if err := h.db.Sys.QueryRow(ctx, `SELECT coalesce(jsonb_array_length(dados->'antes'),0), jsonb_array_length(dados->'depois') FROM audit_log WHERE entidade='loja' AND entidade_id=$1 AND acao='aliquotas_alteradas'`, x.lojaA).Scan(&antes, &depois); err != nil || antes != 0 || depois != 2 {
		t.Fatalf("auditoria: %v %d %d", err, antes, depois)
	}

	// Taxas da forma Pix: 2% da operadora + R$ 1,00 por parcela.
	exec(`UPDATE formas_pagamento SET taxa_operadora=2, taxa_banco=1 WHERE id=$1`, forma["pix"])
	exec(`UPDATE itens SET comissao_pct=5, custo=15 WHERE id=$1`, v.arroz)
	exec(`UPDATE itens SET custo=0 WHERE id=$1`, v.copo)

	mk := func(num int, total, tp, ts, frete, data string) {
		exec(`INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,cliente_id,data_venda,total,total_produtos,total_servicos,frete,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',$2,$3,$4,$5::date,$6::numeric,$7::numeric,$8::numeric,$9::numeric,gen_random_uuid()::text FROM lojas WHERE id=$1`, x.lojaA, num, v.sitVen["Concretizada"], v.cliente, data, total, tp, ts, frete)
	}
	linha := func(num, ordem int, item, tipo, qtd, valor, sub, custo string) {
		exec(`INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,valor_unit,subtotal,custo_unit)
 SELECT tenant_id,id,$3,$4,$5,$6::numeric,$7::numeric,$8::numeric,$9::numeric FROM pedidos WHERE loja_id=$1 AND numero_venda=$2`, x.lojaA, num, ordem, item, tipo, qtd, valor, sub, custo)
	}
	// 901: arroz 3×10 (custo 4) + serviço 30; frete 10; total 70. Receita 60 (sem o frete); custo 12; ICMS 6,00; PIS/COFINS
	// 5% de (18 + 30) = 2,40; comissão 5% de 30 = 1,50; taxas 2% de 70 + 1 = 2,40; sobra 35,70.
	mk(901, "70", "30", "30", "10", "2026-11-08")
	linha(901, 1, v.arroz, "produto", "3", "10", "30", "4")
	linha(901, 2, v.servico, "servico", "1", "30", "30", "0")
	exec(`INSERT INTO pedido_parcelas(tenant_id,pedido_id,numero,vencimento,valor,forma_id) SELECT tenant_id,id,1,'2026-11-20',70,$2 FROM pedidos WHERE loja_id=$1 AND numero_venda=901`, x.lojaA, forma["pix"])
	// 902: arroz 2×10 sem custo na venda: usa o do cadastro (15) = 30 e marca "custo estimado". Prejuízo: 20 - 30 - 2 - 1.
	mk(902, "20", "20", "0", "0", "2026-11-09")
	linha(902, 1, v.arroz, "produto", "2", "10", "20", "0")
	// 903: copo sem nenhum custo → "sem custo". Receita 10; ICMS 1 + PIS/COFINS 0,50; sobra 8,50.
	mk(903, "10", "10", "0", "0", "2026-11-10")
	linha(903, 1, v.copo, "produto", "1", "10", "10", "0")

	base := "?loja_id=" + x.lojaA + "&de=2026-11-01&ate=2026-11-30"
	rel := gerarRel(t, x.admin, "/v1/relatorios/sobra"+base+"&sort=numero&order=asc")
	m := rel.mapas()
	if rel.Total != 3 || len(m) != 3 {
		t.Fatalf("sobra: %+v", rel)
	}
	conferir := func(l map[string]string, receita, custo, imp, com, taxas, sobra, margem, alerta string) {
		t.Helper()
		if l["receita"] != receita || l["custo"] != custo || l["impostos"] != imp || l["comissao"] != com || l["taxas"] != taxas || l["sobra"] != sobra || l["margem"] != margem || l["alerta"] != alerta {
			t.Fatalf("linha %s: %+v", l["numero"], l)
		}
	}
	conferir(m[0], "60.00", "12.00", "8.40", "1.50", "2.40", "35.70", "59.50", "")
	conferir(m[1], "20.00", "30.00", "2.00", "1.00", "0.00", "-13.00", "-65.00", "Prejuízo · Custo estimado")
	conferir(m[2], "10.00", "0.00", "1.50", "0.00", "0.00", "8.50", "85.00", "Sem custo")
	if c := cartao(rel, "Margem"); c["valor"] != "31.20" || !strings.Contains(c["detalhe"].(string), "1 com prejuízo") {
		t.Fatalf("cartão sobra: %+v", rel.Cartoes)
	}
	if c := cartao(rel, "Receita"); c["valor"] != "90.00" {
		t.Fatalf("cartão receita: %+v", rel.Cartoes)
	}
	// Filtro de resultado e ordenação por sobra.
	if f := gerarRel(t, x.admin, "/v1/relatorios/sobra"+base+"&resultado=prejuizo"); f.Total != 1 || f.mapas()[0]["numero"] != "902" {
		t.Fatalf("prejuízo: %+v", f)
	}
	if f := gerarRel(t, x.admin, "/v1/relatorios/sobra"+base+"&resultado=sem_custo"); f.Total != 1 || f.mapas()[0]["numero"] != "903" {
		t.Fatalf("sem custo: %+v", f)
	}
	if f := gerarRel(t, x.admin, "/v1/relatorios/sobra"+base+"&sort=sobra&order=desc"); f.mapas()[0]["numero"] != "901" {
		t.Fatalf("ordem: %+v", f.mapas())
	}
	expect(t, x.admin.do("GET", "/v1/relatorios/sobra/exportar"+base+"&formato=csv", nil), 200)

	// Conta da venda: os mesmos totais da linha do relatório, mais a cascata, as alíquotas, as formas e os itens.
	var id901, id902 string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM pedidos WHERE loja_id=$1 AND numero_venda=901`, x.lojaA).Scan(&id901)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM pedidos WHERE loja_id=$1 AND numero_venda=902`, x.lojaA).Scan(&id902)
	c, raw := lerConta(t, x.admin, id901)
	if raw["receita"] != "60.00" || raw["custo"] != "12.00" || raw["impostos"] != "8.40" || raw["comissao"] != "1.50" || raw["taxas"] != "2.40" || raw["sobra"] != "35.70" || raw["margem"] != "59.50" || raw["frete"] != "10.00" {
		t.Fatalf("conta 901: %+v", raw)
	}
	if len(c.Etapas) != 6 || c.Etapas[5].ID != "sobra" || c.Etapas[5].Valor != "35.70" || c.Etapas[1].Pct != "20.00" {
		t.Fatalf("cascata: %+v", c.Etapas)
	}
	if det, _ := raw["etapas"].([]any)[4].(map[string]any)["detalhe"].(string); !strings.Contains(det, "inclui o frete cobrado") {
		t.Fatalf("detalhe das taxas deve avisar do frete: %q", det)
	}
	if len(c.Aliquotas) != 2 || c.Aliquotas[0].Valor != "6.00" || c.Aliquotas[1].Valor != "2.40" || len(c.Formas) != 1 || c.Formas[0].Valor != "2.40" {
		t.Fatalf("alíquotas e formas: %+v %+v", c.Aliquotas, c.Formas)
	}
	// Os itens fecham exatamente com o total da venda.
	soma := map[string]float64{}
	for _, it := range c.Itens {
		for k, s := range map[string]string{"receita": it.Receita, "custo": it.Custo, "imp": it.Impostos, "com": it.Comissao, "tax": it.Taxas, "sobra": it.Sobra} {
			var f float64
			json.Unmarshal([]byte(s), &f)
			soma[k] += f
		}
	}
	if soma["receita"] != 60 || soma["custo"] != 12 || soma["imp"] != 8.4 || soma["com"] != 1.5 || soma["tax"] != 2.4 || soma["sobra"] < 35.699 || soma["sobra"] > 35.701 {
		t.Fatalf("itens não fecham: %+v %+v", soma, c.Itens)
	}
	// Mínimo sem prejuízo do arroz: custo 4 × (1 - 0,05) / (1 - 0,10 - 0,05 - 0,05) = 4,75.
	if len(c.Itens) != 2 || c.Itens[0].MinimoSemPrej != "4.75" {
		t.Fatalf("mínimo: %+v", c.Itens)
	}
	if c2, _ := lerConta(t, x.admin, id902); len(c2.Selos) != 2 || c2.Selos[0] != "prejuizo" || c2.Selos[1] != "custo_estimado" {
		t.Fatalf("selos 902: %+v", c2.Selos)
	}
	// Devolução de 1 arroz da 901 (valor 10): receita, custo e comissão caem na parte devolvida.
	exec(`WITH d AS (INSERT INTO devolucoes(id,tenant_id,loja_id,codigo,pedido_id,tipo,destino,valor) SELECT gen_random_uuid(),tenant_id,loja_id,1,id,'devolucao','estorno',10 FROM pedidos WHERE id=$1 RETURNING *)
 INSERT INTO devolucao_itens(tenant_id,devolucao_id,ordem,pedido_ordem,item_id,quantidade,valor) SELECT tenant_id,id,1,1,$2,1,10 FROM d`, id901, v.arroz)
	if _, raw := lerConta(t, x.admin, id901); raw["receita"] != "50.00" || raw["custo"] != "8.00" || raw["comissao"] != "1.00" {
		t.Fatalf("com devolução: %+v", raw)
	}

	// Permissões: sem relatorios.custos.ver, nada (relatório, catálogo e conta); alíquotas só config.lojas edita.
	sem := usuarioComLojas(t, h, x.admin, "LX02 Sem Custo", []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, []string{x.lojaA})
	expect(t, sem.do("GET", "/v1/relatorios/sobra"+base, nil), 403)
	expect(t, sem.do("GET", "/v1/vendas/"+id901+"/conta", nil), 403)
	expect(t, sem.do("GET", "/v1/lojas/"+x.lojaA+"/aliquotas", nil), 403)
	if b := sem.do("GET", "/v1/relatorios", nil); strings.Contains(string(b.Body), `"id":"sobra"`) {
		t.Fatal("catálogo mostra a sobra a quem não vê custos")
	}
	ver := usuarioComLojas(t, h, x.admin, "LX02 Ver Custo", []string{"relatorios.vendas.ver", "vendas.vendas.ver", "relatorios.custos.ver"}, []string{x.lojaA})
	expect(t, ver.do("GET", "/v1/vendas/"+id901+"/conta", nil), 200)
	expect(t, ver.do("GET", "/v1/lojas/"+x.lojaA+"/aliquotas", nil), 200)
	expect(t, ver.do("PUT", "/v1/lojas/"+x.lojaA+"/aliquotas", al), 403)
	// Loja sem acesso: 403; orçamento ou venda inexistente: 404.
	expect(t, ver.do("GET", "/v1/lojas/"+x.lojaB+"/aliquotas", nil), 403)
	expect(t, x.admin.do("GET", "/v1/vendas/00000000-0000-0000-0000-000000000000/conta", nil), 404)
	// Venda 920 na loja B: entra no relatório do admin, mas o usuário "ver" só tem a loja A.
	exec(`INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,cliente_id,data_venda,total,total_produtos,total_servicos,frete,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',920,$2,$3,'2026-11-09',10,10,0,0,gen_random_uuid()::text FROM lojas WHERE id=$1`, x.lojaB, v.sitVen["Concretizada"], v.cliente)
	exec(`INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,valor_unit,subtotal,custo_unit)
 SELECT tenant_id,id,1,$2,'produto',1,10,10,3 FROM pedidos WHERE loja_id=$1 AND numero_venda=920`, x.lojaB, v.copo)
	var id920 string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM pedidos WHERE loja_id=$1 AND numero_venda=920`, x.lojaB).Scan(&id920)
	if rb := gerarRel(t, x.admin, "/v1/relatorios/sobra?loja_id="+x.lojaB+"&de=2026-11-01&ate=2026-11-30"); rb.Total != 1 {
		t.Fatalf("a venda da loja B devia entrar no relatório do admin: %+v", rb)
	}
	expect(t, ver.do("GET", "/v1/vendas/"+id920+"/conta", nil), 403)
	soA := gerarRel(t, ver, "/v1/relatorios/sobra?de=2026-11-01&ate=2026-11-30")
	if soA.Total != 3 {
		t.Fatalf("o relatório de quem só vê a loja A devia ter só as vendas 901 a 903: %+v", soA.mapas())
	}
	for _, l := range soA.mapas() {
		if l["numero"] == "920" {
			t.Fatalf("o relatório de quem só vê a loja A trouxe a venda da loja B: %+v", l)
		}
	}

	// MCP: a chave mcp:read não inclui relatorios.custos.ver, então o agente não recebe a conta (erro, sem números).
	s := h.sessaoMCP(t, x.admin)
	pm, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "conta_da_venda", Arguments: map[string]any{"pedido_id": id901}})
	if err != nil || !pm.IsError || strings.Contains(textoMCP(pm), "35.70") {
		t.Fatalf("MCP sem custos devia recusar: %v %v", err, textoMCP(pm))
	}
}

func TestIsolamentoAliquotasLoja(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Aliquotas A")
	b, _ := h.empresa("Aliquotas B")
	var meA map[string]any
	a.do("GET", "/v1/auth/me", nil).JSON(&meA)
	lojaA := meA["loja_atual"].(map[string]any)["id"].(string)
	expect(t, a.do("PUT", "/v1/lojas/"+lojaA+"/aliquotas", map[string]any{"itens": []map[string]any{{"nome": "ICMS", "percentual": "10"}}}), 200)
	expect(t, b.do("GET", "/v1/lojas/"+lojaA+"/aliquotas", nil), 404)
	expect(t, b.do("PUT", "/v1/lojas/"+lojaA+"/aliquotas", map[string]any{"itens": []map[string]any{{"nome": "X", "percentual": "1"}}}), 404)
	ctx := context.Background()
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Aliquotas B'`).Scan(&tenantB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO loja_aliquotas (tenant_id, loja_id, ordem, nome, percentual) VALUES ($1, $2, 2, 'X', 1)`, tenantB, lojaA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM loja_aliquotas`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou em loja_aliquotas: %d %v", n, err)
	}
}

// Desconto de cabeçalho com devolução parcial em várias linhas: relatório e conta fecham centavo a centavo, e uma
// venda em situação que não lança financeiro mostra o aviso (ela não entra no relatório).
func TestSobraDescontoDevolucaoParcialEAviso(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "LX02 Desc")
	v := montarVendas(t, x.admin)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	expect(t, x.admin.do("PUT", "/v1/lojas/"+x.lojaA+"/aliquotas", map[string]any{"itens": []map[string]any{{"nome": "ICMS", "percentual": "10"}, {"nome": "PIS/COFINS", "percentual": "5", "base": "agregado"}}}), 200)
	exec(`UPDATE itens SET comissao_pct=5 WHERE id=$1`, v.arroz)
	mk := func(num int, sit, total, tp, ts string) {
		exec(`INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,cliente_id,data_venda,total,total_produtos,total_servicos,frete,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',$2,$3,$4,'2026-11-08',$5::numeric,$6::numeric,$7::numeric,0,gen_random_uuid()::text FROM lojas WHERE id=$1`, x.lojaA, num, sit, v.cliente, total, tp, ts)
	}
	linha := func(num, ordem int, item, tipo, qtd, valor, sub, custo string) {
		exec(`INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,valor_unit,subtotal,custo_unit)
 SELECT tenant_id,id,$3,$4,$5,$6::numeric,$7::numeric,$8::numeric,$9::numeric FROM pedidos WHERE loja_id=$1 AND numero_venda=$2`, x.lojaA, num, ordem, item, tipo, qtd, valor, sub, custo)
	}
	// 910: arroz 3×10 (custo 4), serviço 30, copo 2×10 (custo 3); bruto 80 e total 70 (desconto de cabeçalho 10, fator 0,875).
	mk(910, v.sitVen["Concretizada"], "70", "50", "30")
	linha(910, 1, v.arroz, "produto", "3", "10", "30", "4")
	linha(910, 2, v.servico, "servico", "1", "30", "30", "0")
	linha(910, 3, v.copo, "produto", "2", "10", "20", "3")
	// Devolve 1 arroz e 1 copo (8,75 cada, já com o desconto).
	exec(`WITH d AS (INSERT INTO devolucoes(id,tenant_id,loja_id,codigo,pedido_id,tipo,destino,valor) SELECT gen_random_uuid(),tenant_id,loja_id,1,id,'devolucao','estorno',17.5 FROM pedidos WHERE loja_id=$1 AND numero_venda=910 RETURNING *),
 a AS (INSERT INTO devolucao_itens(tenant_id,devolucao_id,ordem,pedido_ordem,item_id,quantidade,valor) SELECT tenant_id,id,1,1,$2,1,8.75 FROM d)
 INSERT INTO devolucao_itens(tenant_id,devolucao_id,ordem,pedido_ordem,item_id,quantidade,valor) SELECT tenant_id,id,2,3,$3,1,8.75 FROM d`, x.lojaA, v.arroz, v.copo)
	// 911: situação que não lança financeiro.
	var semFin string
	if err := h.db.Sys.QueryRow(ctx, `SELECT s.id::text FROM situacoes_pedido s JOIN lojas l ON l.tenant_id=s.tenant_id WHERE l.id=$1 AND s.etapa='venda' AND NOT s.lanca_financeiro LIMIT 1`, x.lojaA).Scan(&semFin); err != nil {
		t.Fatal(err)
	}
	mk(911, semFin, "10", "10", "0")
	linha(911, 1, v.copo, "produto", "1", "10", "10", "3")

	base := "?loja_id=" + x.lojaA + "&de=2026-11-01&ate=2026-11-30"
	rel := gerarRel(t, x.admin, "/v1/relatorios/sobra"+base)
	m := rel.mapas()
	if rel.Total != 1 || len(m) != 1 || m[0]["numero"] != "910" {
		t.Fatalf("a venda sem financeiro não deve entrar no relatório: %+v", m)
	}
	// receita 52,50; custo 2×4 + 1×3 = 11; ICMS 5,25 + PIS 5% de (9,50+26,25+5,75=41,50) = 2,08; comissão 5% de 17,50 = 0,88.
	l := m[0]
	if l["receita"] != "52.50" || l["custo"] != "11.00" || l["impostos"] != "7.33" || l["comissao"] != "0.88" || l["taxas"] != "0.00" || l["sobra"] != "33.29" || l["margem"] != "63.41" {
		t.Fatalf("relatório: %+v", l)
	}
	var id910, id911 string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM pedidos WHERE loja_id=$1 AND numero_venda=910`, x.lojaA).Scan(&id910)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM pedidos WHERE loja_id=$1 AND numero_venda=911`, x.lojaA).Scan(&id911)
	c, raw := lerConta(t, x.admin, id910)
	for campo, rel := range map[string]string{"receita": "receita", "custo": "custo", "impostos": "impostos", "comissao": "comissao", "taxas": "taxas", "sobra": "sobra", "margem": "margem"} {
		if raw[campo] != l[rel] {
			t.Fatalf("conta e relatório diferem em %s: %v x %v", campo, raw[campo], l[rel])
		}
	}
	if raw["aviso"] != nil {
		t.Fatalf("venda que lança financeiro não deve ter aviso: %v", raw["aviso"])
	}
	// Os itens somam exatamente os totais, em centavos.
	soma := map[string]decimal.Decimal{}
	for _, it := range c.Itens {
		for k, s := range map[string]string{"receita": it.Receita, "custo": it.Custo, "imp": it.Impostos, "com": it.Comissao, "sobra": it.Sobra} {
			d, _ := decimal.NewFromString(s)
			soma[k] = soma[k].Add(d)
		}
	}
	for k, esperado := range map[string]string{"receita": "52.50", "custo": "11.00", "imp": "7.33", "com": "0.88", "sobra": "33.29"} {
		if soma[k].StringFixed(2) != esperado {
			t.Fatalf("itens somam %s = %s, esperado %s: %+v", k, soma[k], esperado, c.Itens)
		}
	}
	// A venda fora do relatório continua com Conta, mas avisa.
	_, raw2 := lerConta(t, x.admin, id911)
	if a, _ := raw2["aviso"].(string); !strings.Contains(a, "não entra no relatório Margem por pedido") {
		t.Fatalf("faltou o aviso: %v", raw2["aviso"])
	}
}
