// Package eventos é a base de eventos do sistema (outbox transacional). Quem muda um dado de negócio chama Publicar
// na MESMA transação: se ela desfaz, o evento some junto. Um Despachante em segundo plano entrega cada evento aos
// consumidores (sino do ERP, webhooks, avisos por e-mail), pelo menos uma vez e na ordem de cada agregado.
// Plano e catálogo: docs/modulos/eventos-webhooks.md.
package eventos

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/registro"
)

// EventoSistema é a linha da tabela eventos como os consumidores e a API a recebem.
// Tentativa conta a entrega atual (1 na primeira); só vale dentro de Consumidor.Tratar, assim como UltimaTentativa (se
// esta é a última antes de a entrega ficar "falhou") e ProximaEspera (a espera até a próxima tentativa, se esta falhar).
type EventoSistema struct {
	ID         uuid.UUID       `json:"id"`
	TenantID   uuid.UUID       `json:"-"`
	Seq        int64           `json:"seq"`
	Tipo       string          `json:"tipo"`
	Versao     int             `json:"versao"`
	Agregado   string          `json:"agregado"`
	AgregadoID uuid.UUID       `json:"agregado_id"`
	LojaID     *uuid.UUID      `json:"loja_id,omitempty"`
	AtorTipo   string          `json:"ator_tipo,omitempty"`
	AtorNome   string          `json:"ator_nome,omitempty"`
	Canal      string          `json:"canal"`
	Carga      json.RawMessage `json:"carga" type:"object"`
	OcorridoEm time.Time       `json:"ocorrido_em"`
	Tentativa  int             `json:"-"`

	OperacaoID      string        `json:"-"` // código da operação que publicou (REG-01): o consumidor o recebe como origem
	UltimaTentativa bool          `json:"-"`
	ProximaEspera   time.Duration `json:"-"`
}

// Publicar grava o evento na transação tx (já dentro da empresa). O tipo precisa estar no catálogo; o agregado e a
// versão vêm dele. carga é qualquer valor serializável em JSON (objeto): só o necessário, sem dados sensíveis.
//
// Ordem por agregado: chame Publicar depois de alterar (e travar) a linha do agregado; assim duas transações sobre o
// mesmo agregado se enfileiram e os eventos saem na ordem em que as mudanças valeram.
//
// A loja do evento é a da sessão. Quando o agregado tem a própria loja (a do documento, que pode não ser a da sessão),
// use PublicarNaLoja: a leitura dos eventos respeita as lojas de acesso do usuário.
func Publicar(ctx context.Context, tx pgx.Tx, tipo string, agregadoID uuid.UUID, carga any) error {
	if semEventos(ctx) { // DEMO-01
		return nil
	}
	sql, args, err := Comando(ctx, tipo, agregadoID, carga)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, sql, args...)
	return err
}

// PublicarNaLoja é Publicar com a loja do agregado (nil: evento da empresa toda, sem loja, como os cadastros).
func PublicarNaLoja(ctx context.Context, tx pgx.Tx, tipo string, agregadoID uuid.UUID, loja *uuid.UUID, carga any) error {
	if semEventos(ctx) { // DEMO-01
		return nil
	}
	sql, args, err := comando(ctx, tipo, agregadoID, carga, func(*uuid.UUID) *uuid.UUID { return loja })
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, sql, args...)
	return err
}

// Comando devolve o INSERT e os argumentos, para quem grava em lote (pgx.Batch).
func Comando(ctx context.Context, tipo string, agregadoID uuid.UUID, carga any) (string, []any, error) {
	return comando(ctx, tipo, agregadoID, carga, nil)
}

// comando: escolheLoja, se houver, decide a loja do evento a partir da loja da sessão.
func comando(ctx context.Context, tipo string, agregadoID uuid.UUID, carga any, escolheLoja func(*uuid.UUID) *uuid.UUID) (string, []any, error) {
	d, ok := catalogo[tipo]
	if !ok {
		return "", nil, fmt.Errorf("eventos: tipo %q fora do catálogo", tipo)
	}
	raw := []byte("{}")
	if carga != nil {
		var err error
		if raw, err = json.Marshal(carga); err != nil {
			return "", nil, fmt.Errorf("eventos: carga de %s: %w", tipo, err)
		}
	}
	p, tem := authctx.From(ctx)
	canal := p.Canal
	switch {
	case canal != "":
	case tem:
		canal = "api"
	default:
		canal = "sistema"
	}
	var loja, ator *uuid.UUID
	if p.LojaID != uuid.Nil {
		loja = &p.LojaID
	}
	if escolheLoja != nil {
		loja = escolheLoja(loja)
	}
	if id := p.AtorID(); id != uuid.Nil {
		ator = &id
	}
	return `INSERT INTO eventos (id, tenant_id, tipo, versao, agregado, agregado_id, loja_id, ator_tipo, ator_id, ator_nome, canal, carga, operacao_id)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, NULLIF($7, ''), $8, NULLIF($9, ''), $10, $11, NULLIF($12, ''))`,
		[]any{uuid.Must(uuid.NewV7()), tipo, d.Versao, d.Agregado, agregadoID, loja, p.Tipo, ator, p.Nome, canal, raw, registro.IDOperacao(ctx)}, nil
}
