package app_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestRelatorioVendasTotaisFiltrosCustosLojas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R02")
	v := montarVendas(t, x.admin)
	ctx := context.Background()
	// Dados de negócio conhecidos, sem depender de automações de estoque/financeiro.
	for _, loja := range []string{x.lojaA, x.lojaB} {
		_, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,frete,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',901,$2,'2026-11-08',20948.22,20938.22,10,gen_random_uuid()::text FROM lojas WHERE id=$1`, loja, v.sitVen["Concretizada"])
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.db.Sys.Exec(ctx, `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,custo_unit,valor_unit,subtotal) SELECT tenant_id,id,1,$2,'produto',1,12916.68,20938.22,20938.22 FROM pedidos WHERE loja_id=$1 AND numero_venda=901`, loja, v.arroz)
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.db.Sys.Exec(ctx, `INSERT INTO pedido_parcelas(tenant_id,pedido_id,numero,vencimento,valor,forma_id) SELECT tenant_id,id,1,'2026-11-08',20948.22,$2 FROM pedidos WHERE loja_id=$1 AND numero_venda=901`, loja, v.formaDinheiro)
		if err != nil {
			t.Fatal(err)
		}
	}
	u := usuarioComLojas(t, h, x.admin, "R02 Loja A", []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, []string{x.lojaA})
	path := "/v1/relatorios/vendas?loja_id=todas&de=2026-11-01&ate=2026-11-30"
	r := gerarRel(t, u, path)
	if r.Total != 1 || len(r.Cartoes) != 1 || r.Cartoes[0]["valor"] != "20948.22" {
		t.Fatalf("restrito: %+v", r)
	}
	lista := x.admin.do("GET", "/v1/vendas?de=2026-11-01&ate=2026-11-30", nil)
	expect(t, lista, 200)
	if lista.M()["soma"] != r.Cartoes[0]["valor"] {
		t.Fatalf("soma difere da lista: %s", lista.Body)
	}
	for _, formato := range []string{"csv", "xlsx"} {
		res := u.do("GET", "/v1/relatorios/vendas/exportar?formato="+formato+"&loja_id=todas&de=2026-11-01&ate=2026-11-30", nil)
		expect(t, res, 200)
		if formato == "xlsx" {
			f, err := excelize.OpenReader(bytes.NewReader(res.Body))
			if err != nil {
				t.Fatal(err)
			}
			rows, err := f.GetRows(f.GetSheetName(0))
			f.Close()
			if err != nil || len(rows) != 2 {
				t.Fatalf("xlsx: %v %v", rows, err)
			}
		} else if strings.Count(string(res.Body), "Consumidor") != 1 {
			t.Fatalf("csv: %s", res.Body)
		}
	}
	expect(t, u.do("GET", path+"&colunas=custo", nil), 422)
	if len(r.Pagamentos) != 1 || r.Pagamentos[0]["valor"] != "20948.22" {
		t.Fatalf("pagamentos: %+v", r.Pagamentos)
	}
	for _, filtro := range []string{"item_id=" + v.arroz, "forma_id=" + v.formaDinheiro, "situacao_id=" + v.sitVen["Concretizada"], "tipo=produto"} {
		if gerarRel(t, u, path+"&"+filtro).Total != 1 {
			t.Fatalf("filtro %s", filtro)
		}
	}
	if gerarRel(t, u, path+"&tipo=servico").Total != 0 {
		t.Fatal("filtro tipo")
	}
	expect(t, u.do("GET", strings.Replace(path, "loja_id=todas", "loja_id="+x.lojaB, 1), nil), 403)
	expect(t, x.admin.do("GET", strings.Replace(path, "loja_id=todas", "loja_id=00000000-0000-0000-0000-000000000001", 1), nil), 422)
	r = gerarRel(t, x.admin, path)
	if r.Total != 2 || r.Cartoes[2]["detalhe"] != "Markup 62,18% · Margem 38,34%" {
		t.Fatalf("totais: %+v", r)
	}
	for _, id := range []string{"cliente_id", "vendedor_id", "situacao_id", "item_id", "servico_id", "forma_id", "canal_id", "transportadora_id", "centro_custo_id"} {
		expect(t, x.admin.do("GET", path+"&"+id+"=00000000-0000-0000-0000-000000000001", nil), 422)
	}
	r = gerarRel(t, u, path+"&considerar_frete=nao")
	if r.Cartoes[0]["valor"] != "20938.22" {
		t.Fatalf("frete: %+v", r)
	}
	outro, _ := h.empresa("R02 outra empresa")
	if gerarRel(t, outro, path).Total != 0 {
		t.Fatal("vazou empresa")
	}
	_, err := h.db.Sys.Exec(ctx, `WITH d AS (INSERT INTO devolucoes(id,tenant_id,loja_id,codigo,pedido_id,tipo,destino,valor) SELECT gen_random_uuid(),tenant_id,loja_id,1,id,'devolucao','estorno',100 FROM pedidos WHERE loja_id=$1 AND numero_venda=901 RETURNING *) INSERT INTO devolucao_itens(tenant_id,devolucao_id,ordem,pedido_ordem,item_id,quantidade,valor) SELECT tenant_id,id,1,1,$2,0.001,100 FROM d`, x.lojaA, v.arroz)
	if err != nil {
		t.Fatal(err)
	}
	r = gerarRel(t, u, path+"&considerar_devolucoes=sim")
	if r.Cartoes[0]["valor"] != "20848.22" {
		t.Fatalf("devolucoes: %+v", r)
	}
	if corpo := strings.ToLower(string(u.do("GET", path, nil).Body)); strings.Contains(corpo, "margem") || strings.Contains(corpo, "markup") {
		t.Fatal("vazou custo")
	}
	// Sem parcelas e parcela sem forma pertencem ao mesmo grupo, sem duplicá-lo.
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token) SELECT gen_random_uuid(),tenant_id,id,'venda',n.numero,$2,'2026-11-08',10,10,gen_random_uuid()::text FROM lojas CROSS JOIN (VALUES(902),(903))n(numero) WHERE id=$1`, x.lojaA, v.sitVen["Concretizada"])
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO pedido_parcelas(tenant_id,pedido_id,numero,vencimento,valor) SELECT tenant_id,id,1,'2026-11-08',10 FROM pedidos WHERE loja_id=$1 AND numero_venda=903`, x.lojaA)
	if err != nil {
		t.Fatal(err)
	}
	r = gerarRel(t, u, path)
	if len(r.Pagamentos) != 2 {
		t.Fatalf("grupos duplicados: %+v", r.Pagamentos)
	}
	for _, p := range r.Pagamentos {
		if p["rotulo"] == "Não informado" && p["valor"] != "20.00" {
			t.Fatalf("sem forma: %+v", p)
		}
	}

}

