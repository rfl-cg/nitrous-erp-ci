package vendas

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// PERF-03: o relatório de comissões lê as vendas em lotes, com poucas consultas por lote em vez de cerca de 18 por venda. Aqui só
// se lê; a conta continua em comissoesTx, e os valores do documento e o rateio das linhas são os mesmos de obterPedido
// (definirValores) e da devolução (ratearLinhas).

// LoteComissoes é o número de vendas lidas de cada vez (limita a memória e o tamanho do ANY). Variável para o teste forçar
// vários lotes com poucas vendas.
var LoteComissoes = 1000

// vendaCarregada é o que a conta da comissão precisa de uma venda.
type vendaCarregada struct {
	pedido     Pedido             // só os campos usados pela conta e pelo relatório
	proprios   []*decimal.Decimal // percentual próprio do item de cada linha de pedido.Itens (nil = vale o do vendedor)
	lancado    decimal.Decimal    // soma das parcelas do pedido
	baixas     []eventoComissao
	devolvidas []linhaDevolvida
}

// linhaDevolvida é uma linha de uma devolução concluída.
type linhaDevolvida struct {
	devolucao             uuid.UUID
	codigo                int64
	tipo                  string
	data                  time.Time
	valor, abatido, linha decimal.Decimal
	ordem                 int
}

