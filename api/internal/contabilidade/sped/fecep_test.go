package sped

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var atualizarGolden = flag.Bool("atualizar-golden", false, "regrava os arquivos de testdata")

// blocoE devolve só os registros E110, E111 e E116 do arquivo, um por linha.
func blocoE(r Resultado) string {
	var out []string
	for _, l := range r.Linhas {
		switch l[0] {
		case "E110", "E111", "E116":
			out = append(out, "|"+strings.Join(l, "|")+"|")
		}
	}
	return strings.Join(out, "\n") + "\n"
}

func confereGolden(t *testing.T, nome, got string) {
	t.Helper()
	p := filepath.Join("testdata", nome)
	if *atualizarGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Fatalf("%s difere do golden:\n--- got\n%s--- want\n%s", nome, got, want)
	}
}

func entradaFECEP(ano int) Entrada {
	in := entradaModelo()
	in.Ini = time.Date(ano, 10, 1, 0, 0, 0, 0, time.UTC)
	in.Fim = time.Date(ano, 10, 31, 0, 0, 0, 0, time.UTC)
	in.ICMS = ParamsICMS{CodReceita: "0806", Vencimento: time.Date(ano, 11, 9, 0, 0, 0, 0, time.UTC), FECEP: d("2.00"), VencimentoFECEP: time.Date(ano, 11, 9, 0, 0, 0, 0, time.UTC)}
	// sem créditos de entrada: a saída de 18,00 vira ICMS a recolher, e o FECEP (2% de 100) segue em separado
	in.Docs = in.Docs[:2]
	return in
}

func TestFECEPNoE110E111E116(t *testing.T) {
	for ano, golden := range map[int]string{2026: "fecep_020.golden", 2027: "fecep_021.golden"} {
		r := Gerar(entradaFECEP(ano))
		confereGolden(t, golden, blocoE(r))
		if !r.Apuracao.FECEP.Equal(d("2")) || !r.Apuracao.ICMSRecolher.Equal(d("18")) {
			t.Fatalf("apuração: FECEP %s, ICMS a recolher %s", r.Apuracao.FECEP, r.Apuracao.ICMSRecolher)
		}
	}
}

func TestFECEPVencimentoPadraoEReceita(t *testing.T) {
	in := entradaFECEP(2026)
	in.ICMS.VencimentoFECEP = time.Time{}
	got := blocoE(Gerar(in))
	if !strings.Contains(got, "|E116|006|2,00|09112026|2036|||||FECEP 2% (Lei 7.014/96, art. 16-A)|102026|") &&
		!strings.Contains(got, "|E116|006|2,00|09112026|2036||||FECEP 2% (Lei 7.014/96, art. 16-A)|102026|") {
		t.Fatalf("E116 006 sem o vencimento do ICMS como padrão e a receita 2036:\n%s", got)
	}
}

func TestFECEPSoNaBahia(t *testing.T) {
	in := entradaFECEP(2026)
	in.Estab.UF = "MG"
	r := Gerar(in)
	got := blocoE(r)
	if strings.Contains(got, "|E111|") || strings.Contains(got, "|E116|006|") || !r.Apuracao.FECEP.IsZero() {
		t.Fatalf("FECEP não pode ir ao SPED de outra UF:\n%s", got)
	}
}

func TestSemFECEPNaoGeraE111(t *testing.T) {
	in := entradaFECEP(2026)
	in.ICMS.FECEP = d("0")
	if got := blocoE(Gerar(in)); strings.Contains(got, "|E111|") || strings.Contains(got, "|E116|006|") {
		t.Fatalf("sem FECEP não há E111 nem E116 006:\n%s", got)
	}
}

func TestDispensadaDeEFD(t *testing.T) {
	for _, c := range []struct {
		crt   int
		oblig bool
		want  bool
	}{{1, false, true}, {1, true, false}, {2, false, false}, {3, false, false}, {0, false, false}} {
		if got := DispensadaDeEFD(c.crt, c.oblig); got != c.want {
			t.Errorf("crt %d obrigatoria %v: %v, esperado %v", c.crt, c.oblig, got, c.want)
		}
	}
}
