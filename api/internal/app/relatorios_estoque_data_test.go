package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// EST-05: relatório «Estoque» com «Posição em» (saldo e custo numa data passada, reconstruídos do razão de movimentos).

type avisoRel struct {
	Aviso string `json:"aviso"`
}

func hojeBrasilia(t *testing.T) string {
	t.Helper()
	return diaRelogio(0)
}

func TestRelatorioEstoquePosicaoEmData(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "EST05")
	c := x.admin
	b := carregarBase(t, c)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	novo := func(nome string) string {
		t.Helper()
		r := c.do("POST", "/v1/produtos", produto(b, nome, map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "2", "maximo": "0", "atual": "0"}}}))
		expect(t, r, 201)
		id := r.M()["id"].(string)
		exec(`INSERT INTO item_lojas (tenant_id,item_id,loja_id) SELECT tenant_id,id,$2 FROM itens WHERE id=$1 ON CONFLICT DO NOTHING`, id, x.lojaB)
		exec(`DELETE FROM estoque_movimentos WHERE item_id=$1`, id) // o razão do teste é só o que está escrito aqui
		exec(`UPDATE itens SET created_at='2026-01-01T12:00:00Z' WHERE id=$1`, id)
		return id
	}
	mov := func(item, loja, tipo, qtd, quando, origem string) {
		t.Helper()
		exec(`INSERT INTO estoque_movimentos (id,tenant_id,loja_id,item_id,tipo,quantidade,saldo_apos,custo_unit,origem,created_at)
 SELECT gen_random_uuid(),tenant_id,$2,id,$3,$4::numeric,0,0,$6,$5::timestamptz FROM itens WHERE id=$1`, item, loja, tipo, qtd, quando, origem)
	}
	custo := func(item, loja, valor, quando string) {
		t.Helper()
		exec(`INSERT INTO custo_historico (id,tenant_id,loja_id,item_id,custo_depois,origem,created_at)
 SELECT gen_random_uuid(),tenant_id,$2,id,$3::numeric,'compra',$4::timestamptz FROM itens WHERE id=$1`, item, loja, valor, quando)
	}
	arroz := novo("Arroz 5 kg")
	feijao := novo("Feijão 1 kg")
	macarrao := novo("Macarrão 500 g")

	// Arroz, loja A: entra 10 em 10/03; sai 4 em 15/06 (17h30 de Brasília); transferência de 3 para a B em 01/08; devolução +2 em 05/10;
	// ajuste −1 em 10/10; e +5 às 23h30 de 31/10 em Brasília (02h30 UTC de 01/11: só entra de 31/10 em diante).
	mov(arroz, x.lojaA, "entrada", "10", "2026-03-10T15:00:00Z", "compra")
	mov(arroz, x.lojaA, "saida", "4", "2026-06-15T20:30:00Z", "venda")
	mov(arroz, x.lojaA, "saida", "3", "2026-08-01T12:00:00Z", "transferencia")
	mov(arroz, x.lojaB, "entrada", "3", "2026-08-01T12:00:00Z", "transferencia")
	mov(arroz, x.lojaA, "entrada", "2", "2026-10-05T12:00:00Z", "devolucao")
	mov(arroz, x.lojaA, "saida", "1", "2026-10-10T12:00:00Z", "ajuste")
	mov(arroz, x.lojaA, "entrada", "5", "2026-11-01T02:30:00Z", "compra")
	exec(`UPDATE item_lojas SET atual=9 WHERE item_id=$1 AND loja_id=$2`, arroz, x.lojaA)
	exec(`UPDATE item_lojas SET atual=3 WHERE item_id=$1 AND loja_id=$2`, arroz, x.lojaB)
	// custo médio da loja A: 5,00 desde 10/03 e 8,00 desde 20/07 (o da B nunca mudou: fica o do cadastro, 12,00)
	custo(arroz, x.lojaA, "5.00", "2026-03-10T15:00:00Z")
	custo(arroz, x.lojaA, "8.00", "2026-07-20T12:00:00Z")
	exec(`UPDATE item_lojas SET custo_medio=8 WHERE item_id=$1 AND loja_id=$2`, arroz, x.lojaA)
	// Macarrão: o razão diz 5, mas o saldo gravado é 7 (divergência): vale o razão.
	mov(macarrao, x.lojaA, "entrada", "5", "2026-02-01T12:00:00Z", "compra")
	exec(`UPDATE item_lojas SET atual=7 WHERE item_id=$1 AND loja_id=$2`, macarrao, x.lojaA)
	// Produto criado hoje: não existia em 01/09 e não aparece.
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Arroz Novo", map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "4"}}})), 201)
	// Feijão: saldo gravado 9 e razão vazio (estoque legado): o relatório usa o razão (0) e avisa.
	exec(`UPDATE item_lojas SET atual=9 WHERE item_id=$1 AND loja_id=$2`, feijao, x.lojaA)

	linha := func(cl *client, loja, data string) map[string]string {
		t.Helper()
		q := "/v1/relatorios/estoque?nome=Arroz%205%20kg&colunas=nome,estoque,custo_unit,custo_total&posicao_em=" + data
		if loja != "" {
			q += "&loja_id=" + loja
		}
		g := gerarRel(t, cl, q)
		m := g.mapas()
		if len(m) != 1 {
			t.Fatalf("%s %s: %+v", loja, data, m)
		}
		return m[0]
	}
	// loja A: o saldo de cada data (a data do próprio movimento conta; o fim do dia é o de Brasília)
	for data, saldo := range map[string]string{"2026-03-09": "0", "2026-03-10": "10", "2026-04-01": "10", "2026-05-31": "10", "2026-06-14": "10", "2026-06-15": "6", "2026-07-01": "6",
		"2026-08-01": "3", "2026-09-01": "3", "2026-10-05": "5", "2026-10-10": "4", "2026-10-30": "4", "2026-10-31": "9", "2026-11-15": "9"} {
		if m := linha(c, x.lojaA, data); m["estoque"] != saldo {
			t.Errorf("loja A em %s: saldo %s, esperava %s", data, m["estoque"], saldo)
		}
	}
	// a transferência move o saldo na data: a B só tem o que recebeu a partir de 01/08
	if m := linha(c, x.lojaB, "2026-07-31"); m["estoque"] != "0" {
		t.Errorf("loja B antes da transferência: %+v", m)
	}
	if m := linha(c, x.lojaB, "2026-08-01"); m["estoque"] != "3" {
		t.Errorf("loja B na data da transferência: %+v", m)
	}
	// custo médio da data: 5,00 até 19/07, 8,00 depois; sem histórico na loja B vale o do cadastro (12,00)
	if m := linha(c, x.lojaA, "2026-05-31"); m["custo_unit"] != "5.00" || m["custo_total"] != "50.00" {
		t.Errorf("custo em 31/05: %+v", m)
	}
	if m := linha(c, x.lojaA, "2026-09-01"); m["custo_unit"] != "8.00" || m["custo_total"] != "24.00" {
		t.Errorf("custo em 01/09: %+v", m)
	}
	// todas as lojas, só o arroz: A 3 × 8,00 + B 3 × 12,00 = 60,00; o custo unitário é o médio ponderado
	if m := linha(c, "todas", "2026-09-01"); m["nome"] != "Arroz 5 kg" || m["estoque"] != "6" || m["custo_total"] != "60.00" || m["custo_unit"] != "10.00" {
		t.Errorf("todas as lojas em 01/09: %+v", m)
	}
	g := gerarRel(t, c, "/v1/relatorios/estoque?loja_id=todas&posicao_em=2026-09-01")
	// arroz 6 + feijão 0 + macarrão 5 (12,00 do cadastro); o «Arroz Novo» (criado hoje) fica de fora
	if valorCartao(t, g, "Quantidade") != "11" || valorCartao(t, g, "Custo total") != "120.00" || g.Total != 3 {
		t.Errorf("cartões em 01/09: %+v total %d", g.Cartoes, g.Total)
	}

	// feijão (saldo legado, sem movimento) e macarrão (gravado 7, razão 5): vale o razão e o aviso separa os dois casos
	var av avisoRel
	c.do("GET", "/v1/relatorios/estoque?loja_id=todas&posicao_em=2026-09-01", nil).JSON(&av)
	if av.Aviso != "1 item sem movimento no razão (saldo legado); 1 item com saldo diferente do razão: veja o diagnóstico de integridade" {
		t.Errorf("aviso: %q", av.Aviso)
	}
	for _, m := range gerarRel(t, c, "/v1/relatorios/estoque?nome=feij&colunas=nome,estoque&posicao_em=2026-09-01").mapas() {
		if m["estoque"] != "0" {
			t.Errorf("feijão pelo razão: %+v", m)
		}
	}

	// hoje (ou futuro, ou sem a data) = o saldo atual, igual ao de antes (regra 11), sem aviso
	hoje := hojeBrasilia(t)
	semData := c.do("GET", "/v1/relatorios/estoque?loja_id=todas", nil)
	expect(t, semData, 200)
	for _, d := range []string{hoje, "2099-01-01"} {
		com := c.do("GET", "/v1/relatorios/estoque?loja_id=todas&posicao_em="+d, nil)
		expect(t, com, 200)
		var a, bb map[string]any
		semData.JSON(&a)
		com.JSON(&bb)
		// filtros_aplicados ecoa o filtro pedido (posicao_em): é a única diferença esperada
		delete(a, "filtros_aplicados")
		delete(bb, "filtros_aplicados")
		ja, _ := json.Marshal(a)
		jb, _ := json.Marshal(bb)
		if string(ja) != string(jb) {
			t.Errorf("posicao_em=%s diferente de sem data:\n%s\n%s", d, ja, jb)
		}
	}
	if m := linha(c, x.lojaA, hoje); m["estoque"] != "9" {
		t.Errorf("hoje: %+v", m)
	}

	// validações
	expect(t, c.do("GET", "/v1/relatorios/estoque?posicao_em=31-12-2026", nil), 422)
	expect(t, c.do("GET", "/v1/relatorios/estoque?posicao_em=2026-09-01&situacao_estoque=zerado", nil), 422)
	expect(t, c.do("GET", "/v1/relatorios/movimentacoes-estoque?posicao_em=2026-09-01", nil), 422) // só o relatório Estoque aceita

	// quem só tem a loja A: «todas» não mostra a B; sem relatorios.custos.ver não há custo nem pedindo; a loja B é 403
	sem := usuarioComLojas(t, h, c, "EST05 Sem Custo", []string{"relatorios.estoque.ver", "itens.produtos.ver"}, []string{x.lojaA})
	gs := gerarRel(t, sem, "/v1/relatorios/estoque?posicao_em=2026-09-01")
	if m := gs.mapas(); len(m) != 3 || m[0]["estoque"] != "3" {
		t.Errorf("restrito a loja A (todas = só a A): %+v", m)
	}
	if cartao(gs, "Custo total") != nil {
		t.Errorf("custo vazou no cartão: %+v", gs.Cartoes)
	}
	for _, col := range gs.Blocos[0].Colunas {
		if col.ID == "custo_unit" || col.ID == "custo_total" {
			t.Errorf("coluna de custo vazou: %s", col.ID)
		}
	}
	expect(t, sem.do("GET", "/v1/relatorios/estoque?posicao_em=2026-09-01&colunas=nome,custo_total", nil), 422)
	ehProblema403(t, sem.do("GET", "/v1/relatorios/estoque?posicao_em=2026-09-01&loja_id="+x.lojaB, nil), "posição na loja B")
	com := usuarioComLojas(t, h, c, "EST05 Com Custo", []string{"relatorios.estoque.ver", "itens.produtos.ver", "relatorios.custos.ver"}, []string{x.lojaA})
	if m := linha(com, "todas", "2026-09-01"); m["custo_total"] != "24.00" {
		t.Errorf("restrito com custo: %+v", m)
	}

	// isolamento: outra empresa não enxerga nada
	o, _ := h.empresa("EST05 Outra")
	if n := gerarRel(t, o, "/v1/relatorios/estoque?posicao_em=2026-09-01").Total; n != 0 {
		t.Errorf("outra empresa: %d", n)
	}

	// MCP: o mesmo service, pelo gerar_relatorio, com o novo filtro
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": "estoque", "filtros": map[string]string{"loja_id": x.lojaA, "posicao_em": "2026-09-01", "nome": "arroz"}}})
	if err != nil || res.IsError {
		t.Fatalf("gerar_relatorio estoque em data: %v %v", err, textoMCP(res))
	}
	var viaMCP relResp
	if err := json.Unmarshal([]byte(textoMCP(res)), &viaMCP); err != nil {
		t.Fatal(err)
	}
	if viaMCP.Total != 1 || valorCartao(t, viaMCP, "Quantidade") != "3" {
		t.Errorf("estoque em data pelo MCP: %v", textoMCP(res))
	}
}

