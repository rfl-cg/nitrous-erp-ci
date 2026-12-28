package arq

import (
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// Casos plantados (QUAL-25): cada guarda vê o defeito num fonte escrito aqui, deixa passar a exceção justificada e não acusa
// o que só se parece (método, variável local, texto em comentário ou string).

type casoPlantado struct {
	nome string
	src  string
	acha int // quantos achados a guarda deve dar
}

func TestGuardaCopiaDeHelpersPlantada(t *testing.T) {
	excecoesDoTeste := map[string]string{"excecao.go:nz": "nz([]string) []string: outro significado"}
	casos := []casoPlantado{
		{"nz de topo", "package x\nfunc nz(s string) *string { return &s }\n", 1},
		{"escapaLike de topo", "package x\nfunc escapaLike(s string) string { return s }\n", 1},
		{"contem como variável de topo", "package x\nvar contem = func(a []string, s string) bool { return false }\n", 1},
		{"contem num bloco var", "package x\nvar (\n\tcontem = 1\n\tqualquer = 2\n)\n", 1},
		{"escape de LIKE à mão", "package x\nimport \"strings\"\nvar r = strings.NewReplacer(`\\`, `\\\\`, `%`, `\\%`, `_`, `\\_`)\n", 1},
		{"escape de LIKE em função de nome livre", "package x\nimport \"strings\"\nfunc escapeLike(s string) string { return strings.NewReplacer(`\\`, `\\\\`, `%`, `\\%`, `_`, `\\_`).Replace(s) }\n", 1},
		{"nome de outro nome", "package x\nfunc nz2() {}\nfunc contemTudo() {}\n", 0},
		{"método com o nome", "package x\ntype T struct{}\nfunc (T) nz() {}\nfunc (T) contem() {}\n", 0},
		{"variável local com o nome", "package x\nfunc f() { nz := 1; contem := 2; _, _ = nz, contem }\n", 0},
		{"texto em comentário", "package x\n// func nz(s string) *string\n// strings.NewReplacer(`\\`, `\\\\`, `%`, `\\%`, `_`, `\\_`)\nfunc f() {}\n", 0},
		{"Replacer de outra coisa", "package x\nimport \"strings\"\nvar r = strings.NewReplacer(\".\", \"\", \"-\", \"\")\n", 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := arqtest.Plantada(t, "x.go", c.src)
			if got := copiasDeHelpers(f, excecoesDoTeste); len(got) != c.acha {
				t.Errorf("achou %d (%v), queria %d", len(got), got, c.acha)
			}
		})
	}
	// a exceção da lista, com motivo, libera o arquivo e o nome certos; em outro arquivo (ou sem motivo) o mesmo trecho é achado
	const dup = "package x\nfunc nz(s []string) []string { return s }\n"
	if got := copiasDeHelpers(arqtest.Plantada(t, "excecao.go", dup), excecoesDoTeste); len(got) != 0 {
		t.Errorf("exceção com motivo achou %v", got)
	}
	f := arqtest.Plantada(t, "x.go", dup)
	if got := copiasDeHelpers(f, excecoesDoTeste); len(got) != 1 {
		t.Errorf("em outro arquivo achou %d (%v), queria 1", len(got), got)
	}
	if got := copiasDeHelpers(arqtest.Plantada(t, "excecao.go", dup), map[string]string{"excecao.go:nz": ""}); len(got) != 1 {
		t.Errorf("exceção sem motivo achou %d (%v), queria 1", len(got), got)
	}
}

func TestGuardaLeitorDeCSVPlantada(t *testing.T) {
	casos := []casoPlantado{
		{"csv.NewReader", "package x\nimport \"encoding/csv\"\nfunc f(r Reader) { csv.NewReader(r) }\n", 1},
		{"dois leitores", "package x\nimport \"encoding/csv\"\nfunc f(r Reader) { csv.NewReader(r); csv.NewReader(r) }\n", 2},
		{"planilha.LerCSV", "package x\nfunc f(r Reader) { planilha.LerCSV(r) }\n", 0},
		{"csv.NewWriter", "package x\nimport \"encoding/csv\"\nfunc f(w Writer) { csv.NewWriter(w) }\n", 0},
		{"NewReader de outro pacote", "package x\nimport \"bufio\"\nfunc f(r Reader) { bufio.NewReader(r) }\n", 0},
		{"texto em comentário", "package x\n// csv.NewReader(r)\nfunc f() {}\n", 0},
		{"texto em string", "package x\nvar s = \"csv.NewReader(r)\"\n", 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := arqtest.Plantada(t, "x.go", c.src)
			if got := leitoresDeCSV(f, nil); len(got) != c.acha {
				t.Errorf("achou %d (%v), queria %d", len(got), got, c.acha)
			}
		})
	}
	f := arqtest.Plantada(t, "x.go", casos[0].src)
	if got := leitoresDeCSV(f, map[string]string{"x.go": "lê CSV de formato próprio"}); len(got) != 0 {
		t.Errorf("exceção com motivo achou %v", got)
	}
	if got := leitoresDeCSV(f, map[string]string{"x.go": ""}); len(got) != 1 {
		t.Errorf("exceção sem motivo achou %v, queria 1", got)
	}
}
