package financeiro

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/situacoes"
)

// GAP-03: ajuste em massa de contas a pagar e a receber. Cada lançamento é ajustado na sua própria transação, com as mesmas
// travas da edição individual (permissão do lado, fechamento do financeiro, situação que trava, documento de origem, boleto
// ativo); quem não passa recebe a recusa no resultado e não derruba os outros.
//
// Alçada (OE-19): o ajuste nunca mexe em valor, juros ou desconto, então não há como escapar do limite de aprovação; a baixa
// continua passando por ele em `registrarBaixa`.

type LancamentoAjusteLoteInput struct {
	IDs               []uuid.UUID `json:"ids" minItems:"1" maxItems:"500" doc:"Lançamentos a ajustar (de 1 a 500)"`
	PlanoContaID      *uuid.UUID  `json:"plano_conta_id,omitempty" required:"false" doc:"Nova conta do plano (último nível, de pagamento no a pagar e de recebimento no a receber)"`
	CentroCustoID     *uuid.UUID  `json:"centro_custo_id,omitempty" required:"false" doc:"Novo centro de custo"`
	LimparCentroCusto bool        `json:"limpar_centro_custo,omitempty" required:"false" doc:"Remove o centro de custo dos lançamentos. Não pode ser usado com centro_custo_id."`
	Vencimento        string      `json:"vencimento,omitempty" required:"false" doc:"Novo vencimento, AAAA-MM-DD"`
	SituacaoID        *uuid.UUID  `json:"situacao_id,omitempty" required:"false" doc:"Nova situação (só pendentes); lançamento já quitado não pode ter a situação alterada"`
}

type LancamentoAjusteLinha struct {
	ID     uuid.UUID `json:"id"`
	Numero int64     `json:"numero" doc:"Código do lançamento (0 se o id não foi achado)"`
	Ok     bool      `json:"ok"`
	Erro   string    `json:"erro,omitempty" required:"false" doc:"Motivo pelo qual o lançamento não foi alterado"`
}

type LancamentoAjusteResultado struct {
	Atualizados int                     `json:"atualizados"`
	Recusados   int                     `json:"recusados"`
	Itens       []LancamentoAjusteLinha `json:"itens" doc:"Uma linha por lançamento pedido, na ordem recebida"`
}

func mensagensJuntas(err error) string {
	m := cadastros.Mensagens(err)
	if len(m) == 0 {
		return err.Error()
	}
	return strings.Join(m, " ")
}

// AjustarLote muda categoria (plano de contas), centro de custo, vencimento e situação de vários lançamentos.
func (s *Service) AjustarLote(ctx context.Context, tipo string, in LancamentoAjusteLoteInput) (LancamentoAjusteResultado, error) {
	out := LancamentoAjusteResultado{Itens: []LancamentoAjusteLinha{}}
	if err := exigir(ctx, tipo, "editar"); err != nil {
		return out, err
	}
	if len(in.IDs) == 0 || len(in.IDs) > 500 {
		return out, apperr.Invalid(map[string]string{"ids": "Informe de 1 a 500 lançamentos."})
	}
	f := apperr.Fields{}
	venc := num.Data(f, "vencimento", in.Vencimento, false)
	if in.CentroCustoID != nil && in.LimparCentroCusto {
		f.Add("centro_custo_id", "Escolha um centro de custo ou marque para remover, não os dois.")
	}
	if in.PlanoContaID == nil && in.CentroCustoID == nil && !in.LimparCentroCusto && venc == nil && in.SituacaoID == nil {
		f.Add("ids", "Escolha o que ajustar: categoria, centro de custo, vencimento ou situação.")
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	vistos := map[uuid.UUID]bool{}
	for _, id := range in.IDs {
		if vistos[id] {
			continue
		}
		vistos[id] = true
		lin := LancamentoAjusteLinha{ID: id}
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			n, err := s.ajustarUm(ctx, tx, tipo, id, in, venc)
			lin.Numero = n
			return err
		})
		if err != nil {
			lin.Erro = mensagensJuntas(err)
			out.Recusados++
		} else {
			lin.Ok = true
			out.Atualizados++
		}
		out.Itens = append(out.Itens, lin)
	}
	return out, nil
}

