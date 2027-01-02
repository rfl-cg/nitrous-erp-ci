package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ORC-01: revisões do orçamento (retrato imutável, histórico, comparação, restaurar).

type revisaoT struct {
	ID      string
	Numero  int
	Motivo  string
	Total   string
	Linhas  int
	Retrato struct {
		Total string
		Itens []map[string]any
	}
}

type comparacaoT struct {
	Campos     []struct{ Campo, Antes, Depois string }
	Linhas     []struct{ Nome, Mudanca string }
	TotalDe    string `json:"total_de"`
	TotalPara  string `json:"total_para"`
	Diferenca  string
	SemMudanca bool `json:"sem_mudanca"`
}

func corpoOrcamento(x cenarioVenda, itens ...map[string]any) map[string]any {
	return map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "validade": "10 dias", "observacoes": "Entrega em 5 dias", "itens": itens}
}

func TestRevisoesOrcamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisoes Orcamento")
	x := montarVendas(t, c)

	r := c.do("POST", "/v1/orcamentos", corpoOrcamento(x, map[string]any{"item_id": x.arroz, "quantidade": "2"}))
	expect(t, r, 201)
	orc := r.M()["id"].(string)
	numero := r.M()["numero_orcamento"]
	token := r.M()["token"]

	// sem revisão ainda
	var lista []revisaoT
	r = c.do("GET", "/v1/orcamentos/"+orc+"/revisoes", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("lista vazia esperada: %v", lista)
	}

	// revisão 1: não muda o pedido (número, link, total)
	r = c.do("POST", "/v1/orcamentos/"+orc+"/revisoes", map[string]any{"motivo": "Primeira proposta"})
	expect(t, r, 201)
	var r1 revisaoT
	r.JSON(&r1)
	if r1.Numero != 1 || r1.Motivo != "Primeira proposta" || r1.Linhas != 1 || r1.Retrato.Total == "" {
		t.Fatalf("revisão 1: %+v", r1)
	}
	var depois map[string]any
	c.do("GET", "/v1/orcamentos/"+orc, nil).JSON(&depois)
	if depois["numero_orcamento"] != numero || depois["token"] != token || depois["total"] != r1.Total {
		t.Fatalf("criar revisão mudou o pedido: %v", depois)
	}

	// renegocia: troca a quantidade, soma um item e muda a observação
	corpo := corpoOrcamento(x, map[string]any{"item_id": x.arroz, "quantidade": "5"}, map[string]any{"item_id": x.servico, "quantidade": "1"})
	corpo["observacoes"] = "Entrega em 2 dias"
	expect(t, c.do("PUT", "/v1/orcamentos/"+orc, corpo), 200)
	r = c.do("POST", "/v1/orcamentos/"+orc+"/revisoes", map[string]any{"motivo": "Cliente pediu mais"})
	expect(t, r, 201)
	var r2 revisaoT
	r.JSON(&r2)
	if r2.Numero != 2 || r2.Linhas != 2 || r2.Total == r1.Total {
		t.Fatalf("revisão 2: %+v", r2)
	}

	// histórico: a mais nova primeiro; a revisão 1 continua como era
	c.do("GET", "/v1/orcamentos/"+orc+"/revisoes", nil).JSON(&lista)
	if len(lista) != 2 || lista[0].Numero != 2 || lista[1].Numero != 1 {
		t.Fatalf("ordem do histórico: %+v", lista)
	}
	var v1 revisaoT
	c.do("GET", "/v1/orcamentos/"+orc+"/revisoes/1", nil).JSON(&v1)
	if v1.Retrato.Total != r1.Total || len(v1.Retrato.Itens) != 1 {
		t.Fatalf("revisão 1 mudou: %+v", v1)
	}
	expect(t, c.do("GET", "/v1/orcamentos/"+orc+"/revisoes/9", nil), 404)

	// comparação: arroz alterado, serviço adicionado, observação e total mudaram
	var cmp comparacaoT
	r = c.do("GET", "/v1/orcamentos/"+orc+"/revisoes/comparar?de=1&para=2", nil)
	expect(t, r, 200)
	r.JSON(&cmp)
	mud := map[string]string{}
	for _, l := range cmp.Linhas {
		mud[l.Nome] = l.Mudanca
	}
	if mud["Arroz 5 kg"] != "alterada" || mud["Instalação"] != "adicionada" || len(cmp.Linhas) != 2 {
		t.Fatalf("linhas: %v", mud)
	}
	campos := map[string]bool{}
	for _, f := range cmp.Campos {
		campos[f.Campo] = true
	}
	if !campos["observacoes"] || !campos["total"] || cmp.SemMudanca || cmp.TotalDe != r1.Total || cmp.TotalPara != r2.Total || cmp.Diferenca == "" {
		t.Fatalf("campos: %+v", cmp)
	}
	// invertendo, a linha do serviço vira «removida»
	c.do("GET", "/v1/orcamentos/"+orc+"/revisoes/comparar?de=2&para=1", nil).JSON(&cmp)
	mud = map[string]string{}
	for _, l := range cmp.Linhas {
		mud[l.Nome] = l.Mudanca
	}
	if mud["Instalação"] != "removida" {
		t.Fatalf("invertida: %v", mud)
	}
	// a mesma revisão contra ela mesma e a revisão 2 contra o orçamento atual: sem mudança
	c.do("GET", "/v1/orcamentos/"+orc+"/revisoes/comparar?de=2&para=2", nil).JSON(&cmp)
	if !cmp.SemMudanca {
		t.Fatalf("a mesma revisão: %+v", cmp)
	}
	c.do("GET", "/v1/orcamentos/"+orc+"/revisoes/comparar?de=2", nil).JSON(&cmp)
	if !cmp.SemMudanca {
		t.Fatalf("revisão 2 contra o atual: %+v", cmp)
	}
	expect(t, c.do("GET", "/v1/orcamentos/"+orc+"/revisoes/comparar?de=7&para=1", nil), 404)

	// restaurar a revisão 1: o orçamento volta ao que era, nada é apagado e a restauração vira revisão nova.
	// Edita antes, para provar que o estado atual (ainda sem revisão) é guardado.
	corpo["observacoes"] = "Rascunho sem revisão"
	expect(t, c.do("PUT", "/v1/orcamentos/"+orc, corpo), 200)
	r = c.do("POST", "/v1/orcamentos/"+orc+"/revisoes/1/restaurar", map[string]any{})
	expect(t, r, 201)
	var r4 revisaoT
	r.JSON(&r4)
	if r4.Numero != 4 || !strings.Contains(r4.Motivo, "Restaurada a revisão 1") {
		t.Fatalf("restaurar: %+v", r4)
	}
	c.do("GET", "/v1/orcamentos/"+orc, nil).JSON(&depois)
	if depois["total"] != r1.Total || depois["observacoes"] != "Entrega em 5 dias" || len(depois["itens"].([]any)) != 1 || depois["token"] != token {
		t.Fatalf("orçamento restaurado: %v", depois)
	}
	c.do("GET", "/v1/orcamentos/"+orc+"/revisoes", nil).JSON(&lista)
	if len(lista) != 4 || !strings.Contains(lista[1].Motivo, "Antes de restaurar") {
		t.Fatalf("histórico após restaurar: %+v", lista)
	}
	var v3 revisaoT
	c.do("GET", "/v1/orcamentos/"+orc+"/revisoes/3", nil).JSON(&v3)
	if len(v3.Retrato.Itens) != 2 {
		t.Fatalf("o estado anterior à restauração foi guardado: %+v", v3)
	}

	// venda concretizada recusa nova revisão e restauração (a consulta continua)
	expect(t, c.do("POST", "/v1/orcamentos/"+orc+"/gerar-venda", map[string]any{}), 200)
	expect(t, c.do("POST", "/v1/orcamentos/"+orc+"/revisoes", map[string]any{}), 409)
	expect(t, c.do("POST", "/v1/orcamentos/"+orc+"/revisoes/1/restaurar", map[string]any{}), 409)
	expect(t, c.do("GET", "/v1/orcamentos/"+orc+"/revisoes", nil), 200)
}

