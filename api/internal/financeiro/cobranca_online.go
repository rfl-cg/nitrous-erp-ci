package financeiro

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// Conta a receber com cobrança viva ou sem desfecho (MP-04): na maquininha, num link de pagamento ativo ou com dinheiro já recebido
// pelo link e ainda sem baixa. Excluir, cancelar, recriar (alterar a venda), abater ou mudar o valor dessa conta deixaria o mesmo
// dinheiro cobrado duas vezes ou um pagamento sem dono; todo caminho que faz isso passa por cobrancaOnlineImpede. Sem cobrança, nada muda.

// cobrancaPoint devolve a situação da cobrança na maquininha que ainda vale ("" = nenhuma).
func cobrancaPoint(ctx context.Context, tx pgx.Tx, lanc uuid.UUID) (string, error) {
	var sit string
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT situacao FROM mp_point_cobrancas WHERE lancamento_id = $1 AND situacao = ANY($2)
		ORDER BY (situacao = 'conferencia') DESC, created_at DESC LIMIT 1), '')`, lanc, mpPointBloqueiam).Scan(&sit)
	return sit, err
}

// cobrancaLink diz se a conta tem link ativo e se há pagamento aprovado por link sem estorno e sem baixa (a feita à mão encerra).
func cobrancaLink(ctx context.Context, tx pgx.Tx, lanc uuid.UUID) (ativo, comDinheiro bool, err error) {
	err = tx.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM mp_cobrancas WHERE lancamento_id = $1 AND situacao IN ('criando', 'ativa') AND expira_em > now()),
		EXISTS (SELECT 1 FROM mp_pagamentos p JOIN mp_cobrancas c ON c.id = p.cobranca_id
			WHERE c.lancamento_id = $1 AND p.status = 'approved' AND p.baixa_id IS NULL AND p.reembolsado < p.valor)
		AND NOT EXISTS (SELECT 1 FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL AND NOT automatica)`, lanc).Scan(&ativo, &comDinheiro)
	return ativo, comDinheiro, err
}

func recusaPoint(sit, acao string) error {
	switch sit {
	case "":
		return nil
	case "paga":
		return apperr.Conflict("Esta conta foi paga na maquininha e a baixa sai na conciliação de cartões: não dá para " + acao + ". Se o pagamento for devolvido no Mercado Pago, a conta é liberada.")
	case "conferencia":
		return apperr.Conflict("Há uma cobrança desta conta na maquininha em conferência: resolva em Conciliação de cartões antes de " + acao + ".")
	}
	return apperr.Conflict("Há uma cobrança desta conta na maquininha: cancele na maquininha ou na tela da conta antes de " + acao + ".")
}

// naMaquininhaImpede recusa abrir outra forma de cobrança (boleto, Pix) enquanto a maquininha pode receber o mesmo saldo.
func naMaquininhaImpede(ctx context.Context, tx pgx.Tx, lanc uuid.UUID, acao string) error {
	sit, err := cobrancaPoint(ctx, tx, lanc)
	if err != nil {
		return err
	}
	return recusaPoint(sit, acao)
}

// cobrancaOnlineImpede trava a linha da conta (a mesma que o envio à maquininha trava) e recusa a mudança enquanto houver cobrança.
func cobrancaOnlineImpede(ctx context.Context, tx pgx.Tx, lanc uuid.UUID, acao string) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM lancamentos WHERE id = $1 FOR UPDATE`, lanc); err != nil {
		return err
	}
	if err := naMaquininhaImpede(ctx, tx, lanc, acao); err != nil {
		return err
	}
	ativo, comDinheiro, err := cobrancaLink(ctx, tx, lanc)
	switch {
	case err != nil:
		return err
	case comDinheiro:
		return apperr.Conflict("Esta conta recebeu um pagamento pelo link de pagamento que ainda não foi baixado: baixe a conta ou devolva no Mercado Pago antes de " + acao + ".")
	case ativo:
		return apperr.Conflict("Esta conta tem um link de pagamento ativo: cancele o link antes de " + acao + ".")
	}
	return nil
}

// confirmarBaixaNaMaquininha: baixar à mão o que a maquininha está cobrando (ou já cobrou) só com confirmação explícita.
func confirmarBaixaNaMaquininha(ctx context.Context, tx pgx.Tx, lanc uuid.UUID, confirmado bool) error {
	if confirmado {
		return nil
	}
	sit, err := cobrancaPoint(ctx, tx, lanc)
	switch {
	case err != nil || sit == "":
		return err
	case sit == "paga":
		return apperr.ConflictCode(apperr.CodigoCobrancaNaMaquininha, "Esta conta já foi paga na maquininha e a baixa sai na conciliação de cartões. Baixar agora à mão pode contar o dinheiro duas vezes: confirme se for isso mesmo.")
	}
	return apperr.ConflictCode(apperr.CodigoCobrancaNaMaquininha, "Há uma cobrança desta conta na maquininha: o cliente ainda pode pagar nela. Confirme a baixa só se o dinheiro veio por outro meio e cancele a cobrança.")
}
