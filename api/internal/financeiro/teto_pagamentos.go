package financeiro

// Teto de pagamentos do dia por pessoa (PERM-12, financeiro.pagamentos_dia_valor). A regra é uma só e roda depois de toda gravação de
// baixa (nova ou estornada): a baixa consome o desembolso dela enquanto está de pé, em conta a pagar que não é transferência nem
// abatimento. O dia é o de Brasília em que ela foi registrada, não a data digitada.

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// comGerente confere o código de gerente (fora de transação) para os tetos acumulados. Sem «baixar» o código nem é olhado: ninguém o
// testa por uma ação que lhe é negada (a própria ação responde 403).
func (s *Service) comGerente(ctx context.Context, codigo string) (context.Context, error) {
	if !perms.Has(ctx, permBaixar) {
		return ctx, nil
	}
	return consumo.ComGerente(ctx, s.Gerente, codigo, consumo.PagamentosDia)
}

// acertarPagamentos leva ao teto do dia o que cada baixa vale como ficou gravada. novas diz que elas acabaram de nascer.
func acertarPagamentos(ctx context.Context, tx pgx.Tx, novas bool, ids ...uuid.UUID) error {
	if len(ids) == 0 || novas && acesso.ModoDaChave(authctx.Atual(ctx).AcessoModos, consumo.PagamentosDia) != acesso.ModoAtivo {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT b.id, b.lancamento_id, l.loja_id,
			CASE WHEN b.estornada_em IS NULL AND l.transferencia_id IS NULL AND NOT b.sem_caixa THEN b.valor + b.juros + b.multa + b.tarifa - b.desconto ELSE 0 END
		FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id WHERE b.id = ANY($1) AND l.tipo = 'pagar' ORDER BY b.id`, ids)
	if err != nil {
		return err
	}
	type baixa struct {
		ID, Lancamento, Loja uuid.UUID
		Valor                decimal.Decimal
	}
	baixas, err := pgx.CollectRows(rows, pgx.RowToStructByPos[baixa])
	if err != nil {
		return err
	}
	for _, b := range baixas {
		if err := consumo.Acertar(ctx, tx, consumo.Documento{Chave: consumo.PagamentosDia, ID: b.ID, Loja: b.Loja, Valor: b.Valor,
			Entidade: "lancamento", EntidadeID: b.Lancamento, Aprovada: aprovacao.TetoAprovado}); err != nil {
			return err
		}
	}
	return nil
}
