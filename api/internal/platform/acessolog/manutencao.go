package acessolog

import (
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/retencao"
)

// Partições, âncoras e expurgo. Tudo roda como nitrous_sys (sem empresa); as mudanças de estrutura passam por funções do banco
// (migration 1680) que só ele executa e que valem uma partição por vez.

// Meses de partição prontos à frente do mês atual e atrás dele (o mês corrente e o seguinte nascem na subida e a cada rodada).
const (
	mesesAtras   = 1
	mesesAFrente = 3
	// RetencaoPadraoMeses vale para a empresa que não escolheu (§20.5).
	RetencaoPadraoMeses = 12
	// janelaAncoras é quantos dias para trás a rotina confere se faltou âncora (idempotente).
	janelaAncoras = 45 * 24 * time.Hour
)

var particoesFaltando atomic.Int64

// ParticoesFaltando é o medidor do que a última rodada não conseguiu criar (a DEFAULT guarda as linhas enquanto isso): alerta operacional.
func ParticoesFaltando() int64 { return particoesFaltando.Load() }

// GarantirParticoes cria as partições do mês anterior ao mês +3 que ainda não existem. Uma transação por mês: o DDL trava o pai por
// instantes e não pode esperar as outras criações. Devolve quantos meses ficaram sem partição (lock ocupado ou a DEFAULT já tem linhas do mês).
func GarantirParticoes(ctx context.Context, d *db.DB) (int, error) {
	faltando := 0
	for i := -mesesAtras; i <= mesesAFrente; i++ {
		var nome *string
		err := d.SysTx(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT acesso_log_garantir_particao((date_trunc('month', now() AT TIME ZONE 'America/Sao_Paulo') + make_interval(months => $1))::date)`, i).Scan(&nome)
		})
		if err != nil {
			return faltando, err
		}
		if nome == nil {
			faltando++
		}
	}
	particoesFaltando.Store(int64(faltando))
	if faltando > 0 {
		slog.WarnContext(ctx, "acessolog: partições da trilha de acesso sem criar; as linhas ficam na partição padrão até a próxima rodada", "meses", faltando)
	}
	return faltando, nil
}

const sqlAncorar = `INSERT INTO acesso_log_ancoras (tenant_id, dia, ultimo_seq, ultimo_hash, quantidade)
	SELECT tenant_id, dia, max(seq), (array_agg(hash ORDER BY seq DESC))[1], count(*)
	  FROM (SELECT tenant_id, (criado_em AT TIME ZONE 'America/Sao_Paulo')::date AS dia, seq, hash
	          FROM acesso_log WHERE criado_em >= $1 AND criado_em < $2) x
	 WHERE dia < (now() AT TIME ZONE 'America/Sao_Paulo')::date
	 GROUP BY tenant_id, dia
	ON CONFLICT (tenant_id, dia) DO NOTHING`

// Ancorar grava a âncora de cada (empresa, dia) fechado do intervalo que ainda não a tem: o último seq, o último hash e a quantidade do dia.
// O dia de hoje fica de fora (ainda recebe linhas). Idempotente. Devolve quantas âncoras nasceram.
func Ancorar(ctx context.Context, d *db.DB, de, ate time.Time) (int64, error) {
	var n int64
	err := d.SysTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, sqlAncorar, de, ate)
		n = tag.RowsAffected()
		return err
	})
	return n, err
}

// Manter é uma rodada da manutenção: as partições prontas e as âncoras dos dias fechados dos últimos dias.
func Manter(ctx context.Context, d *db.DB) error {
	if _, err := GarantirParticoes(ctx, d); err != nil {
		return fmt.Errorf("partições da trilha de acesso: %w", err)
	}
	agoraT := relogio()
	if _, err := Ancorar(ctx, d, agoraT.Add(-janelaAncoras), agoraT); err != nil {
		return fmt.Errorf("âncoras da trilha de acesso: %w", err)
	}
	return nil
}

// IniciarManutencao roda Manter pouco depois da subida e a cada 6 horas. O canal fecha quando o laço termina.
func IniciarManutencao(ctx context.Context, d *db.DB) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "acessolog: partições e âncoras", Monitor: observ.MonitorIntervalo("acesso-log-manutencao", 6*time.Hour, 60, 30),
		AtrasoInicial: 20 * time.Second, Intervalo: 6 * time.Hour}, func(ctx context.Context) error { return Manter(ctx, d) })
}

// ---- Expurgo por partição inteira ----

type particao struct {
	Nome     string
	Ini, Fim time.Time
}

func listarParticoes(ctx context.Context, tx pgx.Tx) ([]particao, error) {
	rows, err := tx.Query(ctx, `SELECT c.relname, (to_date(substr(c.relname, 5, 6), 'YYYYMM')::timestamp AT TIME ZONE 'America/Sao_Paulo'),
		((to_date(substr(c.relname, 5, 6), 'YYYYMM') + interval '1 month')::timestamp AT TIME ZONE 'America/Sao_Paulo')
		FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE i.inhparent = 'public.acesso_log'::regclass AND n.nspname = 'acesso_particoes' AND c.relname ~ '^log_[0-9]{6}$' ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (particao, error) {
		var p particao
		err := r.Scan(&p.Nome, &p.Ini, &p.Fim)
		return p, err
	})
}

// Expurgar derruba as partições INTEIRAS cujo mês acabou há mais do que a retenção de TODAS as empresas que têm linha nela (a escolhida em
// acesso_log_config, de 6 a 60 meses; sem escolha, 12). Antes de derrubar, ancora cada dia da partição, de modo que a cadeia das linhas
// que ficam continua verificável a partir da âncora. Linha nunca é apagada uma a uma. Devolve quantas partições caíram.
func Expurgar(ctx context.Context, d *db.DB) (int64, error) {
	var ps []particao
	if err := d.SysTx(ctx, func(tx pgx.Tx) (err error) { ps, err = listarParticoes(ctx, tx); return }); err != nil {
		return 0, err
	}
	var caiu int64
	for _, p := range ps {
		var pode bool
		err := d.SysTx(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT $2::timestamptz <= now() - interval '6 months' AND coalesce(bool_and($2::timestamptz <= now() - make_interval(months => coalesce(c.retencao_meses, $3))), true)
				FROM (SELECT DISTINCT tenant_id FROM acesso_log WHERE criado_em >= $1 AND criado_em < $2) t
				LEFT JOIN acesso_log_config c ON c.tenant_id = t.tenant_id`, p.Ini, p.Fim, RetencaoPadraoMeses).Scan(&pode)
		})
		if err != nil {
			return caiu, err
		}
		if !pode {
			continue
		}
		if _, err := Ancorar(ctx, d, p.Ini, p.Fim); err != nil {
			return caiu, err
		}
		var ok bool
		if err := d.SysTx(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT acesso_log_descartar_particao($1)`, p.Nome).Scan(&ok)
		}); err != nil {
			return caiu, err
		}
		if ok {
			caiu++
			slog.InfoContext(ctx, "acessolog: partição da trilha de acesso expurgada", "particao", p.Nome)
		}
	}
	return caiu, nil
}

// RotinaRetencao é a rotina no registro único (platform/retencao). Fica DESLIGADA enquanto o intervalo for zero
// (NITROUS_ACESSO_LOG_EXPURGO_HORAS): a plataforma liga quando decidir; antes disso nada é apagado.
func RotinaRetencao(d *db.DB, intervalo time.Duration) retencao.Rotina {
	return retencao.Rotina{
		Nome: "acesso-log", Tabelas: []string{"acesso_log"}, Intervalo: intervalo, Atraso: 10 * time.Minute,
		Regra:    "remove a partição mensal inteira da trilha de acesso quando o mês terminou há mais tempo que a retenção de todas as empresas nela (6 a 60 meses; padrão 12), após ancorar a cadeia",
		Excecao:  retencao.Excecoes["acesso_log"],
		Executar: func(ctx context.Context) (int64, error) { return Expurgar(ctx, d) },
	}
}
