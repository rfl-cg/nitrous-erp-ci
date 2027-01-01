package vendas

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/audit"
)

// NotaServicoAutomacao é a automação "Nota de serviço" da situação de venda: gerar a NFS-e dos serviços ou gerar e emitir.
// Quem implementa é o Fiscal (internal/fiscal/notasservico); o Vendas só conhece este contrato, sem importar o Fiscal.
type NotaServicoAutomacao interface {
	AutomacaoVenda(ctx context.Context, pedidoID uuid.UUID, emitir bool) error
}

// SetNotaServico liga a automação. Sem ela, a opção "Nota de serviço" das situações não faz nada.
func (s *Service) SetNotaServico(h NotaServicoAutomacao) { s.notaServico = h }

// automacaoNotaServico roda depois do commit da mudança de situação. A venda já mudou de situação e isso não se desfaz:
// uma falha (serviço sem código de tributação, loja sem configuração…) vai para o histórico da venda, não vira erro da troca.
func (s *Service) automacaoNotaServico(ctx context.Context, pedidoID, situacaoID uuid.UUID) {
	if s.notaServico == nil {
		return
	}
	var modo string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		sit, err := obterSituacao(ctx, tx, situacaoID)
		modo = sit.NotaServico
		return err
	}); err != nil || (modo != "gerar" && modo != "emitir") {
		return
	}
	if err := s.notaServico.AutomacaoVenda(ctx, pedidoID, modo == "emitir"); err != nil {
		slog.WarnContext(ctx, "nota de serviço automática", "pedido", pedidoID, "err", err)
		_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
			return audit.Log(ctx, tx, "pedido", pedidoID, "nota_servico_falhou", map[string]string{"motivo": err.Error()})
		})
	}
}
