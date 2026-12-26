package app_test

import (
	"context"
	"strings"
	"testing"
)

// Sondas do revisor (motor-63).
func TestRev63LGPD(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Rev LGPD")
	criar := func(nome string) (string, int) {
		r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": nome})
		expect(t, r, 201)
		return r.M()["id"].(string), int(r.M()["codigo"].(float64))
	}
	a, codA := criar("Zuleika Wanderbroodt")
	bb, _ := criar("Zuleika Wanderbroodt Segunda")
	r := c.do("POST", "/v1/clientes/mesclar", map[string]any{"origem_id": bb, "destino_id": a})
	t.Logf("REV mesclar: %d %.300s", r.Status, r.Body)
	r = c.do("POST", "/v1/clientes/"+a+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR " + itoa(codA)})
	expect(t, r, 200)
	rows, err := h.db.Sys.Query(ctx, `SELECT p.nome, p.anonimizado_em IS NOT NULL, coalesce(s.som,'') FROM pessoas p LEFT JOIN pessoas_som s ON s.pessoa_id = p.id WHERE p.id = ANY($1)`, []string{a, bb})
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var nome, som string
		var anon bool
		if err := rows.Scan(&nome, &anon, &som); err != nil {
			t.Fatal(err)
		}
		t.Logf("REV LGPD nome=%q anonimizado=%v som=%q", nome, anon, som)
		if anon && (strings.Contains(som, "suleik") || strings.Contains(som, "brodt") || strings.Contains(som, "broot") || strings.Contains(som, "brut")) {
			t.Errorf("REV o som guardou o nome de quem foi anonimizado: %q", som)
		}
	}
}

// A Conversa escolhe sozinha o produto quando a lista devolve um só: com o som, um que só «soa parecido» entra no pedido.
func TestRev63ConversaSom(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rev Conversa")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/produtos", produto(x.b, "Cera Liquida Incolor", nil)), 201)
	falarVivo(t, c, "cliente mercado serra")
	o := falarVivo(t, c, "2 serra")
	t.Logf("REV conversa «2 serra»: mensagem=%q itens=%v", o["mensagem"], linhasOuNada(o))
	o = falarVivo(t, c, "estoque serra")
	t.Logf("REV conversa «estoque serra»: mensagem=%q", o["mensagem"])
	// cliente: «cliente sela» quando só existe «Cela Ferragens»
	expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cela Andrade"}), 201)
	o = falarVivo(t, c, "cliente sela")
	t.Logf("REV conversa «cliente sela»: mensagem=%q", o["mensagem"])
}

func linhasOuNada(o map[string]any) any {
	p := pedidoVivoDe(o)
	if p == nil {
		return nil
	}
	return p["itens"]
}

// Nada se perde e o que passa a vir a mais, numa lista que antes era ILIKE.
func TestRev63Listas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rev Listas")
	fin := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/formas-pagamento/"+fin.boleto, map[string]any{"nome": "Boleto Teste", "tipo": "boleto", "conta_bancaria_id": fin.conta, "emite_boleto": true}), 200)
	for _, n := range []string{"Maria Prado", "Mario Prado"} {
		r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": n})
		expect(t, r, 201)
		novoLanc(t, c, "receber", fin.receber(map[string]any{"descricao": "Parcela", "pessoa_id": r.M()["id"]}))
	}
	t.Logf("REV elegíveis q=maria: %d linha(s)", len(buscaGet(t, c, "/v1/financeiro/boletos/elegiveis", "maria")))
	// som na lista ordenada por nome: o parecido entra no meio
	x := carregarBase(t, c)
	for _, n := range []string{"Serra Copo", "Cera Automotiva", "Seringa 10ml", "Arroz Branco", "Aros 26", "Cadeado Cem", "Semente de Girassol", "Sal Grosso", "Salsicha", "Alça Lateral"} {
		expect(t, c.do("POST", "/v1/produtos", produto(x, n, nil)), 201)
	}
	for _, q := range []string{"serra", "arroz", "cera", "cem", "sem", "alsa", "aça", "hora", "ola"} {
		t.Logf("REV produtos q=%q: %v", q, buscaNomes(buscaGet(t, c, "/v1/produtos", q), "nome"))
	}
}
