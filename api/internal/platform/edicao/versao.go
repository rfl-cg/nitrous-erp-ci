// Package edicao concentra a precondição de versão das edições.
package edicao

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

const CodigoVersaoDesatualizada = "versao_desatualizada"

type Precondicao struct {
	Versao *time.Time `json:"versao,omitempty" doc:"Envie o atualizado_em lido no GET para evitar sobrescrever alterações de outra pessoa (409 se mudou). Sem o campo, mantém o comportamento anterior." jsonschema:"Na edição, copie o atualizado_em de ver_ para recusar alterações sobre um registro desatualizado"`
}

// Conferir compara a versão com o registro bloqueado na mesma transação da gravação.
func Conferir(esperada *time.Time, atual time.Time) error {
	if esperada != nil && !esperada.Equal(atual) {
		return conflito()
	}
	return nil
}

func conflito() error {
	return apperr.ConflictCode(CodigoVersaoDesatualizada, "Este registro mudou desde que você abriu. Recarregue para ver a versão atual.")
}

// ConferirLinha só consulta quando a edição informa a versão. A consulta deve bloquear a linha.
func ConferirLinha(ctx context.Context, tx pgx.Tx, esperada *time.Time, entidade, consulta string, args ...any) error {
	if esperada == nil {
		return nil
	}
	var atual time.Time
	err := tx.QueryRow(ctx, consulta, args...).Scan(&atual)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound(entidade)
	}
	if err != nil {
		return err
	}
	return Conferir(esperada, atual)
}
