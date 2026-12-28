package vendas

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/retomada"
)

// ORC-02: a lista dos orçamentos do vendedor para retomar. A regra e a configuração são as do pacote retomada, as mesmas da camada
// «Retomar orçamentos» da Agenda e do aviso do sino. Só lê; nada é enviado ao cliente.

// OrcamentoParaRetomar é um orçamento aberto sem resposta ou perto da validade.
type OrcamentoParaRetomar struct {
	ID               uuid.UUID `json:"id"`
	Numero           int64     `json:"numero"`
	Cliente          string    `json:"cliente"`
	Total            string    `json:"total"`
	Motivo           string    `json:"motivo" enum:"sem_resposta,vencendo"`
	DiasSemMovimento int       `json:"dias_sem_movimento"`
	ValidadeAte      string    `json:"validade_ate" doc:"AAAA-MM-DD; vazio sem validade"`
	LojaID           uuid.UUID `json:"loja_id"`
}

// ListarParaRetomar devolve os orçamentos da própria pessoa (vendedor ou quem criou) que pedem retomada hoje, das lojas a que ela tem
// acesso. Com a rotina desligada na empresa (padrão), a lista vem vazia.
func (s *Service) ListarParaRetomar(ctx context.Context) (ListaRetomar, error) {
	itens, err := s.listarParaRetomar(ctx)
	return ListaRetomar{Itens: itens}, err
}

// ListaRetomar é a resposta de ListarParaRetomar.
type ListaRetomar struct {
	Itens []OrcamentoParaRetomar `json:"itens"`
}

func (s *Service) listarParaRetomar(ctx context.Context) ([]OrcamentoParaRetomar, error) {
	if err := perms.Require(ctx, "vendas.orcamentos.ver"); err != nil {
		return nil, err
	}
	p := authctx.Atual(ctx)
	dono := retomada.Dono(p)
	if dono == uuid.Nil {
		return nil, apperr.Forbidden("A lista de retomada pertence ao usuário conectado.")
	}
	out := []OrcamentoParaRetomar{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, filtrar, err := perms.FiltroLojas(ctx, tx, "")
		if err != nil {
			return err
		}
		args := []any{br.Hoje(), retomada.Donos(dono, false, nil), lojas, filtrar}
		rows, err := tx.Query(ctx, `SELECT p.id, coalesce(p.numero_orcamento, 0), coalesce(nullif(c.nome, ''), nullif(c.razao_social, ''), ''), p.total,
				rg.motivo, $1::date - (p.updated_at AT TIME ZONE 'America/Sao_Paulo')::date, coalesce(p.validade_ate::text, ''), p.loja_id
			FROM pedidos p LEFT JOIN pessoas c ON c.id = p.cliente_id `+retomada.Juncoes("$1::date")+`
			WHERE `+retomada.Onde+` AND `+retomada.DoVendedor("$2::uuid[]")+` AND (NOT $4 OR p.loja_id = ANY($3))
			ORDER BY rg.motivo, p.updated_at LIMIT 200`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var o OrcamentoParaRetomar
			var total decimal.Decimal
			if err := rows.Scan(&o.ID, &o.Numero, &o.Cliente, &total, &o.Motivo, &o.DiasSemMovimento, &o.ValidadeAte, &o.LojaID); err != nil {
				return err
			}
			o.Total = total.StringFixed(2)
			out = append(out, o)
		}
		return rows.Err()
	})
	return out, err
}
