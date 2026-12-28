package app_test

import (
	"context"
	"strings"
	"testing"
)

// TEST-31: as ferramentas de cheque e de comissão que nenhum teste chamava. Gravar pelo agente vira pedido de aprovação humana;
// o efeito conferido é o da rota HTTP e do banco, depois da aprovação.

func TestMCPChequeListarDepositarEDevolver(t *testing.T) {
	h := setup(t)
	x := novoChequeCen(t, h, "MCP Cheque")
	regrasMCP(t, x.c, true, map[string]string{"financeiro": "pedir"})
	ag, _ := novoAgente(t, h, x.c, "Agente cheque")
	lanc := x.parcela(t, "500,00")
	id := x.criar(t, lanc, map[string]any{"valor": "500,00"})

	// listar_cheques: a carteira, o mesmo total da rota HTTP, e o filtro de estado
	l := mapaMCP(t, ag, "listar_cheques", map[string]any{"status": "em_carteira"})
	itens := mapasDe(l, "items")
	if len(itens) != 1 || itens[0]["id"] != id || itens[0]["numero"] != "000123" || itens[0]["emitente"] != "Mercado Silva LTDA" || itens[0]["status"] != "em_carteira" {
		t.Fatalf("listar_cheques: %v", l)
	}
	if http := x.c.do("GET", "/v1/financeiro/cheques?status=em_carteira", nil); http.M()["total"] != l["total"] || l["total"].(float64) != 1 {
		t.Fatalf("o total do MCP e o da rota divergem: %v / %s", l["total"], http.Body)
	}
	if vazio := mapasDe(mapaMCP(t, ag, "listar_cheques", map[string]any{"status": "devolvido"}), "items"); len(vazio) != 0 {
		t.Fatalf("nenhum devolvido ainda: %v", vazio)
	}

	// depositar antes do bom para exige confirmar_antecipado: sem ele o pedido aprovado é recusado e o cheque segue na carteira
	if _, e := aprovada(t, x.c, ag, "depositar_cheque", map[string]any{"id": id, "conta_bancaria_id": x.fin.conta}); e == "" {
		t.Fatal("depositar antes do bom para sem confirmar_antecipado devia ser recusado")
	}
	if n := len(mapasDe(mapaMCP(t, ag, "listar_cheques", map[string]any{"status": "em_carteira"}), "items")); n != 1 {
		t.Fatalf("o cheque devia continuar na carteira: %d", n)
	}
	// com a confirmação: nada muda antes da aprovação e depois o cheque está depositado
	pid := pendenteDe(t, ag.chama("depositar_cheque", map[string]any{"id": id, "conta_bancaria_id": x.fin.conta, "confirmar_antecipado": true}))
	if n := len(mapasDe(mapaMCP(t, ag, "listar_cheques", map[string]any{"status": "depositado"}), "items")); n != 0 {
		t.Fatalf("nada pode mudar antes da aprovação: %d depositados", n)
	}
	expect(t, x.c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	dep := mapasDe(mapaMCP(t, ag, "listar_cheques", map[string]any{"status": "depositado"}), "items")
	if len(dep) != 1 || dep[0]["id"] != id {
		t.Fatalf("depois da aprovação o cheque devia estar depositado: %v", dep)
	}
	if l := x.lancamento(t, lanc, "receber"); l["saldo"] != "500.00" {
		t.Fatalf("a parcela só baixa na compensação: saldo %v", l["saldo"])
	}

	// devolver: exige o motivo; só depois de compensado a parcela está baixada e o estorno a reabre
	x.acao(t, id, "compensar", nil, 200)
	if l := x.lancamento(t, lanc, "receber"); l["saldo"] != "0.00" {
		t.Fatalf("parcela quitada: %v", l["saldo"])
	}
	if _, e := aprovada(t, x.c, ag, "devolver_cheque", map[string]any{"id": id, "motivo": ""}); e == "" {
		t.Fatal("devolver sem motivo devia ser recusado")
	}
	dev := aprovadaOK(t, x.c, ag, "devolver_cheque", map[string]any{"id": id, "motivo": "11 sem fundos"})
	if dev["status"] != "devolvido" || dev["devolvido_motivo"] != "11 sem fundos" {
		t.Fatalf("devolver_cheque: %v", dev)
	}
	if l := x.lancamento(t, lanc, "receber"); l["saldo"] != "500.00" || l["valor_pago"] != "0.00" {
		t.Fatalf("a parcela devia reabrir: saldo %v pago %v", l["saldo"], l["valor_pago"])
	}
	if n := contar(t, h, `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NOT NULL`, lanc); n != 1 {
		t.Fatalf("a baixa estornada tem de ficar na trilha: %d", n)
	}
	if n := baixasDoCheque(t, h, lanc); n != 0 {
		t.Fatalf("não pode sobrar baixa ativa: %d", n)
	}
	if devolvidos := mapasDe(mapaMCP(t, ag, "listar_cheques", map[string]any{"status": "devolvido"}), "items"); len(devolvidos) != 1 || devolvidos[0]["id"] != id {
		t.Fatalf("listar_cheques devolvidos: %v", devolvidos)
	}
	// devolvido não devolve de novo
	if _, e := aprovada(t, x.c, ag, "devolver_cheque", map[string]any{"id": id, "motivo": "de novo"}); e == "" {
		t.Fatal("cheque já devolvido não devolve outra vez")
	}

	// isolamento: o agente de outra empresa não vê o cheque nem mexe nele
	y := novoChequeCen(t, h, "MCP Cheque B")
	regrasMCP(t, y.c, true, map[string]string{"financeiro": "pedir"})
	agB, _ := novoAgente(t, h, y.c, "Agente cheque B")
	if l := mapaMCP(t, agB, "listar_cheques", map[string]any{}); l["total"].(float64) != 0 || len(mapasDe(l, "items")) != 0 {
		t.Fatalf("a empresa B vê cheque de A: %v", l)
	}
	if _, e := aprovada(t, y.c, agB, "depositar_cheque", map[string]any{"id": id, "conta_bancaria_id": y.fin.conta, "confirmar_antecipado": true}); e == "" {
		t.Fatal("a empresa B não deposita o cheque de A")
	}
}

func TestMCPComissoesPreviaEFechar(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("MCP Comissao Fechar")
	f := montarComissoes(t, h, c) // março de 2020: Ana (integral, 1,64) e Bruno (ao receber, 10,00)
	regrasMCP(t, c, true, map[string]string{"vendas_compras": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente comissão")
	periodo := map[string]any{"de": "2020-03-01", "ate": "2020-03-31"}

	// a prévia (e o total que o fechamento vai gerar) existe na rota da pessoa com a permissão...
	pr := c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-03-01&ate=2020-03-31", nil)
	expect(t, pr, 200)
	if pr.M()["total"] != "11.64" {
		t.Fatalf("prévia: %s", pr.Body)
	}
	// ...e a chave do agente (SEG-25) não vê a de todos (vendas.comissoes.todos fica fora do escopo mcp:read), mas a chave
	// criada por uma vendedora vê a prévia só das comissões dela: o total bate com o da lista de comissões dela e nada de outro
	// vendedor aparece. (Antes do SEG-25 a ferramenta devolvia 403 sempre que chamada por chave; TEST-31 fixava esse 403.)
	grupoGanha(t, c, "Vendedor", "config.chaves_api")
	agAna, _ := novoAgente(t, h, f.anaC, "Agente da Ana", "mcp:read")
	prAna := mapaMCP(t, agAna, "previa_fechamento_comissoes", periodo)
	vs := mapasDe(prAna, "vendedores")
	lista := f.anaC.do("GET", "/v1/vendas/comissoes?de=2020-03-01&ate=2020-03-31", nil).M()
	if len(vs) != 1 || vs[0]["vendedor_id"] != f.ana || prAna["total"] != "1.64" || prAna["total"] != lista["total_comissao"] {
		t.Fatalf("a chave da Ana devia ver só a prévia dela (1.64, igual à lista): %v / lista %v", prAna, lista["total_comissao"])
	}
	if tx := textoMCP(agAna.chama("previa_fechamento_comissoes", periodo)); strings.Contains(tx, "Bruno") || strings.Contains(tx, f.bruno) {
		t.Fatalf("a prévia da chave da Ana vazou o outro vendedor: %s", tx)
	}
	// pedir o vendedor de outro: 403 e nada vaza; pedir o próprio funciona
	res := agAna.chama("previa_fechamento_comissoes", map[string]any{"de": "2020-03-01", "ate": "2020-03-31", "vendedor_id": f.bruno})
	if !res.IsError || !strings.Contains(textoMCP(res), "Você pode consultar apenas a própria prévia.") || strings.Contains(textoMCP(res), "10.00") {
		t.Fatalf("o vendedor de outro devia dar 403 sem dados: %s", textoMCP(res))
	}
	if p := mapaMCP(t, agAna, "previa_fechamento_comissoes", map[string]any{"de": "2020-03-01", "ate": "2020-03-31", "vendedor_id": f.ana}); p["total"] != "1.64" {
		t.Fatalf("o próprio vendedor_id devia valer: %v", p)
	}
	// isolamento entre empresas: a chave de outra empresa (com funcionário próprio) não enxerga a Ana nem o Bruno
	outraPrev, _ := h.empresa("MCP Comissao Previa B")
	agOutra, _ := novoAgente(t, h, outraPrev, "Agente comissão prévia B", "mcp:read")
	if p := mapaMCP(t, agOutra, "previa_fechamento_comissoes", periodo); len(mapasDe(p, "vendedores")) != 0 || p["total"] != "0.00" {
		t.Fatalf("a empresa B viu a prévia da A: %v", p)
	}
	var n int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM comissao_fechamentos`).Scan(&n)
	if n != 0 {
		t.Fatalf("a prévia gravou: %d", n)
	}

	// fechar_comissoes: pedido pendente, nada gravado; aprovado, uma conta a pagar por vendedor com o total da prévia
	pid := pendenteDe(t, ag.chama("fechar_comissoes", periodo))
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM comissao_fechamentos`).Scan(&n)
	if n != 0 {
		t.Fatalf("nada pode fechar antes da aprovação: %d", n)
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	var contas int
	var soma string
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*), coalesce(sum(valor), 0)::text FROM lancamentos WHERE descricao LIKE 'Comissões de %' AND cancelado_em IS NULL`).Scan(&contas, &soma); err != nil {
		t.Fatal(err)
	}
	if contas != 2 || soma != "11.64" {
		t.Fatalf("contas a pagar das comissões: %d somando %s (esperava 2 e 11.64)", contas, soma)
	}
	var fechamentos, itens int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM comissao_fechamentos WHERE desfeito_em IS NULL`).Scan(&fechamentos)
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM comissao_fechamento_itens WHERE desfeito_em IS NULL`).Scan(&itens)
	if fechamentos != 2 || itens != 3 {
		t.Fatalf("fechamentos=%d itens=%d", fechamentos, itens)
	}
	// a prévia da Ana depois de fechar: nada a fechar, as duas vendas já estão num fechamento
	v := c.do("GET", "/v1/vendas/comissoes/fechamento/previa?de=2020-03-01&ate=2020-03-31&vendedor_id="+f.ana, nil).M()["vendedores"].([]any)[0].(map[string]any)
	if v["situacao"] != "vazio" || v["ja_fechadas"].(float64) != 2 {
		t.Fatalf("prévia depois de fechar: %v", v)
	}
	// fechar de novo o mesmo período não duplica: o pedido aprovado é recusado
	if _, e := aprovada(t, c, ag, "fechar_comissoes", map[string]any{"de": "2020-03-01", "ate": "2020-03-31", "vendedor_ids": []string{f.ana}}); e == "" {
		t.Fatal("fechar o mesmo período de novo devia ser recusado")
	}
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM lancamentos WHERE descricao LIKE 'Comissões de %' AND cancelado_em IS NULL`).Scan(&contas)
	if contas != 2 {
		t.Fatalf("o fechamento duplicou: %d contas", contas)
	}
	// período futuro e vendedor de outra empresa não fecham
	if _, e := aprovada(t, c, ag, "fechar_comissoes", map[string]any{"de": "2020-03-01", "ate": "2999-01-01"}); e == "" {
		t.Fatal("período futuro devia ser recusado")
	}
	outra, _ := h.empresa("MCP Comissao Fechar B")
	regrasMCP(t, outra, true, map[string]string{"vendas_compras": "pedir"})
	agB, _ := novoAgente(t, h, outra, "Agente comissão B")
	if _, e := aprovada(t, outra, agB, "fechar_comissoes", map[string]any{"de": "2020-03-01", "ate": "2020-03-31", "vendedor_ids": []string{f.ana}}); e == "" {
		t.Fatal("a empresa B não fecha a comissão do vendedor de A")
	}
}

// SEG-25: a chave criada por quem não tem funcionário ligado não tem «própria» prévia: 403, sem dados de ninguém.
func TestMCPComissoesPreviaChaveSemFuncionario(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Comissao Previa Sem Func")
	montarComissoes(t, h, c)
	periodo := map[string]any{"de": "2020-03-01", "ate": "2020-03-31"}
	semVinculoFuncionario(t, h, c)
	semFunc, _ := novoAgente(t, h, c, "Agente sem funcionário", "mcp:read")
	res := semFunc.chama("previa_fechamento_comissoes", periodo)
	if !res.IsError || !strings.Contains(textoMCP(res), "não está vinculado a um funcionário") || strings.Contains(textoMCP(res), "Ana") {
		t.Fatalf("chave sem funcionário devia dar 403 sem dados: %s", textoMCP(res))
	}
}
