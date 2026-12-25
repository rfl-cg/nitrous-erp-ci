package texto

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// reCapitalizaPorByte casa a primeira letra posta à mão por byte: strings.ToUpper(x[:1]) ou ToLower(x[0:1]) na mesma linha.
// É a cópia que DUP-71/DUP-73 tiraram: quem quer a primeira letra usa texto.Capitalizar ou texto.InicialMinuscula (por runa).
var reCapitalizaPorByte = regexp.MustCompile(`To(Upper|Lower)\([^\n]*\[0?:1\]\)`)

// TestCapitalizarSoNoPacoteComum reprova a primeira letra por byte em api/internal (DUP-73, regra 8): o acento quebra
// e a cópia se espalha. Os testes ficam de fora.
func TestCapitalizarSoNoPacoteComum(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, msg := range guardaCapitalizacao(t, raiz) {
		t.Error(msg)
	}
}

func guardaCapitalizacao(t testing.TB, raiz string) []string {
	var erros []string
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{SemParse: true}) {
		if reCapitalizaPorByte.Match(src.Texto) {
			erros = append(erros, src.Rel+": primeira letra por byte (To…(x[:1])): use texto.Capitalizar ou texto.InicialMinuscula")
		}
	}
	return erros
}

// TestGuardaDaCapitalizacaoPegaCopia prova que a guarda funciona: cópias plantadas são reprovadas e a forma correta passa.
func TestGuardaDaCapitalizacaoPegaCopia(t *testing.T) {
	ruins := []string{
		`x := strings.ToUpper(nome[:1]) + nome[1:]`,
		`x := strings.ToLower(motivo[0:1]) + motivo[1:]`,
		`x := strings.ToUpper(nomeEtapa(etapa)[:1]) + nomeEtapa(etapa)[1:]`,
	}
	for _, linha := range ruins {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "pkg"), 0o755)
		if err := os.WriteFile(filepath.Join(dir, "pkg", "a.go"), []byte("package pkg\nfunc f() string { "+linha+" }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if erros := guardaCapitalizacao(t, dir); len(erros) != 1 {
			t.Errorf("%s: esperava 1 reprovação, veio %v", linha, erros)
		}
	}
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "pkg"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "pkg", "ok.go"), []byte("package pkg\nfunc f() string { return Capitalizar(nome) + strings.ToUpper(sigla) }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if erros := guardaCapitalizacao(t, dir); len(erros) != 0 {
		t.Errorf("não esperava reprovação: %v", erros)
	}
}
