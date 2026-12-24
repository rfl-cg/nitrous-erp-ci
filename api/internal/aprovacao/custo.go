package aprovacao

// custo-58: o valor de um pedido sobre uma compra é o total dela. Quem tem o campo «custo» oculto decide e acompanha sem ele:
// some o valor, as quantias do resumo do teto e a aprovação em lote, que pede a soma digitada.

import (
	"context"

	"nitrous/api/internal/platform/acesso"
)

func custoOculto(ctx context.Context) bool { return acesso.Restrito(ctx, acesso.ClasseCusto) }

// esconderValor tira da resposta o que o pedido diria do custo. Só na saída: por dentro o valor continua valendo.
func esconderValor(ctx context.Context, a *Aprovacao) {
	if !a.deCompra || !custoOculto(ctx) {
		return
	}
	a.Valor, a.TetoResumo, a.EmLote = "", acesso.TextoSemQuantias(a.TetoResumo), false
}