func (s *Service) ajustarUm(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID, in LancamentoAjusteLoteInput, venc *time.Time) (int64, error) {
	x, err := carregar(ctx, tx, tipo, id, true)
	if err != nil {
		return 0, err
	}
	switch {
	case x.CanceladoEm != nil:
		return x.Numero, apperr.Conflict("Está cancelado.")
	case x.TransfID != nil:
		return x.Numero, apperr.Conflict("É de uma transferência entre contas; refaça ou exclua a transferência.")
	case ehDocumento(x.Origem):
		return x.Numero, apperr.Conflict("Vem de uma " + nomeDocumento(x.Origem) + "; altere na origem.")
	case !x.PermiteEdicao:
		return x.Numero, apperr.Conflict("A situação " + x.SituacaoNome + " bloqueia a edição.")
	}
	if err := conferirFechamento(ctx, tx, x.Competencia); err != nil {
		return x.Numero, err
	}
	f := apperr.Fields{}
	plano, centro := x.PlanoID, x.CentroID
	mudaClass := in.PlanoContaID != nil || in.CentroCustoID != nil || in.LimparCentroCusto
	if mudaClass {
		var nr int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM lancamento_rateios WHERE lancamento_id = $1`, id).Scan(&nr); err != nil {
			return x.Numero, err
		}
		if nr > 1 {
			return x.Numero, apperr.Conflict("Tem rateio em mais de uma conta; ajuste a categoria na edição do lançamento.")
		}
		switch {
		case in.LimparCentroCusto:
			centro = nil
		case in.CentroCustoID != nil:
			centro = in.CentroCustoID
		}
		if in.PlanoContaID != nil {
			plano = *in.PlanoContaID
			if _, err := validarRateio(ctx, tx, f, "plano_conta_id", movimentacao(tipo), []TabelaRateioItemInput{{PlanoContaID: plano, CentroCustoID: centro, Percentual: "100"}}); err != nil {
				return x.Numero, err
			}
		} else if in.CentroCustoID != nil {
			if err := confere(ctx, tx, f, "centro_custo_id", "centros", *in.CentroCustoID); err != nil {
				return x.Numero, err
			}
		}
	}
	sit := x.SituacaoID
	if in.SituacaoID != nil && *in.SituacaoID != x.SituacaoID {
		if x.Quitado {
			return x.Numero, apperr.Conflict("Está quitado: a situação acompanha a baixa.")
		}
		var quit bool
		if err := tx.QueryRow(ctx, `SELECT quitado FROM situacoes_financeiro WHERE id = $1`, *in.SituacaoID).Scan(&quit); err != nil {
			f.Add("situacao_id", "Situação não encontrada.")
		} else if quit {
			f.Add("situacao_id", "Use uma situação pendente; o lançamento só é quitado com a baixa.")
		}
		if err := situacoes.ChecarBloqueio(ctx, tx, situacoes.Lancamento, x.SituacaoID, "alterar lançamentos"); err != nil {
			return x.Numero, err
		}
		sit = *in.SituacaoID
	}
	vencimento := x.Vencimento
	if venc != nil && !venc.Equal(x.Vencimento) {
		if x.Quitado {
			return x.Numero, apperr.Conflict("Está quitado: não é possível alterar o vencimento.")
		}
		if err := boletoAtivoImpede(ctx, tx, id, "mudar o vencimento"); err != nil {
			return x.Numero, err
		}
		vencimento = *venc
	}
	if err := f.Err(); err != nil {
		return x.Numero, err
	}
	if _, err := tx.Exec(ctx, `UPDATE lancamentos SET plano_conta_id = $2, centro_custo_id = $3, vencimento = $4, situacao_id = $5, updated_at = now() WHERE id = $1`,
		id, plano, centro, vencimento, sit); err != nil {
		return x.Numero, err
	}
	if mudaClass {
		if _, err := tx.Exec(ctx, `UPDATE lancamento_rateios SET plano_conta_id = $2, centro_custo_id = $3 WHERE lancamento_id = $1`, id, plano, centro); err != nil {
			return x.Numero, err
		}
	}
	depois, err := carregar(ctx, tx, tipo, id, false)
	if err != nil {
		return x.Numero, err
	}
	det := map[string]any{"em_massa": true}
	if m := audit.Mudancas("lancamento", mapaRastreado(x), mapaRastreado(depois)); len(m) > 0 {
		det["mudancas"] = m
	}
	if plano != x.PlanoID {
		det["plano_conta_id"] = plano
	}
	return x.Numero, audit.Log(ctx, tx, "lancamento", id, "atualizado", det)
}
