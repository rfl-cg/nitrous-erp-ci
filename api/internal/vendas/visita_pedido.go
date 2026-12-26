package vendas

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PedidoDaVisita é a regra única de «este pedido é desta visita» (`pd` = pedidos, `v` = visitas): mesmo cliente, mesmo vendedor
// (sem vendedor, quem criou) e documento do dia da visita: o do orçamento (virar venda depois não muda) ou, na venda direta, o da
// venda. O pedido confirmado no app de campo sem sinal vale pelo dia da confirmação, não pelo do envio. Usada para marcar a visita que esperava e para mostrar o pedido dela.
const PedidoDaVisita = `pd.deleted_at IS NULL AND NOT pd.importado AND pd.cliente_id = v.pessoa_id
	AND (pd.vendedor_id = v.vendedor_id OR (pd.vendedor_id IS NULL AND pd.created_by = v.user_id))
	AND v.dia = coalesce(timezone('America/Sao_Paulo', pd.confirmado_em)::date, pd.data_orcamento, pd.data_venda)`

// MarcarVisitaComPedido passa a «pedido» a visita que esperava pelo pedido (VU-30: «Fazer pedido» no check-in), quando ele existe
// (`PedidoDaVisita`) e foi feito depois do check-in (10 min de folga para o relógio do aparelho). Vale também para a visita que o
// fim do dia fechou como «sem_checkout» e cujo pedido só subiu depois. Chamada nas duas pontas, na ordem em que chegarem: ao criar
// o pedido (pedidoID) e ao gravar o check-in (visitaID). Quem não aguarda pedido não muda.
func MarcarVisitaComPedido(ctx context.Context, tx pgx.Tx, pedidoID, visitaID *uuid.UUID) error {
	// x:ok sql: só junta a constante PedidoDaVisita
	_, err := tx.Exec(ctx, `UPDATE visitas v SET resultado = 'pedido', motivo_sem_pedido = '', aguarda_pedido = false
		FROM pedidos pd
		WHERE v.aguarda_pedido AND v.checkout_em IS NULL AND v.resultado IN ('em_andamento', 'sem_checkout')
		  AND ($1::uuid IS NULL OR pd.id = $1) AND ($2::uuid IS NULL OR v.id = $2)
		  AND `+PedidoDaVisita+` AND coalesce(pd.confirmado_em, pd.created_at) >= v.checkin_em - interval '10 minutes'`, pedidoID, visitaID)
	return err
}

// confirmadoEm é o momento a gravar com o pedido: só o do app de campo (com rascunho), nunca no futuro (relógio adiantado) e com
// no máximo 30 dias, o prazo de um rascunho no aparelho.
func confirmadoEm(in PedidoInput) *time.Time {
	if in.Confirmado.IsZero() || idDoRascunho(in.OfflineID) == nil {
		return nil
	}
	t, agora := in.Confirmado, time.Now()
	if t.Before(agora.AddDate(0, 0, -30)) {
		return nil
	}
	if t.After(agora) {
		t = agora
	}
	return &t
}