// cadaLinha roda a consulta e chama ler para cada linha do resultado.
func cadaLinha(ctx context.Context, tx pgx.Tx, ler func(pgx.Rows) error, sql string, args ...any) error {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := ler(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// carregarLoteComissoes lê de uma vez, sob a RLS da transação, os documentos, itens, parcelas, baixas e devoluções das vendas.
// Baixas e devoluções vão até `ate`, incluídas as anteriores ao período (os centavos não podem depender do intervalo).
func carregarLoteComissoes(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, ate time.Time) (map[uuid.UUID]*vendaCarregada, error) {
	out := make(map[uuid.UUID]*vendaCarregada, len(ids))
	err := cadaLinha(ctx, tx, func(rows pgx.Rows) error {
		v := &vendaCarregada{}
		p := &v.pedido
		var dVen *time.Time
		var frete, desconto, tp, ts, total decimal.Decimal
		if err := rows.Scan(&p.ID, &p.Etapa, &p.NumeroOrcamento, &p.NumeroVenda, &p.LojaID, &p.LojaNome, &p.ClienteNome, &dVen,
			&frete, &desconto, &p.DescontoTipo, &tp, &ts, &total); err != nil {
			return err
		}
		p.DataVenda = num.DStr(dVen)
		p.definirValores(frete, desconto, tp, ts, total)
		out[p.ID] = v
		return nil
	}, `SELECT p.id, p.etapa, p.numero_orcamento, p.numero_venda, p.loja_id, l.nome, coalesce(c.nome,''), p.data_venda,
			p.frete, p.desconto, p.desconto_tipo, p.total_produtos, p.total_servicos, p.total
		FROM pedidos p JOIN lojas l ON l.id = p.loja_id LEFT JOIN pessoas c ON c.id = p.cliente_id
		WHERE p.id = ANY($1) AND p.deleted_at IS NULL`, ids)
	if err != nil {
		return nil, err
	}
	err = cadaLinha(ctx, tx, func(rows pgx.Rows) error {
		var pedido uuid.UUID
		var it PedidoItem
		var q, subtotal decimal.Decimal
		var proprio *decimal.Decimal
		if err := rows.Scan(&pedido, &it.ItemID, &it.Tipo, &it.Nome, &q, &subtotal, &proprio); err != nil {
			return err
		}
		if v := out[pedido]; v != nil {
			it.Quantidade, it.Subtotal = q.String(), num.S2(subtotal)
			v.pedido.Itens = append(v.pedido.Itens, it)
			v.proprios = append(v.proprios, proprio)
		}
		return nil
	}, `SELECT x.pedido_id, x.item_id, x.tipo, i.nome, x.quantidade, x.subtotal, i.comissao_pct
		FROM pedido_itens x JOIN itens i ON i.id = x.item_id WHERE x.pedido_id = ANY($1) ORDER BY x.pedido_id, x.ordem`, ids)
	if err != nil {
		return nil, err
	}
	err = cadaLinha(ctx, tx, func(rows pgx.Rows) error {
		var pedido uuid.UUID
		var valor decimal.Decimal
		if err := rows.Scan(&pedido, &valor); err != nil {
			return err
		}
		if v := out[pedido]; v != nil {
			v.lancado = v.lancado.Add(num.DecOuZero(num.S2(valor)))
		}
		return nil
	}, `SELECT pedido_id, valor FROM pedido_parcelas WHERE pedido_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	err = cadaLinha(ctx, tx, func(rows pgx.Rows) error {
		var pedido, baixa uuid.UUID
		var d time.Time
		var valor decimal.Decimal
		if err := rows.Scan(&pedido, &d, &baixa, &valor); err != nil {
			return err
		}
		if v := out[pedido]; v != nil {
			v.baixas = append(v.baixas, eventoComissao{data: d.Format("2006-01-02"), ordem: "0" + baixa.String(), valor: valor})
		}
		return nil
	}, `SELECT x.origem_id, b.data, b.id, b.valor FROM lancamento_baixas b JOIN lancamentos x ON x.id=b.lancamento_id
		WHERE x.origem='venda' AND x.origem_id = ANY($1) AND x.tipo='receber' AND x.deleted_at IS NULL
			AND x.cancelado_em IS NULL AND b.estornada_em IS NULL AND b.data <= $2 ORDER BY x.origem_id, b.data, b.id`, ids, ate)
	if err != nil {
		return nil, err
	}
	err = cadaLinha(ctx, tx, func(rows pgx.Rows) error {
		var pedido uuid.UUID
		var d linhaDevolvida
		if err := rows.Scan(&pedido, &d.devolucao, &d.codigo, &d.tipo, &d.data, &d.valor, &d.abatido, &d.ordem, &d.linha); err != nil {
			return err
		}
		if v := out[pedido]; v != nil {
			v.devolvidas = append(v.devolvidas, d)
		}
		return nil
	}, `SELECT d.pedido_id, d.id, d.codigo, d.tipo, d.created_at::date, d.valor, d.abatido, di.pedido_ordem, di.valor
		FROM devolucoes d JOIN devolucao_itens di ON di.devolucao_id=d.id
		WHERE d.pedido_id = ANY($1) AND d.situacao='concluida' AND d.created_at::date <= $2
		ORDER BY d.pedido_id, d.created_at, d.id, di.pedido_ordem`, ids, ate)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// vendaDoLote devolve a venda carregada; some entre a lista e a leitura = o mesmo 404 da leitura do documento.
func vendaDoLote(lote map[uuid.UUID]*vendaCarregada, id uuid.UUID) (*vendaCarregada, error) {
	if v := lote[id]; v != nil {
		return v, nil
	}
	return nil, apperr.NotFound("Documento")
}

// eventos junta as baixas e as devoluções da venda em ordem de data, com a comissão de cada devolução calculada pelos
// percentuais das linhas. `escala` (relatório com frete) ajusta o valor devolvido de cada linha.
func (v *vendaCarregada) eventos(taxas, escala map[int]decimal.Decimal) []eventoComissao {
	eventos := append([]eventoComissao{}, v.baixas...)
	indices := map[uuid.UUID]int{}
	for _, l := range v.devolvidas {
		idx, ok := indices[l.devolucao]
		if !ok {
			d := ComissaoDevolucao{DevolucaoID: l.devolucao, Codigo: l.codigo, Tipo: l.tipo, Data: l.data.Format("2006-01-02"), PedidoID: v.pedido.ID, Valor: num.S2(l.valor)}
			idx = len(eventos)
			indices[l.devolucao] = idx
			eventos = append(eventos, eventoComissao{data: d.Data, ordem: "1" + d.DevolucaoID.String(), abatido: l.abatido, devolucao: &d, itens: map[int]decimal.Decimal{}})
		}
		linha := l.linha
		if k, ok := escala[l.ordem]; ok {
			linha = linha.Mul(k)
		}
		e := &eventos[idx]
		e.itens[l.ordem] = e.itens[l.ordem].Add(linha)
		e.base = e.base.Add(linha)
		e.comissao = e.comissao.Add(linha.Mul(taxas[l.ordem]).Div(decimal.NewFromInt(100)))
	}
	sort.Slice(eventos, func(i, j int) bool {
		if eventos[i].data != eventos[j].data {
			return eventos[i].data < eventos[j].data
		}
		return eventos[i].ordem < eventos[j].ordem
	})
	return eventos
}
