package httpapi

import (
	"mime"
	"strings"
	"testing"
)

func TestDisposicaoEscapaONome(t *testing.T) {
	d := Disposicao("attachment", "a\"; filename=\"evil.exe\r\nX: y ção.pdf")
	if strings.ContainsAny(d, "\r\n") || strings.Count(d, `filename="`) != 1 {
		t.Fatalf("injeção no cabeçalho: %q", d)
	}
	tipo, par, err := mime.ParseMediaType(d)
	if err != nil || tipo != "attachment" || !strings.HasSuffix(par["filename"], "ção.pdf") {
		t.Fatalf("não interpreta: %q %v %v", d, par, err)
	}
}

func TestDisposicaoNomeSimplesFicaIgual(t *testing.T) {
	for _, nome := range []string{"boleto.pdf", "NFe-123_v2.xml", "relatorio 2026.xlsx"} {
		tipo, par, err := mime.ParseMediaType(Disposicao("attachment", nome))
		if err != nil || tipo != "attachment" || par["filename"] != nome {
			t.Fatalf("%q: %v %v", nome, par, err)
		}
	}
}

func TestDisposicaoUTF8EBarras(t *testing.T) {
	d := Disposicao("inline", `a\b/ç;"x.pdf`)
	if strings.ContainsAny(d, "\r\n") || strings.Count(d, `filename="`) != 1 || strings.Contains(d, `\b`) || strings.Contains(d, `a_b/`) {
		t.Fatalf("%q", d)
	}
	_, par, err := mime.ParseMediaType(d)
	if err != nil || par["filename"] != `a\b/ç;"x.pdf` {
		t.Fatalf("filename* não leva o nome real: %q %v %v", d, par, err)
	}
}