// Restaurar com a versão desatualizada recusa (409) e não deixa nada para trás: nem revisão «Antes de restaurar», nem mudança.
func TestRevisoesOrcamentoRestaurarVersao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisoes Versao")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/orcamentos", corpoOrcamento(x, map[string]any{"item_id": x.arroz, "quantidade": "2"}))
	expect(t, r, 201)
	orc := r.M()["id"].(string)
	velha := r.M()["atualizado_em"].(string)
	expect(t, c.do("POST", "/v1/orcamentos/"+orc+"/revisoes", map[string]any{}), 201)
	// outra pessoa edita depois de a tela ler o orçamento
	corpo := corpoOrcamento(x, map[string]any{"item_id": x.arroz, "quantidade": "7"})
	expect(t, c.do("PUT", "/v1/orcamentos/"+orc, corpo), 200)
	var antes map[string]any
	c.do("GET", "/v1/orcamentos/"+orc, nil).JSON(&antes)

	expect(t, c.do("POST", "/v1/orcamentos/"+orc+"/revisoes/1/restaurar", map[string]any{"versao": velha}), 409)
	var lista []revisaoT
	c.do("GET", "/v1/orcamentos/"+orc+"/revisoes", nil).JSON(&lista)
	if len(lista) != 1 {
		t.Fatalf("a restauração recusada deixou revisão: %+v", lista)
	}
	var depois map[string]any
	c.do("GET", "/v1/orcamentos/"+orc, nil).JSON(&depois)
	if depois["atualizado_em"] != antes["atualizado_em"] || depois["total"] != antes["total"] {
		t.Fatalf("a restauração recusada mudou o orçamento: %v", depois)
	}

	// com a versão certa, passa e guarda o estado de antes
	expect(t, c.do("POST", "/v1/orcamentos/"+orc+"/revisoes/1/restaurar", map[string]any{"versao": antes["atualizado_em"]}), 201)
	c.do("GET", "/v1/orcamentos/"+orc+"/revisoes", nil).JSON(&lista)
	if len(lista) != 3 {
		t.Fatalf("revisões após restaurar: %+v", lista)
	}
}

