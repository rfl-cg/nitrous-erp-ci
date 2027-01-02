package plataforma

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/melhoria"
	"nitrous/api/internal/platform/br"
)

// ---------- Lista, números e gráfico (CD-47) ----------

const diasDaSerieIssues = 14

type IssueItem struct {
	Numero     int        `json:"numero"`
	Titulo     string     `json:"titulo"`
	Tipo       string     `json:"tipo" enum:"erro,funcao,atualizacao,outro"`
	Origem     string     `json:"origem" enum:"sentry,ideia,revisao,verificacao,outra"`
	Prioridade string     `json:"prioridade" enum:"alta,media,baixa," doc:"Vazio = sem prioridade"`
	Situacao   string     `json:"situacao" enum:"nova,em_construcao,em_producao,fechada"`
	Lote       int        `json:"lote,omitempty" doc:"Lote de entrega (etiqueta lote:N); 0 = a definir"`
	CriadaEm   time.Time  `json:"criada_em"`
	FechadaEm  *time.Time `json:"fechada_em,omitempty"`
	URL        string     `json:"url"`
}

type IssuesResumo struct {
	Abertas         int      `json:"abertas"`
	AbertasAlta     int      `json:"abertas_prioridade_alta"`
	AbertasSentry   int      `json:"abertas_do_sentry"`
	Fechadas7d      int      `json:"fechadas_7_dias"`
	HorasParaFechar *float64 `json:"horas_para_fechar,omitempty" doc:"Média, entre a abertura e o fechamento, das fechadas em 7 dias"`
	Reabertas       int      `json:"reabertas" doc:"Abertas que já tinham sido fechadas"`
}

type IssuesDia struct {
	Dia      string `json:"dia" doc:"AAAA-MM-DD no horário de Brasília"`
	Abertas  int    `json:"abertas"`
	Fechadas int    `json:"fechadas"`
}

type IssuesRegras struct {
	SentryAbreIssue   bool `json:"sentry_abre_issue" doc:"Erro novo no Sentry abre issue"`
	SentryConfigurado bool `json:"sentry_configurado" doc:"Falso: falta a configuração do Sentry no servidor"`
}

type IssuesPagina struct {
	Configurado  bool         `json:"configurado" doc:"Falso: falta NITROUS_GITHUB_ISSUES_TOKEN no servidor"`
	Disponivel   bool         `json:"disponivel" doc:"Falso: o GitHub não respondeu; vem a última lista lida, se houver"`
	Repo         string       `json:"repo"`
	AtualizadoEm *time.Time   `json:"atualizado_em,omitempty"`
	Truncada     bool         `json:"truncada" doc:"A leitura parou no limite: os números não incluem as issues mais antigas"`
	Itens        []IssueItem  `json:"itens"`
	Total        int          `json:"total"`
	Pagina       int          `json:"pagina"`
	PorPagina    int          `json:"por_pagina"`
	Resumo       IssuesResumo `json:"resumo"`
	Serie        []IssuesDia  `json:"serie"`
	Regras       IssuesRegras `json:"regras"`
}

type IssuesFiltro struct {
	Q, Tipo, Origem, Prioridade, Situacao, Ordem string
	Pagina, PorPag                               int
}

func classificarIssue(i melhoria.IssueGH) IssueItem {
	et := i.Etiquetas
	it := IssueItem{Numero: i.Numero, Titulo: i.Titulo, Tipo: "outro", Origem: "outra", Situacao: melhoria.StatusDe(i.Estado, et),
		CriadaEm: i.CriadaEm, FechadaEm: i.FechadaEm, URL: i.URL}
	switch {
	case melhoria.TemEtiqueta(et, "dependencies"):
		it.Tipo = "atualizacao"
	case melhoria.TemEtiqueta(et, "bug"), melhoria.TemEtiqueta(et, "sentry"):
		it.Tipo = "erro"
	case melhoria.TemEtiqueta(et, "enhancement"), melhoria.TemEtiqueta(et, "ideia"):
		it.Tipo = "funcao"
	}
	switch {
	case melhoria.TemEtiqueta(et, "sentry"):
		it.Origem = "sentry"
	case melhoria.TemEtiqueta(et, "ideia"):
		it.Origem = "ideia"
	case melhoria.TemEtiqueta(et, "revisao"):
		it.Origem = "revisao"
	case melhoria.TemEtiqueta(et, "dependencies"):
		it.Origem = "verificacao"
	}
	for _, p := range []string{"alta", "media", "baixa"} {
		if melhoria.TemEtiqueta(et, "prioridade:"+p) {
			it.Prioridade = p
			break
		}
	}
	for _, e := range et {
		if v, ok := strings.CutPrefix(strings.ToLower(e), "lote:"); ok {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				it.Lote = n
			}
		}
	}
	return it
}

