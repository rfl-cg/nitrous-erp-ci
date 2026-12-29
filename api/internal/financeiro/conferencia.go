package financeiro

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

// ContaConferida é o que a conferência da migração precisa saber de um lançamento: se segue em aberto e quanto falta.
type ContaConferida struct {
	Aberta bool
	Saldo  decimal.Decimal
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
		for _, l := range pg.Items {
			saldo := num.DecOuZero(l.Saldo)
			out[l.ID] = ContaConferida{Aberta: saldo.IsPositive(), Saldo: saldo}
		}
		ids = ids[n:]
	}
	return out, nil
}
