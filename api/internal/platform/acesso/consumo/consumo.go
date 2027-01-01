package consumo

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"log/slog"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/livro"
	"time"
)

// relogio é o «agora» do balde do teto (dia ou mês de Brasília); só os testes o trocam, para atravessar a virada.
var relogio = time.Now

// ComRelogio troca o relógio do consumo e devolve o que desfaz a troca (só para testes).
func ComRelogio(f func() time.Time) (desfazer func()) {
	antes := relogio
	relogio = f
	return func() { relogio = antes }
}

func hoje() time.Time { return br.DiaEmBrasilia(relogio()) }

// periodo é o balde do teto: o dia, ou o dia 1 do mês nos tetos mensais.
func periodo(chave string, d time.Time) string {
	info, _ := acesso.InfoLimite(chave)
	if info.Acumula == acesso.AcumulaMes {
		return br.InicioMes(d).Format(time.DateOnly)
	}
	return d.Format(time.DateOnly)
}

// Consumir reserva o delta dentro da transação do pedido. O balde é o de HOJE (Brasília) na primeira reserva: a data digitada da
// venda não escolhe o dia nem o mês (senão o vendedor no teto retroagiria a venda); em edição vale o período já gravado (PENDENCIAS). O chamador precisa
// recusar a transação se não houver autorização para o excesso devolvido.
func Consumir(ctx context.Context, tx pgx.Tx, pedido uuid.UUID, n acesso.LimiteEfetivo, valor decimal.Decimal) (*acesso.Excesso, error) {
	return consumir(ctx, tx, "pedido", pedido, pedido, authctx.Atual(ctx).Beneficiado(), n, valor)
}

