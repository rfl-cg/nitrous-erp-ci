package vendas

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/mensageria"
)

// PedidoDoCliente é uma linha do portal do cliente (CLI-01).
type PedidoDoCliente struct {
	Etapa    string
	Numero   int64
	Data     string
	Total    string
	Situacao string
	Token    string
}

// PedidosCompartilhaveisDoCliente lista os documentos que o link /p/{token} deve mostrar ao cliente: não excluídos, não
// cancelados (mesma regra de AssinarPedido: situação «Cancelado/Cancelada») e que não sejam rascunho ainda não enviado
// (rascunho = situação que permite edição e não lança estoque nem financeiro, como em avisoDuplicado; vira compartilhável
// quando há um envio ao cliente registrado em pedido_envios). Quem chama já provou quem é o cliente (o link do portal).
func PedidosCompartilhaveisDoCliente(ctx context.Context, tx pgx.Tx, links *linkpublico.Motor, pessoaID uuid.UUID, limite int) ([]PedidoDoCliente, error) {
	rows, err := tx.Query(ctx, `SELECT p.etapa, coalesce(CASE WHEN p.etapa = 'venda' THEN p.numero_venda ELSE p.numero_orcamento END, 0),
			coalesce((CASE WHEN p.etapa = 'venda' THEN p.data_venda ELSE p.data_orcamento END)::text, ''),
			CASE WHEN p.exibir_total OR p.etapa = 'venda' THEN p.total::text ELSE '' END, s.nome, p.id
		FROM pedidos p JOIN situacoes_pedido s ON s.id = CASE WHEN p.etapa = 'venda' THEN p.situacao_venda_id ELSE p.situacao_orcamento_id END
		WHERE p.cliente_id = $1 AND p.deleted_at IS NULL AND lower(btrim(s.nome)) NOT IN ('cancelado','cancelada')
		  AND NOT (s.permite_edicao AND NOT s.lanca_estoque AND NOT s.lanca_financeiro
		           AND NOT EXISTS (SELECT 1 FROM pedido_envios e WHERE e.pedido_id = p.id AND `+mensageria.SituacaoNoHistorico+` = 'enviado'))
		ORDER BY p.created_at DESC LIMIT $2`, pessoaID, limite)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PedidoDoCliente, error) {
		var p PedidoDoCliente
		var id uuid.UUID
		err := r.Scan(&p.Etapa, &p.Numero, &p.Data, &p.Total, &p.Situacao, &id)
		ids = append(ids, id)
		return p, err
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	// LINK-01: o documento de link cancelado ou vencido segue na lista, sem o botão de abrir
	tokens, err := links.Tokens(ctx, tx, linkpublico.Pedido, ids)
	if err != nil {
		return nil, err
	}
	for i, id := range ids {
		out[i].Token = tokens[id]
	}
	return out, nil
}

// EstenderLinksDoCliente é o envio do portal: os documentos do cliente que ele mostra valem ao menos até o portal vencer.
func EstenderLinksDoCliente(ctx context.Context, tx pgx.Tx, links *linkpublico.Motor, pessoaID uuid.UUID, ate time.Time) error {
	rows, err := tx.Query(ctx, `SELECT id FROM pedidos WHERE cliente_id = $1 AND deleted_at IS NULL`, pessoaID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(ids) == 0 {
		return err
	}
	return links.Estender(ctx, tx, linkpublico.Pedido, ids, ate)
}
