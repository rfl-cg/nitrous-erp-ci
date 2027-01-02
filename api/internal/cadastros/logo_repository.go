package cadastros

import (
	"context"
	"encoding/base64"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"log/slog"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
)

func confereLojaLogo(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lojas WHERE id=$1)`, id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return apperr.NotFound("Loja")
	}
	return perms.RequireLoja(ctx, tx, id)
}

// LogoNaTransacao exige uma transação já limitada ao tenant e ao documento da loja.
func LogoNaTransacao(ctx context.Context, tx pgx.Tx, st storage.Storage, loja uuid.UUID) (string, error) {
	if st == nil {
		return "", nil
	}
	var key, mime string
	err := tx.QueryRow(ctx, `SELECT a.storage_key,a.mime FROM lojas l JOIN anexos a ON a.id=l.logo_id WHERE l.id=$1`, loja).Scan(&key, &mime)
	if err == pgx.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	b, err := st.Get(ctx, key)
	if err != nil {
		// A logomarca enfeita o documento: arquivo sumido do armazenamento não pode derrubar impressão nem envio.
		slog.WarnContext(ctx, "logomarca: arquivo ausente no armazenamento", "loja_detalhe", loja, "chave", key, "err", err)
		return "", nil
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}

// Serializa troca e remoção na loja e conserva a chave para limpar o armazenamento só depois do commit.
func logoBloqueada(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (*uuid.UUID, string, error) {
	var id *uuid.UUID
	var key string
	err := tx.QueryRow(ctx, `SELECT l.logo_id,coalesce(a.storage_key,'') FROM lojas l LEFT JOIN anexos a ON a.id=l.logo_id WHERE l.id=$1 FOR NO KEY UPDATE OF l`, loja).Scan(&id, &key)
	return id, key, err
}
func apagarLogoRegistro(ctx context.Context, tx pgx.Tx, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `DELETE FROM anexos WHERE id=$1`, id)
	return err
}
