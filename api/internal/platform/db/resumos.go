package db

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// ResumoAtivoSQL é a expressão SQL que diz se a empresa lê os resumos materializados (D-10). Serve a consultas que escolhem
// o caminho dentro do próprio SQL (CASE), como o saldo das contas.
const ResumoAtivoSQL = "resumo_ativo()"

// ResumosAtivos diz se a empresa do tx lê os resumos materializados do painel e o saldo guardado das contas (D-10).
// Os gatilhos mantêm os resumos sempre, mas a leitura só passa por eles depois que o comando `resumos ativar` reconstruiu
// e conferiu a empresa (tabela resumo_estado, migration 1533). Desligado (o padrão), todo número vem das consultas de antes.
func ResumosAtivos(ctx context.Context, tx pgx.Tx) (bool, error) {
	var ativo bool
	err := tx.QueryRow(ctx, `SELECT `+ResumoAtivoSQL).Scan(&ativo)
	return ativo, err
}
