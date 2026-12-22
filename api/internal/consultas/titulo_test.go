package consultas

import (
	"encoding/json"
	"os"
	"testing"
)

// DUP-73: a cidade (município) vinda da consulta de CNPJ vira título. A primeira letra sobe por runa, então «ÁGUA» sai
// «Água» (antes o corte por byte quebrava o «Á»). ASCII sai igual ao de antes.
func TestTituloComAcentoEAscii(t *testing.T) {
	casos := map[string]string{
		"ÁGUA MINERAL DO VALE LTDA": "Água Mineral do Vale Ltda",
		"ÉDEN":                      "Éden",
		"MERCEARIA DA ESQUINA":      "Mercearia da Esquina",
		"  loja   do joão  ":        "Loja do João",
		"ACME":                      "Acme",
		"":                          "",
	}
	for in, want := range casos {
		if got := titulo(in); got != want {
			t.Errorf("titulo(%q)=%q, esperava %q", in, got, want)
		}
	}
}

// DUP-82: testdata/titulo.json é a tabela que o teste de node de tituloNome (apps/web/tests/consulta-cnpj.test.mjs)
// também lê: o título de nome do servidor e o do navegador seguem uma regra só.
func TestTituloTabelaComumComOWeb(t *testing.T) {
	b, err := os.ReadFile("testdata/titulo.json")
	if err != nil {
		t.Fatal(err)
	}
	var casos []struct {
		Entrada string `json:"entrada"`
		Saida   string `json:"saida"`
	}
	if err := json.Unmarshal(b, &casos); err != nil {
		t.Fatal(err)
	}
	if len(casos) < 20 {
		t.Fatalf("tabela de casos curta demais: %d", len(casos))
	}
	for _, c := range casos {
		if got := titulo(c.Entrada); got != c.Saida {
			t.Errorf("titulo(%q)=%q, esperava %q", c.Entrada, got, c.Saida)
		}
	}
}
