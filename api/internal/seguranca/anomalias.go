package seguranca

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
)

// PERM-28 (permissoes-v2.md §21): detecção de anomalias com linha de base por pessoa. Regras determinísticas, avaliadas a cada 15 minutos sobre a
// trilha de acesso (acesso_log) e, à noite, a linha de base dos últimos 30 dias. Saída: o mesmo alerta de segurança de sempre (sino e e-mail a
// quem administra, deduplicado pela chave do fato). DESLIGADA por padrão: só avalia a empresa que ligou (anomalias_config.ativa).
//
// PERM-13 e PERM-41 podem incluir regras por RegistrarTipo e RegistrarRegraAnomalia.
// A emergência tem alerta obrigatório próprio, independente da configuração.

// LimitesAnomalia são os limites que a empresa pode ajustar; zero vale o padrão do §21.
type LimitesAnomalia struct {
	FatiamentoPct     int `json:"fatiamento_pct,omitempty" minimum:"50" maximum:"99"`
	TetoPct           int `json:"teto_pct,omitempty" minimum:"1" maximum:"99"`
	Cancelamentos     int `json:"cancelamentos,omitempty" minimum:"1" maximum:"1000"`
	JanelaHoras       int `json:"janela_horas,omitempty" minimum:"1" maximum:"168"`
	AparelhoHoras     int `json:"aparelho_horas,omitempty" minimum:"1" maximum:"168"`
	Amostras          int `json:"amostras,omitempty" minimum:"1" maximum:"10000"`
	ExportacaoMinimo  int `json:"exportacao_minimo,omitempty" minimum:"1" maximum:"1000000" doc:"Linhas exportadas por dia abaixo das quais não se avisa (padrão 1000)"`
	VarreduraClientes int `json:"varredura_clientes,omitempty" minimum:"10" maximum:"100000" doc:"Clientes distintos abertos em 30 minutos (padrão 200)"`
	NegacoesRajada    int `json:"negacoes_rajada,omitempty" minimum:"5" maximum:"10000" doc:"Recusas em 10 minutos (padrão 30)"`
	IAGastoMinimo     int `json:"ia_gasto_minimo,omitempty" minimum:"1000" maximum:"1000000000" doc:"Gasto de IA da pessoa no dia, em micro-dólares, abaixo do qual não se avisa (padrão 500000 = US$ 0,50)"`
	IASondagem        int `json:"ia_sondagem,omitempty" minimum:"3" maximum:"10000" doc:"Ferramentas de IA recusadas em 30 minutos (padrão 10)"`
	CarimboDecisoes   int `json:"carimbo_decisoes,omitempty" minimum:"2" maximum:"10000" doc:"Decisões de aprovação no dia acima das quais o ritmo é analisado (padrão 20)"`
	CarimboSegundos   int `json:"carimbo_segundos,omitempty" minimum:"1" maximum:"3600" doc:"Intervalo mediano entre decisões, em segundos, abaixo do qual se avisa (padrão 5)"`
	CircularPedidos   int `json:"circular_pedidos,omitempty" minimum:"1" maximum:"1000" doc:"Aprovações cruzadas no mês, em cada sentido, acima das quais se avisa (padrão 3)"`
	DelegacaoPessoas  int `json:"delegacao_pessoas,omitempty" minimum:"2" maximum:"50" doc:"Pessoas com delegação ativa para a mesma pessoa a partir das quais se avisa (padrão 3)"`
}

