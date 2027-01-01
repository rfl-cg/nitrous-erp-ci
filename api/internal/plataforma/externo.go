package plataforma

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// Portas do console para os pacotes do dono que ficam fora deste (SAAS-02: internal/liberacao): a mesma rota, o mesmo motivo e a mesma
// auditoria, sem cópia.

// OpDono descreve uma rota do console (/plataforma, com login e fora do MCP).
func OpDono(id, metodo, path, resumo string, status ...int) huma.Operation {
	return opDono(id, metodo, path, resumo, status...)
}

// ExigirMotivo é a regra do motivo das ações do painel (ver exigirMotivo).
func ExigirMotivo(f apperr.Fields, motivo string) string { return exigirMotivo(f, motivo) }

// AuditarTx grava a ação do dono na auditoria do console, na transação tx.
func (s *Service) AuditarTx(ctx context.Context, tx pgx.Tx, d Dono, a Acao) error {
	return s.auditarTx(ctx, tx, d, a)
}
