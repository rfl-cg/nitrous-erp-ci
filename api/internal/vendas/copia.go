package vendas

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// gravarCopia grava a cópia de um documento levando as parcelas do original (forma de pagamento e conta do plano, com os
// vencimentos recontados a partir de hoje). Se alguma regra recusar as parcelas copiadas (limite de crédito, por exemplo),
// grava como a cópia sempre foi: à vista, numa parcela só e sem forma, para quem copia ajustar o pagamento na tela.
func (s *Service) gravarCopia(ctx context.Context, tx pgx.Tx, etapa string, p Pedido, in PedidoInput) (Pedido, error) {
	parcelas, err := parcelasDaCopia(ctx, tx, etapa, p, in.Data)
	if err != nil {
		return Pedido{}, err
	}
	if len(parcelas) > 0 {
		com := in
		com.Itens = slices.Clone(in.Itens)
		com.Condicao, com.Parcelas, com.parcelasDaOrigem = p.Condicao, parcelas, true
		var out Pedido
		err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) (err error) { // savepoint: a recusa não perde a transação
			out, _, err = s.gravar(ctx, sp, etapa, uuid.Nil, com, &p.ID)
			return err
		})
		if err == nil {
			return out, MarcarVisitaComPedido(ctx, tx, &out.ID, nil) // VU-30: copiar é uma compra nova
		}
		var recusa *apperr.Error
		if !errors.As(err, &recusa) {
			return out, err
		}
	}
	out, _, err := s.gravar(ctx, tx, etapa, uuid.Nil, in, &p.ID)
	if err != nil {
		return out, err
	}
	return out, MarcarVisitaComPedido(ctx, tx, &out.ID, nil)
}

// parcelasDaCopia monta as parcelas da cópia: os dias entre a data do original e cada vencimento contam de hoje. Não vão o
// vale-compra (o código é de uso do original), a forma desligada nem a conta do plano que deixou de servir.
func parcelasDaCopia(ctx context.Context, tx pgx.Tx, etapa string, p Pedido, hoje string) ([]ParcelaPedidoInput, error) {
	if p.Condicao == "sem" || len(p.Parcelas) == 0 {
		return nil, nil
	}
	doOriginal := p.DataOrcamento
	if etapa == Venda {
		doOriginal = p.DataVenda
	}
	novaData, _ := br.DataISO(hoje)
	base := br.DataISOOu(doOriginal, novaData)
	formas := []uuid.UUID{}
	for _, pc := range p.Parcelas {
		if pc.FormaID != nil {
			formas = append(formas, *pc.FormaID)
		}
	}
	rows, err := tx.Query(ctx, `SELECT id FROM formas_pagamento WHERE id = ANY($1) AND ativo AND tipo <> 'vale'`, formas)
	if err != nil {
		return nil, err
	}
	servem, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	out := make([]ParcelaPedidoInput, 0, len(p.Parcelas))
	for _, pc := range p.Parcelas {
		venc := br.DataISOOu(pc.Vencimento, base)
		x := ParcelaPedidoInput{Vencimento: novaData.Add(max(venc.Sub(base), 0)).Format(time.DateOnly), Valor: pc.Valor}
		if pc.FormaID != nil && slices.Contains(servem, *pc.FormaID) {
			x.FormaID = pc.FormaID
		}
		if pc.PlanoContaID != nil {
			f := apperr.Fields{}
			if err := financeiro.ConferirPlanoDaOrigem(ctx, tx, f, "plano_conta_id", financeiro.Receber, *pc.PlanoContaID); err != nil {
				return nil, err
			}
			if f.Err() == nil {
				x.PlanoContaID = pc.PlanoContaID
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// ratearNoTotal redistribui os valores das parcelas copiadas quando o total da cópia mudou (promoção que acabou ou começou).
func ratearNoTotal(parcelas []ParcelaPedidoInput, total decimal.Decimal) {
	if !total.IsPositive() {
		return
	}
	f := apperr.Fields{}
	vals := make([]decimal.Decimal, len(parcelas))
	soma := decimal.Zero
	for i, p := range parcelas {
		vals[i] = num.Moeda(f, "v", p.Valor)
		soma = soma.Add(vals[i])
	}
	if f.Err() != nil || !soma.IsPositive() || soma.Equal(total) {
		return
	}
	for i, v := range num.RatearAcumulado(total, vals, nil) {
		parcelas[i].Valor = num.S2(v)
	}
}
