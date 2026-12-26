package tray_test

import (
	"testing"

	"nitrous/api/internal/canais/tray"
)

// DUP-257: a chave de origem dos avisos de uma conta não pode mudar com a troca pelo helper comum.
func TestChaveDaContaDourada(t *testing.T) {
	const quer = "6fe732ddd106994e262cbf23085ea8b1e7544ccd7b3c017e41a8ff4e750f76f8"
	if got := tray.ChaveDaContaCom("chave-fixa-dourada", "conta-1"); got != quer {
		t.Fatalf("ChaveDaContaCom = %s, queria %s", got, quer)
	}
}
