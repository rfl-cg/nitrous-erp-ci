package app_test

// conversas-57: «desfazer» só volta sobre o que o próprio Assistente gravou; o que mudou fora (na tela) não é sobrescrito nem apagado.

import (
	"context"
	"strings"
	"testing"
)

func TestConversaDesfazerNaoPassaPorCimaDaTela(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Desfazer")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Outra Pessoa"})
	expect(t, r, 201)
	outro := r.M()["id"].(string)

	comecar := func() string {
		t.Helper()
		falarVivo(t, c, "cliente mercado serra")
		id, _ := pedidoVivoDe(falarVivo(t, c, "2 arroz"))["pedido_id"].(string)
		if id == "" {
			t.Fatal("o orçamento não nasceu")
		}
		return id
	}
	editar := func(id, cliente string) { // na tela de Orçamentos: cliente e quantidade 7
		t.Helper()
		expect(t, c.do("PUT", "/v1/orcamentos/"+id, map[string]any{"cliente_id": cliente, "data": "2026-11-08",
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "7"}}}), 200)
	}
	confere := func(id, cliente string, quantidades ...string) {
		t.Helper()
		var o map[string]any
		g := c.do("GET", "/v1/orcamentos/"+id, nil)
		expect(t, g, 200)
		g.JSON(&o)
		itens := o["itens"].([]any)
		ok := o["cliente_id"] == cliente && len(itens) == len(quantidades)
		for i := 0; ok && i < len(itens); i++ {
			ok = strings.HasPrefix(itens[i].(map[string]any)["quantidade"].(string), quantidades[i])
		}
		if !ok {
			t.Fatalf("orçamento: %s", g.Body)
		}
	}
	recusa := func() {
		t.Helper()
		r := c.do("POST", "/v1/ia/pedido-vivo/comando", map[string]any{"texto": "desfaz"})
		expect(t, r, 409)
		if !strings.Contains(string(r.Body), "fora do Assistente") {
			t.Fatalf("a recusa: %s", r.Body)
		}
	}
	desfaz := func() map[string]any { t.Helper(); return falarVivo(t, c, "desfaz") }

	// dois seguidos: o último item sai e depois o rascunho que a conversa criou
	id := comecar()
	falarVivo(t, c, "1 copo")
	desfaz()
	confere(id, x.cliente, "2")
	if p := pedidoVivoDe(desfaz()); p["pedido_id"] != nil {
		t.Fatalf("o rascunho sai: %v", p)
	}
	expect(t, c.do("GET", "/v1/orcamentos/"+id, nil), 404)
	falarVivo(t, c, "cancela tudo")

	// mudado na tela depois do último passo: não desfaz; um passo novo continua podendo ser desfeito, sem perder o da tela
	id = comecar()
	falarVivo(t, c, "1 copo")
	editar(id, x.cliente)
	recusa()
	confere(id, x.cliente, "7")
	falarVivo(t, c, "1 copo")
	confere(id, x.cliente, "7", "1")
	desfaz()
	confere(id, x.cliente, "7")
	recusa() // o passo de antes da mudança na tela não passa por cima dela
	confere(id, x.cliente, "7")
	falarVivo(t, c, "cancela tudo")

	// desfazer a criação depois de o orçamento mudar de cliente na tela: ele não é apagado
	id = comecar()
	editar(id, outro)
	recusa()
	confere(id, outro, "7")
	falarVivo(t, c, "cancela tudo")

	// tirar o último item apaga o rascunho; os dois «desfazer» seguidos o trazem de volta e o tiram de novo
	comecar()
	falarVivo(t, c, "tira o último")
	id, _ = pedidoVivoDe(desfaz())["pedido_id"].(string)
	confere(id, x.cliente, "2")
	desfaz()
	expect(t, c.do("GET", "/v1/orcamentos/"+id, nil), 404)
	falarVivo(t, c, "cancela tudo")

	// retrato guardado antes da versão (conversa aberta na hora do deploy): não desfaz, mas a conversa segue e o passo novo desfaz
	id = comecar()
	falarVivo(t, c, "1 copo")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE ia_pedidos_vivos SET pilha = (SELECT jsonb_agg(p - 'antes' - 'depois') FROM jsonb_array_elements(pilha) p) WHERE estado = 'aberto'`); err != nil {
		t.Fatal(err)
	}
	recusa()
	confere(id, x.cliente, "2", "1")
	falarVivo(t, c, "1 copo")
	desfaz()
	confere(id, x.cliente, "2", "1")
	recusa()
	falarVivo(t, c, "cancela tudo")

	// apagado na tela: avisa (antes derrubava a requisição)
	id = comecar()
	expect(t, c.do("POST", "/v1/orcamentos/excluir", map[string]any{"ids": []string{id}}), 200)
	if m, _ := desfaz()["mensagem"].(string); !strings.Contains(m, "excluído fora do Assistente") {
		t.Fatalf("apagado: %q", m)
	}
}
