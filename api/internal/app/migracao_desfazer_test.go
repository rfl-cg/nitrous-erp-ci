package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/db/dbtest"
)

// TROCA-78: «Desfazer a importação» de estoque e contas em aberto por loja, a conferência das contas por loja, a lista dos saldos
// que a prévia vai pular e o que se faz com a devolução de uma venda que só existe no histórico.

const rotaDesfazer = "/v1/migracao-gestaoclick/api/desfazer"

func (k *cenarioGC) previaDesfazer(t *testing.T, c *client, recurso, loja string) map[string]any {
	t.Helper()
	r := c.do("GET", rotaDesfazer+"/previa?recurso="+recurso+"&loja_id="+loja, nil)
	expect(t, r, 200)
	return r.M()
}

// desfazer confirma com o nome da loja e espera terminar.
func (k *cenarioGC) desfazer(t *testing.T, recurso, loja string) map[string]any {
	t.Helper()
	nome := k.previaDesfazer(t, k.c, recurso, loja)["loja_nome"].(string)
	r := k.c.do("POST", rotaDesfazer, map[string]any{"recurso": recurso, "loja_id": loja, "confirmacao": strings.ToUpper(nome), "motivo": "Contagem errada na origem"})
	expect(t, r, 202)
	id := r.M()["id"].(string)
	var m map[string]any
	dbtest.Esperar(t, func() bool {
		x := k.c.do("GET", "/v1/migracao-gestaoclick/api/desfazimentos/"+id, nil)
		expect(t, x, 200)
		m = x.M()
		return m["status"] != "pendente" && m["status"] != "executando"
	}, 60*time.Second, func() string { return "o desfazer não terminou" })
	if m["status"] != "concluida" {
		t.Fatalf("desfazer: %v", m)
	}
	return m
}

// saldo é o estoque do produto (e variação) na loja.
func (k *cenarioGC) saldo(t *testing.T, loja, nome, variacao string) string {
	t.Helper()
	var s string
	if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT coalesce((SELECT atual FROM item_lojas l WHERE l.item_id = i.id AND l.loja_id = $2), 0)::float8::text
		FROM itens i WHERE i.tenant_id = $1 AND i.nome = $3 AND coalesce(i.variacao, '') = $4 AND i.deleted_at IS NULL`, k.tenant, loja, nome, variacao).Scan(&s); err != nil {
		t.Fatalf("saldo de %s %s: %v", nome, variacao, err)
	}
	return s
}

func (k *cenarioGC) itemID(t *testing.T, nome, variacao string) string {
	t.Helper()
	var id string
	if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM itens WHERE tenant_id = $1 AND nome = $2 AND coalesce(variacao, '') = $3 AND deleted_at IS NULL`,
		k.tenant, nome, variacao).Scan(&id); err != nil {
		t.Fatalf("item %s %s: %v", nome, variacao, err)
	}
	return id
}