// consumir é o miolo: doc é o id no livro-razão; entidade e entidadeID, onde o histórico aparece; quem é a pessoa, quando o documento
// ainda não guarda saldo de ninguém.
func consumir(ctx context.Context, tx pgx.Tx, entidade string, entidadeID, doc, quem uuid.UUID, n acesso.LimiteEfetivo, valor decimal.Decimal) (*acesso.Excesso, error) {
	var saldo, delta, exigido decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT total,delta,exigido FROM app_consumir_limite($1,$2,$3::text::date,$4,$5,$6,true)`, quem, n.Chave, periodo(n.Chave, hoje()), doc, valor, n.Livre).Scan(&saldo, &delta, &exigido)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	faixa := classificar(n, saldo, exigido)
	if err := audit.Log(ctx, tx, entidade, entidadeID, "limite_consumo", map[string]any{"chave": n.Chave, "delta": delta, "consumido": saldo, "faixa": faixa}); err != nil {
		return nil, err
	}
	e := excesso(n, delta, saldo, faixa)
	medirAcima(e, n, delta, exigido)
	return e, nil
}

// DevolverLiberacaoDoConsumo desconta do liberado do pedido o crédito que voltou ao saldo (até `devolvido`, sem baixar de `minimo`): sem isso o
// teto do mês continuaria ignorando um excesso que ninguém mais paga.
func DevolverLiberacaoDoConsumo(ctx context.Context, tx pgx.Tx, pedido uuid.UUID, chave string, devolvido, minimo decimal.Decimal) error {
	_, err := tx.Exec(ctx, `WITH ev AS (SELECT usuario_id, periodo, extra, greatest(least(extra, $4::numeric), extra - $3::numeric) AS novo
			FROM limite_consumo_eventos WHERE pedido_id = $1 AND chave = $2 FOR UPDATE),
		mudou AS (UPDATE limite_consumo_eventos e SET extra = ev.novo FROM ev WHERE e.pedido_id = $1 AND e.chave = $2 AND ev.novo < ev.extra
			RETURNING ev.usuario_id, ev.periodo, ev.extra - ev.novo AS tirado)
		UPDATE limite_consumos c SET aprovado_extra = c.aprovado_extra - mudou.tirado FROM mudou
		WHERE c.usuario_id = mudou.usuario_id AND c.chave = $2 AND c.periodo = mudou.periodo`, pedido, chave, devolvido, minimo)
	return err
}

// medirAcima anota quanto do delta passa do livre (o que o crédito pré-autorizado precisa cobrir).
func medirAcima(e *acesso.Excesso, n acesso.LimiteEfetivo, delta, exigido decimal.Decimal) {
	if e != nil && n.Livre != nil {
		e.Acima = decimal.Max(decimal.Zero, decimal.Min(delta, exigido.Sub(*n.Livre))).RoundCeil(2)
	}
}

func classificar(n acesso.LimiteEfetivo, total, exigido decimal.Decimal) acesso.FaixaLimite {
	if n.Teto != nil && total.GreaterThan(*n.Teto) {
		return acesso.FaixaNegado
	}
	return n.Classificar(exigido)
}

func excesso(n acesso.LimiteEfetivo, delta, saldo decimal.Decimal, faixa acesso.FaixaLimite) *acesso.Excesso {
	if !delta.IsPositive() || faixa == acesso.FaixaLivre {
		return nil
	}
	acesso.MedirExcesso(n.Chave, faixa)
	info, _ := acesso.InfoLimite(n.Chave)
	return &acesso.Excesso{Chave: n.Chave, Campo: "total", Faixa: faixa, Msg: info.Nome + ": saldo insuficiente.", Valor: saldo}
}

func lerSaldo(ctx context.Context, tx pgx.Tx, n acesso.LimiteEfetivo, d time.Time) (decimal.Decimal, decimal.Decimal, error) {
	return LerConsumo(ctx, tx, authctx.Atual(ctx).Beneficiado(), n.Chave, d)
}

// LerConsumo é o quanto a pessoa já consumiu da chave no período de d (dia, ou mês nos tetos mensais) e o extra já aprovado. É a leitura única
// do consumo: o motor de venda e o «meus_limites» (PERM-30) passam por aqui.
func LerConsumo(ctx context.Context, tx pgx.Tx, usuario uuid.UUID, chave string, d time.Time) (usado, extra decimal.Decimal, err error) {
	err = tx.QueryRow(ctx, `SELECT consumido,aprovado_extra FROM limite_consumos WHERE usuario_id=$1 AND chave=$2 AND periodo=$3::text::date`, usuario, chave, periodo(chave, d)).Scan(&usado, &extra)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return decimal.Zero, decimal.Zero, err
	}
	return usado, extra, nil
}

// Prever classifica o orçamento sem reservar saldo. A conversão repete a conferência sob a trava do consumo.
func Prever(ctx context.Context, tx pgx.Tx, n acesso.LimiteEfetivo, valor decimal.Decimal) (*acesso.Excesso, error) {
	usado, extra, err := lerSaldo(ctx, tx, n, br.HojeData())
	if err != nil {
		return nil, err
	}
	total := usado.Add(valor)
	e := excesso(n, valor, total, classificar(n, total, total.Sub(extra)))
	medirAcima(e, n, valor, total.Sub(extra))
	return e, nil
}

func SaldoLimite(ctx context.Context, tx pgx.Tx, n acesso.LimiteEfetivo, d time.Time) (decimal.Decimal, error) {
	usado, extra, err := lerSaldo(ctx, tx, n, d)
	if err != nil {
		return decimal.Zero, err
	}
	var saldo decimal.Decimal
	if n.Livre != nil {
		saldo = livro.Diferenca(n.Livre.Add(extra), usado)
	}
	if n.Teto != nil && (n.Livre == nil || saldo.GreaterThan(n.Teto.Sub(usado))) {
		saldo = n.Teto.Sub(usado)
	}
	return decimal.Max(decimal.Zero, saldo), nil
}

// Reconcilia sob as mesmas travas do UPSERT. A segunda instrução vê o
// lançamento de qualquer venda que tenha terminado enquanto esperávamos.
func ReconciliarConsumos(ctx context.Context, tx pgx.Tx) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('consumos:'||app_tenant()::text,0))`).Scan(&ok); err != nil || !ok {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM limite_consumos ORDER BY usuario_id,chave,periodo FOR UPDATE`); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `WITH real AS (
 SELECT c.usuario_id,c.chave,c.periodo,c.consumido antes,coalesce(sum(e.valor),0) valor,coalesce(sum(e.extra),0) extra
 FROM limite_consumos c LEFT JOIN limite_consumo_eventos e USING(tenant_id,usuario_id,chave,periodo)
 GROUP BY c.tenant_id,c.usuario_id,c.chave,c.periodo)
 UPDATE limite_consumos c SET consumido=r.valor,aprovado_extra=r.extra FROM real r
 WHERE (c.usuario_id,c.chave,c.periodo)=(r.usuario_id,r.chave,r.periodo) AND (c.consumido,c.aprovado_extra)<>(r.valor,r.extra)
 RETURNING c.usuario_id,c.chave,c.periodo,r.antes,r.valor`)
	if err != nil {
		return err
	}
	type diff struct {
		Usuario      uuid.UUID
		Chave        string
		Periodo      time.Time
		Antes, Valor decimal.Decimal
	}
	diffs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[diff])
	if err != nil {
		return err
	}
	for _, d := range diffs {
		if err := audit.Log(ctx, tx, "usuario", d.Usuario, "limite_divergencia", d); err != nil {
			return err
		}
		if d.Valor.GreaterThan(d.Antes) {
			slog.WarnContext(ctx, "limite_divergencia", "tenant", authctx.Atual(ctx).TenantID, "usuario_detalhe", d.Usuario, "chave", d.Chave, "periodo", br.DataEm(d.Periodo))
		}
	}
	return nil
}
