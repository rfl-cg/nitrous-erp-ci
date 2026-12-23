package canais

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/eventos"
)

// Consumidor é o consumidor «canais» do despachante de eventos: lê estoque.saldo_alterado (publicado dentro da transação do
// movimento) e enfileira o envio do saldo dos anúncios ligados àquele produto (ou a um kit que o tem como componente), nas contas que atendem aquela loja.
// Rollback do movimento não gera evento, e commit nunca perde o job (o evento é gravado na mesma transação).
// A entrega é «pelo menos uma vez»: a coalescência por anúncio (uma tarefa pendente por anúncio ou variação) absorve a repetição.
func (s *Service) Consumidor() eventos.Consumidor { return consumidor{s} }

type consumidor struct{ s *Service }

func (consumidor) Nome() string { return "canais" }

func (c consumidor) Tratar(ctx context.Context, e eventos.EventoSistema) error {
	if e.Tipo != eventos.EstoqueSaldoAlterado {
		return nil
	}
	var carga struct {
		ID     uuid.UUID `json:"id"`
		LojaID uuid.UUID `json:"loja_id"`
	}
	if json.Unmarshal(e.Carga, &carga) != nil || carga.ID == uuid.Nil || carga.LojaID == uuid.Nil {
		return nil // carga que não é nossa: tentar de novo não resolve
	}
	return c.s.EmpurrarEstoque(ctx, e.TenantID, carga.ID, carga.LojaID)
}

// EmpurrarEstoque enfileira o envio do saldo do produto (item) nas contas da loja. Devolve nil quando não há anúncio ligado.
func (s *Service) EmpurrarEstoque(ctx context.Context, tenant, item, loja uuid.UUID) error {
	quando := s.agora().Add(s.cfg.JanelaEstoque)
	return s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT a.conta_id, a.id, NULL::uuid FROM mkt_anuncios a JOIN mkt_contas c ON c.id = a.conta_id
				WHERE a.item_id = $1 AND c.loja_id = $2 AND c.situacao IN ('conectada', 'reconectar')
			UNION ALL
			SELECT a.conta_id, a.id, v.id FROM mkt_variacoes v JOIN mkt_anuncios a ON a.id = v.anuncio_id JOIN mkt_contas c ON c.id = a.conta_id
				WHERE v.item_id = $1 AND c.loja_id = $2 AND c.situacao IN ('conectada', 'reconectar')
			UNION ALL
			SELECT a.conta_id, a.id, NULL::uuid FROM mkt_anuncios a JOIN mkt_contas c ON c.id = a.conta_id JOIN item_componentes k ON k.item_id = a.item_id JOIN itens ki ON ki.id = k.item_id AND NOT ki.estoque_proprio_kit
				WHERE k.componente_id = $1 AND c.loja_id = $2 AND c.situacao IN ('conectada', 'reconectar')
			UNION ALL
			SELECT a.conta_id, a.id, v.id FROM mkt_variacoes v JOIN mkt_anuncios a ON a.id = v.anuncio_id JOIN mkt_contas c ON c.id = a.conta_id JOIN item_componentes k ON k.item_id = v.item_id JOIN itens ki ON ki.id = k.item_id AND NOT ki.estoque_proprio_kit
				WHERE k.componente_id = $1 AND c.loja_id = $2 AND c.situacao IN ('conectada', 'reconectar')`, item, loja)
		if err != nil {
			return err
		}
		type alvo struct {
			conta, anuncio uuid.UUID
			variacao       *uuid.UUID
		}
		var alvos []alvo
		for rows.Next() {
			var a alvo
			if err := rows.Scan(&a.conta, &a.anuncio, &a.variacao); err != nil {
				rows.Close()
				return err
			}
			alvos = append(alvos, a)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, a := range alvos {
			chave := "estoque:" + a.anuncio.String()
			if a.variacao != nil {
				chave += ":" + a.variacao.String()
			}
			if err := s.enfileirar(ctx, tx, a.conta, JobEstoque, a.anuncio.String(), chave, alvoPayload{AnuncioID: a.anuncio, VariacaoID: a.variacao}, quando); err != nil {
				return err
			}
		}
		return nil
	})
}
