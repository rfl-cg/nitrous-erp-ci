package notificacoes

import (
	"reflect"
	"strconv"
	"testing"
)

// A tela de preferências manda o catálogo inteiro num PUT só: o teto da entrada tem de sobrar para ele crescer, senão salvar
// as preferências passa a responder 422.
func TestTetoDasPreferenciasCobreOCatalogo(t *testing.T) {
	campo, _ := reflect.TypeOf(PreferenciasIn{}).FieldByName("Avisos")
	teto, err := strconv.Atoi(campo.Tag.Get("maxItems"))
	if err != nil {
		t.Fatalf("PreferenciasIn.Avisos sem maxItems: %v", err)
	}
	if folga := teto - len(avisos); folga < 50 {
		t.Fatalf("o catálogo tem %d avisos e o PUT aceita %d: aumente o maxItems de PreferenciasIn", len(avisos), teto)
	}
}
