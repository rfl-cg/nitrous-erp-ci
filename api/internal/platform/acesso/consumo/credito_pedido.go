package consumo

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// A conta do crédito de um pedido (PERM-16b): a reserva é o que o pedido passa dos limites menos o que já foi liberado sem crédito.

// Excessos é o que um pedido passa dos limites de quem tem o crédito, em R$: o desconto do pedido, o de cada item (as linhas do mesmo item
// somadas, na ordem do documento) e o do teto mensal.
type Excessos struct {
	Pedido, Mes decimal.Decimal
	Linhas      []ExcessoItem
}

// ExcessoItem é quanto as linhas de um item passam do limite por item, em R$, e o maior desconto em % entre elas.
type ExcessoItem struct {
	Item       uuid.UUID
	Valor, Pct decimal.Decimal
}

// Liberado é o que um gerente, uma aprovação ou quem tem limite para isso já liberou num pedido: o crédito não paga essa parte.
type Liberado struct {
	Pedido decimal.Decimal               `json:"pedido"`
	Mes    decimal.Decimal               `json:"mes"`
	Linhas map[uuid.UUID]decimal.Decimal `json:"linhas,omitempty"`
}

func resto(total, liberado decimal.Decimal) decimal.Decimal {
	return decimal.Max(decimal.Zero, total.Sub(liberado))
}

// Nada diz se não há nada liberado.
func (l Liberado) Nada() bool {
	for _, v := range l.Linhas {
		if v.IsPositive() {
			return false
		}
	}
	return !l.Pedido.IsPositive() && !l.Mes.IsPositive()
}

// Falta é o que o crédito precisa cobrir. As três medidas são do mesmo desconto, então vale a maior; sem itens (o orçamento que só avisa) conta
// o desconto do pedido. A liberação de uma linha não passa para outra.
func (l Liberado) Falta(e Excessos, itens bool) decimal.Decimal {
	v := resto(e.Pedido, l.Pedido)
	if !itens {
		return v
	}
	soma := decimal.Zero
	for _, x := range e.Linhas {
		soma = soma.Add(resto(x.Valor, l.Linhas[x.Item]))
	}
	return decimal.Max(v, soma, resto(e.Mes, l.Mes))
}

// Liberar registra como liberado tudo o que passa do que o crédito cobre. No orçamento (venda=false) só o desconto do pedido é liberado.
func (l Liberado) Liberar(e Excessos, coberto decimal.Decimal, venda bool) Liberado {
	out := Liberado{Pedido: decimal.Max(l.Pedido, e.Pedido.Sub(coberto)), Mes: l.Mes, Linhas: map[uuid.UUID]decimal.Decimal{}}
	for item, v := range l.Linhas {
		out.Linhas[item] = v
	}
	if !venda {
		return out
	}
	out.Mes = decimal.Max(l.Mes, e.Mes.Sub(coberto))
	for _, x := range e.Linhas {
		falta := resto(x.Valor, l.Linhas[x.Item])
		paga := decimal.Min(falta, coberto)
		coberto = coberto.Sub(paga)
		out.Linhas[x.Item] = l.Linhas[x.Item].Add(falta.Sub(paga))
	}
	return out
}

// Limitar corta a liberação no que o pedido passa agora: a linha que saiu ou que voltou ao limite não guarda liberação.
func (l Liberado) Limitar(e Excessos) Liberado {
	out := Liberado{Pedido: decimal.Min(l.Pedido, e.Pedido), Mes: decimal.Min(l.Mes, e.Mes), Linhas: map[uuid.UUID]decimal.Decimal{}}
	for _, x := range e.Linhas {
		if v := decimal.Min(l.Linhas[x.Item], x.Valor); v.IsPositive() {
			out.Linhas[x.Item] = v
		}
	}
	return out
}

// PedidoComCredito é o que o pedido guarda do crédito: de quem é e o que já foi liberado sem ele.
type PedidoComCredito struct {
	Vendedor uuid.UUID
	Liberado Liberado
}

// CreditoDoPedido devolve nil no pedido que nunca usou crédito.
func CreditoDoPedido(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (*PedidoComCredito, error) {
	var out PedidoComCredito
	var liberado []byte
	err := tx.QueryRow(ctx, `SELECT vendedor_id, liberado FROM credito_preautorizado_pedidos WHERE pedido_id = $1`, pedido).Scan(&out.Vendedor, &liberado)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &out, json.Unmarshal(liberado, &out.Liberado)
}

// GravarCreditoDoPedido guarda o titular e o liberado.
func GravarCreditoDoPedido(ctx context.Context, tx pgx.Tx, pedido uuid.UUID, c PedidoComCredito) error {
	liberado, err := json.Marshal(c.Liberado)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO credito_preautorizado_pedidos (pedido_id, vendedor_id, liberado) VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id, pedido_id) DO UPDATE SET vendedor_id = excluded.vendedor_id, liberado = excluded.liberado`, pedido, c.Vendedor, string(liberado))
	return err
}
