package adquirentestest

import (
	"os"
	"testing"

	"nitrous/api/internal/adquirentes"
)

// Ler devolve o conteúdo de testdata/nome, relativo ao pacote em teste.
func Ler(t *testing.T, nome string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + nome)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// LerArquivo lê testdata/nome com o adaptador ad e falha o teste se houver erro.
func LerArquivo(t *testing.T, ad interface {
	Ler(nome string, conteudo []byte) (*adquirentes.Arquivo, error)
}, nome string) *adquirentes.Arquivo {
	t.Helper()
	a, err := ad.Ler(nome, Ler(t, nome))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// Dia formata uma data como AAAA-MM-DD.
func Dia(v interface{ Format(string) string }) string { return v.Format("2006-01-02") }
