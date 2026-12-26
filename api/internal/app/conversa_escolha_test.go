package app_test

import (
	"strings"
	"testing"
)

// motor-63: com o som e o erro de digitação, um resultado só deixou de ser certeza. Só é escolhido sozinho o que tem as palavras
// ditas; o resto é perguntado, na venda, nos módulos da Conversa e no «Anotar rápido».

// opcaoUnica devolve a pergunta e a única opção do cartão de escolha.
func opcaoUnica(t *testing.T, o map[string]any) (string, map[string]any) {
	t.Helper()
	c := tipoCartao(o, "escolha")
	if c == nil {
		t.Fatalf("deveria perguntar: %v", o)
	}
	ops := c["opcoes"].([]any)
	if len(ops) != 1 {
		t.Fatalf("uma opção só: %v", ops)
	}
	return c["texto"].(string), ops[0].(map[string]any)
}

func TestConversaNaoEscolheSozinhoOQueSoParece(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Conversa Só Parecido")
	b := carregarBase(t, c)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Cera Líquida Incolor", nil)), 201)
	expect(t, c.do("POST", "/v1/clientes", clientePF("52998224725", "Felipe Andrade", "Feira de Santana")), 201)
	expect(t, c.do("POST", "/v1/fornecedores", clientePJ("42407426000104", "Distribuidora Wesley")), 201)

	// «serra» só soa como «cera»: pergunta, e nada entra no pedido
	o := falarVivo(t, c, "2 serra")
	pergunta, op := opcaoUnica(t, o)
	if !strings.Contains(pergunta, "parecido com «serra»") || !strings.Contains(op["rotulo"].(string), "Cera") {
		t.Fatalf("pergunta do produto: %q %v", pergunta, op)
	}
	if p := pedidoVivoDe(o); p["pedido_id"] != nil {
		t.Fatalf("o produto só parecido entrou no pedido: %v", p)
	}
	o = comandoVivo(t, c, map[string]any{"toque": map[string]any{"tipo": "escolher", "opcao_id": op["id"]}})
	if l := linhasVivo(o); len(l) != 1 {
		t.Fatalf("depois de confirmar: %v", o)
	}
	// parte do nome continua entrando direto
	for _, fala := range []string{"2 cera liq", "1 incolor"} {
		o = falarVivo(t, c, fala)
		if tipoCartao(o, "escolha") != nil || len(linhasVivo(o)) == 0 {
			t.Fatalf("%q deveria entrar direto: %v", fala, o)
		}
	}

	// cliente pelo som: pergunta; parte do nome: define
	o = falarVivo(t, c, "cliente phelipe")
	pergunta, op = opcaoUnica(t, o)
	if pergunta != "Achei um cliente parecido com «phelipe». É este?" || pedidoVivoDe(o)["cliente_nome"] == "Felipe Andrade" {
		t.Fatalf("cliente pelo som: %q %v", pergunta, o)
	}
	o = falarVivo(t, c, "quanto o phelipe esta devendo")
	if _, op = opcaoUnica(t, o); op["rotulo"] != "Felipe Andrade" {
		t.Fatalf("consulta pelo som: %v", o)
	}
	o = falarVivo(t, c, "cliente felipe")
	if pedidoVivoDe(o)["cliente_nome"] != "Felipe Andrade" || tipoCartao(o, "escolha") != nil {
		t.Fatalf("cliente pelo nome: %v", o)
	}

	// módulos: o produto (ajuste de estoque) e o cadastro (lançamento)
	o = falarVivo(t, c, "ajusta o estoque de serra para 20")
	if pergunta, _ = opcaoUnica(t, o); pergunta != "Achei um produto parecido com «serra». É este?" || tipoCartao(o, "acao") != nil {
		t.Fatalf("ajuste pelo som: %q %v", pergunta, o)
	}
	o = falarVivo(t, c, "ajusta o estoque de cera para 20")
	if tipoCartao(o, "acao") == nil {
		t.Fatalf("ajuste pelo nome: %v", o)
	}
	o = falarVivo(t, c, "lança conta a pagar de 100 para Uesley vence 10/12")
	if pergunta, _ = opcaoUnica(t, o); !strings.HasPrefix(pergunta, "Achei um fornecedor parecido com") || tipoCartao(o, "acao") != nil {
		t.Fatalf("lançamento pelo som: %q %v", pergunta, o)
	}
	o = falarVivo(t, c, "lança conta a pagar de 100 para Wesley vence 10/12")
	if tipoCartao(o, "acao") == nil {
		t.Fatalf("lançamento pelo nome: %v", o)
	}

	// «Anotar rápido»: o parecido vira candidato, sem vínculo
	anotar := func(texto string) (map[string]any, []any) {
		t.Helper()
		r := c.do("POST", "/v1/agenda/anotar-rapido", map[string]any{"texto": texto})
		expect(t, r, 200)
		d := r.M()
		cli, _ := d["cliente"].(map[string]any)
		return cli, d["candidatos"].([]any)
	}
	if cli, cands := anotar("reunião sexta 15h com Phelipe"); cli != nil || len(cands) != 1 {
		t.Fatalf("anotar pelo som: %v %v", cli, cands)
	}
	if cli, cands := anotar("reunião sexta 15h com Felipe"); cli == nil || len(cands) != 0 {
		t.Fatalf("anotar pelo nome: %v %v", cli, cands)
	}
}
