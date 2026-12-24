package notas

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/db/dbtest"
)

// ROB-51: o XML do DANFE não engole o erro do banco. Sem linha (ou nota sem XML) segue com texto vazio, como antes; contexto
// cancelado volta como erro, em vez de gerar um DANFE sem os dados do XML.
func TestXMLDaNotaPropagaErroDeBanco(t *testing.T) {
	ctx := context.Background()
	if x, err := xmlDaNota(ctx, dbtest.SemLinha(), uuid.New()); err != nil || x != "" {
		t.Fatalf("sem linha: x=%q err=%v", x, err)
	}
	if _, err := xmlDaNota(ctx, dbtest.Falhando(context.Canceled), uuid.New()); !errors.Is(err, context.Canceled) {
		t.Fatalf("contexto cancelado deveria voltar como erro, veio %v", err)
	}
}
