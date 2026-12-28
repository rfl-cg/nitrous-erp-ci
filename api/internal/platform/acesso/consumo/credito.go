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
	return InterruptorCredito(ctx, tx)
}

// InterruptorCredito é a chave da empresa, sem olhar o modo do módulo (a tela de quem concede).
func InterruptorCredito(ctx context.Context, tx pgx.Tx) (bool, error) {
	var ligado bool
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT credito_preautorizado FROM acesso_config), false)`).Scan(&ligado)
	return ligado, err
}

// CreditoPossivel: os limites de vendas estão em vigor.
func CreditoPossivel(ctx context.Context) bool {
	return acesso.ModoDaChave(authctx.Atual(ctx).AcessoModos, acesso.LimiteDescontoItem) == acesso.ModoAtivo
}

// TravarCreditos trava, numa consulta só e na ordem do id, tudo o que a gravação do pedido pode usar ou devolver: os créditos da pessoa e os de
// quem já tem reserva nele. Travar em duas consultas daria impasse entre pedidos que se cruzam. As leituras abaixo não travam: quem grava chama
// esta antes.
func TravarCreditos(ctx context.Context, tx pgx.Tx, pedido, vendedor uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT id FROM creditos_preautorizados WHERE vendedor_id = $1 OR vendedor_id IN (
			SELECT c.vendedor_id FROM credito_preautorizado_usos u JOIN creditos_preautorizados c ON c.id = u.credito_id WHERE u.pedido_id = $2)
		ORDER BY id FOR UPDATE`, vendedor, pedido)
	return err
}

// CreditoPre é um crédito como o vendedor o vê.
type CreditoPre struct {
	ID           uuid.UUID  `json:"id"`
	Valor        string     `json:"valor" doc:"Valor concedido, em R$"`
	Disponivel   string     `json:"disponivel" doc:"O que ainda pode ser usado, em R$"`
	Validade     string     `json:"validade" format:"date" doc:"Último dia em que vale (horário de Brasília)"`
	ClienteID    *uuid.UUID `json:"cliente_id" doc:"Só para este cliente; vazio: qualquer cliente"`
	Cliente      string     `json:"cliente"`
	LojaID       *uuid.UUID `json:"loja_id" doc:"Só nesta loja; vazio: qualquer loja"`
	Loja         string     `json:"loja"`
	ConcedidoPor string     `json:"concedido_por"`
	Motivo       string     `json:"motivo"`
	Impedimento  string     `json:"impedimento,omitempty" doc:"Motivo pelo qual o crédito não pode ser usado no momento; o disponível é retornado zerado"`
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
	rows, err := tx.Query(ctx, `SELECT c.id, c.valor, c.valor - coalesce(u.usado, 0), c.validade::text, c.cliente_id, coalesce(p.nome, ''), c.loja_id, coalesce(l.nome, ''), c.criado_por_nome, c.motivo, c.criado_por
		FROM creditos_preautorizados c
		LEFT JOIN pessoas p ON p.id = c.cliente_id LEFT JOIN lojas l ON l.id = c.loja_id
		LEFT JOIN LATERAL (SELECT sum(valor) usado FROM credito_preautorizado_usos WHERE credito_id = c.id AND ativo) u ON true
		WHERE c.vendedor_id = $1 AND c.revogado_em IS NULL AND c.validade >= $2::text::date AND c.valor > coalesce(u.usado, 0)
		ORDER BY c.validade, c.criado_em`, usuario, br.Hoje())
	if err != nil {
		return nil, err
	}
	var concessoes []Concessao
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (CreditoPre, error) {
		var c CreditoPre
		var valor, resta decimal.Decimal
		var concedeu uuid.UUID
		err := r.Scan(&c.ID, &valor, &resta, &c.Validade, &c.ClienteID, &c.Cliente, &c.LojaID, &c.Loja, &c.ConcedidoPor, &c.Motivo, &concedeu)
		c.Valor, c.Disponivel = valor.StringFixed(2), resta.StringFixed(2)
		concessoes = append(concessoes, Concessao{Concedeu: concedeu, Loja: c.LojaID, Valor: valor})
		return c, err
	})
	if err != nil {
		return nil, err
	}
	motivos, err := Impedimentos(ctx, tx, concessoes)
	if err != nil {
		return nil, err
	}
	for i, m := range motivos {
		if m != "" {
			out[i].Impedimento, out[i].Disponivel = m, "0.00"
		}
	}
	return out, nil
}

// UsoPedido é a parte de um crédito reservada a um pedido.
type UsoPedido struct {
	CreditoID uuid.UUID
	Vendedor  uuid.UUID
	Concedeu  uuid.UUID
	Valor     decimal.Decimal
	Ativo     bool
	// Valido: o crédito ainda vale para este pedido (não revogado, não vencido, mesmo cliente e loja, quem concedeu ainda o aprovaria).
	Valido bool
	// Morto: o próprio crédito deixou de valer (revogado, vencido ou suspenso), e não por o pedido ter mudado de cliente ou loja.
	Morto bool
	// Aqui: a restrição de cliente e de loja do crédito aceita este pedido.
	Aqui bool
}