func (l LimitesAnomalia) comPadrao() LimitesAnomalia {
	if l.ExportacaoMinimo <= 0 {
		l.ExportacaoMinimo = 1000
	}
	if l.VarreduraClientes <= 0 {
		l.VarreduraClientes = 200
	}
	if l.NegacoesRajada <= 0 {
		l.NegacoesRajada = 30
	}
	if l.IAGastoMinimo <= 0 {
		l.IAGastoMinimo = 500000
	}
	if l.IASondagem <= 0 {
		l.IASondagem = 10
	}
	if l.CarimboDecisoes <= 0 {
		l.CarimboDecisoes = 20
	}
	if l.CarimboSegundos <= 0 {
		l.CarimboSegundos = 5
	}
	if l.CircularPedidos <= 0 {
		l.CircularPedidos = 3
	}
	if l.DelegacaoPessoas <= 0 {
		l.DelegacaoPessoas = 3
	}
	if l.FatiamentoPct == 0 {
		l.FatiamentoPct = 90
	}
	if l.TetoPct == 0 {
		l.TetoPct = 95
	}
	if l.Cancelamentos == 0 {
		l.Cancelamentos = 3
	}
	if l.JanelaHoras == 0 {
		l.JanelaHoras = 24
	}
	if l.AparelhoHoras == 0 {
		l.AparelhoHoras = 24
	}
	if l.Amostras == 0 {
		l.Amostras = 50
	}
	return l
}

// ConfigAnomalias é a escolha da empresa.
type ConfigAnomalias struct {
	Ativa   bool            `json:"ativa" doc:"Desativada por padrão: ativada, a empresa recebe os alertas de comportamento fora do padrão"`
	Limites LimitesAnomalia `json:"limites"`
}

// relogio diz o «agora» das regras de aprovação; os testes o fixam.
var relogio = time.Now

// ComRelogio troca o relógio das regras de aprovação e devolve o que desfaz a troca (só para testes).
func ComRelogio(f func() time.Time) (desfazer func()) {
	antes := relogio
	relogio = f
	return func() { relogio = antes }
}

// AchadoAnomalia é um fato que uma regra encontrou. Chave repetida na mesma janela do tipo vira um alerta só.
type AchadoAnomalia struct {
	UsuarioID uuid.UUID
	Chave     string
	Texto     string
	Detalhe   map[string]any
	// Envolvidos são as outras pessoas do fato, além de UsuarioID (veja Alerta.Envolvidos).
	Envolvidos []uuid.UUID
}

// RegraAnomalia é uma regra: avalia na transação da empresa (já dentro dela) e devolve os achados.
type RegraAnomalia struct {
	Tipo    string
	Avaliar func(ctx context.Context, tx pgx.Tx, lim LimitesAnomalia) ([]AchadoAnomalia, error)
}

var (
	regrasMu sync.Mutex
	regras   = []RegraAnomalia{
		{ExportacaoVolume, regraExportacaoVolume},
		{ClientesVarredura, regraClientesVarredura},
		{AcessoForaPadrao, regraAcessoForaPadrao},
		{AparelhoNovoExportacao, regraAparelhoNovoExportacao},
		{NegacoesRajada, regraNegacoesRajada},
		{LimiteFatiamento, regraFatiamento},
		{LimiteNoTeto, regraTeto},
		{CancelamentoPosComissao, regraComissao},
		{PermissaoJanela, regraPermissaoJanela},
		{IAGastoPico, regraIAGastoPico},
		{IASondagem, regraIASondagem},
		{AprovacaoCarimbo, regraCarimbo},
		{AprovacaoCircular, regraCircular},
		{DelegacaoCadeia, regraDelegacaoCadeia},
	}
)

// RegistrarRegraAnomalia acrescenta uma regra à rotina (na subida). O tipo precisa estar no catálogo (RegistrarTipo).
func RegistrarRegraAnomalia(r RegraAnomalia) {
	regrasMu.Lock()
	defer regrasMu.Unlock()
	regras = append(regras, r)
}

const sqlDiaDeHoje = `(date_trunc('day', now() AT TIME ZONE 'America/Sao_Paulo') AT TIME ZONE 'America/Sao_Paulo')`

