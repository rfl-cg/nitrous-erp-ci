package vendas

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/num"
)

// ALC-02: alçada de venda. O desconto médio é o mesmo número do desconto máximo do funcionário (descontoPct); a alçada lê por aqui
// para não duplicar a conta (o pacote aprovacao não importa vendas).
func init() {
	aprovacao.DescontoMedioVenda = func(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (decimal.Decimal, error) {
		p, err := obterPedido(ctx, tx, pedido, false)
		if err != nil {
			return decimal.Zero, err
		}
		return descontoPct(p), nil
	}
}

type semAlcadaChave struct{}

// SemAlcada marca o contexto de quem concretiza vendas por conta de um canal externo (importação e sincronização de marketplace, só o
// pacote canais): o pedido já foi pago no canal e a alçada de venda vale para vendedores, não para o canal.
func SemAlcada(ctx context.Context) context.Context {
	return context.WithValue(ctx, semAlcadaChave{}, true)
}

// alcadaVenda aplica a alçada quando a venda passa a lançar estoque ou financeiro (gerar venda, nova situação que lança, ou venda
// nova já nessa situação), ou quando já lançava e o total subiu ou mudaram o cliente ou os itens (edicao-58; conteudo é o de antes da
// gravação, nulo se o conteúdo não muda): acima das réguas da loja (total ou desconto médio), só com a venda aprovada. Cancelar (situação que não lança) nunca passa por aqui. Sem regra ligada nada muda.
// p é o pedido já gravado; antes é o estado anterior (nulo ao criar).
func alcadaVenda(ctx context.Context, tx pgx.Tx, p Pedido, antes *Pedido, conteudo *aprovacao.Conteudo) error {
	if ctx.Value(semAlcadaChave{}) != nil || !p.Situacao.LancaEstoque && !p.Situacao.LancaFinanceiro {
		return nil
	}
	total := num.DecOuZero(p.Total)
	if antes != nil && antes.Etapa == Venda && (antes.Situacao.LancaEstoque || antes.Situacao.LancaFinanceiro) {
		antesTotal := num.DecOuZero(antes.Total)
		trocou, err := conteudo.Trocou(ctx, tx, aprovacao.Venda, p.ID)
		if err != nil {
			return err
		}
		if !total.GreaterThan(antesTotal) && !descontoPct(p).GreaterThan(descontoPct(*antes)) && !trocou {
			return nil // já estava concretizada e nem o total, o desconto, o cliente ou os itens mudaram
		}
	}
	usada, err := aprovacao.ExigirVenda(ctx, tx, p.LojaID, p.ID, total, descontoPct(p))
	if err != nil {
		return aprovacao.RecusarAlteracao(ctx, tx, err, aprovacao.Venda, p.ID, conteudo)
	}
	if usada {
		// a trilha guarda o funcionário (pedido_liberacoes.liberado_por → funcionarios); a aprovação guarda o usuário que decidiu
		var decisor uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT f.id FROM aprovacoes a JOIN funcionarios f ON f.user_id = a.decisor_id
			WHERE a.tipo = 'venda' AND a.alvo_id = $1 AND a.consumida_em IS NOT NULL ORDER BY a.consumida_em DESC LIMIT 1`, p.ID).Scan(&decisor); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}
		return RegistrarLiberacao(ctx, tx, p.ID, "alcada", decisor, total.StringFixed(2))
	}
	return nil
}
