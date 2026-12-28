package db

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// FuncionarioDoUsuario devolve o id do funcionário (não excluído) ligado a este usuário, no tx da empresa (RLS).
// Usuário sem funcionário ligado vira ok=false, sem erro; só falha de banco volta em err. Cada chamador decide o que
// fazer quando não há vínculo (negar, ignorar ou seguir sem regra), porque a mensagem de cada tela é diferente.
func FuncionarioDoUsuario(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (id uuid.UUID, ok bool, err error) {
	return funcionarioPor(ctx, tx, `user_id = $1`, userID)
}

// FuncionarioAtivoDoUsuario é o FuncionarioDoUsuario que só aceita funcionário ativo (a conversão da prospecção em cliente).
func FuncionarioAtivoDoUsuario(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (id uuid.UUID, ok bool, err error) {
	return funcionarioPor(ctx, tx, `user_id = $1 AND ativo`, userID)
}

// FuncionariosDosUsuarios devolve os ids dos funcionários (não excluídos) ligados a qualquer um dos usuários (ordem do banco).
func FuncionariosDosUsuarios(ctx context.Context, tx pgx.Tx, users []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM funcionarios WHERE user_id = ANY($1) AND deleted_at IS NULL`, users)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// funcionarioPor é o ponto único da consulta; variantes futuras (outro critério de vínculo) só trocam o predicado (literal fixo).
func funcionarioPor(ctx context.Context, tx pgx.Tx, predicado string, arg any) (uuid.UUID, bool, error) {
	var id uuid.UUID
	// x:ok sql: predicado é literal fixo («user_id = $1») do único chamador; arg em $1
	err := tx.QueryRow(ctx, `SELECT id FROM funcionarios WHERE `+predicado+` AND deleted_at IS NULL`, arg).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return id, true, nil
}
