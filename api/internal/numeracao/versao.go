package numeracao

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/edicao"
)

// VersaoEdicao considera o modo e somente as chaves que o editor apresenta.
func VersaoEdicao(ctx context.Context, tx pgx.Tx, loja uuid.UUID, tipos []Tipo, atual *time.Time) error {
	chaves := make([]string, 0, len(tipos))
	for _, tipo := range tipos {
		chave, _, err := resolver(ctx, tx, tipo, loja)
		if err != nil {
			return err
		}
		chaves = append(chaves, chave)
	}
	return tx.QueryRow(ctx, `SELECT greatest(
		(SELECT created_at FROM tenants WHERE id=app_tenant()),
		(SELECT atualizado_em FROM numeracao_config WHERE tenant_id=app_tenant()),
		(SELECT max(updated_at) FROM contadores WHERE tenant_id=app_tenant() AND entidade=ANY($1))
	)`, chaves).Scan(atual)
}

// ConferirEdicao serializa ajustes com reservas de documentos. Para cadastros,
// trava apenas os contadores que serão gravados, pois suas reservas não dependem do modo.
func ConferirEdicao(ctx context.Context, tx pgx.Tx, loja uuid.UUID, visiveis, editados []Tipo, esperada *time.Time, atual *time.Time) error {
	if err := travaExclusiva(ctx, tx); err != nil {
		return err
	}
	if esperada == nil {
		return nil
	}
	for _, tipo := range Ordenados(editados) {
		if !mustRegistro(tipo).Cadastro {
			continue
		}
		// Uma linha ausente vale zero e tem a versão inicial da empresa.
		if _, err := tx.Exec(ctx, `INSERT INTO contadores (tenant_id, entidade, valor, updated_at)
			SELECT id, $1, 0, created_at FROM tenants WHERE id=app_tenant()
			ON CONFLICT (tenant_id, entidade) DO UPDATE SET valor=contadores.valor`, string(tipo)); err != nil {
			return err
		}
	}
	if err := VersaoEdicao(ctx, tx, loja, visiveis, atual); err != nil {
		return err
	}
	return edicao.Conferir(esperada, *atual)
}
