package financeiro

import (
	"context"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
)

// Conta a receber presa por uma cobrança online (MP-04): com cobrança sem desfecho na maquininha, ou com dinheiro já recebido pelo
// link de pagamento e ainda sem baixa. Excluir, cancelar, recriar (alterar a venda), abater ou mudar o valor dessa conta deixaria o
// mesmo dinheiro cobrado duas vezes ou um pagamento sem dono. Um link ativo e NÃO pago não prende nada: um pagamento que chegue
// depois vai para conferência. Sem cobrança, nada muda.

// cobrancaPoint devolve a situação da cobrança na maquininha que ainda vale ("" = nenhuma). exceto são as vendas de cartão que quem
// chama está conciliando: a cobrança paga que gerou uma delas é o próprio dinheiro da baixa.
func cobrancaPoint(ctx context.Context, tx pgx.Tx, lanc uuid.UUID, exceto ...uuid.UUID) (string, error) {
	var sit string
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT situacao FROM mp_point_cobrancas WHERE lancamento_id = $1 AND situacao = ANY($2)
		AND NOT coalesce(situacao = 'paga' AND transacao_id = ANY($3), false)
		ORDER BY (situacao = 'conferencia') DESC, created_at DESC LIMIT 1), '')`, lanc, mpPointBloqueiam, exceto).Scan(&sit)
	return sit, err
}

// mpDinheiroSemBaixa: o que torna um pagamento por link (p, da cobrança c) um dinheiro que ainda depende de alguém. Sai pela baixa,
// pelo estorno total no Mercado Pago ou por uma pessoa dizendo que já resolveu. Um segundo pagamento de um link já baixado por
// outro pagamento é dinheiro em dobro: a baixa da conta não é dele.
const mpDinheiroSemBaixa = `p.status = 'approved' AND p.baixa_id IS NULL AND p.resolvido_em IS NULL AND p.reembolsado < p.valor
	AND (NOT EXISTS (SELECT 1 FROM lancamento_baixas b WHERE b.lancamento_id = c.lancamento_id AND b.estornada_em IS NULL AND NOT b.automatica)
		OR EXISTS (SELECT 1 FROM mp_pagamentos q WHERE q.cobranca_id = p.cobranca_id AND q.pagamento_id <> p.pagamento_id AND q.baixa_id IS NOT NULL))`

// cobrancaLink diz se a conta tem link ativo e se há dinheiro recebido por link ainda sem baixa.
func cobrancaLink(ctx context.Context, tx pgx.Tx, lanc uuid.UUID) (ativo, comDinheiro bool, err error) {
	err = tx.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM mp_cobrancas WHERE lancamento_id = $1 AND situacao IN ('criando', 'ativa') AND expira_em > now()),
		EXISTS (SELECT 1 FROM mp_pagamentos p JOIN mp_cobrancas c ON c.id = p.cobranca_id WHERE c.lancamento_id = $1 AND `+mpDinheiroSemBaixa+`)`, lanc).Scan(&ativo, &comDinheiro)
	return ativo, comDinheiro, err
}

// nomeDaConta é como as recusas dizem de qual conta a receber se trata.
func nomeDaConta(ctx context.Context, tx pgx.Tx, lanc uuid.UUID) (string, error) {
	var numero int64
	err := tx.QueryRow(ctx, `SELECT numero FROM lancamentos WHERE id = $1`, lanc).Scan(&numero)
	return "Conta a receber nº " + strconv.FormatInt(numero, 10), err
}

func recusaPoint(conta, sit, acao string) error {
	switch sit {
	case "paga":
		return apperr.Conflict(conta + ": foi paga na maquininha e a baixa é registrada na conciliação de cartões, portanto não é possível " + acao + ". Se o pagamento for devolvido no Mercado Pago, ela é liberada.")
	case "conferencia":
		return apperr.Conflict(conta + ": há uma cobrança na maquininha em conferência. Resolva em Financeiro › Conciliação de cartões antes de " + acao + ".")
	}
	return apperr.Conflict(conta + ": há uma cobrança na maquininha. Cancele no aparelho ou em Financeiro › Conciliação de cartões antes de " + acao + ".")
}

