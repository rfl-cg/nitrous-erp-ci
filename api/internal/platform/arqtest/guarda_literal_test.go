package arqtest

import (
	"strings"
	"testing"
)

// Sem dica própria, a frase aponta para o Dono e para o marcador.
func TestLiteralSemDicaUsaODono(t *testing.T) {
	g := Literal{Frases: map[string]string{"Texto fixo.": ""}, Marcador: "//x:ok", Dono: "pkg.Msg"}
	achados := g.Achados(Plantada(t, "x.go", "package p\nvar _ = \"Texto fixo.\"\n"))
	if len(achados) != 1 || !strings.Contains(achados[0], "use pkg.Msg, ou marque //x:ok motivo") {
		t.Fatalf("achados = %v", achados)
	}
}
