package estoque

// Teto mensal de compras do comprador (PERM-12, compras.mensal_valor). A compra consome o total dela enquanto lança estoque ou
// financeiro, ou já recebeu mercadoria; é acertada depois de toda gravação (salvar, trocar a situação, excluir, receber e estornar o
// recebimento). O mês é o de Brasília em que ela passou a valer.

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

func init() {
	// o que a compra gravada ainda vai consumir: as mesmas regras de «já conta no teto» (valorNoTeto) e do pagamento no ato
	aprovacao.TetoDaCompra = func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (aprovacao.CompraNoTeto, bool, error) {
		var out aprovacao.CompraNoTeto
		c, err := obterCompra(ctx, tx, id, false)
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
			return out, false, nil
		}
		if err != nil {
			return out, false, err
		}
		if !valorNoTeto(&c).IsPositive() {
			out.Falta = num.DecOuZero(c.Total)
		}
		if !lancaFinanceiro(c.Situacao.Lancamento) {
			if out.APagar, err = financeiro.SaiNoAto(ctx, tx, origemDaCompra(c)); err != nil {
				return out, false, err
			}
		}
		out.Comprador, err = compradorDaCompra(ctx, tx, id)
		return out, true, err
	}
}

// saidaAoSalvar é o que a mensagem do teto aponta quando a compra é salva: nova, salvar sem lançar; já contando, só o código; a que
// ainda não contava, salvar sem lançar (o pedido vale para o documento salvo, e não para o que esta gravação mudou).
func saidaAoSalvar(antes *Compra, conta bool) string {
	if antes != nil && conta {
		return aprovacao.SaidaSoCodigo
	}
	return aprovacao.SaidaSalveSemLancar
}

// compradorDaCompra é quem criou a compra (a chave de API vale quem a criou); na criada ao aprovar o pedido de um agente, quem pediu.
func compradorDaCompra(ctx context.Context, tx pgx.Tx, id uuid.UUID) (uuid.UUID, error) {
	var comprador uuid.UUID
	err := tx.QueryRow(ctx, `SELECT coalesce(c.comprador_id, k.created_by, c.created_by, '00000000-0000-0000-0000-000000000000') FROM compras c
		LEFT JOIN api_keys k ON k.id = c.created_by WHERE c.id = $1`, id).Scan(&comprador)
	return comprador, err
}

// comGerente confere o código de gerente (fora de transação) para o teto mensal de compras (e o de pagamentos da compra paga no ato).
func (s *Service) comGerente(ctx context.Context, codigo string) (context.Context, error) {
	return consumo.ComGerente(ctx, s.Gerente, codigo, consumo.ComprasMes, consumo.PagamentosDia)
}

// valorNoTeto é o que a compra gravada consome do teto (nil = excluída ou ainda não criada).
func valorNoTeto(c *Compra) decimal.Decimal {
	if c == nil || !lancaEstoque(c.Situacao.Lancamento) && !lancaFinanceiro(c.Situacao.Lancamento) && !c.TemRecebimento {
		return decimal.Zero
	}
	return num.DecOuZero(c.Total)
}

// acertarTetoCompra compara a compra de antes da gravação com a de agora. quem é o comprador quando não é quem grava (o recebimento é
// do estoquista; a compra, de quem a criou); vazio = quem grava.
func acertarTetoCompra(ctx context.Context, tx pgx.Tx, id, loja, quem uuid.UUID, antes, agora *Compra) error {
	return consumo.Acertar(ctx, tx, consumo.Documento{Chave: consumo.ComprasMes, ID: id, Loja: loja, Antes: valorNoTeto(antes), Valor: valorNoTeto(agora),
		Quem: quem, Entidade: "compra", EntidadeID: id, Aprovada: aprovacao.TetoAprovado})
}

// acertarTetoRecebimento refaz a conta depois de um recebimento registrado ou estornado; antes é a compra como estava.
func acertarTetoRecebimento(ctx context.Context, tx pgx.Tx, antes Compra) error {
	agora, err := obterCompra(ctx, tx, antes.ID, false)
	if err != nil {
		return err
	}
	comprador, err := compradorDaCompra(ctx, tx, antes.ID)
	if err != nil {
		return err
	}
	return acertarTetoCompra(ctx, tx, antes.ID, antes.LojaID, comprador, &antes, &agora)
}
