package observ

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

type ConfigWebObservabilidade struct {
	DSN                string  `json:"dsn"`
	Environment        string  `json:"environment"`
	Release            string  `json:"release"`
	TracesSampleRate   float64 `json:"traces_sample_rate"`
	ReplaysOnErrorRate float64 `json:"replays_on_error_sample_rate"`
}

var dsnWeb = regexp.MustCompile(`^https://[a-zA-Z0-9]+@[a-zA-Z0-9.-]+(:[0-9]+)?(/[a-zA-Z0-9_.-]+)*/[0-9]+$`)

func ConfigurarWeb(ambiente string) ConfigWebObservabilidade {
	dsn := strings.TrimSpace(os.Getenv("NITROUS_SENTRY_WEB_DSN"))
	if !dsnWeb.MatchString(dsn) {
		dsn = ""
	}
	// Mesma release da API: sem variável, usa o SHA da imagem, o mesmo nome dos source maps enviados no deploy.
	return ConfigWebObservabilidade{
		DSN: dsn, Environment: Ambiente(ambiente), Release: Release(),
		TracesSampleRate:   taxaWeb("NITROUS_SENTRY_WEB_TRACES_SAMPLE_RATE", 0),
		ReplaysOnErrorRate: taxaWeb("NITROUS_SENTRY_WEB_REPLAYS_ON_ERROR_SAMPLE_RATE", 0.1),
	}
}

func taxaWeb(nome string, padrao float64) float64 {
	valor := strings.TrimSpace(os.Getenv(nome))
	if valor == "" {
		return padrao
	}
	taxa, err := strconv.ParseFloat(valor, 64)
	if err != nil || math.IsNaN(taxa) || taxa < 0 || taxa > 1 {
		return 0
	}
	return taxa
}

func (c ConfigWebObservabilidade) OrigemIngestao() string {
	if !dsnWeb.MatchString(c.DSN) {
		return ""
	}
	u, err := url.Parse(c.DSN)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// URLRelatorioCSP devolve o endpoint de relatórios de violação de CSP do Sentry, derivado da DSN pública do navegador
// (https://CHAVE@HOST/PROJETO vira https://HOST/api/PROJETO/security/?sentry_key=CHAVE&sentry_environment=...&sentry_release=...).
// Vazio quando não há DSN web válida: sem Sentry configurado, a CSP não leva relatório.
func (c ConfigWebObservabilidade) URLRelatorioCSP() string {
	if !dsnWeb.MatchString(c.DSN) {
		return ""
	}
	u, err := url.Parse(c.DSN)
	if err != nil || u.User == nil {
		return ""
	}
	segmentos := strings.Split(strings.Trim(u.Path, "/"), "/")
	projeto := segmentos[len(segmentos)-1]
	prefixo := strings.Join(segmentos[:len(segmentos)-1], "/")
	if prefixo != "" {
		prefixo = "/" + prefixo
	}
	q := url.Values{}
	q.Set("sentry_key", u.User.Username())
	if c.Environment != "" {
		q.Set("sentry_environment", c.Environment)
	}
	if c.Release != "" {
		q.Set("sentry_release", c.Release)
	}
	return u.Scheme + "://" + u.Host + prefixo + "/api/" + projeto + "/security/?" + q.Encode()
}

func (c ConfigWebObservabilidade) Registrar(api huma.API) {
	type saida struct {
		CacheControl string `header:"Cache-Control"`
		Body         ConfigWebObservabilidade
	}
	huma.Register(api, huma.Operation{
		OperationID: "config-observabilidade-web", Method: http.MethodGet,
		Path: "/publico/observabilidade", Summary: "Configuração pública de observabilidade do navegador",
		Tags: []string{"Observabilidade"},
	}, func(_ context.Context, _ *struct{}) (*saida, error) {
		return &saida{CacheControl: "no-store", Body: c}, nil
	})
}
