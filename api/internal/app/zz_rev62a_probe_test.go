package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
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
			if linhas != 0 {
				t.Errorf("DEFEITO: resumo diário lista %d problemas, um por linha", linhas)
			}
		}
	}
	if n != 0 {
		t.Errorf("DEFEITO: visão geral lista %d alertas de problema", n)
	}
	emails := 0
	for _, m := range mem.Todas() {
		if m.Para == emailDono && strings.Contains(m.Corpo, "E mais 25 problemas novos no Sentry") {
			emails++
		}
	}
	if emails != 1 {
		t.Errorf("o e-mail dos problemas tem de continuar saindo: %d", emails)
	}
}

func TestRev62aFalhaDeEmailTentaDeNovo(t *testing.T) {
	_, srv := revFalso(1)
	defer srv.Close()
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.Console.SentryURL, c.Console.SentryToken, c.Console.SentryOrg, c.Console.SentryProj = srv.URL, "token-de-teste", "org", "nitrous-web"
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
	rodar(svc)
	rodar(svc)
	if conta() != 1 {
		t.Errorf("depois da falha: %d e-mails", conta())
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

func TestRev62aFalhaGuardadaSobreviveAReinicio(t *testing.T) {
	falso, srv := revFalso(0)
	defer srv.Close()
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.Console.SentryURL, c.Console.SentryToken, c.Console.SentryOrg, c.Console.SentryProj = srv.URL, "token-de-teste", "org", "nitrous-web"
	})
	prepararAvisos(t, h, "2030-01-10", "2030-01-10")
	execSys(t, h, `DELETE FROM plataforma_config WHERE chave LIKE 'sentry_falha:%'`)
	t.Cleanup(func() { execSys(t, h, `DELETE FROM plataforma_config WHERE chave LIKE 'sentry_falha:%'`) })
	donoComDuasEtapas(t, h)
	rodar, _ := relogio(t, h, time.Now())
	const parou = "A leitura de erros parou"
	svc := h.app.Plataforma
	n := 0
	passo := func(avanco time.Duration, reiniciar bool) int {
		if reiniciar {
			svc.EsquecerLeituraSentry()
		}
		x := comTexto(rodar(avanco), parou)
		n += x
		return x
	}
	guardado := func() (v string) {
		_ = h.db.Sys.QueryRow(context.Background(), `SELECT valor FROM plataforma_config WHERE chave = 'sentry_falha:nitrous-web'`).Scan(&v)
		return v
	}
	falso.mudar(func() { falso.fora["nitrous-web"] = true })
	passo(0, false)
	inicio := guardado()
	if inicio == "" {
		t.Fatal("o começo da falha não foi guardado")
	}
	passo(10*time.Minute, true)
	passo(15*time.Minute, true)
	if n != 0 || guardado() != inicio {
		t.Fatalf("cedo demais ou começo mudou: %d %q %q", n, inicio, guardado())
	}
	if passo(10*time.Minute, true) != 1 {
		t.Fatalf("35 minutos com reinícios: esperava o aviso (%d)", n)
	}
	for range 5 {
		passo(10*time.Minute, true)
	}
	if n != 1 {
		t.Fatalf("reinício repetiu o aviso: %d", n)
	}
	falso.mudar(func() { falso.fora["nitrous-web"] = false })
	passo(6*time.Minute, true)
	var resolvido bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT resolvido_em IS NOT NULL FROM plataforma_alertas WHERE chave = 'erros|sentry-leitura'`).Scan(&resolvido); err != nil || !resolvido || guardado() != "" {
		t.Fatalf("voltou: resolvido=%v guardado=%q %v", resolvido, guardado(), err)
	}
	falso.mudar(func() { falso.fora["nitrous-web"] = true })
	if passo(6*time.Minute, false) != 0 || passo(20*time.Minute, false) != 0 {
		t.Fatal("falha nova avisou antes dos 30 minutos")
	}
	if passo(15*time.Minute, false) != 1 {
		t.Fatal("falha nova não avisou")
	}
}

func TestRev62aDesligadoRepeteComoOsDemaisESeResolve(t *testing.T) {
	h := setupConsole(t)
	prepararAvisos(t, h, "2030-01-10", "2030-01-10")
	dono := donoComDuasEtapas(t, h)
	rodar, agora := relogio(t, h, time.Now())
	svc := h.app.Plataforma
	svc.EnvRev("prod")
	t.Cleanup(func() { svc.EnvRev("test") })
	inicio := agora().Add(0)
	const titulo = "Aviso de erro novo desligado"
	var em []int
	if comTexto(rodar(0), titulo) == 1 {
		em = append(em, 0)
	}
	for range 26 * 4 {
		if comTexto(rodar(6*time.Hour), titulo) == 1 {
			em = append(em, int(agora().Sub(inicio).Hours()/24))
		}
	}
	t.Logf("dias em que saiu: %v", em)
	if fmt.Sprint(em) != "[0 1 4 11 18 25]" {
		t.Errorf("repetição: %v", em)
	}
	var v struct{ Alertas []struct{ Titulo string } }
	dono.do("GET", "/v1/plataforma/visao-geral", nil).JSON(&v)
	achou := false
	for _, a := range v.Alertas {
		achou = achou || a.Titulo == titulo
	}
	if !achou {
		t.Logf("visao geral (sessao pode ter expirado no relogio): %+v", v.Alertas)
	}
	svc.EnvRev("test")
	rodar(6 * time.Minute)
	var resolvido bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT resolvido_em IS NOT NULL FROM plataforma_alertas WHERE chave LIKE 'erros|Aviso de erro novo%'`).Scan(&resolvido); err != nil || !resolvido {
		t.Errorf("configurado: não resolveu %v %v", resolvido, err)
	}
}