// naMaquininhaImpede recusa abrir outra forma de cobrança (boleto, Pix) enquanto a maquininha pode receber o mesmo saldo.
func naMaquininhaImpede(ctx context.Context, tx pgx.Tx, lanc uuid.UUID, acao string) error {
	sit, err := cobrancaPoint(ctx, tx, lanc)
	if err != nil || sit == "" {
		return err
	}
	conta, err := nomeDaConta(ctx, tx, lanc)
	if err != nil {
		return err
	}
	return recusaPoint(conta, sit, acao)
}

// cobrancaOnlineImpede trava a linha da conta (a mesma que o envio à maquininha trava) e recusa a mudança enquanto houver cobrança
// sem desfecho na maquininha ou dinheiro de link sem baixa.
func cobrancaOnlineImpede(ctx context.Context, tx pgx.Tx, lanc uuid.UUID, acao string) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM lancamentos WHERE id = $1 FOR UPDATE`, lanc); err != nil {
		return err
	}
	if err := naMaquininhaImpede(ctx, tx, lanc, acao); err != nil {
		return err
	}
	_, comDinheiro, err := cobrancaLink(ctx, tx, lanc)
	if err != nil || !comDinheiro {
		return err
	}
	conta, err := nomeDaConta(ctx, tx, lanc)
	if err != nil {
		return err
	}
	return apperr.ConflictCode(apperr.CodigoPagamentoLinkSemBaixa, conta+": recebeu um pagamento pelo link de pagamento que ainda não foi baixado. Baixe a conta (se ainda estiver em aberto), devolva no Mercado Pago ou marque «Já resolvi» em Financeiro › Conciliação de cartões antes de "+acao+".")
}

// semConfirmarAqui: onde a operação não tem o botão de confirmar (lotes e «aceitar propostas»), a recusa diz onde confirmar.
func semConfirmarAqui(err error) error {
	if e, ok := apperr.As(err); ok && e.Code == apperr.CodigoCobrancaNaMaquininha {
		return apperr.ConflictCode(e.Code, e.Msg+" Para confirmar, concilie este repasse individualmente em Financeiro › Conciliação de cartões.")
	}
	return err
}

// confirmarBaixaNaMaquininha: baixar o que a maquininha está cobrando (ou já cobrou) só com confirmação explícita.
func confirmarBaixaNaMaquininha(ctx context.Context, tx pgx.Tx, lanc uuid.UUID, confirmado bool, exceto ...uuid.UUID) error {
	if confirmado {
		return nil
	}
	sit, err := cobrancaPoint(ctx, tx, lanc, exceto...)
	if err != nil || sit == "" {
		return err
	}
	conta, err := nomeDaConta(ctx, tx, lanc)
	if err != nil {
		return err
	}
	if sit == "paga" {
		return apperr.ConflictCode(apperr.CodigoCobrancaNaMaquininha, conta+": já foi paga na maquininha e a baixa é registrada na conciliação de cartões. Registrar a baixa agora pode duplicar o valor: confirme para continuar.")
	}
	return apperr.ConflictCode(apperr.CodigoCobrancaNaMaquininha, conta+": há uma cobrança na maquininha e o cliente ainda pode pagar nela. Confirme a baixa só se o valor foi recebido por outro meio e cancele a cobrança.")
}

// conferirBoletoPix (MP-04c) pede confirmação antes de cobrar na maquininha ou criar um link para uma conta que já tem boleto ou
// Pix do banco em aberto: o cliente pode pagar os dois. Vale o boleto que ainda não foi pago, cancelado nem rejeitado (por
// arquivo ou pela API), o cancelado aqui cuja baixa ainda não foi ao banco (lá ele segue pagável) e o Pix do banco ativo e
// dentro da validade; o Pix estático não fica registrado. Só uma pessoa confirma, a confirmação vai para o histórico da conta e
// nada é cancelado. Quem chama segura a trava da conta, a mesma de quem gera boleto e Pix.
func conferirBoletoPix(ctx context.Context, tx pgx.Tx, lanc uuid.UUID, confirmado bool) error {
	if confirmado {
		if err := soPessoa(ctx, "Só uma pessoa, na tela, confirma a cobrança de uma conta com boleto ou Pix em aberto."); err != nil {
			return err
		}
	}
	var boleto, pix bool
	if err := tx.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM boletos WHERE lancamento_id = $1 AND (situacao NOT IN ('cancelado', 'rejeitado', 'pago')
			OR (situacao = 'cancelado' AND instrucao = 'baixa'))),
		EXISTS (SELECT 1 FROM banco_api_pix WHERE lancamento_id = $1 AND situacao = 'ativa' AND expira_em > now())`, lanc).Scan(&boleto, &pix); err != nil {
		return err
	}
	var o string
	switch {
	case boleto && pix:
		o = "boleto e Pix"
	case boleto:
		o = "boleto"
	case pix:
		o = "Pix"
	default:
		return nil
	}
	if confirmado {
		return audit.Log(ctx, tx, "lancamento", lanc, "cobranca_com_boleto_aberto", map[string]any{"em_aberto": o})
	}
	conta, err := nomeDaConta(ctx, tx, lanc)
	if err != nil {
		return err
	}
	return apperr.ConflictCode(apperr.CodigoBoletoPixEmAberto, "Já existe "+o+" em aberto para esta conta ("+conta+"): se o cliente pagar os dois, o valor entra em duplicidade. Nada é cancelado automaticamente; uma pessoa precisa confirmar na tela para cobrar.")
}

