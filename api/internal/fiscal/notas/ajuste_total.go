package notas

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// NotaAjusteTotal é o «Ajustar total» da nota (design/fiscal-preview.html): valores da nota inteira, rateados pelos itens.
// Campo vazio mantém os valores de cada item; "0" zera em todos.
type NotaAjusteTotal struct {
	Frete    string `json:"frete,omitempty" required:"false" doc:"Frete da nota inteira em reais, rateado pelos itens; vazio = mantém o de cada item; 0 = zera" jsonschema:"frete da nota inteira em reais, rateado pelos itens (até 2 casas); vazio mantém o de cada item, 0 zera"`
	Seguro   string `json:"seguro,omitempty" required:"false" doc:"Seguro da nota inteira em reais, rateado pelos itens; vazio = mantém o de cada item; 0 = zera" jsonschema:"seguro da nota inteira em reais, rateado pelos itens (até 2 casas); vazio mantém o de cada item, 0 zera"`
	Desconto string `json:"desconto,omitempty" required:"false" doc:"Desconto da nota inteira em reais, rateado pelos itens; vazio = mantém o de cada item; 0 = zera" jsonschema:"desconto da nota inteira em reais, rateado pelos itens (até 2 casas); vazio mantém o de cada item, 0 zera"`
	Outras   string `json:"outras,omitempty" required:"false" doc:"Outras despesas da nota inteira em reais, rateadas pelos itens; vazio = mantém as de cada item; 0 = zera" jsonschema:"outras despesas da nota inteira em reais, rateadas pelos itens (até 2 casas); vazio mantém as de cada item, 0 zera"`
}

// ratearAjusteTotal troca os valores dos itens pelo rateio do total informado, na proporção do valor dos produtos, e devolve a
// entrada sem o ajuste: os impostos saem do mesmo cálculo de sempre sobre os itens. O valor de cada produto vem de uma montagem
// sem o ajuste (inclui o preço do cadastro); os erros dela não são guardados, porque a montagem seguinte repete todos. Devolve
// também os totais dessa montagem, que a auditoria guarda como o «antes» da nota nova.
func (s *Service) ratearAjusteTotal(ctx context.Context, tx pgx.Tx, modelo int, loja uuid.UUID, in NotaInput, f apperr.Fields) (NotaInput, *NotaTotais, error) {
	a := *in.AjusteTotal
	in.AjusteTotal = nil
	base, _, err := s.montar(ctx, tx, modelo, loja, in, apperr.Fields{})
	if err != nil || len(base.Itens) != len(in.Itens) {
		return in, nil, err
	}
	produtos := make([]decimal.Decimal, len(base.Itens))
	for i, it := range base.Itens {
		produtos[i] = num.DecOuZero(it.Subtotal)
	}
	in.Itens = slices.Clone(in.Itens)
	for _, c := range []struct {
		campo, valor string
		item         func(*NotaItemInput) *string
	}{
		{"frete", a.Frete, func(i *NotaItemInput) *string { return &i.Frete }},
		{"seguro", a.Seguro, func(i *NotaItemInput) *string { return &i.Seguro }},
		{"desconto", a.Desconto, func(i *NotaItemInput) *string { return &i.Desconto }},
		{"outras", a.Outras, func(i *NotaItemInput) *string { return &i.Outras }},
	} {
		if c.valor == "" {
			continue
		}
		campo := "ajuste_total." + c.campo
		total := num.DecCampo(f, campo, c.valor, false)
		if !total.Equal(total.Round(2)) {
			f.Add(campo, "Use no máximo 2 casas.")
			continue
		}
		if total.IsNegative() {
			continue // o erro já está no campo
		}
		partes := ratear(total, produtos)
		if total.IsPositive() && !slices.ContainsFunc(partes, decimal.Decimal.IsPositive) {
			f.Add(campo, "Não há valor de produtos para ratear: informe a quantidade e o valor dos itens.")
			continue
		}
		for i := range in.Itens {
			*c.item(&in.Itens[i]) = num.S2(partes[i])
		}
	}
	return in, &base.Totais, nil
}

// totaisDoAjuste são os valores que o «Ajustar total» mexe, e o total que sai deles.
type totaisDoAjuste struct {
	Frete    string `json:"frete"`
	Seguro   string `json:"seguro"`
	Desconto string `json:"desconto"`
	Outras   string `json:"outras"`
	Total    string `json:"total"`
}

func doAjuste(t NotaTotais) totaisDoAjuste {
	return totaisDoAjuste{Frete: t.Frete, Seguro: t.Seguro, Desconto: t.Desconto, Outras: t.Outras, Total: t.Total}
}

// auditarAjuste junta à auditoria da nota o antes e o depois desses valores, quando o ajuste foi pedido (API e MCP) ou quando eles
// mudaram (a tela grava as linhas já rateadas, sem mandar o pedido).
func auditarAjuste(dados map[string]any, pedido *NotaAjusteTotal, antes *totaisDoAjuste, depois NotaTotais) map[string]any {
	d := doAjuste(depois)
	if pedido != nil {
		dados["ajuste_total"] = pedido
	}
	if antes != nil && (pedido != nil || *antes != d) {
		dados["totais"] = map[string]any{"antes": *antes, "depois": d}
	}
	return dados
}
