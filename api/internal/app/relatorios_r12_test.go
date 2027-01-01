package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// linhasCSV conta as linhas do arquivo, cabeçalho incluído.
func linhasCSV(r resp) int {
	return len(strings.Split(strings.TrimSpace(string(r.Body)), "\n"))
}

func TestRelatorioR12(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R12")
	v := montarVendas(t, x.admin)
	ctx := context.Background()
	for _, loja := range []string{x.lojaA, x.lojaB} {
		_, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,numero_orcamento,situacao_venda_id,situacao_orcamento_id,data_venda,data_orcamento,total,total_produtos,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',901,901,$2,$3,'2026-11-08','2026-11-01',100,100,gen_random_uuid()::text FROM lojas WHERE id=$1`, loja, v.sitVen["Concretizada"], v.sitOrc["Concretizado"])
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.db.Sys.Exec(ctx, `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,custo_unit,valor_unit,subtotal) SELECT tenant_id,id,1,$2,'produto',10,4,10,100 FROM pedidos WHERE loja_id=$1 AND numero_venda=901`, loja, v.arroz)
		if err != nil {
			t.Fatal(err)
		}
		for n, dest := range []string{"estorno", "vale"} {
			tipo := "devolucao"
			if n == 1 {
				tipo = "troca"
			}
			_, err = h.db.Sys.Exec(ctx, `WITH d AS (INSERT INTO devolucoes(id,tenant_id,loja_id,codigo,pedido_id,tipo,destino,valor) SELECT gen_random_uuid(),tenant_id,loja_id,$3,id,$4,$5,20 FROM pedidos WHERE loja_id=$1 AND numero_venda=901 RETURNING *) INSERT INTO devolucao_itens(tenant_id,devolucao_id,ordem,pedido_ordem,item_id,quantidade,valor) SELECT tenant_id,id,1,1,$2,2,20 FROM d`, loja, v.arroz, n+1, tipo, dest)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	u := usuarioComLojas(t, h, x.admin, "R12 restrito", []string{"relatorios.vendas.ver", "vendas.devolucoes.ver", "vendas.orcamentos.ver"}, []string{x.lojaA})
	outro, _ := h.empresa("R12 outro tenant")
	session := h.sessaoMCPNome(t, x.admin, "R12", "mcp:read")
	for _, id := range []string{"devolucoes", "produtos-devolvidos", "orcamentos"} {
		path := "/v1/relatorios/" + id + "?loja_id=todas&de=2026-11-01&ate=2026-11-30"
		expect(t, x.soA.do("GET", path, nil), 403)
		r := gerarRel(t, u, path)
		quer := 1
		if id == "devolucoes" {
			quer = 2
		}
		if r.Total != quer {
			t.Fatalf("%s: %+v", id, r)
		}
		if gerarRel(t, u, path+"&tipo=servico").Total != 0 {
			t.Fatal("tipo não filtrou", id)
		}
		if gerarRel(t, u, strings.Replace(path, "de=2026-11-01", "de=2026-11-20", 1)).Total != 0 {
			t.Fatal("período não filtrou", id)
		}
		if gerarRel(t, outro, path).Total != 0 {
			t.Fatal("vazou tenant", id)
		}
		expect(t, u.do("GET", strings.Replace(path, "loja_id=todas", "loja_id="+x.lojaB, 1), nil), 403)
		expect(t, u.do("GET", path+"&cliente_id=00000000-0000-0000-0000-000000000001", nil), 422)
		csv := u.do("GET", strings.Replace(path, "?", "/exportar?formato=csv&", 1), nil)
		expect(t, csv, 200)
		if id == "produtos-devolvidos" {
			if r.coluna(1)[0] != "4.000" && r.coluna(1)[0] != "4" {
				t.Fatalf("quantidade: %+v", r)
			}
			if r.coluna(2)[0] != "40.00" {
				t.Fatalf("valor: %+v", r)
			}
			expect(t, u.do("GET", path+"&colunas=custo_total", nil), 422)
			a := gerarRel(t, x.admin, strings.Replace(path, "loja_id=todas", "loja_id="+x.lojaA, 1)+"&colunas=custo_total,lucro")
			if a.coluna(0)[0] != "16.00" || a.coluna(1)[0] != "24.00" {
				t.Fatalf("custo/lucro: %+v", a)
			}
		}
		if id == "orcamentos" && r.Cartoes[1]["valor"] != "100.00" {
			t.Fatalf("orçamento convertido: %+v", r)
		}
		res, err := session.CallTool(ctx, mcpGerar(id, map[string]string{"loja_id": "todas", "de": "2026-11-01", "ate": "2026-11-30"}))
		if err != nil || res.IsError {
			t.Fatalf("MCP %s: %v %v", id, err, textoMCP(res))
		}
		var via relResp
		if err = json.Unmarshal([]byte(textoMCP(res)), &via); err != nil {
			t.Fatal(err)
		}
		// mcp:read não concede custos; compara as mesmas colunas também no HTTP.
		var cols []string
		for _, col := range via.Blocos[0].Colunas {
			cols = append(cols, col.ID)
		}
		http := gerarRel(t, x.admin, path+"&colunas="+strings.Join(cols, ","))
		if !reflect.DeepEqual(via, http) {
			t.Fatalf("MCP difere HTTP %s", id)
		}
	}
	// Orçamentos sem venda permanecem no relatório, mesmo com validade vencida.
	for n, validade := range []string{"2020-01-01", "2099-01-01"} {
		_, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_orcamento,situacao_orcamento_id,data_orcamento,validade,total,token)
 SELECT gen_random_uuid(),tenant_id,id,'orcamento',$2,$3,'2026-11-01',$4::date,50,gen_random_uuid()::text FROM lojas WHERE id=$1`, x.lojaA, 902+n, v.sitOrc["Em aberto"], validade)
		if err != nil {
			t.Fatal(err)
		}
	}
	quotes := gerarRel(t, u, "/v1/relatorios/orcamentos?loja_id=todas&de=2026-11-01&ate=2026-11-30")
	if quotes.Total != 3 || quotes.Cartoes[1]["valor"] != "200.00" || quotes.Cartoes[2]["valor"] != "66.67" {
		t.Fatalf("aberto/vencido/convertido: %+v", quotes)
	}

	// Orçamento convertido aparece como Concretizado; situacao_id filtra pela situação do orçamento (não da venda).
	porSituacao := map[string]int{}
	for _, m := range gerarRel(t, x.admin, "/v1/relatorios/orcamentos?loja_id=todas&de=2026-11-01&ate=2026-11-30").mapas() {
		porSituacao[m["situacao"]]++
	}
	if porSituacao["Concretizado"] != 2 || porSituacao["Em aberto"] != 2 {
		t.Fatalf("situações dos orçamentos: %v", porSituacao)
	}
	for nome, quer := range map[string]int{"Concretizado": 2, "Em aberto": 2} {
		r := gerarRel(t, x.admin, "/v1/relatorios/orcamentos?loja_id=todas&de=2026-11-01&ate=2026-11-30&situacao_id="+v.sitOrc[nome])
		if r.Total != quer {
			t.Fatalf("situacao_id %s: %+v", nome, r)
		}
	}

	// Custo: 2 arroz × custo 4 = 8 em cada devolução da loja A. Sem relatorios.custos.ver, a coluna e a ordenação não existem.
	dev := "/v1/relatorios/devolucoes?loja_id=" + x.lojaA + "&de=2026-11-01&ate=2026-11-30"
	custos := gerarRel(t, x.admin, dev+"&colunas=custo").mapas()
	if len(custos) != 2 || custos[0]["custo"] != "8.00" || custos[1]["custo"] != "8.00" {
		t.Fatalf("custo das devoluções: %+v", custos)
	}
	expect(t, x.admin.do("GET", dev+"&sort=custo&order=desc", nil), 200)
	expect(t, u.do("GET", dev+"&colunas=custo", nil), 422)
	expect(t, u.do("GET", dev+"&sort=custo", nil), 422)

	// Outra empresa, com venda, devolução e orçamento na própria loja: nada disso entra nos totais, nas linhas nem no CSV.
	vo := montarVendas(t, outro)
	execSys := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	execSys(`INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,numero_orcamento,situacao_venda_id,situacao_orcamento_id,data_venda,data_orcamento,total,total_produtos,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',901,901,$2,$3,'2026-11-08','2026-11-01',100,100,gen_random_uuid()::text FROM lojas WHERE id=$1`, vo.b.loja, vo.sitVen["Concretizada"], vo.sitOrc["Concretizado"])
	execSys(`INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,custo_unit,valor_unit,subtotal) SELECT tenant_id,id,1,$2,'produto',10,4,10,100 FROM pedidos WHERE loja_id=$1 AND numero_venda=901`, vo.b.loja, vo.arroz)
	execSys(`WITH d AS (INSERT INTO devolucoes(id,tenant_id,loja_id,codigo,pedido_id,tipo,destino,valor) SELECT gen_random_uuid(),tenant_id,loja_id,1,id,'devolucao','estorno',20 FROM pedidos WHERE loja_id=$1 AND numero_venda=901 RETURNING *) INSERT INTO devolucao_itens(tenant_id,devolucao_id,ordem,pedido_ordem,item_id,quantidade,valor) SELECT tenant_id,id,1,1,$2,2,20 FROM d`, vo.b.loja, vo.arroz)
	execSys(`INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_orcamento,situacao_orcamento_id,data_orcamento,validade,total,token) SELECT gen_random_uuid(),tenant_id,id,'orcamento',903,$2,'2026-11-01','2099-01-01',50,gen_random_uuid()::text FROM lojas WHERE id=$1`, vo.b.loja, vo.sitOrc["Em aberto"])
	// A outra empresa vê só o que é dela: uma devolução e dois orçamentos (a venda 901 também tem número de orçamento).
	if n := gerarRel(t, outro, "/v1/relatorios/devolucoes?loja_id=todas&de=2026-11-01&ate=2026-11-30").Total; n != 1 {
		t.Fatalf("outra empresa, devoluções: %d", n)
	}
	if n := gerarRel(t, outro, "/v1/relatorios/orcamentos?loja_id=todas&de=2026-11-01&ate=2026-11-30").Total; n != 2 {
		t.Fatalf("outra empresa, orçamentos: %d", n)
	}
	for _, c := range []struct {
		path string
		quer int
	}{
		{"/v1/relatorios/devolucoes?loja_id=todas&de=2026-11-01&ate=2026-11-30", 4},
		{"/v1/relatorios/produtos-devolvidos?loja_id=todas&de=2026-11-01&ate=2026-11-30", 1},
		{"/v1/relatorios/orcamentos?loja_id=todas&de=2026-11-01&ate=2026-11-30", 4},
	} {
		if r := gerarRel(t, x.admin, c.path); r.Total != c.quer {
			t.Fatalf("vazou outra empresa: %s %+v", c.path, r)
		}
	}
	// CSV: a loja A do usuário restrito (3 orçamentos, 2 devoluções) e, para o administrador, as duas lojas sem a outra empresa.
	csvOrc := u.do("GET", "/v1/relatorios/orcamentos/exportar?formato=csv&loja_id=todas&de=2026-11-01&ate=2026-11-30", nil)
	expect(t, csvOrc, 200)
	if n := linhasCSV(csvOrc); n != 4 || strings.Contains(strings.ToLower(string(csvOrc.Body)), "custo") {
		t.Fatalf("CSV de orçamentos do restrito: %d linhas\n%s", n, csvOrc.Body)
	}
	csvOrcAdmin := x.admin.do("GET", "/v1/relatorios/orcamentos/exportar?formato=csv&loja_id=todas&de=2026-11-01&ate=2026-11-30", nil)
	expect(t, csvOrcAdmin, 200)
	if n := linhasCSV(csvOrcAdmin); n != 5 {
		t.Fatalf("CSV de orçamentos do administrador: %d linhas", n)
	}
	csvDev := u.do("GET", "/v1/relatorios/devolucoes/exportar?formato=csv&loja_id=todas&de=2026-11-01&ate=2026-11-30", nil)
	expect(t, csvDev, 200)
	if n := linhasCSV(csvDev); n != 3 || strings.Contains(string(csvDev.Body), "Valor custo") {
		t.Fatalf("CSV de devoluções do restrito: %d linhas\n%s", n, csvDev.Body)
	}
	expect(t, u.do("GET", "/v1/relatorios/devolucoes/exportar?formato=csv&colunas=custo&loja_id=todas&de=2026-11-01&ate=2026-11-30", nil), 422)
	csvAdmin := x.admin.do("GET", "/v1/relatorios/devolucoes/exportar?formato=csv&colunas=custo&loja_id=todas&de=2026-11-01&ate=2026-11-30", nil)
	expect(t, csvAdmin, 200)
	if n := linhasCSV(csvAdmin); n != 5 || !strings.Contains(string(csvAdmin.Body), "Valor custo") {
		t.Fatalf("CSV de devoluções do administrador: %d linhas\n%s", n, csvAdmin.Body)
	}
}

// Com filtro de item, valor e custo da devolução saem só das linhas do item: documento de 40 com arroz (20) e coco (20).
func TestRelatorioR12FiltroItem(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R12 itens")
	v := montarVendas(t, x.admin)
	ctx := context.Background()
	execSys := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Venda 903: 10 arroz (custo 4, valor 10) e 5 coco (custo 2, valor 20).
	execSys(`INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,numero_orcamento,situacao_venda_id,situacao_orcamento_id,data_venda,data_orcamento,total,total_produtos,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',903,903,$2,$3,'2026-11-08','2026-11-01',200,200,gen_random_uuid()::text FROM lojas WHERE id=$1`, x.lojaA, v.sitVen["Concretizada"], v.sitOrc["Concretizado"])
	execSys(`INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,custo_unit,valor_unit,subtotal) SELECT tenant_id,id,1,$2,'produto',10,4,10,100 FROM pedidos WHERE loja_id=$1 AND numero_venda=903`, x.lojaA, v.arroz)
	execSys(`INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,custo_unit,valor_unit,subtotal) SELECT tenant_id,id,2,$2,'produto',5,2,20,100 FROM pedidos WHERE loja_id=$1 AND numero_venda=903`, x.lojaA, v.coco)
	// Devolução de 2 arroz e 1 coco: o documento registra 40, e cada linha de item, 20.
	execSys(`WITH d AS (INSERT INTO devolucoes(id,tenant_id,loja_id,codigo,pedido_id,tipo,destino,valor) SELECT gen_random_uuid(),tenant_id,loja_id,1,id,'devolucao','estorno',40 FROM pedidos WHERE loja_id=$1 AND numero_venda=903 RETURNING *) INSERT INTO devolucao_itens(tenant_id,devolucao_id,ordem,pedido_ordem,item_id,quantidade,valor) SELECT tenant_id,id,1,1,$2,2,20 FROM d`, x.lojaA, v.arroz)
	execSys(`INSERT INTO devolucao_itens(tenant_id,devolucao_id,ordem,pedido_ordem,item_id,quantidade,valor) SELECT d.tenant_id,d.id,2,2,$2,1,20 FROM devolucoes d WHERE d.pedido_id IN (SELECT id FROM pedidos WHERE loja_id=$1 AND numero_venda=903)`, x.lojaA, v.coco)

	base := "/v1/relatorios/devolucoes?loja_id=todas&de=2026-11-01&ate=2026-11-30&colunas=valor,custo"
	for _, c := range []struct {
		item, valor, custo, lucro string
	}{
		// Arroz: 2 un, valor 20, custo 2 × 4 = 8, lucro 12.
		{v.arroz, "20.00", "8.00", "12.00"},
		// Coco: 1 un, valor 20, custo 1 × 2 = 2, lucro 18.
		{v.coco, "20.00", "2.00", "18.00"},
		// Sem filtro de item: o documento inteiro, valor 40, custo 8 + 2 = 10, lucro 30.
		{"", "40.00", "10.00", "30.00"},
	} {
		path := base
		if c.item != "" {
			path += "&item_id=" + c.item
		}
		ms := gerarRel(t, x.admin, path).mapas()
		if len(ms) != 1 || ms[0]["valor"] != c.valor || ms[0]["custo"] != c.custo {
			t.Fatalf("filtro %q: %+v", c.item, ms)
		}
		// A tela não tem coluna de lucro nesse relatório: o lucro da linha é valor − custo.
		vl, _ := strconv.ParseFloat(ms[0]["valor"], 64)
		cu, _ := strconv.ParseFloat(ms[0]["custo"], 64)
		if lucro := fmt.Sprintf("%.2f", vl-cu); lucro != c.lucro {
			t.Fatalf("lucro com filtro %q: %s, quer %s", c.item, lucro, c.lucro)
		}
	}
}
