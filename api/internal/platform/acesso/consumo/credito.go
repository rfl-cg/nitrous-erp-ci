package consumo

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

// Crédito de aprovação pré-autorizado (PERM-16b, Q9): o livro do crédito. As regras de quem concede ficam em aprovacao/credito.go e as de quando o
// pedido usa, em vendas/credito.go. Vale só com o módulo de vendas em «ativo» (os limites em vigor) e a chave da empresa ligada: fora disso nada é
// lido nem muda.

// CreditoLigado diz se a empresa usa o crédito pré-autorizado. Com o módulo de vendas fora de «ativo» não consulta o banco.
func CreditoLigado(ctx context.Context, tx pgx.Tx) (bool, error) {
	if !CreditoPossivel(ctx) {
		return false, nil
	}
	var ligado bool
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT credito_preautorizado FROM acesso_config), false)`).Scan(&ligado)
	return ligado, err
}

// CreditoPossivel: os limites de vendas estão em vigor.
func CreditoPossivel(ctx context.Context) bool {
	return acesso.ModoDaChave(authctx.Atual(ctx).AcessoModos, acesso.LimiteDescontoItem) == acesso.ModoAtivo
}

// CreditoPre é um crédito como o vendedor o vê.
type CreditoPre struct {
	ID           uuid.UUID  `json:"id"`
	Valor        string     `json:"valor" doc:"Valor concedido, em R$"`
	Disponivel   string     `json:"disponivel" doc:"O que ainda pode ser usado, em R$"`
	Validade     string     `json:"validade" format:"date" doc:"Último dia em que vale (horário de Brasília)"`
	ClienteID    *uuid.UUID `json:"cliente_id" doc:"Só para este cliente; vazio = qualquer cliente"`
	Cliente      string     `json:"cliente"`
	LojaID       *uuid.UUID `json:"loja_id" doc:"Só nesta loja; vazio = qualquer loja"`
	Loja         string     `json:"loja"`
	ConcedidoPor string     `json:"concedido_por"`
	Motivo       string     `json:"motivo"`
}

// MeusCreditos são os créditos da pessoa que ainda valem e têm saldo. Vazio (nil) quando desligado.
func MeusCreditos(ctx context.Context, tx pgx.Tx, usuario uuid.UUID) ([]CreditoPre, error) {
	if usuario == uuid.Nil {
		return nil, nil
	}
	ligado, err := CreditoLigado(ctx, tx)
	if err != nil || !ligado {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT c.id, c.valor, c.valor - coalesce(u.usado, 0), c.validade::text, c.cliente_id, coalesce(p.nome, ''), c.loja_id, coalesce(l.nome, ''), c.criado_por_nome, c.motivo
		FROM creditos_preautorizados c
		JOIN users g ON g.id = c.criado_por AND g.ativo
		LEFT JOIN pessoas p ON p.id = c.cliente_id LEFT JOIN lojas l ON l.id = c.loja_id
		LEFT JOIN LATERAL (SELECT sum(valor) usado FROM credito_preautorizado_usos WHERE credito_id = c.id AND ativo) u ON true
		WHERE c.vendedor_id = $1 AND c.revogado_em IS NULL AND c.validade >= $2::text::date AND c.valor > coalesce(u.usado, 0)
		ORDER BY c.validade, c.criado_em`, usuario, br.Hoje())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (CreditoPre, error) {
		var c CreditoPre
		var valor, resta decimal.Decimal
		err := r.Scan(&c.ID, &valor, &resta, &c.Validade, &c.ClienteID, &c.Cliente, &c.LojaID, &c.Loja, &c.ConcedidoPor, &c.Motivo)
		c.Valor, c.Disponivel = valor.StringFixed(2), resta.StringFixed(2)
		return c, err
	})
}

// UsoPedido é a parte de um crédito reservada a um pedido.
type UsoPedido struct {
	CreditoID uuid.UUID
	Vendedor  uuid.UUID
	Concedeu  uuid.UUID
	Valor     decimal.Decimal
	Desconto  decimal.Decimal
	Ativo     bool
	// Valido: o crédito ainda vale para este pedido (não revogado, não vencido, mesmo cliente e loja, quem concedeu continua ativo).
	Valido bool
}

// UsosDoPedido lê as reservas do pedido, travando as linhas dos créditos (a concorrência serializa na linha do crédito).
func UsosDoPedido(ctx context.Context, tx pgx.Tx, pedido uuid.UUID, cliente *uuid.UUID, loja uuid.UUID) ([]UsoPedido, error) {
	rows, err := tx.Query(ctx, `SELECT u.credito_id, c.vendedor_id, c.criado_por, u.valor, u.desconto, u.ativo,
			c.revogado_em IS NULL AND c.validade >= $2::text::date AND (c.cliente_id IS NULL OR c.cliente_id IS NOT DISTINCT FROM $3)
				AND (c.loja_id IS NULL OR c.loja_id = $4) AND g.ativo
		FROM credito_preautorizado_usos u JOIN creditos_preautorizados c ON c.id = u.credito_id JOIN users g ON g.id = c.criado_por
		WHERE u.pedido_id = $1 ORDER BY c.id FOR UPDATE OF c`, pedido, br.Hoje(), cliente, loja)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[UsoPedido])
}

