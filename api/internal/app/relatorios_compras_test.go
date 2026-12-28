package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRelatorioComprasTotaisFiltrosLojas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R08")
	v := montarVendas(t, x.admin)
	ctx := context.Background()
	var funcionario, usuario, andamento, confirmada, cancelada, outroFuncionario string
	err := h.db.Sys.QueryRow(ctx, `SELECT f.id::text,f.user_id::text FROM funcionarios f JOIN lojas l ON l.tenant_id=f.tenant_id WHERE l.id=$1 AND f.user_id IS NOT NULL LIMIT 1`, x.lojaA).Scan(&funcionario, &usuario)
	if err != nil {
		t.Fatal(err)
	}
	err = h.db.Sys.QueryRow(ctx, `SELECT max(id::text) FILTER (WHERE nome='Em andamento'), max(id::text) FILTER (WHERE nome='Confirmada'), max(id::text) FILTER (WHERE nome='Cancelada') FROM situacoes_compra WHERE tenant_id=(SELECT tenant_id FROM lojas WHERE id=$1)`, x.lojaA).Scan(&andamento, &confirmada, &cancelada)
	if err != nil {
		t.Fatal(err)
	}
	err = h.db.Sys.QueryRow(ctx, `SELECT f.id::text FROM funcionarios f JOIN lojas l ON l.tenant_id=f.tenant_id WHERE l.id=$1 AND f.id::text<>$2 LIMIT 1`, x.lojaA, funcionario).Scan(&outroFuncionario)
	if err != nil {
		t.Fatal(err)
	}
	fr := x.admin.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor Dois", "documento": "04221987000125"})
	expect(t, fr, 201)
	fornecedor2 := fr.M()["id"].(string)
	for _, p := range []struct {
		loja, situacao, data, total, frete, fornecedor, nfe string
		numero                                              int
		deleted                                             bool
	}{
		{x.lojaA, andamento, "2026-11-08", "100.00", "10.00", v.cliente, "10", 801, false}, {x.lojaA, confirmada, "2026-11-09", "200.00", "20.00", v.cliente, "9", 802, false}, {x.lojaB, confirmada, "2026-11-10", "300.00", "30.00", fornecedor2, "100", 803, false}, {x.lojaA, confirmada, "2026-11-10", "900.00", "90.00", v.cliente, "", 804, true}, {x.lojaA, cancelada, "2026-11-10", "50.00", "5.00", v.cliente, "", 805, false},
	} {
		_, err = h.db.Sys.Exec(ctx, `INSERT INTO compras(id,tenant_id,loja_id,tipo,numero,fornecedor_id,data_emissao,situacao_id,total,frete,created_by,deleted_at,nfe_numero) SELECT gen_random_uuid(),tenant_id,id,'produto',$2,$3,$4::date,$5,$6::numeric,$7::numeric,$8,CASE WHEN $9 THEN now() END,nullif($10,'') FROM lojas WHERE id=$1`, p.loja, p.numero, p.fornecedor, p.data, p.situacao, p.total, p.frete, usuario, p.deleted, p.nfe)
		if err != nil {
			t.Fatal(err)
		}
	}
	path := "/v1/relatorios/compras?loja_id=todas&de=2026-11-01&ate=2026-11-30"
	r := gerarRel(t, x.admin, path)
	if r.Total != 4 || len(r.linhas()) != 4 || valorCartao(t, r, "Valor total") != "650.00" || valorCartao(t, r, "Fretes") != "65.00" {
		t.Fatalf("totais: %+v", r)
	}
	if got := gerarRel(t, x.admin, path+"&situacao_id="+andamento); got.Total != 1 || valorCartao(t, got, "Valor total") != "100.00" {
		t.Fatalf("situação: %+v", got)
	}
	if got := gerarRel(t, x.admin, strings.Replace(path, "de=2026-11-01", "de=2026-11-09", 1)); got.Total != 3 {
		t.Fatalf("período: %+v", got)
	}
	if got := gerarRel(t, x.admin, path+"&situacao_id="+cancelada); got.Total != 1 || valorCartao(t, got, "Valor total") != "50.00" {
		t.Fatalf("cancelada entra no relatório: %+v", got)
	}
	if got := gerarRel(t, x.admin, path+"&vendedor_id="+funcionario); got.Total != 4 {
		t.Fatalf("funcionário: %+v", got)
	}
	if got := gerarRel(t, x.admin, path+"&vendedor_id="+outroFuncionario); got.Total != 0 || len(got.linhas()) != 0 {
		t.Fatalf("outro funcionário não criou compras: %+v", got)
	}
	if got := gerarRel(t, x.admin, path+"&fornecedor_id="+fornecedor2); got.Total != 1 || valorCartao(t, got, "Valor total") != "300.00" {
		t.Fatalf("fornecedor: %+v", got)
	}
	if got := gerarRel(t, x.admin, path+"&colunas=numero,nfe&sort=nfe&order=asc"); strings.Join(got.coluna(0), ",") != "805,802,801,803" {
		t.Fatalf("NFe ordena como número: %v", got.linhas())
	}
	outra, _ := h.empresa("R08 Outra")
	if got := gerarRel(t, outra, path); got.Total != 0 || len(got.linhas()) != 0 {
		t.Fatalf("isolamento entre empresas: %+v", got)
	}
	u := usuarioComLojas(t, h, x.admin, "R08 Loja A", []string{"relatorios.estoque.ver", "estoque.compras.ver"}, []string{x.lojaA})
	got := gerarRel(t, u, path)
	if got.Total != 3 || len(got.linhas()) != 3 || len(got.Cartoes) != 3 || valorCartao(t, got, "Valor total") != "350.00" || valorCartao(t, got, "Fretes") != "35.00" {
		t.Fatalf("restrito: %+v", got)
	}
	// Valores da compra não são custo: aparecem sem a permissão de custos.
	valores := gerarRel(t, u, path+"&colunas=numero,valor,frete&sort=valor&order=asc")
	if strings.Join(valores.coluna(1), ",") != "50.00,100.00,200.00" || strings.Join(valores.coluna(2), ",") != "5.00,10.00,20.00" {
		t.Fatalf("valores sem permissão de custos: %v", valores.linhas())
	}
	s := h.sessaoMCP(t, x.admin)
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": "compras", "filtros": map[string]string{"loja_id": "todas", "de": "2026-11-01", "ate": "2026-11-30"}}})
	if err != nil || res.IsError {
		t.Fatalf("MCP: %v %v", err, textoMCP(res))
	}
	var m relResp
	if err = json.Unmarshal([]byte(textoMCP(res)), &m); err != nil {
		t.Fatal(err)
	}
	if m.Total != r.Total {
		t.Fatalf("MCP: %+v", m)
	}
}

