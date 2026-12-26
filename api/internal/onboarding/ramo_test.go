package onboarding

import (
	"slices"
	"testing"

	"nitrous/api/internal/platform/acesso"
)

func TestSugestoesPorRamo(t *testing.T) {
	s := Sugestoes(nil)
	if len(s.Formas) != 0 || len(s.Grupos) != 0 {
		t.Fatalf("sem ramo não sugere: %+v", s)
	}
	s = Sugestoes([]string{"atacado"})
	if !slices.Contains(s.Formas, "boleto") || !slices.Contains(s.Formas, "transferencia") || slices.Contains(s.Formas, "dinheiro") {
		t.Fatalf("atacado: %+v", s)
	}
	s = Sugestoes([]string{"varejo", "atacado"})
	if len(s.Formas) != 6 {
		t.Fatalf("união sem repetir: %+v", s.Formas)
	}
	// todo ramo tem sugestão e todo grupo sugerido é um modelo que existe
	for _, sg := range Segmentos {
		r := Sugestoes([]string{sg})
		if len(r.Formas) == 0 || len(r.Grupos) == 0 {
			t.Fatalf("ramo %s sem sugestão", sg)
		}
		for _, chave := range r.Grupos {
			if _, ok := acesso.ModeloPorChave(chave); !ok {
				t.Fatalf("modelo %q não existe", chave)
			}
		}
	}
}
