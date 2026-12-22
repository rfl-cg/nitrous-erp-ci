package app_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"nitrous/api/internal/platform/httpapi/suportecampos"
)

// CD-17: cada campo de cada consulta aberta ao suporte está numa lista revisada, como visível ou oculto. Campo ou rota nova reprova
// até alguém decidir. «visível» é o que a limpeza de suporte não toca; os campos `sensivel` (PERM-17) ainda saem mascarados antes.
const listaDeCamposDoSuporte = "testdata/suporte_campos_visiveis.golden"

func TestSuporteTodoCampoAbertoFoiClassificado(t *testing.T) {
	h := setup(t)
	spec := h.anon().do("GET", "/v1/openapi.json", nil)
	expect(t, spec, 200)
	campos, err := suportecampos.Listar(spec.Body)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(listaDeCamposDoSuporte)
	if err != nil {
		t.Fatal(err)
	}
	revisados := strings.Split(strings.TrimSpace(string(b)), "\n")
	var novos, sumidos []string
	for _, c := range campos {
		if !slices.Contains(revisados, c) {
			novos = append(novos, c)
		}
	}
	for _, c := range revisados {
		if !slices.Contains(campos, c) {
			sumidos = append(sumidos, c)
		}
	}
	if len(novos)+len(sumidos) > 0 {
		t.Fatalf("Acesso de suporte: a lista de campos mudou. Para cada linha nova, decida se o suporte pode ver o campo (visível) ou não "+
			"(oculto, em platform/httpapi/suporte_ocultar.go) e atualize %s.\nSem classificação:\n  %s\nSaíram (apague da lista):\n  %s",
			listaDeCamposDoSuporte, strings.Join(novos, "\n  "), strings.Join(sumidos, "\n  "))
	}
}
