package estoque

import (
	"github.com/google/uuid"
	"nitrous/api/internal/platform/db/dbtest"
	"strings"
	"testing"
)

func TestRegrasFiscaisInvalidasImpedemAntecipacao(t *testing.T) {
	tx := &dbtest.TxLinha{Resposta: dbtest.ComJSON(`{"privado":true}`)}
	if _, _, err := situacaoSaidaDoItem(t.Context(), tx, uuid.Nil, "BA"); err == nil || !strings.Contains(err.Error(), "itens.regras_fiscais") || strings.Contains(err.Error(), "privado") {
		t.Fatalf("erro fiscal: %v", err)
	}
}