func pesoPrioridade(p string) int {
	switch p {
	case "alta":
		return 0
	case "media":
		return 1
	case "baixa":
		return 2
	}
	return 3
}

// numerosDasIssues calcula os cartões e o gráfico sobre a lista inteira (sem os filtros da tela).
func numerosDasIssues(lista []melhoria.IssueGH, agora time.Time) (IssuesResumo, []IssuesDia) {
	var r IssuesResumo
	hoje := agora.In(br.Local())
	serie := make([]IssuesDia, diasDaSerieIssues)
	indice := map[string]int{}
	for k := range serie {
		d := hoje.AddDate(0, 0, k-diasDaSerieIssues+1).Format("2006-01-02")
		serie[k].Dia, indice[d] = d, k
	}
	var horas float64
	semana := agora.Add(-7 * 24 * time.Hour)
	for _, i := range lista {
		it := classificarIssue(i)
		if k, ok := indice[i.CriadaEm.In(br.Local()).Format("2006-01-02")]; ok {
			serie[k].Abertas++
		}
		if i.Estado == "open" {
			r.Abertas++
			if it.Prioridade == "alta" {
				r.AbertasAlta++
			}
			if it.Origem == "sentry" {
				r.AbertasSentry++
			}
			if i.MotivoEstado == "reopened" {
				r.Reabertas++
			}
			continue
		}
		if i.FechadaEm == nil {
			continue
		}
		if k, ok := indice[i.FechadaEm.In(br.Local()).Format("2006-01-02")]; ok {
			serie[k].Fechadas++
		}
		if i.FechadaEm.After(semana) {
			r.Fechadas7d++
			horas += i.FechadaEm.Sub(i.CriadaEm).Hours()
		}
	}
	if r.Fechadas7d > 0 {
		m := horas / float64(r.Fechadas7d)
		r.HorasParaFechar = &m
	}
	return r, serie
}

func (s *Service) Issues(ctx context.Context, f IssuesFiltro) (IssuesPagina, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return IssuesPagina{}, err
	}
	out := IssuesPagina{Repo: s.gh.console.Repo(), Itens: []IssueItem{}, Serie: []IssuesDia{}, Pagina: max(f.Pagina, 1), PorPagina: f.PorPag}
	if out.PorPagina < 1 || out.PorPagina > 100 {
		out.PorPagina = 25
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { out.Regras, e = s.regrasDeIssues(ctx, tx); return })
	if err != nil {
		return IssuesPagina{}, err
	}
	s.auditarLeitura(ctx, d, "issues")
	if !s.gh.console.Configurado() {
		return out, nil
	}
	out.Configurado = true
	lista, truncada, em, ok := s.gh.console.Instantaneo(ctx)
	out.Disponivel, out.Truncada = ok, truncada
	if em.IsZero() {
		return out, nil
	}
	out.AtualizadoEm = &em
	out.Resumo, out.Serie = numerosDasIssues(lista, s.Now())
	q := strings.ToLower(strings.TrimSpace(f.Q))
	var passam []IssueItem
	for _, i := range lista {
		it := classificarIssue(i)
		switch {
		case f.Tipo != "" && it.Tipo != f.Tipo,
			f.Origem != "" && it.Origem != f.Origem,
			f.Prioridade != "" && cmp.Or(it.Prioridade, "sem") != f.Prioridade,
			(f.Situacao == "" || f.Situacao == "abertas") && i.Estado != "open",
			f.Situacao != "" && f.Situacao != "abertas" && f.Situacao != "todas" && it.Situacao != f.Situacao,
			q != "" && !strings.Contains(strings.ToLower(i.Titulo+" "+i.Corpo), q) && strings.TrimPrefix(q, "#") != strconv.Itoa(i.Numero):
			continue
		}
		passam = append(passam, it)
	}
	slices.SortStableFunc(passam, func(a, b IssueItem) int {
		if f.Ordem != "recentes" {
			if c := cmp.Compare(pesoPrioridade(a.Prioridade), pesoPrioridade(b.Prioridade)); c != 0 {
				return c
			}
		}
		return cmp.Or(b.CriadaEm.Compare(a.CriadaEm), cmp.Compare(b.Numero, a.Numero))
	})
	out.Total = len(passam)
	ini := (out.Pagina - 1) * out.PorPagina //janela:ok a lista vem da API do GitHub (já em memória), não de uma consulta SQL
	if ini < len(passam) {
		out.Itens = passam[ini:min(ini+out.PorPagina, len(passam))]
	}
	return out, nil
}
