package financeiro

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/dourado"
)

// DUP-199: o `$n` montado com len(args) saiu de saldoAnterior e realizadoAno e foi para db.Condicoes.Param. testdata/param_dourado.txt é a
// consulta (texto e argumentos) que cada caso mandou ao banco no commit anterior à troca (47ace6797): tem de continuar byte a byte a mesma
// (regra 11). FIN-04 mudou de propósito as 4 linhas de realizadoAno: o orçamento deixa de ler a conta a pagar da fatura do cartão (origem
// `fatura_cartao`) e passa a ler os itens, como a DRE; é a única diferença. Sem banco: a transação é o dourado.Gravador, que devolve erro depois de anotar a consulta.

func TestParamFinanceiroMesmoSQLDeAntes(t *testing.T) {
	ctx := context.Background()
	ini := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	lojas := []uuid.UUID{douradoIDA, douradoIDB}
	var obtido []string
	for _, conta := range []uuid.UUID{uuid.Nil, douradoIDA} {
		for _, ls := range [][]uuid.UUID{nil, lojas} {
			g := &dourado.Gravador{}
			_, _ = saldoAnterior(ctx, g, ini, ls, conta)
			obtido = append(obtido, g.Linha(fmt.Sprintf("saldoAnterior/%v/%v", conta != uuid.Nil, ls != nil)))
		}
	}
	for _, loja := range []*uuid.UUID{nil, &douradoIDA} {
		for _, excluir := range []uuid.UUID{uuid.Nil, douradoIDB} {
			g := &dourado.Gravador{}
			_, _ = realizadoAno(ctx, g, 2026, 3, 5, loja, excluir)
			obtido = append(obtido, g.Linha(fmt.Sprintf("realizadoAno/%v/%v", loja != nil, excluir != uuid.Nil)))
		}
	}
	dourado.Confere(t, "testdata/param_dourado.txt", obtido)
}
