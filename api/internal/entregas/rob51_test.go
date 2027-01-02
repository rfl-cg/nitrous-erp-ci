package entregas

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/db/dbtest"
)

// ROB-51: o número da venda da parada não engole o erro do banco. Sem linha segue com 0 (como antes); contexto cancelado ou
// transação abortada volta como erro, em vez de publicar o evento e auditar com «numero_venda: 0».
func TestNumeroVendaDoPedidoPropagaErroDeBanco(t *testing.T) {
	ctx := context.Background()
	if nv, err := numeroVendaDoPedido(ctx, dbtest.SemLinha(), uuid.New()); err != nil || nv != 0 {
		t.Fatalf("sem linha: nv=%d err=%v", nv, err)
	}
	for _, e := range []error{context.Canceled, errors.New(`ERROR: current transaction is aborted (SQLSTATE 25P02)`)} {
		if _, err := numeroVendaDoPedido(ctx, dbtest.Falhando(e), uuid.New()); !errors.Is(err, e) {
			t.Fatalf("erro %v deveria voltar, veio %v", e, err)
		}
	}
}

// ROB-51: a situação «entregue» do desfazer não engole o erro do banco (o chamador o registra e marca a pendência). Sem linha de
// configuração devolve nulo e falso, como antes.
func TestSituacaoEntregueDaVendaPropagaErroDeBanco(t *testing.T) {
	ctx := context.Background()
	if id, na, err := situacaoEntregueDaVenda(ctx, dbtest.SemLinha(), uuid.New()); err != nil || id != nil || na {
		t.Fatalf("sem linha: id=%v na=%v err=%v", id, na, err)
	}
	if _, _, err := situacaoEntregueDaVenda(ctx, dbtest.Falhando(context.Canceled), uuid.New()); !errors.Is(err, context.Canceled) {
		t.Fatalf("contexto cancelado deveria voltar como erro, veio %v", err)
	}
}
