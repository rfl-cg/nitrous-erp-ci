package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail"
)

func revFalso(n int) (*sentryFalso, *httptest.Server) {
	lista := []map[string]any{}
	for i := 1; i <= n; i++ {
		lista = append(lista, problema(fmt.Sprintf("NITROUS-WEB-%d", i), "TypeError", "/itens/produtos"))
	}
	f := &sentryFalso{projetos: map[string][]map[string]any{"nitrous-web": lista}, fora: map[string]bool{}}
	return f, httptest.NewServer(f)
}

func TestRev62aInundaVisaoGeralEResumoDiario(t *testing.T) {
	_, srv := revFalso(30)
	defer srv.Close()
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.Console.SentryURL, c.Console.SentryToken, c.Console.SentryOrg, c.Console.SentryProj = srv.URL, "token-de-teste", "org", "nitrous-web"
	})
	prepararAvisos(t, h, "2030-01-10", "2030-01-10")
	dono := donoComDuasEtapas(t, h)
	var v struct {
		Semaforo string
		Resumo   string
		Alertas  []struct{ Nivel, Titulo string }
	}
	dono.do("GET", "/v1/plataforma/visao-geral", nil).JSON(&v)
	n := 0
	for _, a := range v.Alertas {
		if strings.HasPrefix(a.Titulo, "Tela com erro") {
			n++
		}
	}
	t.Logf("visao geral: semaforo=%s alertas=%d dos quais problemas=%d resumo=%q", v.Semaforo, len(v.Alertas), n, v.Resumo)
	execSys(t, h, `UPDATE plataforma_config SET valor = '{"ativo":true,"hora":0,"alertas":true}' WHERE chave = 'resumo'`)
	t.Cleanup(func() { execSys(t, h, `DELETE FROM plataforma_config WHERE chave = 'resumo_ultimo'`) })
	svc, mem := h.app.Plataforma, h.app.Mail.(*mail.Memoria)
	svc.ResetarPassoAlertas()
	if err := svc.Avisar(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, m := range mem.Todas() {
		if strings.HasPrefix(m.Assunto, "Resumo diário") {
			linhas := strings.Count(m.Corpo, "Tela com erro")
			t.Logf("resumo diario: %d linhas de problema", linhas)
			if linhas > 5 {
				t.Errorf("DEFEITO: resumo diário lista %d problemas, um por linha", linhas)
			}
		}
	}
	if n > 5 {
		t.Errorf("DEFEITO: visão geral lista %d alertas de problema", n)
	}
}

func TestRev62aFalhaDeEmailEDuasInstancias(t *testing.T) {
	_, srv := revFalso(1)
	defer srv.Close()
	var cfg config.Config
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.Console.SentryURL, c.Console.SentryToken, c.Console.SentryOrg, c.Console.SentryProj = srv.URL, "token-de-teste", "org", "nitrous-web"
		cfg = *c
	})
	prepararAvisos(t, h, "2030-01-10", "2030-01-10")
	donoComDuasEtapas(t, h)
	svc, mem := h.app.Plataforma, h.app.Mail.(*mail.Memoria)
	conta := func() (n int) {
		for _, m := range mem.Todas() {
			if m.Para == emailDono && strings.Contains(m.Corpo, "NITROUS-WEB-1)") {
				n++
			}
		}
		return n
	}
	rodar := func(s *plataforma.Service) {
		s.ResetarPassoAlertas()
		if err := s.Avisar(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	mem.Erro = errors.New("smtp fora")
	rodar(svc)
	var linhas int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_alertas`).Scan(&linhas); err != nil || linhas != 0 {
		t.Fatalf("falha de e-mail marcou como enviado: %d %v", linhas, err)
	}
	mem.Erro = nil
	// segunda instância (mesmo banco) rodando enquanto a primeira envia
	outra := plataforma.NewService(h.app.Plataforma.DBRev(), cfg, mem, nil, "rev")
	var dentro atomic.Bool
	mem.AoEnviar = func(_ context.Context, m mail.Msg) {
		if strings.Contains(m.Corpo, "NITROUS-WEB-1)") && dentro.CompareAndSwap(false, true) {
			rodar(outra)
		}
	}
	t.Cleanup(func() { mem.AoEnviar = nil })
	rodar(svc)
	t.Logf("duas instâncias concorrentes: %d e-mails do mesmo problema", conta())
	if conta() != 1 {
		t.Errorf("DEFEITO (só com 2 instâncias): %d e-mails", conta())
	}
}

func TestRev62aDataJaVencidaSemHistoricoUmSoAviso(t *testing.T) {
	h := setupConsole(t)
	prepararAvisos(t, h, "2026-12-16", "")
	donoComDuasEtapas(t, h)
	rodar, _ := relogio(t, h, time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC))
	n := comTexto(rodar(0), "VPS (hospedagem)")
	for range 80 {
		n += comTexto(rodar(12*time.Hour), "VPS (hospedagem)")
	}
	if n != 1 {
		t.Errorf("esperava 1 aviso em 40 dias, vieram %d", n)
	}
}
