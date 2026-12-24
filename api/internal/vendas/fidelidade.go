package vendas

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/pontos"
)

// FID-01: a venda que vale (financeiro lançado) rende pontos de fidelidade; cancelar ou devolver tira de volta.
// O livro de pontos é o pacote platform/pontos; aqui só se informa o que mudou na venda.

func sincronizarPontos(ctx context.Context, tx pgx.Tx, p Pedido, deve bool) error {
	total, err := decimal.NewFromString(p.Total)
	if err != nil {
		total = decimal.Zero
	}
	frete := num.DecOuZero(p.Frete) // vazio ou inválido = sem frete
	return pontos.SincronizarVenda(ctx, tx, pontos.Venda{PedidoID: p.ID, LojaID: p.LojaID, ClienteID: p.ClienteID, Numero: p.Numero(), Data: p.DataVenda, Total: total, Frete: frete, Ator: authctx.Atual(ctx).Nome}, deve)
}

// estornarPontosDevolucao tira os pontos da venda na proporção do que já foi devolvido (inclui a devolução recém-criada).
func estornarPontosDevolucao(ctx context.Context, tx pgx.Tx, p Pedido, devolucao uuid.UUID) error {
	if ok, err := pontos.TemPontos(ctx, tx, p.ID); err != nil || !ok { // programa desligado ou venda sem pontos: nada a estornar (regra 11)
		return err
	}
	total, err := decimal.NewFromString(p.Total)
	if err != nil {
		return nil
	}
	var devolvido decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(valor), 0) FROM devolucoes WHERE pedido_id = $1`, p.ID).Scan(&devolvido); err != nil {
		return err
	}
	return pontos.EstornarDevolucao(ctx, tx, p.ID, devolucao, p.ClienteID, total, devolvido, p.Numero(), authctx.Atual(ctx).Nome)
}

// EmitirValeTx cria um vale-compra dentro da transação de quem chama (o resgate de pontos da fidelidade usa o mesmo serviço de vales).
// Devolve o id e o código do vale.
func EmitirValeTx(ctx context.Context, tx pgx.Tx, cliente uuid.UUID, valor decimal.Decimal, origem, observacao string) (uuid.UUID, string, error) {
	return criarVale(ctx, tx, &cliente, valor, origem, nil, observacao, nil)
}
