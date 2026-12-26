package marketing

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

type FiltroRelatorioROI struct {
	httpapi.ListParams
	Tipo   string `query:"tipo" enum:"campanhas,promocoes,compras" json:"tipo"`
	De     string `query:"de" format:"date" json:"de"`
	Ate    string `query:"ate" format:"date" json:"ate"`
	ItemID string `query:"item_id" format:"uuid"`
}

type LinhaRelatorioROI struct {
	ID            uuid.UUID `json:"id"`
	Nome          string    `json:"nome"`
	Receita       string    `json:"receita"`
	Lucro         string    `json:"lucro" sensivel:"custo"`
	Investimento  string    `json:"investimento"`
	ROIPct        *string   `json:"roi_pct" sensivel:"custo"`
	Vendas        *int      `json:"vendas,omitempty"`
	TicketMedio   *string   `json:"ticket_medio,omitempty"`
	CustoPorVenda *string   `json:"custo_por_venda,omitempty"`
	LucroAnterior string    `json:"lucro_anterior,omitempty" sensivel:"custo"`
	LucroExtra    string    `json:"lucro_extra,omitempty" sensivel:"custo"`
	RecuperadoPct *string   `json:"recuperado_pct,omitempty"`
	Restante      string    `json:"restante,omitempty"`
	DiasRetorno   *string   `json:"dias_retorno,omitempty"`
	Parcial       bool      `json:"parcial,omitempty" doc:"Há custos de lojas sem acesso: o investimento está incompleto e o ROI não é calculado"`
}

type totaisROI struct {
	id                                   uuid.UUID
	nome                                 string
	receita, lucro, custo, lucroAnterior decimal.Decimal
	vendas, dias                         int
	parcial                              bool
}

func percentualROI(valor, base decimal.Decimal) *string {
	if !base.IsPositive() {
		return nil
	}
	pct := valor.Mul(decimal.NewFromInt(100)).Div(base).StringFixed(2)
	return &pct
}

func linhaROI(tipo string, t totaisROI) LinhaRelatorioROI {
	out := LinhaRelatorioROI{ID: t.id, Nome: t.nome, Receita: num.S2(t.receita), Lucro: num.S2(t.lucro), Investimento: num.S2(t.custo)}
	switch tipo {
	case "campanhas":
		out.Parcial = t.parcial
		if !t.parcial {
			out.ROIPct = percentualROI(t.lucro.Sub(t.custo), t.custo)
		}
		out.Vendas = &t.vendas
		if t.vendas > 0 {
			vendas := decimal.NewFromInt(int64(t.vendas))
			ticket, custo := num.S2(t.receita.Div(vendas)), num.S2(t.custo.Div(vendas))
			out.TicketMedio = &ticket
			if !t.parcial {
				out.CustoPorVenda = &custo
			}
		}
	case "promocoes":
		extra := t.lucro.Sub(t.lucroAnterior)
		out.LucroAnterior, out.LucroExtra = num.S2(t.lucroAnterior), num.S2(extra)
		out.ROIPct = percentualROI(extra, t.custo)
	case "compras":
		restante := decimal.Max(decimal.Zero, t.custo.Sub(t.receita))
		out.Restante = num.S2(restante)
		out.RecuperadoPct = percentualROI(t.receita, t.custo)
		out.ROIPct = percentualROI(t.lucro, t.custo)
		if t.custo.IsPositive() && t.receita.IsPositive() {
			dias := restante.Mul(decimal.NewFromInt(int64(t.dias))).Div(t.receita).Ceil().String()
			out.DiasRetorno = &dias
		}
	}
	return out
}

func PermissaoRelatorioROI(ctx context.Context, tipo string) error {
	perm := "relatorios.vendas.ver"
	switch tipo {
	case "campanhas":
		if err := perms.Require(ctx, VerCampanhasROI); err != nil {
			return err
		}
	case "promocoes":
	case "compras":
		perm = "relatorios.estoque.ver"
	default:
		return apperr.Invalid(map[string]string{"tipo": "Escolha campanhas, promoções ou compras."})
	}
	if err := perms.Require(ctx, perm); err != nil {
		return err
	}
	if tipo == "compras" { // custo-58: o investimento de cada linha é o que se pagou na compra
		if err := acesso.ExigirCusto(ctx); err != nil {
			return err
		}
	}
	return perms.Require(ctx, "relatorios.custos.ver")
}

func (s *Service) RelatorioROI(ctx context.Context, f FiltroRelatorioROI) (out httpapi.Page[LinhaRelatorioROI], err error) {
	if err = PermissaoRelatorioROI(ctx, f.Tipo); err != nil {
		return
	}
	campos := apperr.Fields{}
	de, ate := num.Data(campos, "de", f.De, true), num.Data(campos, "ate", f.Ate, true)
	if de != nil && ate != nil && ate.Before(*de) {
		campos.Add("ate", "A data final deve ser igual ou posterior à inicial.")
	}
	if len(campos) > 0 {
		return out, apperr.Invalid(campos)
	}
	jan := paginaJanela(f.ListParams)
	out.Page, out.PerPage = jan.Page, jan.Per
	out.Items = []LinhaRelatorioROI{}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		var item *uuid.UUID
		if f.ItemID != "" {
			id, parseErr := uuid.Parse(f.ItemID)
			if parseErr != nil {
				return apperr.Invalid(map[string]string{"item_id": "Escolha um produto válido."})
			}
			item = &id
			if err := confereROI(ctx, tx, "item_id", "SELECT NULL::uuid FROM itens WHERE id=$1 AND tipo='produto' AND deleted_at IS NULL", id); err != nil {
				return err
			}
		}
		out.Items, out.Total, err = consultarROI(ctx, tx, f, *de, *ate, item, lojas, restrito, jan)
		return err
	})
	return
}

func ResumoCampanhasROI(ctx context.Context, tx pgx.Tx, de, ate time.Time, lojas []uuid.UUID, filtrar bool) (LinhaRelatorioROI, error) {
	if err := PermissaoRelatorioROI(ctx, "campanhas"); err != nil {
		return LinhaRelatorioROI{}, err
	}
	var t totaisROI
	err := tx.QueryRow(ctx, campanhasROISQL+`SELECT coalesce(sum(receita),0),coalesce(sum(lucro),0),coalesce(sum(custo),0),coalesce(sum(vendas),0),coalesce(bool_or(parcial),false)
		FROM resultado WHERE $5='' AND $6::uuid IS NULL`, de, ate, lojas, filtrar, "", nil, nil).Scan(&t.receita, &t.lucro, &t.custo, &t.vendas, &t.parcial)
	return linhaROI("campanhas", t), err
}
