package vendas

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/flex"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// Pedido de campo (VC-04): o que o vendedor precisa saber ANTES de enviar. Nenhuma regra nova: a conferência roda o
// mesmo `gravar` de `Criar` (desconto e código de gerente, preços, estoque, pagamento, vales) dentro de uma transação
// que sempre desfaz, então o que o campo mostra como «ponto para conferir» é exatamente o que o envio recusaria.

// RegrasCampo é o que a tela precisa para limitar o que o vendedor digita; a regra continua valendo no servidor.
type RegrasCampo struct {
	DescontoMaxPct *string `json:"desconto_max_pct" doc:"Teto de desconto do usuário, em %. Vazio = sem teto. Acima dele, só com o código de gerente (ou com saldo flex)"`
	SaldoFlex      *string `json:"saldo_flex" doc:"CRM-G11: saldo flex do mês, em R$. Vazio = flex desligado ou sem cadastro de funcionário. O servidor confere de novo no envio"`
	// REG-01: as demais regras de venda do funcionário (vazio = sem regra), para a tela avisar antes de enviar
	PedidoMinimo *string     `json:"pedido_minimo" doc:"Valor mínimo do pedido, em R$. Vazio = sem mínimo"`
	PrecoTravado bool        `json:"preco_travado" doc:"O vendedor não altera o valor unitário da tabela"`
	MaxParcelas  *int        `json:"max_parcelas" doc:"Máximo de parcelas. Vazio = sem limite"`
	Formas       []uuid.UUID `json:"formas" doc:"Formas de pagamento permitidas. Vazio = todas"`
	Tabelas      []uuid.UUID `json:"tabelas" doc:"Tabelas de preço permitidas. Vazio = todas"`
}

// ConferenciaCampo é o resultado de uma conferência que passou em todas as regras do servidor.
type ConferenciaCampo struct {
	Total       string           `json:"total" doc:"Total que o servidor calculou para o pedido"`
	DescontoPct string           `json:"desconto_pct" doc:"Desconto total (linhas e geral) sobre o bruto, em %"`
	Flex        *flex.FlexEfeito `json:"flex,omitempty" required:"false" doc:"CRM-G11: com o flex ligado, o que este pedido consumiria e geraria do saldo do vendedor (nada é gravado)"`
}

// errConferido encerra a transação da conferência: o pedido foi validado e nada é gravado.
var errConferido = errors.New("pedido conferido")

func (s *Service) RegrasCampo(ctx context.Context) (RegrasCampo, error) {
	if err := perms.Require(ctx, "vendas.orcamentos.ver|vendas.vendas.ver"); err != nil {
		return RegrasCampo{}, err
	}
	var out RegrasCampo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		out.Formas, out.Tabelas = []uuid.UUID{}, []uuid.UUID{}
		var err error
		if out.SaldoFlex, err = flexSaldoDe(ctx, tx); err != nil {
			return err
		}
		var max *decimal.Decimal
		// lê só desconto_max_pct do funcionário do usuário (não o id): por isso não usa db.FuncionarioDoUsuario
		err = tx.QueryRow(ctx, `SELECT desconto_max_pct FROM funcionarios WHERE user_id = $1 AND deleted_at IS NULL`, authctx.Atual(ctx).DonoID()).Scan(&max)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		if max != nil {
			v := max.StringFixed(2)
			out.DescontoMaxPct = &v
		}
		r, err := cadastros.RegrasVendaDoUsuario(ctx, tx, authctx.Atual(ctx).DonoID())
		if err != nil || r == nil {
			return err
		}
		out.PedidoMinimo, out.PrecoTravado, out.MaxParcelas, out.Formas, out.Tabelas = r.PedidoMinimo, r.PrecoTravado, r.MaxParcelas, r.Formas, r.Tabelas
		return nil
	})
	return out, err
}

// ConferirCampo valida o pedido como `Criar` validaria (orçamento) e desfaz tudo. Erros de regra voltam como 422 por campo.
func (s *Service) ConferirCampo(ctx context.Context, in PedidoInput) (ConferenciaCampo, error) {
	if err := perms.Require(ctx, perm(Orcamento, "criar")); err != nil {
		return ConferenciaCampo{}, err
	}
	ctx, err := s.autorizacaoGerente(ctx, in.CodigoGerente)
	if err != nil {
		return ConferenciaCampo{}, err
	}
	var out Pedido
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if out, _, err = s.gravar(ctx, tx, Orcamento, uuid.Nil, in, nil); err != nil {
			return err
		}
		return errConferido
	})
	if err != nil && !errors.Is(err, errConferido) {
		return ConferenciaCampo{}, err
	}
	return ConferenciaCampo{Total: out.Total, DescontoPct: descontoPct(out).StringFixed(2), Flex: out.Flex}, nil
}
