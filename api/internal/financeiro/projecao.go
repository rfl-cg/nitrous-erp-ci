package financeiro

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/db"
)

// Projeções (LX-14f): a leitura do que a projeção de caixa precisa do Financeiro, sobre as mesmas regras do fluxo de caixa. O saldo
// inicial é o do fluxo (saldoAnterior), as faturas de cartão abertas são as da previsão do fluxo (faturasAbertasPorDia) e o saldo em
// aberto de cada título é o do aging (SaldoSQL). A conta de cenários fica no pacote de relatórios, em funções puras.

// CaixaAbertoDia é o que ainda está em aberto com vencimento num dia. Data zero reúne o que já estava vencido na data de partida.
type CaixaAbertoDia struct {
	Data           time.Time
	Receber, Pagar decimal.Decimal
}

// CaixaBase é o ponto de partida da projeção de caixa.
type CaixaBase struct {
	// SaldoInicial é o das contas bancárias ativas antes da data de partida (saldo inicial mais as baixas anteriores).
	SaldoInicial decimal.Decimal
	// Abertos tem um item por dia com saldo a receber ou a pagar, do vencido até o fim da janela, na ordem das datas.
	// As faturas de cartão ainda abertas entram a pagar, no vencimento delas.
	Abertos []CaixaAbertoDia
	// RecebidoMes e PagoMes são o dinheiro que já entrou e saiu (baixas) desde o início do mês da data de partida até ela.
	RecebidoMes, PagoMes decimal.Decimal
}

// FiltroCaixaBase pede a base da projeção: a data de partida, a janela em dias (a partir dela) e as lojas já resolvidas pelo chamador.
type FiltroCaixaBase struct {
	Lojas        []uuid.UUID
	FiltrarLojas bool
	Hoje         time.Time
	Dias         int
}

