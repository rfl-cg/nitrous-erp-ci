package financeiro

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// ContaEmAbertoPainel é uma linha do widget «Contas a vencer e vencidas» do painel.
type ContaEmAbertoPainel struct {
	ID         uuid.UUID
	Descricao  string
	Pessoa     string
	Vencimento string
	Saldo      string
}

// ContasEmAberto lista lançamentos em aberto de um lado (receber ou pagar) por vencimento: aba vencidas, hoje ou proximos
// (7 dias), nas lojas do escopo. Devolve as primeiras linhas, o total de linhas e a soma dos saldos.
func (s *Service) ContasEmAberto(ctx context.Context, tipo, aba string, esc *EscopoLojas, limite int) ([]ContaEmAbertoPainel, int, string, error) {
	if err := tipoValido(tipo); err != nil {
		return nil, 0, "", err
	}
	if err := perms.Require(ctx, permLanc(tipo, "ver")); err != nil {
		return nil, 0, "", err
	}
	var cond string
	switch aba {
	case "vencidas":
		cond = "$V < " + hojeSQL()
	case "hoje":
		cond = "$V = " + hojeSQL()
	case "proximos":
		cond = "$V > " + hojeSQL() + " AND $V <= " + hojeSQL() + " + 7"
	default:
		return nil, 0, "", apperr.Invalid(map[string]string{"aba": "Use vencidas, hoje ou proximos."})
	}
	out := []ContaEmAbertoPainel{}
	total, soma := 0, decimal.Zero
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, filtrar, err := esc.resolver(ctx, tx, "todas")
		if err != nil {
			return err
		}
		var arg []uuid.UUID
		if filtrar {
			arg = lojas
			if arg == nil {
				arg = []uuid.UUID{}
			}
		}
		from := ` FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id
			LEFT JOIN pessoas p ON p.id = l.pessoa_id LEFT JOIN funcionarios fu ON fu.id = l.funcionario_id
			WHERE l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.tipo = $1 AND NOT s.quitado AND ($2::uuid[] IS NULL OR l.loja_id = ANY($2)) AND ` + strings.ReplaceAll(cond, "$V", "l.vencimento")
		resumosAtivos, err := db.ResumosAtivos(ctx, tx)
		if err != nil {
			return err
		}
		// PERM-05: as contas a receber que a pessoa não alcança não entram; o resumo por vencimento (D-10) não tem dono, então a soma lê os lançamentos.
		args := []any{tipo, arg}
		if tipo == Receber {
			pred, err := acesso.Escopo(ctx, tx, acesso.DomReceber, acesso.OpVer)
			if err != nil {
				return err
			}
			var sql string
			if sql, args = pred.AnexarA(args, "l"); sql != "" {
				from += " AND " + sql
				resumosAtivos = false
			}
		}
		if resumosAtivos { // D-10: contagem e soma vêm do resumo por vencimento; só as primeiras linhas leem lançamentos
			err = tx.QueryRow(ctx, `SELECT coalesce(sum(r.qtd),0)::int, coalesce(sum(r.saldo),0) FROM resumo_financeiro_dia r
				WHERE r.tipo = $1 AND NOT r.quitado AND ($2::uuid[] IS NULL OR r.loja_id = ANY($2)) AND `+strings.ReplaceAll(cond, "$V", "r.vencimento"), tipo, arg).Scan(&total, &soma)
		} else {
			err = tx.QueryRow(ctx, `SELECT count(*)::int, coalesce(sum(`+saldoSQL+`),0)`+from, args...).Scan(&total, &soma)
		}
		if err != nil {
			return err
		}
		// x:ok sql: saldoSQL é constante; cond escolhida por switch entre literais; LIMIT %d recebe inteiro
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT l.id, l.descricao, coalesce(p.razao_social, p.nome, fu.nome, ''), l.vencimento::text, `+saldoSQL+`::text`+from+
			` ORDER BY l.vencimento, l.numero, l.parcela LIMIT %d`, limite), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c ContaEmAbertoPainel
			var saldo string
			if err := rows.Scan(&c.ID, &c.Descricao, &c.Pessoa, &c.Vencimento, &saldo); err != nil {
				return err
			}
			c.Saldo = num.S2(decimal.RequireFromString(saldo))
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, total, num.S2(soma), err
}
