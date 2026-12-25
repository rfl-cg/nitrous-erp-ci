package plataforma

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
)

type revDo func(*http.Request) (*http.Response, error)

func (f revDo) Do(r *http.Request) (*http.Response, error) { return f(r) }

func revResp(status int, corpo, link string) (*http.Response, error) {
	h := http.Header{}
	if link != "" {
		h.Set("Link", link)
	}
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(corpo))}, nil
}

func revSvc(do revDo, agora *time.Time) *Service {
	return &Service{cfg: config.Console{SentryURL: "https://sentry.nitrous.test", SentryToken: "seg", SentryOrg: "o", SentryProj: "nitrous-web"},
		httpCli: do, Now: func() time.Time { return *agora }}
}

func TestRev62aFalhasDeLeituraAvisam(t *testing.T) {
	for nome, do := range map[string]revDo{
		"401":       func(*http.Request) (*http.Response, error) { return revResp(401, `{}`, "") },
		"429":       func(*http.Request) (*http.Response, error) { return revResp(429, `{}`, "") },
		"302":       func(*http.Request) (*http.Response, error) { return revResp(302, ``, "") },
		"timeout":   func(*http.Request) (*http.Response, error) { return nil, context.DeadlineExceeded },
		"json ruim": func(*http.Request) (*http.Response, error) { return revResp(200, `<html>`, "") },
		"objeto":    func(*http.Request) (*http.Response, error) { return revResp(200, `{"detail":"x"}`, "") },
		"rede":      func(*http.Request) (*http.Response, error) { return nil, errors.New("sem rota") },
	} {
		agora := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
		s := revSvc(do, &agora)
		if e := s.sentryProblemas(context.Background()); len(e.avisos) != 0 || e.Disponivel {
			t.Errorf("%s: cedo demais %+v", nome, e.avisos)
		}
		agora = agora.Add(31 * time.Minute)
		e := s.sentryProblemas(context.Background())
		if len(e.avisos) != 1 || e.avisos[0].Titulo != tituloLeituraParada || strings.Contains(e.avisos[0].Detalhe, "seg ") {
			t.Errorf("%s: %+v", nome, e.avisos)
		} else {
			t.Logf("%s: %s", nome, e.avisos[0].Detalhe)
		}
	}
}

func TestRev62aPaginacao(t *testing.T) {
	agora := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	pedidos := 0
	s := revSvc(func(r *http.Request) (*http.Response, error) {
		pedidos++
		return revResp(200, `[{"shortId":"N-1","level":"error","count":"1","firstSeen":null}]`,
			`<https://outro.example/x>; rel="previous"; results="false"; cursor="0:0:1", <https://outro.example/x>; rel="next"; results="true"; cursor="0:100:0"`)
	}, &agora)
	e := s.sentryProblemas(context.Background())
	if pedidos != 5 || e.completo || !e.Disponivel || e.total != 5 {
		t.Errorf("pedidos=%d completo=%v disp=%v total=%d", pedidos, e.completo, e.Disponivel, e.total)
	}
}

// O que a web manda hoje: culprit = modelo da rota, sem mensagem.
func TestRev62aRuidoDaWeb(t *testing.T) {
	for nome, i := range map[string]issueSentry{
		"Failed to fetch sem mensagem": {ShortID: "W-1", Title: "TypeError", Culprit: "/vendas", Level: "error", IssueCategory: "error"},
		"extensão com culprit=rota":    {ShortID: "W-2", Title: "Error", Culprit: "/login", Level: "error", IssueCategory: "error"},
		"relatório de CSP":             {ShortID: "W-3", Title: "Blocked 'connect' from 'ads.example'", Culprit: "connect-src 'self'", Level: "error", IssueCategory: "error"},
	} {
		if avisavel(i) {
			t.Errorf("LACUNA: %s gera e-mail", nome)
		}
	}
}
