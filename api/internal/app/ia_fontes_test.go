package app_test

import (
	"encoding/json"
	"strings"
	"testing"
)

// IA-V2-06: só vira chip a ref que ESTA pergunta recebeu de uma consulta e que existe na empresa; ref desconhecida, id solto e registro de outra empresa somem.
func TestIAFontesValidadas(t *testing.T) {
	h := setup(t)
	var cartaB string
	l := &llmFalso{roteiro: func(n int, _ map[string]any) string {
		if n == 1 {
			return respFerramenta("buscar_clientes", map[string]any{"busca": "Fontes Alfa"})
		}
		return respTexto("Achei o cliente Fontes Alfa. [[fonte:ra]] Repetida [[fonte:ra]] e inventada [[fonte:rzz]] e solta [[fonte:" + cartaB + "]].")
	}}
	novoAppIA(t, h, l)
	a, _ := h.empresa("IA Fontes A")
	b, _ := h.empresa("IA Fontes B")
	expect(t, a.do("POST", "/v1/clientes", clientePJ("42407426000104", "Fontes Alfa Ltda")), 201)
	var cb map[string]any
	rb := b.do("POST", "/v1/clientes", clientePJ("62111444000151", "Fontes Beta Ltda"))
	expect(t, rb, 201)
	rb.JSON(&cb)
	cartaB, _ = cb["id"].(string)

	// desligado: o texto sai como o modelo escreveu e sem fontes
	l.n = 0
	out := conversar(t, a, "Quem é o cliente Fontes Alfa?")
	if out["fontes"] != nil {
		t.Fatalf("sem o recurso não há fontes: %v", out["fontes"])
	}
	expect(t, a.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"fontes"}}), 200)
	l.mu.Lock()
	l.n, l.reqs = 0, nil
	l.mu.Unlock()
	out = conversar(t, a, "Quem é o cliente Fontes Alfa?")
	fontes, _ := out["fontes"].([]any)
	if len(fontes) != 1 {
		t.Fatalf("esperava 1 fonte, veio %v (resposta %v)", out["fontes"], out["resposta"])
	}
	f := fontes[0].(map[string]any)
	if f["tipo"] != "cliente" || f["rotulo"] != "Fontes Alfa Ltda" || f["id"] == cartaB {
		t.Fatalf("fonte: %v", f)
	}
	if r, _ := out["resposta"].(string); strings.Contains(r, "[[") || !strings.Contains(r, "Achei o cliente Fontes Alfa.") {
		t.Fatalf("o texto deveria sair sem as marcas: %q", r)
	}
	// o prompt só ganha a regra das fontes com o recurso ligado, e a consulta entregou a ref (o id continua escondido do modelo)
	l.mu.Lock()
	defer l.mu.Unlock()
	corpo := ""
	for _, r := range l.reqs {
		bs, _ := jsonCompacto(r)
		corpo += bs
	}
	if !strings.Contains(corpo, "FONTES:") || !strings.Contains(corpo, `\"ref\":\"ra\"`) && !strings.Contains(corpo, `"ref":"ra"`) {
		t.Fatalf("o modelo não recebeu a regra ou a ref: %.400s", corpo)
	}
	if strings.Contains(corpo, f["id"].(string)) {
		t.Fatal("o id interno chegou ao modelo")
	}
}

func jsonCompacto(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}
