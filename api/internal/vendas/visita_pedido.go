package vendas

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// MarcarVisitaComPedido passa a «pedido» a visita que esperava pelo pedido (VU-30: «Fazer pedido» no check-in), quando ele existe:
// mesmo cliente, mesmo vendedor, documento do dia da visita e criado depois do check-in (10 min de folga para o relógio do aparelho).
// Vale também para a visita que o fim do dia fechou como «sem_checkout» e cujo pedido só subiu depois. Chamada nas duas pontas, na
// ordem em que chegarem: ao criar o pedido (pedidoID) e ao gravar o check-in (visitaID). Quem não aguarda pedido não muda.
func MarcarVisitaComPedido(ctx context.Context, tx pgx.Tx, pedidoID, visitaID *uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE visitas v SET resultado = 'pedido', motivo_sem_pedido = '', aguarda_pedido = false
		FROM pedidos pd
		WHERE v.aguarda_pedido AND v.checkout_em IS NULL AND v.resultado IN ('em_andamento', 'sem_checkout')
		  AND ($1::uuid IS NULL OR pd.id = $1) AND ($2::uuid IS NULL OR v.id = $2)
		  AND pd.deleted_at IS NULL AND NOT pd.importado AND pd.cliente_id = v.pessoa_id
		  AND (pd.vendedor_id = v.vendedor_id OR (pd.vendedor_id IS NULL AND pd.created_by = v.user_id))
		  AND v.dia = coalesce(pd.data_venda, pd.data_orcamento) AND pd.created_at >= v.checkin_em - interval '10 minutes'`, pedidoID, visitaID)
	return err
}
