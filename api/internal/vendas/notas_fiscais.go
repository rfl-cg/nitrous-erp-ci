package vendas

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// EmissorDeNotas é o que Vendas pede ao Fiscal (o service fiscal implementa): evita dependência circular entre os pacotes.
type EmissorDeNotas interface {
	NotaDaSituacao(ctx context.Context, pedidoID uuid.UUID, emitir bool) (aviso string)
}

// ConfigurarNotas liga a automação "Nota de produtos" das situações de venda ao Fiscal.
func (s *Service) ConfigurarNotas(n EmissorDeNotas) { s.notas = n }

// notaDaSituacao roda depois do commit: a venda já existe; a nota gerada ou emitida nunca a desfaz.
func (s *Service) notaDaSituacao(ctx context.Context, pedidoID, situacaoID uuid.UUID) string {
	if s.notas == nil {
		return ""
	}
	var modo string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT nota_produto FROM situacoes_pedido WHERE id = $1 AND etapa = 'venda'`, situacaoID).Scan(&modo)
	})
	if err != nil || (modo != "gerar" && modo != "emitir") {
		return ""
	}
	return s.notas.NotaDaSituacao(ctx, pedidoID, modo == "emitir")
}
