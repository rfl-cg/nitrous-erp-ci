package contabilidade

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/platform/audit"
)

// BaixarPacote confere o escopo de arquivos, abre o ZIP do pacote de XML e registra o download na auditoria
// (a falha de auditoria não impede a entrega do arquivo, como antes).
func (s *Service) BaixarPacote(ctx context.Context, id uuid.UUID) (pacote.ArquivoPacoteFiscal, error) {
	if _, err := contadorEmpresa(ctx, EscArquivos); err != nil {
		return pacote.ArquivoPacoteFiscal{}, err
	}
	a, err := s.pacote.Baixar(ctx, id)
	if err != nil {
		return pacote.ArquivoPacoteFiscal{}, err
	}
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "contab_geracao", id, "pacote_baixado", map[string]any{"arquivo": a.Nome})
	})
	return a, nil
}
