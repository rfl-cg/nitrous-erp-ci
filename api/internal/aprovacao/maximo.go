package aprovacao

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/casar"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

// PERM-13b: o valor máximo de quem aprova (limite alcada.aprovacao_valor_max, em Grupos › Limites). Sem linha, nada muda. Vale em qualquer
// modo do motor: preencher o limite é ligá-lo. Não é a alçada (a partir de quanto se pede aprovação) nem o máximo do nível do fluxo.
//
// Quem decide por autoridade própria usa só o próprio máximo. Quem só decide no lugar de outra pessoa (substituição ou delegação) usa o
// de quem é coberto e, na delegação, o menor entre esse e o limite próprio da delegação.

// maximos resolve o máximo de cada pessoa uma vez por transação (a fila confere muitos pedidos de uma vez).
type maximos struct {
	ligado *bool
	memo   map[[2]uuid.UUID]*decimal.Decimal
}

// existe diz se há algum máximo configurado na empresa (ou numa delegação recebida): sem nenhum, nada mais é consultado.
func (m *maximos) existe(ctx context.Context, tx pgx.Tx) (bool, error) {
	if m.ligado != nil {
		return *m.ligado, nil
	}
	var ha bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM limites WHERE chave=$1)`, acesso.LimiteAprovacaoValor).Scan(&ha); err != nil {
		return false, err
	}
	if d := authctx.Atual(ctx).Delegacao; d != nil && !ha {
		ha = slices.ContainsFunc(d.Vigentes, func(v authctx.DelegacaoVigente) bool { return v.Limites[acesso.LimiteAprovacaoValor] != "" })
	}
	m.ligado = &ha
	return ha, nil
}

// daPessoa é o máximo configurado para a pessoa na loja, só o dela: nenhuma delegação recebida entra na conta.
func (m *maximos) daPessoa(ctx context.Context, tx pgx.Tx, usuario, loja uuid.UUID) (*decimal.Decimal, error) {
	k := [2]uuid.UUID{usuario, loja}
	if v, ok := m.memo[k]; ok {
		return v, nil
	}
	p := authctx.Atual(ctx)
	p.Delegacao = nil
	r, err := acesso.ResolverLimitesDaPessoa(authctx.With(ctx, p), tx, p.TenantID, usuario, loja, []string{acesso.LimiteAprovacaoValor}, time.Now())
	if err != nil {
		return nil, err
	}
	ef := r[acesso.LimiteAprovacaoValor]
	v := menor(ef.Livre, ef.Teto)
	if m.memo == nil {
		m.memo = map[[2]uuid.UUID]*decimal.Decimal{}
	}
	m.memo[k] = v
	return v, nil
}

// menor devolve o mais restritivo dos dois (nil = sem limite).
func menor(a, b *decimal.Decimal) *decimal.Decimal {
	if a == nil || b != nil && b.LessThan(*a) {
		return b
	}
	return a
}

// doAprovador devolve o maior valor que a pessoa da sessão decide neste pedido (nil = sem limite).
func (m *maximos) doAprovador(ctx context.Context, tx pgx.Tx, pedido, loja uuid.UUID, tipo Tipo) (*decimal.Decimal, error) {
	if ha, err := m.existe(ctx, tx); err != nil || !ha {
		return nil, err
	}
	p := authctx.Atual(ctx)
	temPermissao := p.Delegacao == nil || slices.ContainsFunc(p.Delegacao.Proprias, func(g string) bool { return casar.Concessao(g, PermAprovar) })
	if temPermissao {
		var atende bool
		if err := tx.QueryRow(ctx, `SELECT app_aprovacao_nivel_atende($1,$2)`, pedido, p.UserID).Scan(&atende); err != nil {
			return nil, err
		}
		if atende {
			return m.daPessoa(ctx, tx, p.UserID, loja)
		}
	}
	var out *decimal.Decimal
	coberto := false
	if !temPermissao {
		for _, v := range p.Delegacao.Vigentes {
			if !slices.ContainsFunc(v.Acoes, func(a string) bool { return casar.Concessao(a, PermAprovar) }) {
				continue
			}
			x, err := m.daPessoa(ctx, tx, v.DeID, loja)
			if err != nil {
				return nil, err
			}
			if texto := v.Limites[acesso.LimiteAprovacaoValor]; texto != "" {
				proprio, err := decimal.NewFromString(texto)
				if err != nil {
					return nil, err
				}
				x = menor(x, &proprio)
			}
			coberto, out = true, menor(out, x)
		}
	}
	rows, err := tx.Query(ctx, `SELECT titular_id FROM aprovacao_substitutos WHERE usuario_id=$1 AND tipo=$2 AND now()>=inicio AND now()<fim AND NOT delegacao
		AND app_aprovacao_nivel_atende($3,titular_id) ORDER BY titular_id`, p.UserID, string(tipo), pedido)
	if err != nil {
		return nil, err
	}
	titulares, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	for _, u := range titulares {
		x, err := m.daPessoa(ctx, tx, u, loja)
		if err != nil {
			return nil, err
		}
		coberto, out = true, menor(out, x)
	}
	if !coberto {
		return m.daPessoa(ctx, tx, p.UserID, loja)
	}
	return out, nil
}

// valorDoDocumento é o que o «Aprovar até» compara: nas contas a pagar, a soma de todas as parcelas do mesmo parcelamento, compra ou nota
// (aprovar parcela por parcela não escapa); nos demais, o valor do pedido.
func valorDoDocumento(ctx context.Context, tx pgx.Tx, tipo Tipo, alvo uuid.UUID, valor decimal.Decimal) (decimal.Decimal, error) {
	if tipo != Pagamento {
		return valor, nil
	}
	var total decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(g.valor+g.juros-g.desconto),0) FROM lancamentos x JOIN lancamentos g ON g.tipo='pagar' AND g.deleted_at IS NULL AND g.cancelado_em IS NULL
		AND (g.id=x.id OR g.grupo_id=x.grupo_id OR x.origem IN ('compra','nota') AND g.origem=x.origem AND g.origem_id=x.origem_id) WHERE x.id=$1`, alvo).Scan(&total); err != nil {
		return valor, err
	}
	return decimal.Max(total, valor), nil
}

func acimaDoMaximo(valor, max decimal.Decimal) error {
	return apperr.Forbidden(fmt.Sprintf("Este pedido é de um documento de %s, acima do valor máximo que pode ser aprovado por esta pessoa (%s). Solicite a aprovação a outra pessoa.", br.Reais(valor), br.Reais(max)))
}

// conferirMaximo recusa (403) a decisão acima do máximo de quem decide. A exportação não é em dinheiro (o valor é o número de linhas).
func conferirMaximo(ctx context.Context, tx pgx.Tx, pedido, alvo, loja uuid.UUID, tipo Tipo, valor decimal.Decimal) error {
	if tipo == Exportacao {
		return nil
	}
	max, err := (&maximos{}).doAprovador(ctx, tx, pedido, loja, tipo)
	if err != nil || max == nil {
		return err
	}
	total, err := valorDoDocumento(ctx, tx, tipo, alvo, valor)
	if err != nil || !total.GreaterThan(*max) {
		return err
	}
	return acimaDoMaximo(total, *max)
}
