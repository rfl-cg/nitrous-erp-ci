package app_test

import "testing"

// SEG-12 (auditoria L10): %, _ e \ digitados num filtro de lista valem como texto, não como curinga do LIKE.
// A busca sem esses caracteres segue igual (cobertura em busca_motor_test.go).

func TestBuscaCuringaDigitadoEhLiteral(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Busca Curinga")
	b := carregarBase(t, c)
	for _, p := range []map[string]any{
		{"tipo_pessoa": "PF", "nome": "Desconto 50% Cliente", "email": "a_b@nitrous.test"},
		{"tipo_pessoa": "PF", "nome": "Desconto 500 Cliente", "email": "aXb@nitrous.test"},
		{"tipo_pessoa": "PF", "nome": "Maria Souza"},
	} {
		expect(t, c.do("POST", "/v1/clientes", p), 201)
	}
	for _, nome := range []string{"Camisa 50% algodao", "Camisa 500 algodao", "Peca a_b", "Peca aXb"} {
		expect(t, c.do("POST", "/v1/produtos", produto(b, nome, nil)), 201)
	}

	casos := []struct {
		caminho, campo, q string
		quer              []string
	}{
		{"/v1/clientes", "nome", "50%", []string{"Desconto 50% Cliente"}},
		{"/v1/clientes", "nome", "%%%%", nil},
		{"/v1/clientes", "nome", "_", []string{"Desconto 50% Cliente"}}, // só o e-mail a_b tem sublinhado
		{"/v1/clientes", "nome", "maria", []string{"Maria Souza"}},      // sem curinga: igual
		{"/v1/clientes?email=a_b", "nome", "", []string{"Desconto 50% Cliente"}},
		{"/v1/produtos", "nome", "50%", []string{"Camisa 50% algodao"}},
		{"/v1/produtos", "nome", "a_b", []string{"Peca a_b"}},
		{"/v1/produtos", "nome", "%%%%", nil},
		{"/v1/produtos", "nome", "camisa", []string{"Camisa 50% algodao", "Camisa 500 algodao"}},
		{"/v1/itens/sugestoes", "nome", "a_b", []string{"Peca a_b"}},
		{"/v1/itens/sugestoes", "nome", `\`, nil},
	}
	for _, k := range casos {
		got := buscaNomes(buscaGet(t, c, k.caminho, k.q), k.campo)
		if len(got) != len(k.quer) {
			t.Errorf("%s q=%q: %v, quer %v", k.caminho, k.q, got, k.quer)
			continue
		}
		for _, n := range k.quer {
			if !buscaContem(got, n) {
				t.Errorf("%s q=%q: %v, quer %v", k.caminho, k.q, got, k.quer)
			}
		}
	}

	// financeiro: q, descrição e NF-e
	fb := montarFin(t, c)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", fb.pagar(map[string]any{"descricao": "Taxa 50% adiantada"})), 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", fb.pagar(map[string]any{"descricao": "Taxa 500 adiantada"})), 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", fb.pagar(map[string]any{"descricao": "Aluguel", "nfe": "a_b"})), 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", fb.pagar(map[string]any{"descricao": "Energia", "nfe": "aXb"})), 201)
	for _, k := range []struct {
		caminho, q string
		quer       int
	}{
		{"/v1/financeiro/contas-a-pagar", "50%", 1},
		{"/v1/financeiro/contas-a-pagar", "%%%%", 0},
		{"/v1/financeiro/contas-a-pagar", "adiantada", 2},
		{"/v1/financeiro/contas-a-pagar?descricao=50%25", "", 1},
		{"/v1/financeiro/contas-a-pagar?nfe=a_b", "", 1},
		{"/v1/financeiro/contas-a-pagar?nfe=aXb", "", 1},
	} {
		if got := buscaGet(t, c, k.caminho, k.q); len(got) != k.quer {
			t.Errorf("%s q=%q: %d resultado(s), quer %d", k.caminho, k.q, len(got), k.quer)
		}
	}
}
