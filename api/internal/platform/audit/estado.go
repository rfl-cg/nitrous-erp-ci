package audit

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Estado é o retrato do que um salvamento vai mexer, tirado antes dele. Sem mudança, não há registro (REG-06B).
type Estado struct {
	tx       pgx.Tx
	consulta string
	args     []any
	antes    string
}

// Retratar lê o que `consulta` devolve agora, sem as colunas de carimbo. `consulta` é constante do serviço; valores só por `args`.
// Em coleção ordenada, selecione a posição (`row_number() OVER (ORDER BY ...)`) em vez do número gravado.
func Retratar(ctx context.Context, tx pgx.Tx, consulta string, args ...any) (*Estado, error) {
	e := &Estado{tx: tx, consulta: consulta, args: args}
	var err error
	e.antes, err = e.ler(ctx)
	return e, err
}

func (e *Estado) ler(ctx context.Context) (string, error) {
	var r string
	err := e.tx.QueryRow(ctx, `SELECT coalesce(string_agg(linha, E'\n' ORDER BY linha), '') FROM (
		SELECT (to_jsonb(q) - ARRAY['updated_at', 'atualizado_em', 'edicao_atualizado_em'])::text AS linha FROM (`+e.consulta+`) q) l`, e.args...).Scan(&r)
	return r, err
}

// Mudou diz se o retrato é outro depois do salvamento. Estado nulo (criação) mudou. Falha na releitura vai para `err`.
func (e *Estado) Mudou(ctx context.Context, err *error) bool {
	if e == nil {
		return true
	}
	depois, falha := e.ler(ctx)
	*err = falha
	return falha == nil && depois != e.antes
}
