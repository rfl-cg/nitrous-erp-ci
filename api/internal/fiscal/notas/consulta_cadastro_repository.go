package notas

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/perms"
)

func (s *Service) prepararConsultaCadastro(ctx context.Context, lojaID uuid.UUID, uf string) (FiscalConfig, error) {
	// A UF do cliente escolhe o autorizador. A loja fornece o ambiente e o A1.
	cfg := FiscalConfig{UF: uf}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaAlvo(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		if loja == uuid.Nil {
			return apperr.InvalidMsg("Selecione a loja para consultar na SEFAZ.")
		}
		cfg.LojaID = loja
		err = tx.QueryRow(ctx, `SELECT coalesce(f.nfe_ambiente, 2) FROM lojas l
			LEFT JOIN fiscal_lojas f ON f.loja_id = l.id WHERE l.id = $1`, loja).Scan(&cfg.NFe.Ambiente)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Loja")
		}
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "consulta_cadastro_sefaz", loja, "consultar", map[string]any{
			"uf": uf, "ambiente": cfg.NFe.Ambiente, "simulado": s.configEmissao().Simulado,
		})
	})
	return cfg, err
}

func (s *Service) emissorConsultaCadastro(ctx context.Context, cfg FiscalConfig) (fiscal.Emissor, error) {
	var em fiscal.Emissor
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		em, err = s.emissorDaLoja(ctx, tx, cfg, NFe, cfg.NFe.Ambiente)
		return err
	})
	return em, err
}