// UsosDoPedido lê as reservas do pedido (quem grava trava antes, com TravarCreditos).
func UsosDoPedido(ctx context.Context, tx pgx.Tx, pedido uuid.UUID, cliente *uuid.UUID, loja uuid.UUID) ([]UsoPedido, error) {
	rows, err := tx.Query(ctx, `SELECT u.credito_id, c.vendedor_id, c.criado_por, u.valor, u.ativo,
			c.revogado_em IS NULL AND c.validade >= $2::text::date,
			(c.cliente_id IS NULL OR c.cliente_id IS NOT DISTINCT FROM $3) AND (c.loja_id IS NULL OR c.loja_id = $4), c.valor
		FROM credito_preautorizado_usos u JOIN creditos_preautorizados c ON c.id = u.credito_id
		WHERE u.pedido_id = $1 ORDER BY c.id`, pedido, br.Hoje(), cliente, loja)
	if err != nil {
		return nil, err
	}
	var concessoes []Concessao
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (UsoPedido, error) {
		var u UsoPedido
		var vivo bool
		var total decimal.Decimal
		err := r.Scan(&u.CreditoID, &u.Vendedor, &u.Concedeu, &u.Valor, &u.Ativo, &vivo, &u.Aqui, &total)
		u.Morto = !vivo
		concessoes = append(concessoes, Concessao{Concedeu: u.Concedeu, Loja: &loja, Valor: total})
		return u, err
	})
	if err != nil {
		return nil, err
	}
	motivos, err := Impedimentos(ctx, tx, concessoes)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Morto = out[i].Morto || motivos[i] != ""
		out[i].Valido = !out[i].Morto && out[i].Aqui
	}
	return out, nil
}

// CreditoDisponivel é um crédito utilizável por um pedido, com o que sobra para ele.
type CreditoDisponivel struct {
	ID       uuid.UUID
	Concedeu uuid.UUID
	Resta    decimal.Decimal // valor − usos ativos dos OUTROS pedidos (o que o próprio pedido já reservou está dentro); zero se impedido
	// Impedimento: por que não pode ser usado agora ("" = pode).
	Impedimento string
}

// Disponiveis devolve os créditos da pessoa que valem para o pedido (cliente e loja), do mais específico e do que vence antes. Quem grava
// trava antes, com TravarCreditos: a soma vê o que os pedidos concorrentes já gravaram.
func Disponiveis(ctx context.Context, tx pgx.Tx, vendedor, pedido uuid.UUID, cliente *uuid.UUID, loja uuid.UUID) ([]CreditoDisponivel, error) {
	rows, err := tx.Query(ctx, `SELECT c.id, c.criado_por, c.valor, c.valor - coalesce((SELECT sum(u.valor) FROM credito_preautorizado_usos u
				WHERE u.credito_id = c.id AND u.ativo AND u.pedido_id <> $5), 0)
		FROM creditos_preautorizados c
		WHERE c.vendedor_id = $1 AND c.revogado_em IS NULL AND c.validade >= $2::text::date AND (c.cliente_id IS NULL OR c.cliente_id = $3)
			AND (c.loja_id IS NULL OR c.loja_id = $4)
		ORDER BY (c.cliente_id IS NULL), (c.loja_id IS NULL), c.validade, c.criado_em`, vendedor, br.Hoje(), cliente, loja, pedido)
	if err != nil {
		return nil, err
	}
	var concessoes []Concessao
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (CreditoDisponivel, error) {
		var c CreditoDisponivel
		var total decimal.Decimal
		err := r.Scan(&c.ID, &c.Concedeu, &total, &c.Resta)
		c.Resta = decimal.Max(decimal.Zero, c.Resta)
		concessoes = append(concessoes, Concessao{Concedeu: c.Concedeu, Loja: &loja, Valor: total})
		return c, err
	})
	if err != nil {
		return nil, err
	}
	motivos, err := Impedimentos(ctx, tx, concessoes)
	if err != nil {
		return nil, err
	}
	for i, m := range motivos {
		if m != "" {
			out[i].Impedimento, out[i].Resta = m, decimal.Zero
		}
	}
	return out, nil
}

// ExcessoDoMes é quanto do desconto do pedido passa do livre do teto mensal pelo estado de agora: somado ao que os outros pedidos do mesmo
// balde gastaram (menos o que foi liberado neles). Calcula do desconto final, e não do registro do pedido, que fica parado quando quem edita não
// tem teto. O balde é o do registro do pedido; sem registro, o da pessoa no mês de hoje.
func ExcessoDoMes(ctx context.Context, tx pgx.Tx, pedido, usuario uuid.UUID, chave string, desconto, livre decimal.Decimal) (decimal.Decimal, error) {
	var outros decimal.Decimal
	err := tx.QueryRow(ctx, `WITH ev AS (SELECT usuario_id, periodo, valor, extra FROM limite_consumo_eventos WHERE pedido_id = $1 AND chave = $2 AND valor > 0)
		SELECT coalesce((SELECT c.consumido - c.aprovado_extra FROM limite_consumos c WHERE c.chave = $2
				AND c.usuario_id = coalesce((SELECT usuario_id FROM ev), $3) AND c.periodo = coalesce((SELECT periodo FROM ev), $4::text::date)), 0)
			- coalesce((SELECT valor - extra FROM ev), 0)`, pedido, chave, usuario, periodo(chave, br.HojeData())).Scan(&outros)
	return decimal.Max(decimal.Zero, decimal.Min(desconto, outros.Add(desconto).Sub(livre))).RoundCeil(2), err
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
func GravarUsos(ctx context.Context, tx pgx.Tx, pedido, vendedor uuid.UUID, partes map[uuid.UUID]decimal.Decimal) error {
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
		if _, err := tx.Exec(ctx, `INSERT INTO credito_preautorizado_usos (credito_id, pedido_id, valor) VALUES ($1, $2, $3)
			ON CONFLICT (tenant_id, credito_id, pedido_id) DO UPDATE SET valor = excluded.valor, ativo = true`,
			id, pedido, partes[id]); err != nil {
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
