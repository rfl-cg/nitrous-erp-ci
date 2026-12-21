package plataforma

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

// ---------- Erros e desempenho (CD-05) ----------

type PontoReq struct {
	Em    time.Time `json:"em"`
	Reqs  int       `json:"requisicoes"`
	P95Ms int       `json:"p95_ms"`
	Erros int       `json:"erros_5xx"`
}

type ProblemaSentry struct {
	Codigo         string    `json:"codigo"`
	Titulo         string    `json:"titulo"`
	Local          string    `json:"local"`
	Eventos        int       `json:"eventos"`
	Usuarios       int       `json:"usuarios_afetados"`
	VistoPorUltimo time.Time `json:"visto_por_ultimo"`
	Link           string    `json:"link,omitempty"`
}

type SentryEstado struct {
	Configurado  bool             `json:"configurado"`
	Disponivel   bool             `json:"disponivel" doc:"Falso: o Sentry não respondeu (a tela mostra o último resultado, se houver)"`
	AtualizadoEm *time.Time       `json:"atualizado_em,omitempty"`
	Problemas    []ProblemaSentry `json:"problemas"`
}

type Erros struct {
	Agora        AmostraMin   `json:"agora" doc:"A janela aberta do minuto atual"`
	ReqPorMin    int          `json:"requisicoes_por_minuto" doc:"Média da última hora"`
	PicoReqMin   int          `json:"pico_requisicoes_por_minuto"`
	P50Ms        int          `json:"p50_ms"`
	P95Ms        int          `json:"p95_ms"`
	TaxaErro     float64      `json:"taxa_5xx_pct"`
	Serie        []PontoReq   `json:"serie_24h" doc:"Médias de 15 minutos"`
	RotasLentas  []RotaLenta  `json:"rotas_lentas"`
	Sentry       SentryEstado `json:"sentry"`
	MedindoDesde time.Time    `json:"medindo_desde"`
}

type cacheSentry struct {
	em    time.Time
	dados []ProblemaSentry
	ok    bool
}

const validadeSentry = 5 * time.Minute

type issueSentry struct {
	ShortID   string    `json:"shortId"`
	Title     string    `json:"title"`
	Culprit   string    `json:"culprit"`
	Count     string    `json:"count"`
	UserCount int       `json:"userCount"`
	LastSeen  time.Time `json:"lastSeen"`
	Permalink string    `json:"permalink"`
}

func (s *Service) sentryProblemas(ctx context.Context) SentryEstado {
	est := SentryEstado{Problemas: []ProblemaSentry{}}
	if s.cfg.SentryToken == "" || s.cfg.SentryOrg == "" || s.cfg.SentryProj == "" {
		return est
	}
	est.Configurado = true
	s.mu.Lock()
	c := s.sentry
	s.mu.Unlock()
	if !c.em.IsZero() && s.Now().Sub(c.em) < validadeSentry {
		est.Disponivel, est.Problemas = c.ok, c.dados
		t := c.em
		est.AtualizadoEm = &t
		return est
	}
	u := strings.TrimRight(s.cfg.SentryURL, "/") + "/api/0/projects/" + url.PathEscape(s.cfg.SentryOrg) + "/" + url.PathEscape(s.cfg.SentryProj) +
		"/issues/?query=is%3Aunresolved&statsPeriod=24h&limit=10&sort=date"
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("Authorization", "Bearer "+s.cfg.SentryToken)
	lista := []ProblemaSentry{}
	ok := false
	if res, err := s.httpCli.Do(req); err != nil {
		slog.Warn("console: Sentry indisponível", "err", err)
	} else {
		func() {
			defer res.Body.Close()
			if res.StatusCode != 200 {
				slog.Warn("console: Sentry recusou a consulta", "status", res.StatusCode)
				return
			}
			var is []issueSentry
			if err := rede.LerJSON(res.Body, 2<<20, &is); err != nil {
				if errors.Is(err, rede.ErrCorpoGrande) {
					slog.Warn("console: Sentry mandou resposta grande demais", "err", err)
				}
				return
			}
			ok = true
			for _, i := range is {
				n, _ := strconv.Atoi(i.Count)
				lista = append(lista, ProblemaSentry{Codigo: i.ShortID, Titulo: i.Title, Local: i.Culprit, Eventos: n, Usuarios: i.UserCount, VistoPorUltimo: i.LastSeen, Link: i.Permalink})
			}
		}()
	}
	now := s.Now()
	if !ok { // falhou: guarda a tentativa por 1 minuto para não martelar o Sentry e devolve o último resultado bom
		s.mu.Lock()
		s.sentry.em = now.Add(-validadeSentry + time.Minute)
		lista = s.sentry.dados
		s.mu.Unlock()
		est.Problemas = lista
		if est.Problemas == nil {
			est.Problemas = []ProblemaSentry{}
		}
		return est
	}
	s.mu.Lock()
	s.sentry = cacheSentry{em: now, dados: lista, ok: true}
	s.mu.Unlock()
	est.Disponivel, est.Problemas = true, lista
	est.AtualizadoEm = &now
	return est
}