// Volume: empresa grande não pode travar. Mede o método escolhido (soma do razão) contra a volta a partir do saldo de hoje.
func TestRelatorioEstoquePosicaoEmDataVolume(t *testing.T) {
	if testing.Short() {
		t.Skip("volume")
	}
	h := setup(t)
	x := novoCenarioLojas(t, h, "EST05V")
	c := x.admin
	b := carregarBase(t, c)
	ctx := context.Background()
	const produtos, porLoja = 120, 150
	for i := 0; i < produtos; i++ {
		expect(t, c.do("POST", "/v1/produtos", produto(b, fmt.Sprintf("Volume %03d", i), map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "0"}}})), 201)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var tenant string
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id::text FROM lojas WHERE id=$1`, x.lojaA).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO item_lojas (tenant_id,item_id,loja_id) SELECT tenant_id,item_id,$2 FROM item_lojas WHERE loja_id=$1 ON CONFLICT DO NOTHING`, x.lojaA, x.lojaB)
	exec(`DELETE FROM estoque_movimentos WHERE tenant_id=$1`, tenant)
	exec(`UPDATE itens SET created_at='2026-01-01T12:00:00Z' WHERE tenant_id=$1`, tenant)
	exec(`INSERT INTO estoque_movimentos (id,tenant_id,loja_id,item_id,tipo,quantidade,saldo_apos,custo_unit,origem,created_at)
 SELECT gen_random_uuid(),il.tenant_id,il.loja_id,il.item_id,CASE WHEN g%3=0 THEN 'saida' ELSE 'entrada' END,1+g%5,0,5,'ajuste','2026-01-01'::timestamptz+g*interval '2 days'
 FROM item_lojas il CROSS JOIN generate_series(1,$2::int) g WHERE il.tenant_id=$1`, tenant, porLoja)
	exec(`UPDATE item_lojas il SET atual=coalesce((SELECT sum(CASE WHEN tipo='entrada' THEN quantidade ELSE -quantidade END) FROM estoque_movimentos m WHERE m.item_id=il.item_id AND m.loja_id=il.loja_id),0) WHERE il.tenant_id=$1`, tenant)
	exec(`INSERT INTO custo_historico (id,tenant_id,loja_id,item_id,custo_depois,origem,created_at)
 SELECT gen_random_uuid(),il.tenant_id,il.loja_id,il.item_id,3+g,'compra','2026-01-01'::timestamptz+g*interval '60 days' FROM item_lojas il CROSS JOIN generate_series(1,4) g WHERE il.tenant_id=$1`, tenant)

	// oráculo independente: soma do razão até 31/05/2026 de um produto na loja A
	var item, esperado string
	if err := h.db.Sys.QueryRow(ctx, `SELECT i.id::text, trim_scale(coalesce(sum(CASE WHEN m.tipo='entrada' THEN m.quantidade ELSE -m.quantidade END) FILTER (WHERE m.created_at<'2026-06-01T03:00:00Z'),0))::text
 FROM itens i JOIN estoque_movimentos m ON m.item_id=i.id AND m.loja_id=$1 WHERE i.nome='Volume 007' GROUP BY i.id`, x.lojaA).Scan(&item, &esperado); err != nil {
		t.Fatal(err)
	}
	ini := time.Now()
	g := gerarRel(t, c, "/v1/relatorios/estoque?loja_id=todas&posicao_em=2026-05-31&per_page=50&colunas=nome,estoque,custo_total")
	durSoma := time.Since(ini)
	if g.Total != produtos || len(g.linhas()) != 50 {
		t.Fatalf("total %d, linhas %d", g.Total, len(g.linhas()))
	}
	if cartao(g, "Quantidade") == nil || valorCartao(t, g, "Custo total") == "0.00" {
		t.Errorf("cartões: %+v", g.Cartoes)
	}
	// o saldo da loja A bate com o oráculo (o item 007 em «todas» soma A e B, que têm o mesmo razão)
	for _, m := range gerarRel(t, c, "/v1/relatorios/estoque?loja_id="+x.lojaA+"&nome=Volume%20007&posicao_em=2026-05-31&colunas=nome,estoque").mapas() {
		if m["estoque"] != esperado {
			t.Errorf("saldo de %s: %s, razão %s", item, m["estoque"], esperado)
		}
	}
	// a volta a partir do saldo de hoje (alternativa), para registrar a medição
	ini = time.Now()
	var n int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM (SELECT il.item_id, il.loja_id, il.atual-coalesce(sum(CASE WHEN m.tipo='entrada' THEN m.quantidade ELSE -m.quantidade END),0) saldo
 FROM item_lojas il LEFT JOIN estoque_movimentos m ON m.item_id=il.item_id AND m.loja_id=il.loja_id AND m.created_at>='2026-06-01T03:00:00Z' WHERE il.tenant_id=$1 GROUP BY il.item_id,il.loja_id,il.atual) z`, tenant).Scan(&n); err != nil {
		t.Fatal(err)
	}
	durVolta := time.Since(ini)
	t.Logf("EST-05 volume (%d produtos x 2 lojas x %d movimentos): relatório pela soma do razão (com custo e contagem) %v; volta pelo saldo de hoje (só saldo, SQL cru) %v", produtos, porLoja, durSoma, durVolta)
	if durSoma > 15*time.Second {
		t.Errorf("relatório lento demais: %v", durSoma)
	}
}
