package fiscal

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// DIFALDestinoSQL é a soma, nos itens de nota (alias i), do DIFAL do estado de destino destacado em nota_itens.tributos. Fica num só lugar:
// o relatório fiscal da empresa e a conferência do contador usam a mesma expressão.
const DIFALDestinoSQL = `coalesce(sum(nullif(i.tributos#>>'{difal,valor_destino}','')::numeric),0)`

// DIFALDoPeriodo soma o DIFAL destacado nas saídas autorizadas de uma loja (ambiente de produção, notas não excluídas) entre os dias ini e fim, inclusive.
func DIFALDoPeriodo(ctx context.Context, tx pgx.Tx, loja any, ini, fim string) (decimal.Decimal, error) {
	var v decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT `+DIFALDestinoSQL+` FROM nota_itens i JOIN notas_fiscais n ON n.id = i.nota_id
		WHERE n.loja_id = $1 AND n.deleted_at IS NULL AND n.ambiente = 1 AND n.status = 'autorizada' AND n.tipo_operacao = 1
		AND n.emissao >= $2::date AND n.emissao < $3::date + 1`, loja, ini, fim).Scan(&v)
	return v, err
}