func (k *cenarioGC) ajustar(t *testing.T, tipo, item, quantidade string) {
	t.Helper()
	expect(t, k.c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": tipo, "itens": []map[string]any{{"item_id": item, "quantidade": quantidade}}}), 201)
}

func TestMigracaoGCDesfazerEstoquePorLoja(t *testing.T) {
	k := novoCenarioGC(t, "GC Desfaz Estoque")
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"categorias", "produtos", "estoque"}, map[string]any{}))
	const blusao, camiseta = "Blusão Moletom", "Camiseta Básica"

	if p := k.previaDesfazer(t, k.c, "estoque", k.lojaA); p["total"].(float64) != 2 || p["desfazer"].(float64) != 2 || p["quantidade"] != "13" {
		t.Fatalf("prévia antes do movimento: %v", p)
	}
	// produto que já teve movimento no Nitrous fica, e vai para a lista de contagem manual
	k.ajustar(t, "saida", k.itemID(t, blusao, "Creme"), "1")
	p := k.previaDesfazer(t, k.c, "estoque", k.lojaA)
	bloqueados := p["bloqueados"].([]any)
	if p["desfazer"].(float64) != 1 || p["nao_desfazer"].(float64) != 1 || len(bloqueados) != 1 || !strings.Contains(bloqueados[0].(map[string]any)["ref"].(string), blusao) {
		t.Fatalf("prévia com movimento: %v", p)
	}

	// a confirmação é o nome da loja, e o motivo é obrigatório
	expect(t, k.c.do("POST", rotaDesfazer, map[string]any{"recurso": "estoque", "loja_id": k.lojaA, "confirmacao": "outra", "motivo": "x"}), 422)
	expect(t, k.c.do("POST", rotaDesfazer, map[string]any{"recurso": "estoque", "loja_id": k.lojaA, "confirmacao": p["loja_nome"], "motivo": "  "}), 422)
	if k.saldo(t, k.lojaA, camiseta, "") != "10" {
		t.Fatal("a recusa não pode mexer no saldo")
	}

	// outra empresa não enxerga a loja nem a operação
	outra, _ := k.h.empresa("GC Desfaz Outra")
	expect(t, outra.do("GET", rotaDesfazer+"/previa?recurso=estoque&loja_id="+k.lojaA, nil), 422)

	x := k.desfazer(t, "estoque", k.lojaA)
	if pr := progressoDe(x, "estoque"); pr["criados"].(float64) != 1 || pr["ignorados"].(float64) != 1 {
		t.Fatalf("andamento: %v", x)
	}
	expect(t, outra.do("GET", "/v1/migracao-gestaoclick/api/desfazimentos/"+x["id"].(string), nil), 404)
	if a, c, b := k.saldo(t, k.lojaA, camiseta, ""), k.saldo(t, k.lojaA, blusao, "Creme"), k.saldo(t, k.lojaB, camiseta, ""); a != "0" || c != "2" || b != "5" {
		t.Fatalf("saldos depois de desfazer: camiseta A %s, blusão A %s, camiseta B %s", a, c, b)
	}
	// o estorno é um movimento novo: o da importação continua no extrato
	if n := k.contar(t, `SELECT count(*) FROM estoque_movimentos WHERE tenant_id = $1 AND origem = 'estorno_migracao'`); n != 1 {
		t.Fatalf("estornos: %d", n)
	}
	// repetir não desfaz duas vezes
	if p := k.previaDesfazer(t, k.c, "estoque", k.lojaA); p["desfazer"].(float64) != 0 {
		t.Fatalf("segunda prévia: %v", p)
	}
	if pr := progressoDe(k.desfazer(t, "estoque", k.lojaA), "estoque"); pr["criados"].(float64) != 0 {
		t.Fatalf("segunda vez: %v", pr)
	}

	// a importação seguinte traz o que a origem tem agora, só para o que foi desfeito
	k.f.set("relatorios/estoque?loja_id=10",
		map[string]any{"produto_id": "320", "nome": camiseta, "variacao": nil, "estoque": 12, "valor_custo": 22},
		map[string]any{"produto_id": "330", "nome": blusao, "variacao": "Creme", "estoque": 7, "valor_custo": 85})
	concluiu(t, k.rodarCom(t, []string{"estoque"}, map[string]any{}))
	if a, c, b := k.saldo(t, k.lojaA, camiseta, ""), k.saldo(t, k.lojaA, blusao, "Creme"), k.saldo(t, k.lojaB, camiseta, ""); a != "12" || c != "2" || b != "5" {
		t.Fatalf("saldos depois de importar de novo: camiseta A %s, blusão A %s, camiseta B %s", a, c, b)
	}
}

// A prévia da importação diz, antes, quais saldos ficarão de fora porque o produto já teve movimento naquela loja.
func TestMigracaoGCPreviaListaSaldoIgnorado(t *testing.T) {
	k := novoCenarioGC(t, "GC Saldo Ignorado")
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"categorias", "produtos"}, map[string]any{}))
	k.ajustar(t, "entrada", k.itemID(t, "Blusão Moletom", "Creme"), "1")

	expect(t, k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": []string{"estoque"}}), 200)
	var m map[string]any
	dbtest.Esperar(t, func() bool {
		r := k.c.do("GET", "/v1/migracao-gestaoclick/api/previa", nil)
		expect(t, r, 200)
		m = r.M()
		return m["status"] != "lendo"
	}, 60*time.Second, func() string { return "a prévia não terminou" })
	l, _ := m["estoque_ignorado"].([]any)
	if len(l) != 1 {
		t.Fatalf("saldos ignorados: %v", m)
	}
	if i := l[0].(map[string]any); i["ref"] != "Blusão Moletom - Creme" || i["quantidade"] != "3" || i["loja_nome"] == "" {
		t.Fatalf("saldo ignorado: %v", i)
	}
}

