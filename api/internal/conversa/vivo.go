package conversa

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/vendas"
)

// snap é o retrato do pedido antes de um passo: «desfazer» volta a ele pelas mesmas regras de gravação de vendas.
type snap struct {
	ExistiaPedido bool                     `json:"existia_pedido"`
	Itens         []vendas.PedidoItemInput `json:"itens"`
	ClienteID     *uuid.UUID               `json:"cliente_id"`
	CondicaoID    *uuid.UUID               `json:"condicao_id"`
	Condicao      string                   `json:"condicao"`
	Desconto      string                   `json:"desconto"`
	DescontoTipo  string                   `json:"desconto_tipo"`
	// versão do orçamento em volta do passo (nil = não havia orçamento): Antes é a do retrato, Depois a que o Assistente gravou. «desfazer»
	// só volta sobre a versão que ele mesmo gravou. Retrato guardado antes disto não tem nenhuma.
	Antes  *time.Time `json:"antes,omitempty"`
	Depois *time.Time `json:"depois,omitempty"`
}

// pendente é a pergunta que a conversa fez e espera resposta: escolher entre opções, ou confirmar o resumo.
type pendente struct {
	Tipo       string   `json:"tipo"` // adicionar, cliente, condicao, remover, confirmar
	Opcoes     []string `json:"opcoes,omitempty"`
	Quantidade string   `json:"quantidade,omitempty"`
	Unidade    string   `json:"unidade,omitempty"`
	Versao     string   `json:"versao,omitempty"` // confirmar: o pedido que o resumo mostrou (se mudar, mostra o resumo de novo)
	Repetir    bool     `json:"repetir,omitempty"`
	// cliente: a pergunta veio de uma consulta ou do «repete», e o toque no cliente faz isso, sem pô-lo no pedido em aberto.
	// Vazio (o «cliente Fulano», e o que já estava guardado) define o cliente do pedido.
	Acao Acao `json:"acao,omitempty"`
}

type vivo struct {
	ID         uuid.UUID
	UsuarioID  uuid.UUID
	LojaID     uuid.UUID
	PedidoID   *uuid.UUID
	ClienteID  *uuid.UUID
	CondicaoID *uuid.UUID
	Estado     string
	Pilha      []snap
	Soltos     []vendas.PedidoItemInput // itens ditos antes do cliente (o orçamento exige cliente)
	Pendente   *pendente
}

const maxPilha = 20

func (s *Service) travar(id uuid.UUID) func() {
	s.mu.Lock()
	m, ok := s.locks[id]
	if !ok {
		m = &lockRef{}
		s.locks[id] = m
	}
	m.n++
	s.mu.Unlock()
	m.Lock()
	return func() {
		m.Unlock()
		s.mu.Lock()
		m.n--
		if m.n == 0 {
			delete(s.locks, id)
		}
		s.mu.Unlock()
	}
}

// carregar acha o pedido vivo aberto da pessoa; se a loja da sessão mudou desde então, fecha aquele (cada pedido é de uma loja).
// O índice único parcial (um aberto por pessoa) garante que dois primeiros comandos ao mesmo tempo não criem dois pedidos vivos.
func (s *Service) carregar(ctx context.Context, pr authctx.Principal, criar bool) (*vivo, error) {
	var v *vivo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lerAberto := func() (*vivo, error) {
			row := tx.QueryRow(ctx, `SELECT id, usuario_id, loja_id, pedido_id, cliente_id, condicao_pagamento_id, estado, pilha, pendente, itens_soltos
				FROM ia_pedidos_vivos WHERE usuario_id = $1 AND estado = 'aberto' ORDER BY updated_at DESC LIMIT 1`, pr.UserID)
			x := &vivo{}
			var pilha, pend, soltos []byte
			if err := row.Scan(&x.ID, &x.UsuarioID, &x.LojaID, &x.PedidoID, &x.ClienteID, &x.CondicaoID, &x.Estado, &pilha, &pend, &soltos); err != nil {
				return nil, err
			}
			_ = json.Unmarshal(pilha, &x.Pilha)
			_ = json.Unmarshal(soltos, &x.Soltos)
			if len(pend) > 0 && string(pend) != "null" {
				x.Pendente = &pendente{}
				_ = json.Unmarshal(pend, x.Pendente)
			}
			return x, nil
		}
		x, err := lerAberto()
		if err == nil && x.LojaID != pr.LojaID {
			if _, err := tx.Exec(ctx, `UPDATE ia_pedidos_vivos SET estado = 'cancelado', updated_at = now() WHERE id = $1`, x.ID); err != nil {
				return err
			}
			x, err = nil, pgx.ErrNoRows
		}
		if err == nil {
			v = x
			return nil
		}
		if err != pgx.ErrNoRows {
			return err
		}
		if !criar {
			return nil
		}
		novo := uuid.Must(uuid.NewV7())
		if _, err = tx.Exec(ctx, `INSERT INTO ia_pedidos_vivos (id, tenant_id, usuario_id, loja_id) VALUES ($1, app_tenant(), $2, $3) ON CONFLICT DO NOTHING`, novo, pr.UserID, pr.LojaID); err != nil {
			return err
		}
		// se outra requisição criou primeiro, o insert não fez nada: lê o que ficou
		v, err = lerAberto()
		return err
	})
	return v, err
}

func (s *Service) salvar(ctx context.Context, v *vivo) error {
	if len(v.Pilha) > maxPilha {
		v.Pilha = v.Pilha[len(v.Pilha)-maxPilha:]
	}
	pilha, _ := json.Marshal(v.Pilha)
	soltos, _ := json.Marshal(v.Soltos)
	if v.Soltos == nil {
		soltos = []byte("[]")
	}
	var pend any
	if v.Pendente != nil {
		b, _ := json.Marshal(v.Pendente)
		pend = b
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE ia_pedidos_vivos SET pedido_id = $2, cliente_id = $3, condicao_pagamento_id = $4, estado = $5, pilha = $6, pendente = $7, itens_soltos = $8, updated_at = now() WHERE id = $1`,
			v.ID, v.PedidoID, v.ClienteID, v.CondicaoID, v.Estado, pilha, pend, soltos)
		return err
	})
}
