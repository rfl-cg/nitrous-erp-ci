package authctx

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Uma negação somada a outra, em qualquer ordem e repetida, continua valendo em Can (busca binária).
func TestNegacoesValemEmQualquerOrdem(t *testing.T) {
	custo, impressao, margem := "relatorios.custos.ver", "cadastros.clientes.imprimir", "vendas.vendas.abaixo_custo"
	for _, ordem := range [][]string{
		{custo, impressao, margem}, {custo, margem, impressao}, {impressao, custo, margem},
		{impressao, margem, custo}, {margem, custo, impressao}, {margem, impressao, custo},
	} {
		lista := Negacoes([]string{ordem[0]}, ordem[1], ordem[2], ordem[0])
		p := Principal{Perms: []string{"*"}, PermsNega: lista}
		for _, k := range ordem {
			if p.Can(k) {
				t.Fatalf("%v: %s passou com a lista %v", ordem, k, lista)
			}
		}
		if len(lista) != 3 || !slices.IsSorted(lista) || !p.Can("vendas.vendas.ver") {
			t.Fatalf("%v: lista %v", ordem, lista)
		}
	}
	if Negacoes(nil) != nil {
		t.Fatal("sem negação a lista é nil")
	}
	original := []string{"b", "a"}
	Negacoes(original, "c")
	if original[0] != "b" {
		t.Fatal("a lista recebida não muda")
	}
}

// Guarda: ninguém soma negações com append fora de Negacoes (a lista sairia da ordem e Can deixaria uma negação passar).
func TestNegacoesSemAppendAvulso(t *testing.T) {
	avulso := regexp.MustCompile(`(?i)permsNega\w*\s*=\s*append\(|append\([^\n]*permsNega\b|\.Nega\s*=\s*append\(`)
	err := filepath.WalkDir("../..", func(caminho string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(caminho, ".go") || strings.HasSuffix(caminho, "_test.go") {
			return err
		}
		b, err := os.ReadFile(caminho)
		if err != nil {
			return err
		}
		for i, linha := range strings.Split(string(b), "\n") {
			if avulso.MatchString(linha) {
				t.Errorf("%s:%d monta PermsNega sem authctx.Negacoes: %s", caminho, i+1, strings.TrimSpace(linha))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