func regraExportacaoVolume(ctx context.Context, tx pgx.Tx, lim LimitesAnomalia) ([]AchadoAnomalia, error) {
	rows, err := tx.Query(ctx, `SELECT h.usuario_id, h.q, coalesce(b.p95, 0), (now() AT TIME ZONE 'America/Sao_Paulo')::date
		FROM (SELECT usuario_id, sum(coalesce(quantidade, 0))::numeric q FROM acesso_log
			WHERE evento = 'exportar' AND usuario_id IS NOT NULL AND criado_em >= `+sqlDiaDeHoje+` GROUP BY 1) h
		LEFT JOIN anomalias_base b ON b.usuario_id = h.usuario_id AND b.metrica = 'exportacao_dia'
		WHERE h.q > greatest($1::numeric, 3 * coalesce(b.p95, 0))`, lim.ExportacaoMinimo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AchadoAnomalia
	for rows.Next() {
		var u uuid.UUID
		var q, p95 float64
		var dia time.Time
		if err := rows.Scan(&u, &q, &p95, &dia); err != nil {
			return nil, err
		}
		out = append(out, AchadoAnomalia{UsuarioID: u, Chave: "exp:" + u.String() + ":" + dia.Format("2006-01-02"),
			Texto:   fmt.Sprintf("%%s exportou %.0f linhas hoje; o volume habitual (p95 dos últimos 30 dias) é %.0f e o mínimo para alerta é %d.", q, p95, lim.ExportacaoMinimo),
			Detalhe: map[string]any{"linhas": q, "p95": p95}})
	}
	return out, rows.Err()
}

func regraClientesVarredura(ctx context.Context, tx pgx.Tx, lim LimitesAnomalia) ([]AchadoAnomalia, error) {
	rows, err := tx.Query(ctx, `SELECT usuario_id, count(DISTINCT entidade_id)::int, (extract(epoch FROM now())::bigint / 1800)
		FROM acesso_log WHERE evento = 'ver' AND dominio = 'clientes' AND usuario_id IS NOT NULL AND entidade_id IS NOT NULL AND criado_em > now() - interval '30 minutes'
		GROUP BY usuario_id HAVING count(DISTINCT entidade_id) > $1`, lim.VarreduraClientes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AchadoAnomalia
	for rows.Next() {
		var u uuid.UUID
		var n int
		var janela int64
		if err := rows.Scan(&u, &n, &janela); err != nil {
			return nil, err
		}
		out = append(out, AchadoAnomalia{UsuarioID: u, Chave: fmt.Sprintf("var:%s:%d", u, janela), Texto: fmt.Sprintf("%%s acessou %d clientes diferentes em 30 minutos (limite %d).", n, lim.VarreduraClientes),
			Detalhe: map[string]any{"clientes": n}})
	}
	return out, rows.Err()
}

func regraNegacoesRajada(ctx context.Context, tx pgx.Tx, lim LimitesAnomalia) ([]AchadoAnomalia, error) {
	// A rotina roda a cada 15 min. Para cada recusa da rodada, inclua os 10 min
	// anteriores a ela, mesmo que atravessem o início da rodada.
	rows, err := tx.Query(ctx, `WITH janelas AS (
		SELECT usuario_id, criado_em, seq, count(*) OVER (PARTITION BY usuario_id ORDER BY criado_em
			RANGE BETWEEN interval '10 minutes' PRECEDING AND CURRENT ROW) AS recusas
		FROM acesso_log WHERE evento = 'negado' AND usuario_id IS NOT NULL AND criado_em > now() - interval '25 minutes')
		SELECT usuario_id, max(recusas), min(seq) FROM janelas
		WHERE criado_em > now() - interval '15 minutes' AND recusas > $1 GROUP BY usuario_id`, lim.NegacoesRajada)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AchadoAnomalia
	for rows.Next() {
		var u uuid.UUID
		var n int
		var janela int64
		if err := rows.Scan(&u, &n, &janela); err != nil {
			return nil, err
		}
		out = append(out, AchadoAnomalia{UsuarioID: u, Chave: fmt.Sprintf("neg:%s:%d", u, janela), Texto: fmt.Sprintf("%%s teve %d acessos recusados em 10 minutos (limite %d).", n, lim.NegacoesRajada),
			Detalhe: map[string]any{"recusas": n}})
	}
	return out, rows.Err()
}

// regraAparelhoNovoExportacao: exportação nos últimos 15 minutos feita em aparelho criado menos de 24 h antes dela.
func regraAparelhoNovoExportacao(ctx context.Context, tx pgx.Tx, lim LimitesAnomalia) ([]AchadoAnomalia, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT l.usuario_id, l.aparelho_id FROM acesso_log l JOIN sessoes_aparelhos a ON a.id = l.aparelho_id
		WHERE l.evento = 'exportar' AND l.usuario_id IS NOT NULL AND l.criado_em > now() - interval '15 minutes' AND a.usuario_id=l.usuario_id AND a.criado_em<=l.criado_em AND a.criado_em > l.criado_em - make_interval(hours=>$1)`, lim.AparelhoHoras)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AchadoAnomalia
	for rows.Next() {
		var u, ap uuid.UUID
		if err := rows.Scan(&u, &ap); err != nil {
			return nil, err
		}
		out = append(out, AchadoAnomalia{UsuarioID: u, Chave: "apn:" + u.String() + ":" + ap.String(), Texto: fmt.Sprintf("%%s exportou dados num aparelho visto pela primeira vez há menos de %d horas.", lim.AparelhoHoras),
			Detalhe: map[string]any{"aparelho_id": ap}})
	}
	return out, rows.Err()
}

// regraAcessoForaPadrao: acesso sensível nos últimos 15 minutos numa hora da semana em que a pessoa não tem nenhuma marca na grade de 30 dias
// (só vale para quem já tem ao menos 50 acessos na base, para a regra não gritar com quem está começando).
func regraAcessoForaPadrao(ctx context.Context, tx pgx.Tx, lim LimitesAnomalia) ([]AchadoAnomalia, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT l.usuario_id,
			(extract(dow FROM l.criado_em AT TIME ZONE 'America/Sao_Paulo')::int * 24 + extract(hour FROM l.criado_em AT TIME ZONE 'America/Sao_Paulo')::int) AS pos,
			(extract(epoch FROM l.criado_em)::bigint / 3600) AS hora
		FROM acesso_log l JOIN anomalias_base b ON b.usuario_id = l.usuario_id AND b.metrica = 'horarios' AND b.amostras >= $1 AND b.grade IS NOT NULL
		WHERE l.evento IN ('ver', 'listar', 'revelar', 'exportar') AND NOT l.emergencia AND l.usuario_id IS NOT NULL AND l.criado_em > now() - interval '15 minutes'
		  AND substr(b.grade, (extract(dow FROM l.criado_em AT TIME ZONE 'America/Sao_Paulo')::int * 24 + extract(hour FROM l.criado_em AT TIME ZONE 'America/Sao_Paulo')::int) + 1, 1) = '0'`, lim.Amostras)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AchadoAnomalia
	for rows.Next() {
		var u uuid.UUID
		var pos int
		var hora int64
		if err := rows.Scan(&u, &pos, &hora); err != nil {
			return nil, err
		}
		out = append(out, AchadoAnomalia{UsuarioID: u, Chave: fmt.Sprintf("hor:%s:%d", u, hora), Texto: "%s acessou dados sensíveis em um horário sem atividade nos últimos 30 dias.",
			Detalhe: map[string]any{"posicao_semana": pos}})
	}
	return out, rows.Err()
}

// CalcularBases recalcula a linha de base de cada pessoa da empresa da transação: o p95, a média e o desvio das linhas exportadas por dia e a
// grade de horários, sobre os últimos 30 dias da trilha. Devolve quantas pessoas ganharam base.
func CalcularBases(ctx context.Context, tx pgx.Tx) (int, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM anomalias_base`); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO anomalias_base (usuario_id, metrica, media, desvio, p95, amostras)
		SELECT usuario_id, 'exportacao_dia', round(avg(q), 2), round(coalesce(stddev_pop(q), 0), 2), round(percentile_cont(0.95) WITHIN GROUP (ORDER BY q)::numeric, 2), count(*)::int
		FROM (SELECT usuario_id, (criado_em AT TIME ZONE 'America/Sao_Paulo')::date dia, sum(coalesce(quantidade, 0))::numeric q FROM acesso_log
			WHERE evento = 'exportar' AND usuario_id IS NOT NULL AND criado_em > now() - interval '30 days' AND criado_em < `+sqlDiaDeHoje+` GROUP BY 1, 2) d WHERE EXISTS(SELECT 1 FROM users WHERE id=d.usuario_id) GROUP BY usuario_id`)
	if err != nil {
		return 0, err
	}
	n := int(tag.RowsAffected())
	_, err = tx.Exec(ctx, `INSERT INTO anomalias_base (usuario_id, metrica, amostras, grade)
		SELECT usuario_id, 'horarios', total, (SELECT string_agg(CASE WHEN p.pos IS NULL THEN '0' ELSE '1' END, '' ORDER BY g) FROM generate_series(0, 167) g
				LEFT JOIN (SELECT DISTINCT extract(dow FROM criado_em AT TIME ZONE 'America/Sao_Paulo')::int * 24 + extract(hour FROM criado_em AT TIME ZONE 'America/Sao_Paulo')::int pos
					FROM acesso_log x WHERE x.usuario_id = t.usuario_id AND x.evento IN ('ver', 'listar', 'revelar', 'exportar') AND x.criado_em > now() - interval '30 days' AND x.criado_em < now() - interval '15 minutes') p ON p.pos = g)
		FROM (SELECT usuario_id, count(*)::int total FROM acesso_log WHERE evento IN ('ver', 'listar', 'revelar', 'exportar') AND usuario_id IS NOT NULL
			AND criado_em > now() - interval '30 days' AND criado_em < now() - interval '15 minutes' GROUP BY usuario_id) t WHERE EXISTS(SELECT 1 FROM users WHERE id=t.usuario_id)`)
	return n, err
}

