package plataforma

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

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

	// Só para a rotina de alertas (sentry.go): a resposta HTTP não muda.
	total       int      // problemas não resolvidos lidos (a lista acima mostra só os mais novos)
	completo    bool     // todos os projetos foram lidos agora e por inteiro: só então um problema ausente conta como resolvido
	avisos      []Alerta // da própria leitura (parada ou sem configuração): aparecem na visão geral como os demais alertas
	porProblema []Alerta // um por problema que pede aviso: só a rotina de e-mail usa, para não encher a visão geral e o resumo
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
		a = append(a, Alerta{Nivel: "critico", Area: "erros", Titulo: tituloErros5xx, Detalhe: fmt.Sprintf("%.1f%% das requisições na última hora.", e.TaxaErro)})
	} else if e.TaxaErro >= 0.5 {
		a = append(a, Alerta{Nivel: "atencao", Area: "erros", Titulo: "Erros 5xx acima do normal", Detalhe: fmt.Sprintf("%.2f%% das requisições na última hora.", e.TaxaErro)})
	}
	if n := e.Sentry.total; n > 0 {
		a = append(a, Alerta{Nivel: "info", Area: "erros", Titulo: texto.Plural(n, "problema aberto", "problemas abertos") + " no Sentry", Chave: fmt.Sprintf("%d problema(s) aberto(s) no Sentry", n), Detalhe: "Veja a tela Erros e desempenho."})
	}
	return append(a, e.Sentry.avisos...)
}
