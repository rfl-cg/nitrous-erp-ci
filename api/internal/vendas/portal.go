package vendas

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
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
	out, docs, err := compartilhaveis(ctx, tx, pessoaID, limite)
	if err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]uuid.UUID, len(docs))
	for i, d := range docs {
		ids[i] = d.id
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

type docDoCliente struct{ id, loja uuid.UUID }

// compartilhaveis é a consulta do que o portal mostra (a lista e o envio do portal usam a mesma), na ordem da tela.
func compartilhaveis(ctx context.Context, tx pgx.Tx, pessoaID uuid.UUID, limite int) ([]PedidoDoCliente, []docDoCliente, error) {
	rows, err := tx.Query(ctx, `SELECT p.etapa, coalesce(CASE WHEN p.etapa = 'venda' THEN p.numero_venda ELSE p.numero_orcamento END, 0),
			coalesce((CASE WHEN p.etapa = 'venda' THEN p.data_venda ELSE p.data_orcamento END)::text, ''),
			CASE WHEN p.exibir_total OR p.etapa = 'venda' THEN p.total::text ELSE '' END, s.nome, p.id, p.loja_id
		FROM pedidos p JOIN situacoes_pedido s ON s.id = CASE WHEN p.etapa = 'venda' THEN p.situacao_venda_id ELSE p.situacao_orcamento_id END
		WHERE p.cliente_id = $1 AND p.deleted_at IS NULL AND lower(btrim(s.nome)) NOT IN ('cancelado','cancelada')
		  AND NOT (s.permite_edicao AND NOT s.lanca_estoque AND NOT s.lanca_financeiro
		           AND NOT EXISTS (SELECT 1 FROM pedido_envios e WHERE e.pedido_id = p.id AND `+mensageria.SituacaoNoHistorico+` = 'enviado'))
		ORDER BY p.created_at DESC LIMIT $2`, pessoaID, limite)
	if err != nil {
		return nil, nil, err
	}
	var docs []docDoCliente
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PedidoDoCliente, error) {
		var p PedidoDoCliente
		var d docDoCliente
		err := r.Scan(&p.Etapa, &p.Numero, &p.Data, &p.Total, &p.Situacao, &d.id, &d.loja)
		docs = append(docs, d)
		return p, err
	})
	return out, docs, err
}

// EstenderLinksDoCliente é o envio do portal: os documentos que ele mostra, nas lojas de quem envia, valem ao menos até o portal
// vencer. Link cancelado ou já vencido não volta.
func EstenderLinksDoCliente(ctx context.Context, tx pgx.Tx, links *linkpublico.Motor, pessoaID uuid.UUID, limite int, ate time.Time) error {
	_, docs, err := compartilhaveis(ctx, tx, pessoaID, limite)
	if err != nil {
		return err
	}
	lojas, todas, err := perms.Lojas(ctx, tx)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for _, d := range docs {
		if todas || slices.Contains(lojas, d.loja) {
			ids = append(ids, d.id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return links.Estender(ctx, tx, linkpublico.Pedido, ids, ate)
}