// conferirLinkAtivo (MP-04d) é o sentido inverso de conferirBoletoPix: pede a confirmação de uma pessoa antes de emitir boleto ou
// Pix do banco, ou de mandar o Pix por e-mail, para uma conta cujo link de pagamento ainda pode ser pago (ou já foi, sem baixa).
// emitido é o que a pessoa está emitindo («o boleto», «o Pix»). A confirmação vai para o histórico da conta; nada é cancelado.
func conferirLinkAtivo(ctx context.Context, tx pgx.Tx, lanc uuid.UUID, confirmado bool, emitido string) error {
	if confirmado {
		if err := soPessoa(ctx, "Só uma pessoa, na tela, confirma a cobrança de uma conta com link de pagamento ativo."); err != nil {
			return err
		}
	}
	// a mesma trava de quem cria o link: um não passa pelo outro
	if _, err := tx.Exec(ctx, `SELECT 1 FROM lancamentos WHERE id = $1 FOR UPDATE`, lanc); err != nil {
		return err
	}
	ativo, comDinheiro, err := cobrancaLink(ctx, tx, lanc)
	if err != nil || (!ativo && !comDinheiro) {
		return err
	}
	if confirmado {
		return audit.Log(ctx, tx, "lancamento", lanc, "cobranca_com_link_ativo", map[string]any{"emitido": emitido})
	}
	conta, err := nomeDaConta(ctx, tx, lanc)
	if err != nil {
		return err
	}
	o := "Há um link de pagamento ativo para esta conta (" + conta + "): se o cliente pagar o link e " + emitido + ", o valor entra em duplicidade."
	if comDinheiro {
		o = "Esta conta (" + conta + ") já recebeu um pagamento pelo link de pagamento, ainda sem baixa: emitir " + emitido + " pode cobrar o cliente duas vezes."
	}
	return apperr.ConflictCode(apperr.CodigoLinkPagamentoAtivo, o+" Nada é cancelado automaticamente; uma pessoa precisa confirmar na tela para emitir.")
}
