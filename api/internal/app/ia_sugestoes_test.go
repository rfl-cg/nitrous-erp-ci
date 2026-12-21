package app_test

import "testing"

// IA-V2-07: com o recurso ligado a resposta traz até 3 sugestões e sai sem as marcas; desligado, nada muda.
func TestIASugestoes(t *testing.T) {
	h := setup(t)
	appIAFake(t, h)
	c, _ := h.empresa("IA Sugestoes")
	out := conversar(t, c, "responda com sugestoes")
	if out["sugestoes"] != nil {
		t.Fatalf("sem o recurso não há sugestões: %v", out["sugestoes"])
	}
	expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"sugestoes"}}), 200)
	out = conversar(t, c, "responda com sugestoes")
	s, _ := out["sugestoes"].([]any)
	if len(s) != 3 || s[0] != "Quais contas vencem esta semana?" || out["resposta"] != "Resposta pronta." {
		t.Fatalf("sugestões: %v resposta %q", out["sugestoes"], out["resposta"])
	}
	// o modelo que não escreve sugestões deixa o campo vazio
	out = conversar(t, c, "oi")
	if out["sugestoes"] != nil {
		t.Fatalf("sem marcas, sem sugestões: %v", out["sugestoes"])
	}
}
