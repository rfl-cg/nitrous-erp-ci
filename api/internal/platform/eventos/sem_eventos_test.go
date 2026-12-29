package eventos

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// Com SemEventos, nenhuma porta de publicação toca a transação (aqui nula: qualquer uso dela entraria em pânico).
func TestSemEventosNaoPublicaNada(t *testing.T) {
	ctx := SemEventos(context.Background())
	if !semEventos(ctx) || semEventos(context.Background()) {
		t.Fatal("a marca só vale no contexto que a recebeu")
	}
	id := uuid.New()
	if err := Publicar(ctx, nil, VendaCriada, id, map[string]any{"id": id}); err != nil {
		t.Fatalf("Publicar: %v", err)
	}
	if err := PublicarNaLoja(ctx, nil, VendaCriada, id, nil, map[string]any{"id": id}); err != nil {
		t.Fatalf("PublicarNaLoja: %v", err)
	}
	if err := PublicarMinimo(ctx, nil, id, id, "1", "2"); err != nil {
		t.Fatalf("PublicarMinimo: %v", err)
	}
	if err := DeAuditoria(ctx, nil, "pedido", id, "criado", nil); err != nil {
		t.Fatalf("DeAuditoria: %v", err)
	}
}
