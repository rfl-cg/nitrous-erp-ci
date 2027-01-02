package plataforma

// O que um pacote do console fora deste usa (e-mail da empresa, CD-35): a mesma rota «só do dono», o mesmo motivo obrigatório e a
// mesma auditoria. Nada aqui muda a regra; só a expõe.

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// OpDono é a operação do console: /plataforma, com login e fora do MCP.
func OpDono(id, metodo, path, resumo string, status ...int) huma.Operation {
	return opDono(id, metodo, path, resumo, status...)
}

// MotivoObrigatorio apara o motivo e exige o tamanho mínimo.
func MotivoObrigatorio(motivo string) (string, error) { return motivoObrigatorio(motivo) }

// AuditarTx grava a ação do dono na mesma transação dela.
func (s *Service) AuditarTx(ctx context.Context, tx pgx.Tx, d Dono, a Acao) error {
	return s.auditarTx(ctx, tx, d, a)
}

// AuditarLeitura registra que o dono abriu um conteúdo (no máximo uma linha por sessão e detalhe a cada 15 minutos).
func (s *Service) AuditarLeitura(ctx context.Context, d Dono, tela string, dados map[string]any) {
	s.auditarLeituraDe(ctx, d, tela, uuid.Nil, dados)
}