func lerConfigAnomalias(ctx context.Context, tx pgx.Tx) (ConfigAnomalias, error) {
	var c ConfigAnomalias
	err := tx.QueryRow(ctx, `SELECT ativa,limites FROM anomalias_config`).Scan(&c.Ativa, &c.Limites)
	if err == pgx.ErrNoRows {
		err = nil
	}
	c.Limites = c.Limites.comPadrao()
	return c, err
}

// LerConfigAnomalias devolve a escolha da empresa (config.seguranca).
func (s *Service) LerConfigAnomalias(ctx context.Context) (ConfigAnomalias, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return ConfigAnomalias{}, err
	}
	var out ConfigAnomalias
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { out, e = lerConfigAnomalias(ctx, tx); return e })
	return out, err
}

// SalvarConfigAnomalias liga, desliga e ajusta os limites. Ligar deixa o rastro da auditoria; a base nasce na próxima rodada da noite (sem base,
// as regras que a usam só valem o mínimo fixo).
func (s *Service) SalvarConfigAnomalias(ctx context.Context, in ConfigAnomalias) (ConfigAnomalias, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return ConfigAnomalias{}, err
	}
	p := authctx.Atual(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO anomalias_config (ativa,limites,atualizado_por) VALUES ($1,$2,$3)
 ON CONFLICT (tenant_id) DO UPDATE SET ativa=excluded.ativa,limites=excluded.limites,atualizado_por=excluded.atualizado_por,atualizado_em=now()`, in.Ativa, in.Limites, p.DonoID()); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "anomalias_config", p.TenantID, "alterada", in)
	})
	if err != nil {
		return ConfigAnomalias{}, err
	}
	return s.LerConfigAnomalias(ctx)
}

// RodarAnomalias avalia as regras de cada empresa que ligou e devolve quantos alertas novos nasceram. Uma empresa que falha não para as outras.
func (s *Service) RodarAnomalias(ctx context.Context) (int, error) {
	regrasMu.Lock()
	rs := append([]RegraAnomalia(nil), regras...)
	regrasMu.Unlock()
	novos := 0
	err := s.porEmpresaAtiva(ctx, func(tctx context.Context) error {
		n := 0
		e := s.db.Tx(tctx, func(tx pgx.Tx) error {
			cfg, err := lerConfigAnomalias(tctx, tx)
			if err != nil || !cfg.Ativa {
				return err
			}
			lim := cfg.Limites.comPadrao()
			conf, err := lerConfig(tctx, tx)
			if err != nil {
				return err
			}
			for _, r := range rs {
				if slices.Contains(conf.Desligados, r.Tipo) {
					continue
				}
				achados, err := r.Avaliar(tctx, tx, lim)
				if err != nil {
					return fmt.Errorf("regra %s: %w", r.Tipo, err)
				}
				for _, a := range achados {
					nome, achou, err := db.NomeDe(tctx, tx, "users", a.UsuarioID)
					if err != nil {
						return err
					}
					if !achou {
						nome = "Um usuário"
					}
					ok, err := Registrar(tctx, tx, Alerta{Tipo: r.Tipo, Chave: a.Chave, UserID: a.UsuarioID, Texto: strings.Replace(a.Texto, "%s", nome, 1), Detalhe: a.Detalhe, Envolvidos: a.Envolvidos})
					if err != nil {
						return err
					}
					if ok {
						n++
					}
				}
			}
			return nil
		})
		if e == nil {
			novos += n
		}
		return e
	})
	return novos, err
}

func (s *Service) porEmpresaAtiva(ctx context.Context, fn func(context.Context) error) error {
	return jobs.PorEmpresa(ctx, s.db.Sys, `SELECT tenant_id FROM anomalias_config WHERE ativa AND atualizado_em<=$1`, time.Now(), "segurança: anomalias", "Segurança", fn)
}

func (s *Service) RodarBasesAnomalias(ctx context.Context) error {
	return s.porEmpresaAtiva(ctx, func(tctx context.Context) error {
		return s.db.Tx(tctx, func(tx pgx.Tx) error {
			var ativa bool
			if err := tx.QueryRow(tctx, `SELECT ativa FROM anomalias_config FOR UPDATE`).Scan(&ativa); err != nil || !ativa {
				return err
			}
			_, err := CalcularBases(tctx, tx)
			return err
		})
	})
}

// IniciarAnomalias liga as duas rotinas: a avaliação a cada 15 minutos e a base à noite (a cada 24 h; recalcular é idempotente).
func (s *Service) IniciarAnomalias(ctx context.Context) <-chan struct{} {
	a := jobs.Periodica(ctx, jobs.Rotina{Rotulo: "seguranca: anomalias", Monitor: observ.MonitorIntervalo("seguranca-anomalias", 15*time.Minute, 4, 2),
		AtrasoInicial: 45 * time.Second, Intervalo: 15 * time.Minute}, func(ctx context.Context) error { _, err := s.RodarAnomalias(ctx); return err })
	noite := br.HojeEm(br.Fuso).Add(time.Hour)
	if !noite.After(time.Now()) {
		noite = noite.AddDate(0, 0, 1)
	}
	b := jobs.Periodica(ctx, jobs.Rotina{Rotulo: "seguranca: bases das anomalias", Monitor: observ.MonitorIntervalo("seguranca-anomalias-base", 24*time.Hour, 3, 2),
		AtrasoInicial: time.Until(noite), Intervalo: 24 * time.Hour}, s.RodarBasesAnomalias)
	pronto := make(chan struct{})
	jobs.Go(ctx, "segurança: parada das anomalias", func() { <-a; <-b; close(pronto) })
	return pronto
}
