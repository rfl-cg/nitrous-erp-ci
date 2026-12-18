package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/relatorios"
)

// LX-14c: estoque parado, giro, cobertura, ruptura, capital parado, custo oculto sem permissão, restrição de loja,
// widget do painel e ferramenta MCP.
func TestGiroEstoqueRelatorioPainelMCP(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Estoque parado")
	v := montarVendas(t, x.admin)
	ctx := context.Background()

	novo := func(nome string, loja, atual string, custoMedio string) string {
		r := x.admin.do("POST", "/v1/produtos", produto(v.b, nome, map[string]any{"lojas": []map[string]any{{"loja_id": loja, "atual": atual}}}))
		expect(t, r, 201)
		id := r.M()["id"].(string)
		if _, err := h.db.Sys.Exec(ctx, `UPDATE item_lojas SET custo_medio=$3::numeric WHERE item_id=$1 AND loja_id=$2`, id, loja, custoMedio); err != nil {
			t.Fatal(err)
		}
		return id
	}
	numero := 5000
	venda := func(item, loja string, dias int, qtd string) {
		numero++
		var pid string
		err := h.db.Sys.QueryRow(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,cliente_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token)
			SELECT gen_random_uuid(),tenant_id,id,$2,'venda',$3,$4,$5::date-$6::int,10,10,gen_random_uuid()::text FROM lojas WHERE id=$1 RETURNING id`,
			loja, v.cliente, numero, v.sitVen["Concretizada"], br.Hoje(), dias).Scan(&pid)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,valor_unit,subtotal)
			SELECT tenant_id,id,1,$2,'produto',$3::numeric,1,$3::numeric FROM pedidos WHERE id=$1`, pid, item, qtd); err != nil {
			t.Fatal(err)
		}
	}
	parado := novo("Item parado", x.lojaA, "5", "10")
	venda(parado, x.lojaA, 120, "1")
	girando := novo("Item girando", x.lojaA, "10", "4")
	venda(girando, x.lojaA, 30, "6")
	venda(girando, x.lojaA, 10, "3")
	venda(girando, x.lojaA, 100, "5") // fora do período de 90 dias: não entra no giro
	// o saldo já existia antes do período: estoque médio = 10
	if _, err := h.db.Sys.Exec(ctx, `UPDATE estoque_movimentos SET created_at=now()-interval '200 days' WHERE item_id=$1`, girando); err != nil {
		t.Fatal(err)
	}
	novo("Item novo", x.lojaA, "3", "7")
	ruptura := novo("Item ruptura", x.lojaA, "0", "9")
	venda(ruptura, x.lojaA, 5, "2")
	paradoB := novo("Item parado B", x.lojaB, "7", "2")
	venda(paradoB, x.lojaB, 200, "1")

	const path = "/v1/relatorios/giro-estoque"
	const cols = "&colunas=nome,loja,saldo,custo_medio,capital,ultima_venda,dias_sem_venda,vendido,giro,cobertura,situacao,classe"
	linhas := func(c *client, q string) (relatorios.RelatorioResultado, map[string][]string) {
		t.Helper()
		var out relatorios.RelatorioResultado
		r := c.do("GET", path+q, nil)
		expect(t, r, 200)
		r.JSON(&out)
		por := map[string][]string{}
		for _, l := range out.Blocos[0].Linhas {
			por[l[0]] = l
		}
		return out, por
	}
	cartao := func(out relatorios.RelatorioResultado, rotulo string) string {
		for _, c := range out.Cartoes {
			if c.Rotulo == rotulo {
				return c.Valor
			}
		}
		return "(sem)"
	}

	// capital parado nas duas lojas: A 5×10 = 50 e B 7×2 = 14; classes pela curva (A = 78%, C = o resto)
	out, por := linhas(x.admin, "?situacao=parado&loja_id=todas&per_page=100"+cols)
	if out.Total != 2 || len(por["Item parado"]) == 0 || len(por["Item parado B"]) == 0 {
		t.Fatalf("parados: %+v", out.Blocos[0].Linhas)
	}
	p := por["Item parado"] // nome,loja,saldo,custo,capital,ultima,dias,vendido,giro,cobertura,situacao,classe
	if p[2] != "5" || p[3] != "10.00" || p[4] != "50.00" || p[6] != "120" || p[10] != "Parado" || p[11] != "A" {
		t.Fatalf("item parado: %v", p)
	}
	if b := por["Item parado B"]; b[4] != "14.00" || b[6] != "200" || b[11] != "C" {
		t.Fatalf("item parado B: %v", b)
	}
	if cartao(out, "Capital parado") != "64.00" || cartao(out, "Itens parados") != "2" || out.Grafico == nil || len(out.Grafico.Pontos) != 2 ||
		out.Grafico.Pontos[0].Classe != "A" || out.Grafico.Pontos[0].Valor != "50.00" {
		t.Fatalf("cartões e curva: %+v %+v", out.Cartoes, out.Grafico)
	}
	// o filtro de dias deixa só o mais antigo; a loja filtra
	if o, _ := linhas(x.admin, "?situacao=parado&loja_id=todas&dias_parado=150"); o.Total != 1 {
		t.Fatalf("dias_parado=150: %d", o.Total)
	}
	if o, _ := linhas(x.admin, "?situacao=parado&loja_id="+x.lojaA); o.Total != 1 || cartao(o, "Capital parado") != "50.00" {
		t.Fatalf("loja A: %d %+v", o.Total, o.Cartoes)
	}

	// giro = 9 vendidos ÷ estoque médio 10; cobertura = 10 ÷ (9 ÷ 90 dias) = 100 dias; recém-chegado e quem vende não ficam parados
	_, por = linhas(x.admin, "?loja_id=todas&per_page=100"+cols)
	g := por["Item girando"]
	if g[2] != "10" || g[5] != br.DataEm(time.Now().AddDate(0, 0, -10)) || g[6] != "10" || g[7] != "9" || g[8] != "0.90" || g[9] != "100" || g[10] != "Em giro" || g[11] != "" {
		t.Fatalf("item girando: %v (última venda esperada %s)", g, br.DataEm(time.Now().AddDate(0, 0, -10)))
	}
	if n := por["Item novo"]; n[6] != "0" || n[10] != "Em giro" || n[5] != "" {
		t.Fatalf("item novo (sem venda, cadastrado hoje): %v", n)
	}

	// ruptura: sem saldo e com venda na janela
	out, por = linhas(x.admin, "?situacao=ruptura&loja_id=todas"+cols)
	if out.Total != 1 || por["Item ruptura"][10] != "Ruptura" || cartao(out, "Em ruptura") != "1" {
		t.Fatalf("ruptura: %+v", out.Blocos[0].Linhas)
	}
	if o, _ := linhas(x.admin, "?situacao=ruptura&loja_id=todas&dias_ruptura=3"); o.Total != 0 {
		t.Fatalf("ruptura com janela de 3 dias: %d", o.Total)
	}

	// sem relatorios.custos.ver: nada de custo, capital, classe, curva ou ordenação por custo; só as lojas do usuário
	semCusto := usuarioComLojas(t, h, x.admin, "Parado sem custo", relatorios.PermsSaldoVenda, []string{x.lojaA})
	out, _ = linhas(semCusto, "?loja_id=todas&situacao=parado&per_page=100")
	if out.Total != 1 || cartao(out, "Capital parado") != "(sem)" || cartao(out, "Capital em estoque") != "(sem)" || cartao(out, "Itens parados") != "1" || out.Grafico != nil {
		t.Fatalf("sem custos: %+v %+v", out.Cartoes, out.Grafico)
	}
	for _, id := range []string{"custo_medio", "capital", "classe"} {
		expect(t, semCusto.do("GET", path+"?colunas=nome,"+id, nil), 422)
	}
	expect(t, semCusto.do("GET", path+"?sort=capital", nil), 422)
	if strings.Contains(string(semCusto.do("GET", path+"?loja_id=todas", nil).Body), "Item parado B") {
		t.Fatal("usuário só da loja A viu item da loja B")
	}
	expect(t, semCusto.do("GET", path+"?loja_id="+x.lojaB, nil), 403)
	comCusto := usuarioComLojas(t, h, x.admin, "Parado com custo", append(append([]string{}, relatorios.PermsSaldoVenda...), relatorios.PermCustos), []string{x.lojaA})
	if o, _ := linhas(comCusto, "?loja_id=todas&situacao=parado"+cols); o.Total != 1 || cartao(o, "Capital parado") != "50.00" {
		t.Fatalf("com custos, loja A: %d %+v", o.Total, o.Cartoes)
	}
	expect(t, usuarioComLojas(t, h, x.admin, "Parado sem venda", []string{"relatorios.estoque.ver", "itens.produtos.ver"}, []string{x.lojaA}).do("GET", path, nil), 403)

	expect(t, x.admin.do("GET", path+"?dias_parado=0", nil), 422)
	expect(t, x.admin.do("GET", path+"?situacao=outra", nil), 422)
	csv := x.admin.do("GET", path+"/exportar?formato=csv&situacao=parado&loja_id=todas&colunas=nome,capital,dias_sem_venda", nil)
	expect(t, csv, 200)
	if !strings.Contains(string(csv.Body), "Capital em estoque") || !strings.Contains(string(csv.Body), "Item parado") {
		t.Fatalf("exportação: %s", csv.Body)
	}
	outra, _ := h.empresa("Outra empresa de estoque parado")
	if o, _ := linhas(outra, "?situacao=parado&loja_id=todas"); o.Total != 0 {
		t.Fatalf("outra empresa: %d", o.Total)
	}

	// widget do painel: o mesmo capital parado do relatório; sem custos o servidor recusa
	painel := painelDados(t, x.admin, map[string]any{"widgets": []any{widget("capital", "kpi_capital_parado")}})
	if valorDe(t, painel["capital"], "valor") != "64.00" {
		t.Fatalf("widget: %+v", painel["capital"])
	}
	if p := painelDados(t, semCusto, map[string]any{"widgets": []any{widget("capital", "kpi_capital_parado")}}); p["capital"].Status != "proibido" {
		t.Fatalf("widget sem custos: %+v", p["capital"])
	}

	// MCP: mesma consulta do relatório
	s := h.sessaoMCPNome(t, x.admin, "Giro do estoque")
	m, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "giro_estoque", Arguments: map[string]any{"situacao": "parado", "loja_id": "todas", "dias_parado": 100}})
	if err != nil {
		t.Fatal(err)
	}
	var rel relatorios.RelatorioResultado
	// A chave mcp:read não tem relatorios.custos.ver: o agente recebe o relatório sem os cartões de custo (perms.PodeVerCustos).
	if m.IsError || json.Unmarshal([]byte(textoMCP(m)), &rel) != nil || rel.Total != 2 || cartao(rel, "Capital parado") != "(sem)" || cartao(rel, "Itens parados") != "2" {
		t.Fatalf("MCP: %s", textoMCP(m))
	}
}
