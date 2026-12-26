package consumo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
)

// PERM-16b: o que quem concede um crédito aprova HOJE. É a mesma conta na concessão (aprovacao/credito.go) e no uso (aqui): quem perde a
// permissão de aprovar, é desativado ou passa a ter um máximo menor que o crédito deixa o crédito sem valer até recuperar.

const (
	impedidoSemAlcada = "Crédito suspenso: quem concedeu já não aprova descontos."
	impedidoPeloTeto  = "Crédito suspenso: o valor passa do que quem concedeu aprova hoje."
)

// Alcada é a autoridade própria da pessoa numa loja: nenhuma delegação ou substituição entra.
type Alcada struct {
	Aprova bool
	Teto   *decimal.Decimal // em R$; nil = sem teto, como nas aprovações
}

// AlcadaDe lê a permissão de aprovar e o teto em reais: o menor entre o valor máximo de aprovação e o teto mensal de desconto da pessoa.
func AlcadaDe(ctx context.Context, tx pgx.Tx, quem, loja uuid.UUID) (Alcada, error) {
	tenant := authctx.Atual(ctx).TenantID
	p, ok, err := acesso.PrincipalDaPessoa(ctx, tx, tenant, quem)
	if err != nil || !ok {
		return Alcada{}, err
	}
	out := Alcada{Aprova: acesso.TemPerm(p, "alcada.aprovar")}
	sem := authctx.Atual(ctx)
	sem.Delegacao = nil
	lim, err := acesso.ResolverLimitesDaPessoa(authctx.With(ctx, sem), tx, tenant, quem, loja, []string{acesso.LimiteAprovacaoValor, acesso.DescontoMensal}, time.Now())
	if err != nil {
		return Alcada{}, err
	}
	for _, chave := range []string{acesso.LimiteAprovacaoValor, acesso.DescontoMensal} {
		for _, v := range []*decimal.Decimal{lim[chave].Livre, lim[chave].Teto} {
			if v != nil && (out.Teto == nil || v.LessThan(*out.Teto)) {
				out.Teto = v
			}
		}
	}
	return out, nil
}

// Impedimento diz por que um crédito deste valor não pode ser usado agora ("" = pode).
func (a Alcada) Impedimento(valor decimal.Decimal) string {
	switch {
	case !a.Aprova:
		return impedidoSemAlcada
	case a.Teto != nil && valor.GreaterThan(*a.Teto):
		return impedidoPeloTeto
	}
	return ""
}

// alcadas resolve cada concedente uma vez por consulta.
type alcadas map[[2]uuid.UUID]Alcada

func (m alcadas) de(ctx context.Context, tx pgx.Tx, quem, loja uuid.UUID) (Alcada, error) {
	k := [2]uuid.UUID{quem, loja}
	if a, ok := m[k]; ok {
		return a, nil
	}
	a, err := AlcadaDe(ctx, tx, quem, loja)
	if err == nil {
		m[k] = a
	}
	return a, err
}

// Impedimentos devolve, na ordem dos pedidos, o motivo de cada crédito não poder ser usado ("" = pode).
func Impedimentos(ctx context.Context, tx pgx.Tx, itens []Concessao) ([]string, error) {
	m := alcadas{}
	out := make([]string, len(itens))
	for i, c := range itens {
		loja := authctx.Atual(ctx).LojaID
		if c.Loja != nil {
			loja = *c.Loja
		}
		a, err := m.de(ctx, tx, c.Concedeu, loja)
		if err != nil {
			return nil, err
		}
		out[i] = a.Impedimento(c.Valor)
	}
	return out, nil
}

// Concessao é o que a conferência olha num crédito: quem concedeu, a loja dele (nil = qualquer: vale a loja em uso) e o valor.
type Concessao struct {
	Concedeu uuid.UUID
	Loja     *uuid.UUID
	Valor    decimal.Decimal
}