// LerCaixaBase lê, numa transação do chamador (RLS ativo), o saldo das contas, o saldo em aberto por vencimento (a receber e a pagar,
// sem as transferências entre contas) e o que já foi recebido e pago no mês. A permissão é conferida por quem chama.
func LerCaixaBase(ctx context.Context, tx pgx.Tx, f FiltroCaixaBase) (CaixaBase, error) {
	var out CaixaBase
	fim := f.Hoje.AddDate(0, 0, f.Dias-1)
	var lojas []uuid.UUID // nil = todas
	if f.FiltrarLojas {
		if lojas = f.Lojas; lojas == nil {
			lojas = []uuid.UUID{}
		}
	}
	saldo, err := saldoAnterior(ctx, tx, f.Hoje, lojas, uuid.Nil)
	if err != nil {
		return out, err
	}
	out.SaldoInicial = saldo

	c := db.NovasCondicoes("l.deleted_at IS NULL", "l.cancelado_em IS NULL", "l.transferencia_id IS NULL").ComArgs(f.Hoje, fim)
	if f.FiltrarLojas {
		c.Add("l.loja_id = ANY(?)", lojas)
	}
	// x:ok sql: saldoSQL é constante do pacote; as condições são literais e $n
	rows, err := tx.Query(ctx, `SELECT dia, tipo, sum(saldo) FROM (SELECT CASE WHEN l.vencimento < $1 THEN NULL ELSE l.vencimento END AS dia, l.tipo, `+saldoSQL+` AS saldo
		FROM lancamentos l WHERE `+strings.Join(c.Onde, " AND ")+` AND l.vencimento <= $2) x GROUP BY dia, tipo HAVING sum(saldo) > 0 ORDER BY dia NULLS FIRST`, c.Args...)
	if err != nil {
		return out, err
	}
	porDia := map[string]*CaixaAbertoDia{}
	var ordem []string
	dia := func(d *time.Time) *CaixaAbertoDia {
		k := ""
		if d != nil {
			k = d.Format("2006-01-02")
		}
		x := porDia[k]
		if x == nil {
			x = &CaixaAbertoDia{}
			if d != nil {
				x.Data = *d
			}
			porDia[k] = x
			ordem = append(ordem, k)
		}
		return x
	}
	for rows.Next() {
		var d *time.Time
		var tipo string
		var v decimal.Decimal
		if err := rows.Scan(&d, &tipo, &v); err != nil {
			rows.Close()
			return out, err
		}
		if x := dia(d); tipo == Receber {
			x.Receber = x.Receber.Add(v)
		} else {
			x.Pagar = x.Pagar.Add(v)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	faturas, err := faturasAbertasPorDia(ctx, tx, f.Hoje, fim, lojas)
	if err != nil {
		return out, err
	}
	for _, ft := range faturas {
		d := ft.vencimento
		x := dia(&d)
		x.Pagar = x.Pagar.Add(ft.total)
	}
	out.Abertos = ordenarCaixaAbertos(ordem, porDia)

	meses, err := LerCaixaMensal(ctx, tx, f.Lojas, f.FiltrarLojas, f.Hoje.AddDate(0, 0, 1-f.Hoje.Day()), f.Hoje)
	if err != nil {
		return out, err
	}
	for _, m := range meses {
		out.RecebidoMes, out.PagoMes = m.Recebido, m.Pago
	}
	return out, nil
}

// CaixaMes é o dinheiro que entrou e saiu num mês (Mes é o dia 1), já com juros, multa, desconto e tarifa de cada baixa.
type CaixaMes struct {
	Mes            time.Time
	Recebido, Pago decimal.Decimal
}

// LerCaixaMensal soma, mês a mês, o efeito das baixas no caixa entre as duas datas (inclusive), pela regra do saldo das contas
// e sem as transferências entre contas. Só saem os meses com movimento, em ordem. A permissão é conferida por quem chama.
func LerCaixaMensal(ctx context.Context, tx pgx.Tx, lojas []uuid.UUID, filtrar bool, de, ate time.Time) ([]CaixaMes, error) {
	m := db.NovasCondicoes("b.estornada_em IS NULL", "l.deleted_at IS NULL", "l.cancelado_em IS NULL", "l.transferencia_id IS NULL").ComArgs(de, ate)
	if filtrar {
		if lojas == nil {
			lojas = []uuid.UUID{}
		}
		m.Add("l.loja_id = ANY(?)", lojas)
	}
	// x:ok sql: efeitoBaixaSQL é constante do pacote; as condições são literais e $n
	rows, err := tx.Query(ctx, `SELECT date_trunc('month', b.data)::date, l.tipo, coalesce(sum(`+efeitoBaixaSQL+`), 0) FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id
		WHERE `+strings.Join(m.Onde, " AND ")+` AND b.data >= $1 AND b.data <= $2 GROUP BY 1, l.tipo ORDER BY 1`, m.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CaixaMes
	for rows.Next() {
		var mes time.Time
		var tipo string
		var v decimal.Decimal
		if err := rows.Scan(&mes, &tipo, &v); err != nil {
			return nil, err
		}
		if len(out) == 0 || !out[len(out)-1].Mes.Equal(mes) {
			out = append(out, CaixaMes{Mes: mes})
		}
		if tipo == Receber {
			out[len(out)-1].Recebido = v
		} else {
			out[len(out)-1].Pago = v.Neg() // o efeito do pagamento é negativo
		}
	}
	return out, rows.Err()
}

// ordenarCaixaAbertos devolve os dias por data: o vencido (Data zero) na frente, depois os dias dos lançamentos e das faturas misturados.
func ordenarCaixaAbertos(ordem []string, porDia map[string]*CaixaAbertoDia) []CaixaAbertoDia {
	out := make([]CaixaAbertoDia, 0, len(ordem))
	for _, k := range ordem {
		out = append(out, *porDia[k])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Data.Before(out[j].Data) })
	return out
}
