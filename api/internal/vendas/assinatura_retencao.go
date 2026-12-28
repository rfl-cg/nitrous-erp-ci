package vendas

// Retenção (LGPD) da foto da fachada colhida com a assinatura presencial (LX-11): 12 meses, como a foto da visita. Sai só a foto;
// a assinatura, o documento e o resto continuam.

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/retencao"
)

// RotinaRetencao entra no registro único das retenções (platform/retencao).
func (s *Service) RotinaRetencao() retencao.Rotina {
	return retencao.Rotina{
		Nome: "assinaturas-foto", Tabelas: []string{"assinaturas"}, Intervalo: 24 * time.Hour, Atraso: 2 * time.Minute,
		Regra:    "foto da fachada da assinatura presencial com mais de 12 meses; a assinatura é mantida",
		Executar: s.purgarFotosAssinatura,
	}
}

func (s *Service) purgarFotosAssinatura(ctx context.Context) (int64, error) {
	var total int64
	err := jobs.PorEmpresa(ctx, s.db.Sys, "SELECT tenant_id FROM app_empresas_fotos_assinatura($1)", time.Now(), "retenção das fotos de assinatura", "Retenção de fotos", func(ctx context.Context) error {
		return s.db.Tx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE assinaturas SET foto = NULL WHERE foto IS NOT NULL AND created_at < now() - interval '12 months'`)
			total += tag.RowsAffected()
			return err
		})
	})
	return total, err
}
