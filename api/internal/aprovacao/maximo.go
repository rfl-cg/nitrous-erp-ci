package aprovacao

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

// PERM-13b: o valor máximo de quem aprova (limite alcada.aprovacao_valor_max, em Grupos › Limites). Sem linha, nada muda. Vale em qualquer
// modo do motor: preencher o limite é ligá-lo. Não é a alçada (a partir de quanto se pede aprovação) nem o máximo do nível do fluxo.

// maximoDoAprovador devolve o maior valor que a pessoa decide na loja (nil = sem limite). Quem está substituindo alguém fica com o mais
// restritivo entre o próprio e o de cada titular substituído: a substituição não dá limite maior. A delegação (PERM-25) já vem pelo motor.
func maximoDoAprovador(ctx context.Context, tx pgx.Tx, usuario, loja uuid.UUID, tipo Tipo) (*decimal.Decimal, error) {
	pessoas := []uuid.UUID{usuario}
	rows, err := tx.Query(ctx, `SELECT titular_id FROM aprovacao_substitutos WHERE usuario_id=$1 AND tipo=$2 AND now()>=inicio AND now()<fim ORDER BY titular_id`, usuario, string(tipo))
	if err != nil {
		return nil, err
	}
	titulares, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	var menor *decimal.Decimal
	tenant := authctx.Atual(ctx).TenantID
	for _, u := range append(pessoas, titulares...) {
		m, err := acesso.ResolverLimitesDaPessoa(ctx, tx, tenant, u, loja, []string{acesso.LimiteAprovacaoValor}, time.Now())
		if err != nil {
			return nil, err
		}
		ef := m[acesso.LimiteAprovacaoValor]
		for _, v := range []*decimal.Decimal{ef.Livre, ef.Teto} {
			if v != nil && (menor == nil || v.LessThan(*menor)) {
				menor = v
			}
		}
	}
	return menor, nil
}

// conferirMaximo recusa (403) a decisão acima do máximo da pessoa. A exportação não é em dinheiro (o valor é o número de linhas).
func conferirMaximo(ctx context.Context, tx pgx.Tx, usuario, loja uuid.UUID, tipo Tipo, valor decimal.Decimal) error {
	if tipo == Exportacao || usuario == uuid.Nil {
		return nil
	}
	max, err := maximoDoAprovador(ctx, tx, usuario, loja, tipo)
	if err != nil || max == nil || !valor.GreaterThan(*max) {
		return err
	}
	return apperr.Forbidden(fmt.Sprintf("Este pedido é de %s, acima do valor máximo que pode ser aprovado por esta pessoa (%s). Peça a outra pessoa.", br.Reais(valor), br.Reais(*max)))
}