func TestRelatorioProdutosComprados(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R08 itens")
	v := montarVendas(t, x.admin)
	ctx := context.Background()
	fr := x.admin.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor Itens", "documento": "04221987000125"})
	expect(t, fr, 201)
	fornecedor := fr.M()["id"].(string)
	fr = x.admin.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor Sem Compras", "documento": "11222333000181"})
	expect(t, fr, 201)
	semCompras := fr.M()["id"].(string)
	var situacao string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM situacoes_compra WHERE tenant_id=(SELECT tenant_id FROM lojas WHERE id=$1) LIMIT 1`, x.lojaA).Scan(&situacao); err != nil {
		t.Fatal(err)
	}
	for n, loja := range []string{x.lojaA, x.lojaA, x.lojaB} {
		var compra string
		err := h.db.Sys.QueryRow(ctx, `INSERT INTO compras(id,tenant_id,loja_id,tipo,numero,fornecedor_id,data_emissao,situacao_id,total) SELECT gen_random_uuid(),tenant_id,id,'produto',$2,$3,'2026-11-08',$4,100 FROM lojas WHERE id=$1 RETURNING id::text`, loja, 900+n, fornecedor, situacao).Scan(&compra)
		if err != nil {
			t.Fatal(err)
		}
		if n == 2 {
			if _, err = h.db.Sys.Exec(ctx, `UPDATE compras SET tipo='servico' WHERE id=$1`, compra); err != nil {
				t.Fatal(err)
			}
		}
		for j, item := range []string{v.arroz, v.copo} {
			_, err = h.db.Sys.Exec(ctx, `INSERT INTO compra_itens(tenant_id,compra_id,ordem,item_id,tipo,quantidade,custo_unit,subtotal) SELECT tenant_id,id,$2,$3,'produto',$4,$5,$4::numeric*$5::numeric FROM compras WHERE id=$1`, compra, j+1, item, j+1, 10*(n+1))
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE compra_itens SET tipo='servico' WHERE compra_id IN (SELECT id FROM compras WHERE numero=902 AND loja_id=$1)`, x.lojaB); err != nil {
		t.Fatal(err)
	}
	grupo := x.admin.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Grãos"})
	expect(t, grupo, 201)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET grupo_id=$1 WHERE id=$2`, grupo.M()["id"].(string), v.arroz); err != nil {
		t.Fatal(err)
	}
	filtrosItens := "?loja_id=todas&de=2026-11-01&ate=2026-11-30"
	if got := gerarRel(t, x.admin, "/v1/relatorios/produtos-comprados"+filtrosItens+"&grupo_id="+grupo.M()["id"].(string)); got.Total != 1 || got.linhas()[0][1] != "Arroz 5 kg" {
		t.Fatalf("grupo: %+v", got)
	}
	if got := gerarRel(t, x.admin, "/v1/relatorios/produtos-comprados"+filtrosItens+"&item_id="+v.copo); got.Total != 1 || got.linhas()[0][1] != "Copo" {
		t.Fatalf("item: %+v", got)
	}
	if got := gerarRel(t, x.admin, "/v1/relatorios/produtos-comprados"+filtrosItens+"&fornecedor_id="+fornecedor); got.Total != 2 {
		t.Fatalf("fornecedor: %+v", got)
	}
	if got := gerarRel(t, x.admin, "/v1/relatorios/produtos-comprados"+filtrosItens+"&fornecedor_id="+semCompras); got.Total != 0 {
		t.Fatalf("outro fornecedor: %+v", got)
	}
	// A referência não filtra por tipo, funcionário nem transportadora nestes relatórios.
	for _, f := range []string{"tipo=produto", "vendedor_id=" + v.cliente, "transportadora_id=" + v.cliente} {
		expect(t, x.admin.do("GET", "/v1/relatorios/produtos-comprados"+filtrosItens+"&"+f, nil), 422)
		expect(t, x.admin.do("GET", "/v1/relatorios/servicos-contratados"+filtrosItens+"&"+f, nil), 422)
	}
	serv := gerarRel(t, x.admin, "/v1/relatorios/servicos-contratados?loja_id=todas&de=2026-11-01&ate=2026-11-30")
	if serv.Total != 2 || valorCartao(t, serv, "Custo total") != "100.00" {
		t.Fatalf("serviços: %+v", serv)
	}
	u := usuarioComLojas(t, h, x.admin, "Itens A", []string{"relatorios.estoque.ver", "estoque.compras.ver", "relatorios.custos.ver"}, []string{x.lojaA})
	r := gerarRel(t, u, "/v1/relatorios/produtos-comprados?loja_id=todas&de=2026-11-01&ate=2026-11-30&sort=produto&order=asc")
	if r.Total != 2 {
		t.Fatalf("total: %+v", r)
	}
	if valorCartao(t, r, "Custo total") != "200.00" {
		t.Fatalf("rateio: %+v", r)
	}
	sem := usuarioComLojas(t, h, x.admin, "Sem custos itens", []string{"relatorios.estoque.ver", "estoque.compras.ver"}, []string{x.lojaA})
	oculto := gerarRel(t, sem, "/v1/relatorios/produtos-comprados?loja_id=todas&de=2026-11-01&ate=2026-11-30")
	if len(oculto.Cartoes) != 2 || cartao(oculto, "Custo total") != nil || valorCartao(t, oculto, "Valor total") != "90.00" {
		t.Fatalf("custo exposto ou valor escondido: %+v", oculto)
	}
	vistas := map[string]bool{}
	for _, col := range oculto.Blocos[0].Colunas {
		vistas[col.ID] = true
	}
	if !vistas["valor_unit"] || !vistas["valor_total"] || vistas["custo_total"] {
		t.Fatalf("colunas sem permissão de custos: %+v", oculto.Blocos[0].Colunas)
	}
	expect(t, sem.do("GET", "/v1/relatorios/produtos-comprados?loja_id=todas&de=2026-11-01&ate=2026-11-30&sort=custo_total", nil), 422)
	expect(t, sem.do("GET", "/v1/relatorios/produtos-comprados?loja_id=todas&de=2026-11-01&ate=2026-11-30&colunas=produto,custo_total", nil), 422)
	rateio := gerarRel(t, u, "/v1/relatorios/produtos-comprados?loja_id=todas&de=2026-11-01&ate=2026-11-30&sort=produto&order=asc&colunas=produto,custo_total")
	if got := rateio.linhas(); len(got) != 2 || strings.Join(got[0], "|") != "Arroz 5 kg|66.66" || strings.Join(got[1], "|") != "Copo|133.34" {
		t.Fatalf("centavos do rateio: %v", got)
	}
	linhas := r.linhas()
	if len(linhas) != 2 || strings.Join(linhas[0][1:], "|") != "Arroz 5 kg|2|15.00|30.00" || strings.Join(linhas[1][1:], "|") != "Copo|4|15.00|60.00" {
		t.Fatalf("linhas: %v", linhas)
	}
}
