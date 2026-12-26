package app_test

import (
	"context"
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
	pergunta, _ = opcaoUnica(t, o)
	if pergunta != "Achei um cliente parecido com «phelipe». É este?" || pedidoVivoDe(o)["cliente_nome"] == "Felipe Andrade" {
		t.Fatalf("cliente pelo som: %q %v", pergunta, o)
	}
	o = falarVivo(t, c, "o phelipe esta devendo")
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

// R1 da revisão do motor-63: numa consulta ou no «repete», o toque no cliente oferecido faz o que foi perguntado. Ele não troca o
// cliente do pedido em aberto; só o «cliente Fulano» (e o que já estava guardado sem a ação) faz isso.
func TestConversaToqueNoClienteFazOQueFoiPerguntado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Conversa Toque na Consulta")
	b := carregarBase(t, c)
	criar := func(rota string, corpo map[string]any) string {
		t.Helper()
		r := c.do("POST", rota, corpo)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	criar("/v1/produtos", produto(b, "Cera Líquida Incolor", nil))
	rodo := criar("/v1/produtos", produto(b, "Rodo de Alumínio", nil))
	criar("/v1/clientes", clientePF("52998224725", "Maria Souza", "Feira de Santana"))
	felipe := criar("/v1/clientes", clientePF("11144477735", "Felipe Andrade", "Feira de Santana"))
	criar("/v1/clientes", clientePF("39053344705", "Joana Lima", "Feira de Santana"))
	criar("/v1/clientes", clientePF("12345678909", "Joana Prado", "Feira de Santana"))

	falarVivo(t, c, "cliente maria souza")
	o := falarVivo(t, c, "2 cera")
	pedido := pedidoVivoDe(o)["pedido_id"]
	if pedido == nil {
		t.Fatalf("pedido da Maria: %v", o)
	}
	daMaria := func(quando string, o map[string]any) {
		t.Helper()
		p := pedidoVivoDe(o)
		if p["pedido_id"] != pedido || p["cliente_nome"] != "Maria Souza" || len(linhasVivo(o)) != 1 {
			t.Fatalf("%s: o pedido da Maria mudou: %v", quando, p)
		}
	}
	tocar := func(opcao any) map[string]any {
		t.Helper()
		return comandoVivo(t, c, map[string]any{"toque": map[string]any{"tipo": "escolher", "opcao_id": opcao}})
	}
	// pergunta, confere o título do cartão (uma opção só não é «qual deles») e toca nela
	perguntarETocar := func(fala string) map[string]any {
		t.Helper()
		o := falarVivo(t, c, fala)
		_, op := opcaoUnica(t, o)
		if titulo := tipoCartao(o, "escolha")["titulo"]; titulo != "Cliente parecido" {
			t.Fatalf("%q: título %v", fala, titulo)
		}
		daMaria(fala, o)
		return tocar(op["id"])
	}
	nomeDoCartao := func(o map[string]any) any {
		t.Helper()
		cc := tipoCartao(o, "cliente")
		if cc == nil {
			t.Fatalf("sem cartão do cliente: %v", o)
		}
		return cc["cliente"].(map[string]any)["nome"]
	}

	for _, caso := range [][2]string{
		{"o phelipe esta devendo", "Felipe Andrade não tem nada em aberto."},
		{"o que o phelipe costuma levar", "Felipe Andrade ainda não tem pedidos"},
		{"repete o pedido do phelipe", "ainda não tem pedido para repetir"},
	} {
		fala, resposta := caso[0], caso[1]
		o = perguntarETocar(fala)
		if !strings.Contains(o["mensagem"].(string), resposta) {
			t.Fatalf("%q: %v", fala, o["mensagem"])
		}
		daMaria(fala, o)
	}
	if o = falarVivo(t, c, "2 serra"); tipoCartao(o, "escolha")["titulo"] != "Produto parecido" {
		t.Fatalf("título do produto: %v", o)
	}

	// com mais de um achado vale o mesmo
	o = falarVivo(t, c, "a joana esta devendo")
	escolha := tipoCartao(o, "escolha")
	if escolha == nil || len(escolha["opcoes"].([]any)) != 2 || escolha["titulo"] != "Qual cliente?" {
		t.Fatalf("duas Joanas: %v", o)
	}
	o = tocar(escolha["opcoes"].([]any)[0].(map[string]any)["id"])
	if nome, _ := nomeDoCartao(o).(string); !strings.HasPrefix(nome, "Joana") {
		t.Fatalf("resposta sobre a Joana: %v", o)
	}
	daMaria("duas Joanas", o)

	// o «repete» faz o que a frase pede, como com o nome certo, e diz de quem é o pedido agora
	criar("/v1/orcamentos", map[string]any{"cliente_id": felipe, "data": "2026-11-01", "itens": []map[string]any{{"item_id": rodo, "quantidade": "3"}}})
	o = perguntarETocar("repete o pedido do phelipe")
	if !strings.Contains(o["mensagem"].(string), "Repeti o") || nomeDoCartao(o) != "Felipe Andrade" ||
		pedidoVivoDe(o)["cliente_nome"] != "Felipe Andrade" || pedidoVivoDe(o)["pedido_id"] != pedido || len(linhasVivo(o)) != 2 {
		t.Fatalf("repetir pelo som: %v", o)
	}

	// o «cliente Fulano» continua definindo o cliente do pedido
	falarVivo(t, c, "cliente maria souza")
	o = falarVivo(t, c, "cliente phelipe")
	_, op := opcaoUnica(t, o)
	if o = tocar(op["id"]); pedidoVivoDe(o)["cliente_nome"] != "Felipe Andrade" {
		t.Fatalf("cliente pelo toque: %v", o)
	}

	// pergunta guardada antes desta correção (sem a ação): o toque segue definindo o cliente
	falarVivo(t, c, "cliente maria souza")
	_, op = opcaoUnica(t, falarVivo(t, c, "o phelipe esta devendo"))
	r, err := h.db.Sys.Exec(context.Background(), `UPDATE ia_pedidos_vivos SET pendente = pendente - 'acao' WHERE estado = 'aberto' AND pendente->>'acao' = 'devendo'`)
	if err != nil || r.RowsAffected() != 1 {
		t.Fatalf("tirar a ação guardada: %v %v", r.RowsAffected(), err)
	}
	if o = tocar(op["id"]); pedidoVivoDe(o)["cliente_nome"] != "Felipe Andrade" {
		t.Fatalf("pergunta antiga: %v", o)
	}
}
