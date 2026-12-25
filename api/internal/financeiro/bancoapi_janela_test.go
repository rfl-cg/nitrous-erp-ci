package financeiro

import (
	"testing"
	"time"
)

func TestJanelaAvisoDeduplicaPorAlgunsSegundos(t *testing.T) {
	var j janelaAviso
	t0 := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	if j.jaVisto("c|boleto|cod|RECEBIDO", t0) {
		t.Fatal("o primeiro aviso não pode ser repetido")
	}
	if !j.jaVisto("c|boleto|cod|RECEBIDO", t0.Add(2*time.Second)) {
		t.Fatal("o mesmo aviso em 2 s deveria ser deduplicado")
	}
	if j.jaVisto("c|boleto|outro|RECEBIDO", t0.Add(2*time.Second)) {
		t.Fatal("outro código não é repetição")
	}
	if j.jaVisto("c|boleto|cod|RECEBIDO", t0.Add(validadeAviso+time.Second)) {
		t.Fatal("passada a validade, o aviso volta a ser consultado")
	}
}
