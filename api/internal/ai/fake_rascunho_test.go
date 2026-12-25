package ai

import "testing"

func TestFakeRascunhoTodoDia(t *testing.T) {
	m := fakeRascunho("paguei 980 de luz todo dia 10")
	if m["descricao"] != "luz" || m["plano"] != "luz" || m["data_texto"] != "dia 10" || m["valor"] != "980" {
		t.Fatalf("%v", m)
	}
}
