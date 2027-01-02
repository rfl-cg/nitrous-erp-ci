package financeiro

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

// ContaConferida é o que a conferência da migração precisa saber de um lançamento: se segue em aberto e quanto falta.
type ContaConferida struct {
	Aberta bool
	Saldo  decimal.Decimal
	LojaID uuid.UUID
}

// ConferirContas devolve, dos ids pedidos, os lançamentos do tipo (pagar ou receber) que existem (não apagados nem cancelados),
// pela mesma lista da tela (mesmas permissões e restrição de lojas). Quem não aparece no mapa foi apagado ou cancelado.
func (s *Service) ConferirContas(ctx context.Context, tipo string, ids []uuid.UUID) (map[uuid.UUID]ContaConferida, error) {
	out := map[uuid.UUID]ContaConferida{}
	const lote = 500
	for len(ids) > 0 {
		n := min(lote, len(ids))
		pg, err := s.Listar(ctx, tipo, FiltroLancamentos{IDs: ids[:n], LojaID: "todas", PerPage: lote})
		if err != nil {
			return nil, err
		}
		lojas, err := s.lojasDosLancamentos(ctx, ids[:n])
		if err != nil {
			return nil, err
		}
		for _, l := range pg.Items {
			saldo := num.DecOuZero(l.Saldo)
			out[l.ID] = ContaConferida{Aberta: saldo.IsPositive(), Saldo: saldo, LojaID: lojas[l.ID]}
		}
		ids = ids[n:]
	}
	return out, nil
}

// lojasDosLancamentos devolve a loja de cada lançamento: a lista da tela só traz o nome, e a conferência separa por loja.
func (s *Service) lojasDosLancamentos(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	out := map[uuid.UUID]uuid.UUID{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, loja_id FROM lancamentos WHERE id = ANY($1)`, ids)
		if err != nil {
			return err
		}
		var id, loja uuid.UUID
		_, err = pgx.ForEachRow(rows, []any{&id, &loja}, func() error {
			out[id] = loja
			return nil
		})
		return err
	})
	return out, err
}
