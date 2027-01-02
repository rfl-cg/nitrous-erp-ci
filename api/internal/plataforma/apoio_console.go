package plataforma

// O que um pacote do console fora deste usa (e-mail da empresa, CD-35): o motivo obrigatório e a leitura registrada (a rota e a auditoria em
// transação estão em externo.go). Nada aqui muda a regra; só a expõe.

import (
	"context"

	"github.com/google/uuid"
)

// MotivoObrigatorio apara o motivo e exige o tamanho mínimo.
func MotivoObrigatorio(motivo string) (string, error) { return motivoObrigatorio(motivo) }

// AuditarLeitura registra que o dono abriu um conteúdo (no máximo uma linha por sessão e detalhe a cada 15 minutos).
func (s *Service) AuditarLeitura(ctx context.Context, d Dono, tela string, dados map[string]any) {
	s.auditarLeituraDe(ctx, d, tela, uuid.Nil, dados)
}
