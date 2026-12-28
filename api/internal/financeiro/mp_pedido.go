package financeiro

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// MP-02b: link de pagamento do Mercado Pago a partir da venda. A venda não tem cobrança própria: o alvo são as contas a receber
// que ela gerou (uma por parcela). Quem cria o link é o mesmo CriarLinkMP da MP-01, com as mesmas regras e a mesma idempotência.

// MPParcelaVenda é uma parcela (conta a receber) da venda com o link mais recente, se houver.
type MPParcelaVenda struct {
	LancamentoID uuid.UUID `json:"lancamento_id"`
	Parcela      int       `json:"parcela"`
	Parcelas     int       `json:"parcelas"`
	Vencimento   string    `json:"vencimento"`
	Saldo        string    `json:"saldo" doc:"Saldo a receber; 0,00 = quitada"`
	Aberta       bool      `json:"aberta" doc:"Tem saldo a receber: pode ganhar link de pagamento"`
	Link         *MPLink   `json:"link,omitempty" doc:"Link mais recente desta parcela (ativa, paga, em conferência, expirada ou cancelada)"`
}

// MPVenda reúne as parcelas da venda para o botão «Gerar link de pagamento».
type MPVenda struct {
	PedidoID uuid.UUID        `json:"pedido_id"`
	Parcelas []MPParcelaVenda `json:"parcelas"`
}

type MPLinkVendaInput struct {
	LancamentoID       *uuid.UUID `json:"lancamento_id,omitempty" required:"false" nullable:"true" doc:"Parcela a cobrar. Vazio: permitido apenas quando a venda tem uma única parcela em aberto"`
	ExpiraHoras        int        `json:"expira_horas,omitempty" required:"false" minimum:"1" maximum:"720" doc:"Validade do link. Padrão: 7 dias"`
	ConfirmarBoletoPix bool       `json:"confirmar_boleto_pix_em_aberto,omitempty" required:"false" doc:"Como em criar-link-mercado-pago"`
}

// parcelasMPVenda lê as contas a receber vivas da venda, da primeira parcela para a última, com o link mais recente de cada uma.
func (s *Service) parcelasMPVenda(ctx context.Context, pedidoID uuid.UUID) ([]MPParcelaVenda, error) {
	out := []MPParcelaVenda{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var lojaVenda uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT loja_id FROM pedidos WHERE id = $1 AND deleted_at IS NULL AND etapa = 'venda'`, pedidoID).Scan(&lojaVenda); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("Venda")
			}
			return err
		}
		if err := perms.RequireLoja(ctx, tx, lojaVenda); err != nil {
			return err
		}
		if err := acesso.ExigirRegistro(ctx, tx, acesso.DomVendas, acesso.OpVer, pedidoID, "Venda"); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, loja_id FROM lancamentos WHERE origem = 'venda' AND origem_id = $1 AND tipo = 'receber' AND deleted_at IS NULL AND cancelado_em IS NULL
			ORDER BY parcela, numero`, pedidoID)
		if err != nil {
			return err
		}
		type par struct{ id, loja uuid.UUID }
		ids, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (par, error) {
			var x par
			return x, r.Scan(&x.id, &x.loja)
		})
		if err != nil {
			return err
		}
		for _, pr := range ids {
			id := pr.id
			// parcela de loja sem acesso fica de fora, sem derrubar a chamada inteira
			if err := perms.RequireLoja(ctx, tx, pr.loja); err != nil {
				if e, ok := apperr.As(err); ok && e.Kind == apperr.KindForbidden {
					continue
				}
				return err
			}
			x, err := carregar(ctx, tx, Receber, id, false)
			if err != nil {
				return err
			}
			p := MPParcelaVenda{LancamentoID: x.ID, Parcela: x.Parcela, Parcelas: x.Parcelas, Vencimento: x.Vencimento.Format("2006-01-02"), Saldo: num.S2(x.saldo()), Aberta: x.saldo().Sign() > 0}
			lr, err := tx.Query(ctx, `SELECT `+mpCols+` FROM mp_cobrancas c JOIN integracoes_conexoes k ON k.id = c.conexao_id
				WHERE c.lancamento_id = $1 AND c.situacao <> 'criando' ORDER BY c.created_at DESC LIMIT 1`, id)
			if err != nil {
				return err
			}
			ls, err := pgx.CollectRows(lr, lerMPLink)
			if err != nil {
				return err
			}
			if len(ls) > 0 {
				p.Link = &ls[0]
			}
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

// LinksMPDaVenda lista as parcelas da venda com o link de pagamento de cada uma. Exige financeiro.receber.ver.
func (s *Service) LinksMPDaVenda(ctx context.Context, pedidoID uuid.UUID) (MPVenda, error) {
	if err := perms.Require(ctx, "vendas.vendas.ver"); err != nil {
		return MPVenda{}, err
	}
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return MPVenda{}, err
	}
	ps, err := s.parcelasMPVenda(ctx, pedidoID)
	return MPVenda{PedidoID: pedidoID, Parcelas: ps}, err
}

// CriarLinkMPDaVenda cria (ou devolve o ativo) o link de pagamento da parcela em aberto da venda. Com uma só parcela em aberto ela é
// a escolhida; com várias, quem chama indica qual (lancamento_id). Exige integracoes.mercadopago.cobrar e financeiro.receber.ver.
func (s *Service) CriarLinkMPDaVenda(ctx context.Context, pedidoID uuid.UUID, in MPLinkVendaInput) (MPLink, error) {
	if err := perms.Require(ctx, PermMPCobrar); err != nil {
		return MPLink{}, err
	}
	if err := perms.Require(ctx, "vendas.vendas.ver"); err != nil {
		return MPLink{}, err
	}
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return MPLink{}, err
	}
	if err := s.mpPronto(); err != nil {
		return MPLink{}, err
	}
	ps, err := s.parcelasMPVenda(ctx, pedidoID)
	if err != nil {
		return MPLink{}, err
	}
	abertas := []MPParcelaVenda{}
	for _, p := range ps {
		if p.Aberta {
			abertas = append(abertas, p)
		}
	}
	if len(abertas) == 0 {
		if len(ps) > 0 {
			return MPLink{}, apperr.Conflict("Todas as parcelas desta venda já foram recebidas: não há saldo para cobrar.")
		}
		return MPLink{}, apperr.Conflict("Esta venda não tem conta a receber. Troque a situação para uma que lance no financeiro e informe as parcelas.")
	}
	alvo := uuid.Nil
	switch {
	case in.LancamentoID != nil:
		for _, p := range abertas {
			if p.LancamentoID == *in.LancamentoID {
				alvo = p.LancamentoID
			}
		}
		if alvo == uuid.Nil {
			return MPLink{}, apperr.InvalidMsg("Essa parcela não é uma conta a receber em aberto desta venda.")
		}
	case len(abertas) == 1:
		alvo = abertas[0].LancamentoID
	default:
		return MPLink{}, apperr.InvalidMsg(fmt.Sprintf("A venda tem %d parcelas em aberto: escolha qual cobrar (lancamento_id).", len(abertas)))
	}
	l, err := s.CriarLinkMP(ctx, MPLinkInput{LancamentoID: alvo, ExpiraHoras: in.ExpiraHoras, ConfirmarBoletoPix: in.ConfirmarBoletoPix})
	if err != nil && errors.Is(err, pgx.ErrNoRows) {
		return MPLink{}, apperr.NotFound("Venda")
	}
	return l, err
}