func TestMigracaoGCDesfazerContasPorLojaEConferencia(t *testing.T) {
	k := novoCenarioGC(t, "GC Desfaz Contas")
	conta := func(id, valor, loja string) map[string]any {
		return map[string]any{"id": id, "codigo": "R" + id, "descricao": "Venda a prazo " + id, "valor_total": valor, "cliente_id": "101", "liquidado": "0", "data_vencimento": diaRelogio(-10), "loja_id": loja}
	}
	k.f.set("recebimentos?loja_id=10?liquidado=ab", conta("9001", "150.00", "10"), conta("9003", "60.00", "10"), conta("9004", "40.00", "10"))
	k.f.set("recebimentos?loja_id=20?liquidado=ab", conta("9201", "70.00", "20"))
	k.conectar(t)
	recursos := []string{"categorias", "clientes", "fornecedores", "contas_receber", "contas_pagar"}
	concluiu(t, k.rodarCom(t, recursos, map[string]any{}))

	lancamento := func(externo string) string {
		var id string
		if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT nitrous_id::text FROM migracao_gc_ids WHERE tenant_id = $1 AND recurso = 'contas_receber' AND split_part(externo_id, '@', 1) = $2`,
			k.tenant, externo).Scan(&id); err != nil {
			t.Fatalf("conta %s no mapa: %v", externo, err)
		}
		return id
	}
	baixada, editada, intacta := lancamento("9001"), lancamento("9003"), lancamento("9004")

	// L6: a conferência separa as contas em aberto por loja
	linhas := k.conferirAgora(t)
	for recurso, quer := range map[string]string{"contas_receber_aberto_qtd:10": "3", "contas_receber_aberto_valor:10": "250.00", "contas_receber_aberto_qtd:20": "1", "contas_receber_aberto_valor:20": "70.00"} {
		if l := linhaConf(linhas, recurso); l == nil || l["origem"] != quer || l["destino"] != quer {
			t.Fatalf("%s: %v, esperava %s", recurso, l, quer)
		}
	}

	expect(t, k.c.do("POST", "/v1/financeiro/contas-a-receber/"+baixada+"/baixas", map[string]any{}), 200)
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET updated_at = created_at + interval '1 minute' WHERE id = $1`, editada); err != nil {
		t.Fatal(err)
	}
	p := k.previaDesfazer(t, k.c, "contas_receber", k.lojaA)
	if p["total"].(float64) != 3 || p["desfazer"].(float64) != 1 || p["nao_desfazer"].(float64) != 2 || p["valor"] != "40.00" {
		t.Fatalf("prévia das contas: %v", p)
	}
	x := k.desfazer(t, "contas_receber", k.lojaA)
	if pr := progressoDe(x, "contas_receber"); pr["criados"].(float64) != 1 || pr["ignorados"].(float64) != 2 {
		t.Fatalf("andamento: %v", x)
	}
	vivas := func(loja string) int {
		return k.contar(t, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND tipo = 'receber' AND deleted_at IS NULL AND loja_id = $2`, loja)
	}
	if vivas(k.lojaA) != 2 || vivas(k.lojaB) != 1 {
		t.Fatalf("contas depois de desfazer: A %d, B %d", vivas(k.lojaA), vivas(k.lojaB))
	}
	if n := k.contar(t, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NOT NULL`, intacta); n != 1 {
		t.Fatal("a conta intacta deveria ter sido excluída pelo financeiro")
	}

	// só a desfeita volta na importação seguinte, com o valor atual da origem
	k.f.set("recebimentos?loja_id=10?liquidado=ab", conta("9001", "150.00", "10"), conta("9003", "60.00", "10"), conta("9004", "45.00", "10"))
	if pr := progressoDe(k.rodarCom(t, []string{"contas_receber"}, map[string]any{}), "contas_receber"); pr["criados"].(float64) != 1 {
		t.Fatalf("segunda importação: %v", pr)
	}
	if vivas(k.lojaA) != 3 || lancamento("9004") == intacta {
		t.Fatalf("a conta desfeita deveria voltar: %d", vivas(k.lojaA))
	}

	// L6: loja certa numa e errada na outra aparece
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET valor = valor + 1 WHERE id = (SELECT nitrous_id FROM migracao_gc_ids WHERE recurso = 'contas_receber' AND split_part(externo_id, '@', 1) = '9201' AND tenant_id = $1)`, k.tenant); err != nil {
		t.Fatal(err)
	}
	linhas = k.conferirAgora(t)
	certa, errada := linhaConf(linhas, "contas_receber_aberto_valor:10"), linhaConf(linhas, "contas_receber_aberto_valor:20")
	if certa["estado"] != "ok" || errada["estado"] == "ok" {
		t.Fatalf("conferência por loja: certa %v, errada %v", certa, errada)
	}

	// a ferramenta MCP mostra a mesma prévia, só lendo
	s := k.h.sessaoMCP(t, k.c, "mcp:read", "mcp:write")
	res, err := chamarMCP(s, "previa_desfazer_migracao_gestaoclick", map[string]any{"recurso": "contas_receber", "loja_id": k.lojaB})
	if err != nil || !strings.Contains(fmt.Sprint(res), "total") {
		t.Fatalf("MCP: %v %v", res, err)
	}
	if vivas(k.lojaB) != 1 {
		t.Fatal("a prévia não pode mexer nas contas")
	}
}

// L11: a venda feita no GestãoClick só existe no histórico, sem venda no Nitrous: não há devolução sobre ela. O que se faz hoje é
// emitir o vale avulso e dar entrada do produto por ajuste de estoque.
func TestMigracaoGCDevolucaoDeVendaDoHistorico(t *testing.T) {
	k := novoCenarioGC(t, "GC Devolucao Historico")
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"categorias", "clientes", "produtos", "estoque", "vendas"}, map[string]any{"historico_desde": "2026-01-01"}))
	expect(t, k.c.do("GET", "/v1/devolucoes/venda?por=venda&numero=1", nil), 404)

	expect(t, k.c.do("POST", "/v1/vales-compra", map[string]any{"valor": "49.90", "observacao": "Troca da venda nº 1 do GestãoClick"}), 201)
	k.ajustar(t, "entrada", k.itemID(t, "Camiseta Básica", ""), "1")
	if s := k.saldo(t, k.lojaA, "Camiseta Básica", ""); s != "11" {
		t.Fatalf("saldo depois da entrada: %s", s)
	}
}