// Só produto sem custo acende o aviso; serviço com custo zero não (a referência não tem custo de serviço).
func TestRelatorioVendasAvisoSemCustoSoProdutos(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R02C")
	v := montarVendas(t, x.admin)
	ctx := context.Background()
	path := "/v1/relatorios/vendas?loja_id=" + x.lojaA + "&de=2019-05-05&ate=2019-05-05"
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,total_servicos,frete,token) SELECT gen_random_uuid(),tenant_id,id,'venda',911,$2,'2019-05-05',260,10,250,0,gen_random_uuid()::text FROM lojas WHERE id=$1`, x.lojaA, v.sitVen["Concretizada"])
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,custo_unit,valor_unit,subtotal) SELECT tenant_id,id,1,$2,'produto',1,5,10,10 FROM pedidos WHERE loja_id=$1 AND numero_venda=911`, x.lojaA, v.arroz)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,custo_unit,valor_unit,subtotal) SELECT tenant_id,id,2,$2,'servico',1,0,250,250 FROM pedidos WHERE loja_id=$1 AND numero_venda=911`, x.lojaA, v.servico)
	if err != nil {
		t.Fatal(err)
	}
	r := gerarRel(t, x.admin, path)
	if r.Total != 1 || len(r.Cartoes) != 3 {
		t.Fatalf("venda misturada: %+v", r)
	}
	if strings.Contains(detalhe(r, 1), "sem custo") || strings.Contains(detalhe(r, 2), "sem custo") {
		t.Fatalf("serviço com custo zero acendeu o aviso: %+v", r.Cartoes)
	}
	// Controle: produto com custo zero continua avisando.
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,frete,token) SELECT gen_random_uuid(),tenant_id,id,'venda',912,$2,'2019-05-05',10,10,0,gen_random_uuid()::text FROM lojas WHERE id=$1`, x.lojaA, v.sitVen["Concretizada"])
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,custo_unit,valor_unit,subtotal) SELECT tenant_id,id,1,$2,'produto',1,0,10,10 FROM pedidos WHERE loja_id=$1 AND numero_venda=912`, x.lojaA, v.arroz)
	if err != nil {
		t.Fatal(err)
	}
	r = gerarRel(t, x.admin, path)
	if !strings.Contains(detalhe(r, 1), "Há itens sem custo") {
		t.Fatalf("produto sem custo não avisou: %+v", r.Cartoes)
	}
	r = gerarRel(t, x.admin, path+"&colunas=numero,markup,margem_venda&sort=markup&order=desc")
	linhas := r.mapas()
	if len(linhas) != 2 || linhas[0]["numero"] != "911" || linhas[1]["numero"] != "912" || linhas[1]["markup"] != "" || linhas[1]["margem_venda"] != "" {
		t.Fatalf("percentuais por venda: %+v", linhas)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pedido_itens SET custo_unit=0 WHERE pedido_id IN (SELECT id FROM pedidos WHERE loja_id=$1 AND numero_venda=911)`, x.lojaA); err != nil {
		t.Fatal(err)
	}
	r = gerarRel(t, x.admin, path)
	if got := detalhe(r, 2); got != "Markup — · Margem — · Há itens sem custo" {
		t.Fatalf("lucro no relatório: %s", got)
	}
	kpi := painelDados(t, x.admin, map[string]any{"de": "2019-05-05", "ate": "2019-05-05", "lojas": []string{x.lojaA}, "widgets": []any{widget("lucro", "kpi_lucro")}})["lucro"]
	if valorDe(t, kpi, "detalhe") != "Markup — · Margem —" || kpi.Dados["markup_pct"] != nil || kpi.Dados["margem_venda_pct"] != nil {
		t.Fatalf("percentuais no painel: %+v", kpi)
	}
}

func detalhe(r relResp, i int) string {
	s, _ := r.Cartoes[i]["detalhe"].(string)
	return s
}