// CreditoDisponivel é um crédito utilizável por um pedido, com o que sobra para ele.
type CreditoDisponivel struct {
	ID       uuid.UUID
	Concedeu uuid.UUID
	Resta    decimal.Decimal // valor − usos ativos dos OUTROS pedidos (o que o próprio pedido já reservou está dentro)
}

// Disponiveis trava e devolve os créditos da pessoa que valem para o pedido (cliente e loja), do mais específico e do que vence antes.
func Disponiveis(ctx context.Context, tx pgx.Tx, vendedor, pedido uuid.UUID, cliente *uuid.UUID, loja uuid.UUID) ([]CreditoDisponivel, error) {
	rows, err := tx.Query(ctx, `SELECT c.id, c.criado_por, c.valor FROM creditos_preautorizados c JOIN users g ON g.id = c.criado_por AND g.ativo
		WHERE c.vendedor_id = $1 AND c.revogado_em IS NULL AND c.validade >= $2::text::date AND (c.cliente_id IS NULL OR c.cliente_id = $3)
			AND (c.loja_id IS NULL OR c.loja_id = $4)
		ORDER BY c.id FOR UPDATE OF c`, vendedor, br.Hoje(), cliente, loja)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[CreditoDisponivel])
	if err != nil || len(out) == 0 {
		return out, err
	}
	// depois da trava: a soma vê o que os pedidos concorrentes já gravaram
	ids := make([]uuid.UUID, len(out))
	for i, c := range out {
		ids[i] = c.ID
	}
	usados := map[uuid.UUID]decimal.Decimal{}
	ordem := map[uuid.UUID]int{}
	rows, err = tx.Query(ctx, `SELECT c.id, coalesce(sum(u.valor) FILTER (WHERE u.ativo AND u.pedido_id <> $2), 0),
			row_number() OVER (ORDER BY (c.cliente_id IS NULL), (c.loja_id IS NULL), c.validade, c.criado_em)
		FROM creditos_preautorizados c LEFT JOIN credito_preautorizado_usos u ON u.credito_id = c.id
		WHERE c.id = ANY($1) GROUP BY c.id`, ids, pedido)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id uuid.UUID
		var v decimal.Decimal
		var n int
		if err := rows.Scan(&id, &v, &n); err != nil {
			rows.Close()
			return nil, err
		}
		usados[id], ordem[id] = v, n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Resta = decimal.Max(decimal.Zero, out[i].Resta.Sub(usados[out[i].ID]))
	}
	slices.SortFunc(out, func(a, b CreditoDisponivel) int { return ordem[a.ID] - ordem[b.ID] })
	return out, nil
}

// SomaDisponivel é quanto o pedido pode usar ao todo entre os créditos aceitos.
func SomaDisponivel(cs []CreditoDisponivel, aceito func(uuid.UUID) bool) decimal.Decimal {
	total := decimal.Zero
	for _, c := range cs {
		if aceito == nil || aceito(c.Concedeu) {
			total = total.Add(c.Resta)
		}
	}
	return total
}

// GravarUsos substitui a reserva do pedido pelas partes informadas (vazio = devolve tudo) e registra a mudança no histórico do pedido.
func GravarUsos(ctx context.Context, tx pgx.Tx, pedido, vendedor uuid.UUID, partes map[uuid.UUID]decimal.Decimal, desconto decimal.Decimal) error {
	antes := decimal.Zero
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(u.valor) FILTER (WHERE u.ativo), 0) FROM credito_preautorizado_usos u JOIN creditos_preautorizados c ON c.id = u.credito_id
		WHERE u.pedido_id = $1 AND c.vendedor_id = $2`, pedido, vendedor).Scan(&antes); err != nil {
		return err
	}
	ids := make([]uuid.UUID, 0, len(partes))
	depois := decimal.Zero
	for id, v := range partes {
		ids, depois = append(ids, id), depois.Add(v)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	if _, err := tx.Exec(ctx, `DELETE FROM credito_preautorizado_usos u USING creditos_preautorizados c WHERE c.id = u.credito_id AND u.pedido_id = $1
		AND c.vendedor_id = $2 AND NOT u.credito_id = ANY($3)`, pedido, vendedor, ids); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `INSERT INTO credito_preautorizado_usos (credito_id, pedido_id, valor, desconto) VALUES ($1, $2, $3, $4)
			ON CONFLICT (tenant_id, credito_id, pedido_id) DO UPDATE SET valor = excluded.valor, desconto = excluded.desconto, ativo = true`,
			id, pedido, partes[id], desconto); err != nil {
			return err
		}
	}
	if antes.Equal(depois) {
		return nil
	}
	return audit.Log(ctx, tx, "pedido", pedido, "credito_preautorizado_usado", map[string]any{"antes": antes.StringFixed(2), "usado": depois.StringFixed(2)})
}

// DevolverCredito desativa as reservas do pedido (venda cancelada ou pedido excluído): o saldo volta. Sem reserva, não faz nada.
func DevolverCredito(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) error {
	var devolvido decimal.Decimal
	if err := tx.QueryRow(ctx, `WITH d AS (UPDATE credito_preautorizado_usos SET ativo = false WHERE pedido_id = $1 AND ativo RETURNING valor)
		SELECT coalesce(sum(valor), 0) FROM d`, pedido).Scan(&devolvido); err != nil {
		return err
	}
	if devolvido.IsZero() {
		return nil
	}
	return audit.Log(ctx, tx, "pedido", pedido, "credito_preautorizado_devolvido", map[string]any{"valor": devolvido.StringFixed(2)})
}
