package vendas

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// Prazo e parcelas no pedido do vendedor (CEL-05): só no boleto e no cartão de crédito. Nas demais formas, o pagamento é à vista.
var formasComPrazo = []string{"boleto", "cartao_credito"}

const msgPrazoSoBoletoECartao = "Prazo e parcelamento somente no boleto e no cartão de crédito. Nas demais formas, o pagamento vence na data do pedido."

// ehDoVendedor: o pedido saiu do app de campo (traz o id do rascunho) ou está na conferência dele. O formulário do escritório,
// as cópias, a importação e a conversa não passam por aqui.
func ehDoVendedor(in PedidoInput) bool { return in.OfflineID != nil || in.doVendedor }

// conferirPrazoDoVendedor é regra fixa: o código de gerente não libera. Uma parcela vencendo até a data do pedido (a entrada) aceita
// qualquer forma.
func conferirPrazoDoVendedor(ctx context.Context, tx pgx.Tx, f apperr.Fields, data time.Time, parcelas []parc) error {
	var depois []parc
	ids := []uuid.UUID{}
	for _, p := range parcelas {
		if !p.venc.After(data) {
			continue
		}
		depois = append(depois, p)
		if p.forma != nil {
			ids = append(ids, *p.forma)
		}
	}
	if len(depois) == 0 {
		return nil
	}
	linhas, err := tx.Query(ctx, `SELECT id FROM formas_pagamento WHERE id = ANY($1) AND tipo = ANY($2)`, ids, formasComPrazo)
	if err != nil {
		return err
	}
	aceitas, err := pgx.CollectRows(linhas, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, p := range depois {
		if p.forma == nil || !slices.Contains(aceitas, *p.forma) {
			f.Add("parcelas", msgPrazoSoBoletoECartao)
			break
		}
	}
	return nil
}