func TestRevisoesOrcamentoNumeracaoConcorrente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisoes Concorrente")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/orcamentos", corpoOrcamento(x, map[string]any{"item_id": x.arroz, "quantidade": "1"}))
	expect(t, r, 201)
	orc := r.M()["id"].(string)

	const n = 8
	var wg sync.WaitGroup
	status := make([]int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			status[i] = c.do("POST", "/v1/orcamentos/"+orc+"/revisoes", map[string]any{}).Status
		}(i)
	}
	wg.Wait()
	for _, s := range status {
		if s != 201 {
			t.Fatalf("status das revisões simultâneas: %v", status)
		}
	}
	var lista []revisaoT
	c.do("GET", "/v1/orcamentos/"+orc+"/revisoes", nil).JSON(&lista)
	if len(lista) != n {
		t.Fatalf("revisões: %d", len(lista))
	}
	for i, rv := range lista {
		if rv.Numero != n-i {
			t.Fatalf("numeração com buraco ou repetida: %+v", lista)
		}
	}
}

func TestIsolamentoRevisoesOrcamento(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Revisoes A")
	bc, _ := h.empresa("Revisoes B")
	xa := montarVendas(t, a)
	r := a.do("POST", "/v1/orcamentos", corpoOrcamento(xa, map[string]any{"item_id": xa.arroz, "quantidade": "1"}))
	expect(t, r, 201)
	orc := r.M()["id"].(string)
	expect(t, a.do("POST", "/v1/orcamentos/"+orc+"/revisoes", map[string]any{}), 201)

	// B não vê, não cria, não compara e não restaura revisão da A
	expect(t, bc.do("GET", "/v1/orcamentos/"+orc+"/revisoes", nil), 404)
	expect(t, bc.do("GET", "/v1/orcamentos/"+orc+"/revisoes/1", nil), 404)
	expect(t, bc.do("POST", "/v1/orcamentos/"+orc+"/revisoes", map[string]any{}), 404)
	expect(t, bc.do("GET", "/v1/orcamentos/"+orc+"/revisoes/comparar?de=1&para=1", nil), 404)
	expect(t, bc.do("POST", "/v1/orcamentos/"+orc+"/revisoes/1/restaurar", map[string]any{}), 404)

	ctx := context.Background()
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Revisoes B'`).Scan(&tenantB)
	// FK composta: a revisão da B não pode apontar para um pedido da A
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO pedido_revisoes (id, tenant_id, pedido_id, numero, dados) VALUES (gen_random_uuid(), $1, $2, 1, '{}')`, tenantB, orc)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	// imutável: sem UPDATE
	_, err = h.db.Sys.Exec(ctx, `UPDATE pedido_revisoes SET motivo = 'x' WHERE pedido_id = $1`, orc)
	if err == nil || !strings.Contains(err.Error(), "imutável") {
		t.Fatalf("UPDATE deveria ser barrado: %v", err)
	}
	// a aplicação não pode alterar nem apagar revisões (nem por SQL direto)
	for _, sql := range []string{`UPDATE pedido_revisoes SET motivo = 'x'`, `DELETE FROM pedido_revisoes`, `TRUNCATE pedido_revisoes`} {
		if _, err := h.db.App.Exec(ctx, sql); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("%s deveria ser negado ao nitrous_app: %v", sql, err)
		}
	}
	// sem empresa na sessão, nenhuma linha aparece
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM pedido_revisoes`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("RLS falhou em pedido_revisoes: %d linhas sem tenant", n)
	}
}

func TestMCPRevisoesOrcamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisoes MCP")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/orcamentos", corpoOrcamento(x, map[string]any{"item_id": x.arroz, "quantidade": "1"}))
	expect(t, r, 201)
	orc := r.M()["id"].(string)

	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	chama := func(nome string, args map[string]any) *mcp.CallToolResult {
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		return res
	}
	res := chama("criar_revisao_orcamento", map[string]any{"orcamento_id": orc, "motivo": "pelo agente"})
	if res.IsError || !strings.Contains(textoMCP(res), `"numero":1`) || !strings.Contains(textoMCP(res), "pelo agente") {
		t.Fatalf("criar_revisao_orcamento: %s", textoMCP(res))
	}
	corpo := corpoOrcamento(x, map[string]any{"item_id": x.arroz, "quantidade": "3"})
	expect(t, c.do("PUT", "/v1/orcamentos/"+orc, corpo), 200)
	chama("criar_revisao_orcamento", map[string]any{"orcamento_id": orc})
	res = chama("listar_revisoes_orcamento", map[string]any{"orcamento_id": orc})
	if res.IsError || !strings.Contains(textoMCP(res), `"numero":2`) || !strings.Contains(textoMCP(res), `"numero":1`) {
		t.Fatalf("listar_revisoes_orcamento: %s", textoMCP(res))
	}
	res = chama("comparar_revisoes_orcamento", map[string]any{"orcamento_id": orc, "de": 1, "para": 2})
	if res.IsError || !strings.Contains(textoMCP(res), `"mudanca":"alterada"`) {
		t.Fatalf("comparar_revisoes_orcamento: %s", textoMCP(res))
	}
	res = chama("comparar_revisoes_orcamento", map[string]any{"orcamento_id": orc, "de": 5})
	if !res.IsError {
		t.Fatalf("revisão inexistente deveria falhar: %s", textoMCP(res))
	}
	// o agente de outra empresa não enxerga o orçamento
	o, _ := h.empresa("Revisoes MCP Outra")
	s2 := h.sessaoMCP(t, o, "mcp:read", "mcp:write")
	res2, _ := s2.CallTool(ctx, &mcp.CallToolParams{Name: "listar_revisoes_orcamento", Arguments: map[string]any{"orcamento_id": orc}})
	if res2 == nil || !res2.IsError {
		t.Fatalf("outra empresa não deveria ver: %+v", res2)
	}
}