func (s *Service) Erros(ctx context.Context) (Erros, error) {
	if _, err := s.Dono(ctx); err != nil {
		return Erros{}, err
	}
	return s.erros(ctx)
}

func (s *Service) erros(ctx context.Context) (Erros, error) {
	out := Erros{Serie: []PontoReq{}, RotasLentas: s.req.RotasLentas(8), MedindoDesde: s.req.Desde()}
	out.Agora = s.req.Agora()
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var reqs, err5 *int64
		var p50, p95, pico *int
		if err := tx.QueryRow(ctx, `SELECT sum(reqs), sum(erros_5xx), (avg(p50_ms) FILTER (WHERE reqs > 0))::int, max(p95_ms), max(reqs)
			FROM plataforma_metricas WHERE resolucao = 'min' AND coletado_em >= now() - interval '1 hour'`).Scan(&reqs, &err5, &p50, &p95, &pico); err != nil {
			return err
		}
		var minutos int
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM plataforma_metricas WHERE resolucao = 'min' AND coletado_em >= now() - interval '1 hour'`).Scan(&minutos); err != nil {
			return err
		}
		if reqs != nil && minutos > 0 {
			out.ReqPorMin = int(*reqs) / minutos
			if *reqs > 0 && err5 != nil {
				out.TaxaErro = float64(*err5) / float64(*reqs) * 100
			}
		}
		if p50 != nil {
			out.P50Ms = *p50
		}
		if p95 != nil {
			out.P95Ms = *p95
		}
		if pico != nil {
			out.PicoReqMin = *pico
		}
		rows, err := tx.Query(ctx, `SELECT date_bin('15 minutes', coletado_em, TIMESTAMPTZ '2000-01-01') AS b, (sum(reqs) / count(*))::int, coalesce(max(p95_ms), 0), coalesce(sum(erros_5xx), 0)::int
			FROM plataforma_metricas WHERE resolucao = 'min' AND coletado_em >= now() - interval '24 hours' GROUP BY b ORDER BY b`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p PontoReq
			if err := rows.Scan(&p.Em, &p.Reqs, &p.P95Ms, &p.Erros); err != nil {
				return err
			}
			out.Serie = append(out.Serie, p)
		}
		return rows.Err()
	})
	if err != nil {
		return out, err
	}
	out.Sentry = s.sentryProblemas(ctx)
	return out, nil
}

func (e Erros) alertas() []Alerta {
	var a []Alerta
	if e.TaxaErro >= 2 {
		a = append(a, Alerta{Nivel: "critico", Area: "erros", Titulo: "Erros 5xx altos", Detalhe: fmt.Sprintf("%.1f%% das requisições na última hora.", e.TaxaErro)})
	} else if e.TaxaErro >= 0.5 {
		a = append(a, Alerta{Nivel: "atencao", Area: "erros", Titulo: "Erros 5xx acima do normal", Detalhe: fmt.Sprintf("%.2f%% das requisições na última hora.", e.TaxaErro)})
	}
	if e.Sentry.Disponivel && len(e.Sentry.Problemas) > 0 {
		a = append(a, Alerta{Nivel: "info", Area: "erros", Titulo: texto.Plural(len(e.Sentry.Problemas), "problema aberto", "problemas abertos") + " no Sentry", Chave: fmt.Sprintf("%d problema(s) aberto(s) no Sentry", len(e.Sentry.Problemas)), Detalhe: "Veja a tela Erros e desempenho."})
	}
	return a
}
