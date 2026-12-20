package notas

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/ordem"
	"nitrous/api/internal/platform/perms"
)

// Serializa a troca de padrões com as edições e exclusões de natureza da empresa.
func travarPadroesNatureza(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('fiscal_naturezas:' || app_tenant()::text, 0))`)
	return err
}

func salvarPadroesNatureza(ctx context.Context, tx pgx.Tx, id uuid.UUID, antes []NaturezaPadraoLoja, in NaturezaOperacaoInput, locais map[uuid.UUID]string) error {
	for _, p := range antes {
		if slices.Contains(in.Lojas, p.LojaID) && (in.PadroesPorLoja == nil || locais[p.LojaID] == p.Padrao) {
			delete(locais, p.LojaID)
			continue
		}
		if err := perms.RequireLoja(ctx, tx, p.LojaID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM fiscal_naturezas_padroes_loja WHERE natureza_id=$1 AND loja_id=$2`, id, p.LojaID); err != nil {
			return err
		}
	}
	for _, loja := range ordem.UUIDs(locais) { // ordem fixa: o erro é sempre o da menor loja e as gravações saem na mesma ordem (ROB-80)
		padrao := locais[loja]
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		// A natureza que perdeu o padrão também mudou para quem abriu seu formulário.
		if _, err := tx.Exec(ctx, `UPDATE fiscal_naturezas n SET updated_at=clock_timestamp()
  FROM fiscal_naturezas_padroes_loja p
  WHERE p.loja_id=$1 AND p.padrao=$2 AND n.id=p.natureza_id`, loja, padrao); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO fiscal_naturezas_padroes_loja (tenant_id, loja_id, padrao, natureza_id)
   VALUES (app_tenant(), $1, $2, $3)
   ON CONFLICT (tenant_id, loja_id, padrao) DO UPDATE SET natureza_id=excluded.natureza_id`, loja, padrao, id); err != nil {
			return err
		}
	}
	return nil
}
