package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail"
)

// Tela que quebra vira e-mail ao dono sem o usuário reportar; e os avisos deixam de repetir a toda hora.

type sentryFalso struct {
	mu       sync.Mutex
	projetos map[string][]map[string]any
	fora     map[string]bool
}

func (f *sentryFalso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	partes := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // api/0/projects/<org>/<projeto>/issues
	if r.Header.Get("Authorization") != "Bearer token-de-teste" || len(partes) != 6 || f.fora[partes[4]] {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	lista := f.projetos[partes[4]]
	if lista == nil {
		lista = []map[string]any{}
	}
	_ = json.NewEncoder(w).Encode(lista)
}

func (f *sentryFalso) mudar(fn func()) { f.mu.Lock(); defer f.mu.Unlock(); fn() }

func problema(id, titulo, culprit string) map[string]any {
	return map[string]any{"shortId": id, "title": titulo, "culprit": culprit, "count": "5", "userCount": 2, "level": "error", "issueCategory": "error",
		"firstSeen": "2026-12-25T12:00:00Z", "lastSeen": "2026-12-25T12:05:00Z", "permalink": "https://sentry.nitrous.test/issues/" + id}
}

// prepararAvisos zera o histórico, deixa só os alertas ligados (sem resumo diário) e fixa as datas informadas; no fim devolve as
// datas como estavam, porque plataforma_config vale para os outros testes.
func prepararAvisos(t *testing.T, h *harness, vps, dominio string) {
	t.Helper()
	ctx := context.Background()
	antes := map[string]string{}
	rows, err := h.db.Sys.Query(ctx, `SELECT chave, valor FROM plataforma_config WHERE chave IN ('vps_vence_em', 'dominio_vence_em')`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		antes[k] = v
	}
	rows.Close()
	t.Cleanup(func() {
		execSys(t, h, `DELETE FROM plataforma_config WHERE chave IN ('vps_vence_em', 'dominio_vence_em') OR chave LIKE 'sentry_falha:%'`)
		for k, v := range antes {
			execSys(t, h, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, $2)`, k, v)
		}
	})
	execSys(t, h, `TRUNCATE plataforma_alertas`)
	execSys(t, h, `DELETE FROM plataforma_config WHERE chave IN ('vps_vence_em', 'dominio_vence_em', 'resumo_ultimo') OR chave LIKE 'sentry_falha:%'`)
	for k, v := range map[string]string{"vps_vence_em": vps, "dominio_vence_em": dominio, "resumo": `{"ativo":false,"hora":8,"alertas":true}`} {
		execSys(t, h, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, $2) ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor`, k, v)
	}
}

// relogio roda a rotina de alertas avançando o relógio do console e devolve os e-mails que saíram nessa rodada.
func relogio(t *testing.T, h *harness, inicio time.Time) (rodar func(avanco time.Duration) []mail.Msg, agora func() time.Time) {
	svc := h.app.Plataforma
	memoria := h.app.Mail.(*mail.Memoria)
	atual := inicio
	svc.Now = func() time.Time { return atual }
	t.Cleanup(func() { svc.Now = time.Now })
	return func(avanco time.Duration) []mail.Msg {
		t.Helper()
		atual = atual.Add(avanco)
		antes := len(memoria.Todas())
		svc.ResetarPassoAlertas()
		if err := svc.Avisar(context.Background()); err != nil {
			t.Fatal(err)
		}
		var novos []mail.Msg
		for _, m := range memoria.Todas()[antes:] {
			if m.Para == emailDono && strings.Contains(m.Corpo, "O console do Nitrous detectou") {
				novos = append(novos, m)
			}
		}
		return novos
	}, func() time.Time { return atual }
}

func comTexto(msgs []mail.Msg, s string) (n int) {
	for _, m := range msgs {
		if strings.Contains(m.Corpo, s) {
			n++
		}
	}
	return n
}

func TestPlataformaProblemaNovoDoSentryAvisaUmaVez(t *testing.T) {
	falso := &sentryFalso{projetos: map[string][]map[string]any{}, fora: map[string]bool{}}
	srv := httptest.NewServer(falso)
	defer srv.Close()
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.Console.SentryURL, c.Console.SentryToken, c.Console.SentryOrg = srv.URL, "token-de-teste", "org"
		c.Console.SentryProj = "nitrous-api, nitrous-web"
	})
	prepararAvisos(t, h, "2030-01-10", "2030-01-10")
	dono := donoComDuasEtapas(t, h)
	rodar, _ := relogio(t, h, time.Now())
	var todos []mail.Msg
	passo := func(avanco time.Duration) []mail.Msg {
		n := rodar(avanco)
		todos = append(todos, n...)
		return n
	}
	passo(0) // o que já havia para avisar (backup não visível etc.) sai antes e não se mistura
	if n := len(passo(6 * time.Minute)); n != 0 {
		t.Fatalf("nada de novo, nenhum e-mail: %d", n)
	}

	tela := problema("NITROUS-WEB-1", "TypeError: cliente maria@nitrous.test CPF 123.456.789-09", "/vendas/vendas/$id?busca=Maria+Silva")
	cron := problema("NITROUS-API-7", "Cron failure: backup-base", "")
	ruido := problema("NITROUS-WEB-8", "ResizeObserver loop limit exceeded", "")
	aviso := problema("NITROUS-API-9", "certificado vencido", "")
	aviso["level"] = "warning"
	falso.mudar(func() {
		falso.projetos["nitrous-web"] = []map[string]any{tela, ruido}
		falso.projetos["nitrous-api"] = []map[string]any{problema("NITROUS-API-1", "*errors.errorString: POST /v1/x", "POST /v1/x"), cron, aviso}
	})
	novos := passo(6 * time.Minute)
	if len(novos) != 1 {
		t.Fatalf("os problemas novos saem num e-mail só, em até 10 minutos: %d", len(novos))
	}
	corpo := novos[0].Corpo
	for _, quer := range []string{"Tela com erro: /vendas/vendas/$id (NITROUS-WEB-1)", "Erro no servidor: POST /v1/x (NITROUS-API-1)",
		"2 pessoas afetadas, 5 ocorrências", "https://sentry.nitrous.test/issues/NITROUS-WEB-1", "Para parar:"} {
		if !strings.Contains(corpo, quer) {
			t.Errorf("falta %q no e-mail:\n%s", quer, corpo)
		}
	}
	for _, fora := range []string{"maria@nitrous.test", "123.456.789-09", "Maria", "NITROUS-API-7", "NITROUS-WEB-8", "NITROUS-API-9"} {
		if strings.Contains(corpo+novos[0].Assunto, fora) {
			t.Errorf("%q não podia sair:\n%s", fora, corpo)
		}
	}
	var guardado string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT titulo FROM plataforma_alertas WHERE chave = 'erros|sentry:NITROUS-WEB-1'`).Scan(&guardado); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(guardado, "maria") || strings.Contains(guardado, "Maria") {
		t.Fatalf("título guardado com dado pessoal: %q", guardado)
	}
	passo(6 * time.Minute)
	passo(time.Hour)
	if n := comTexto(todos, "NITROUS-WEB-1)"); n != 1 {
		t.Fatalf("o mesmo problema sai uma vez só: %d", n)
	}

	// um projeto fora do ar não esconde o outro, e o problema dele não conta como resolvido
	falso.mudar(func() {
		falso.fora["nitrous-api"] = true
		falso.projetos["nitrous-web"] = []map[string]any{tela, problema("NITROUS-WEB-2", "RangeError", "/estoque/compras")}
	})
	if n := passo(6 * time.Minute); len(n) != 1 || comTexto(n, "NITROUS-WEB-2)") != 1 {
		t.Fatalf("o projeto que responde continua avisando: %+v", n)
	}
	var est struct {
		Sentry struct {
			Disponivel bool
			Problemas  []struct{ Codigo string }
		}
	}
	dono.do("GET", "/v1/plataforma/erros", nil).JSON(&est)
	var codigos []string
	for _, p := range est.Sentry.Problemas {
		codigos = append(codigos, p.Codigo)
	}
	if est.Sentry.Disponivel || !slices.Contains(codigos, "NITROUS-WEB-2") || !slices.Contains(codigos, "NITROUS-API-1") {
		t.Fatalf("a tela junta os projetos e guarda o último resultado do que falhou: %+v", est.Sentry)
	}
	const semLeitura = "A leitura de erros parou"
	for range 4 { // 24 minutos sem ler: ainda não
		passo(6 * time.Minute)
	}
	if n := comTexto(todos, semLeitura); n != 0 {
		t.Fatalf("antes de 30 minutos não avisa: %d", n)
	}
	// um reinício ou uma publicação no meio não zera os 30 minutos: o começo da falha está no banco
	h.app.Plataforma.EsquecerLeituraSentry()
	for range 2 {
		passo(6 * time.Minute)
	}
	if n := comTexto(todos, semLeitura); n != 1 {
		t.Fatalf("passados 30 minutos avisa uma vez, sem repetir a cada rodada: %d", n)
	}
	if comTexto(todos, "nitrous-api (HTTP 500)") != 1 {
		t.Fatal("o aviso diz qual projeto não responde e por quê")
	}
	falso.mudar(func() { falso.fora["nitrous-api"] = false })
	passo(6 * time.Minute)
	if n := comTexto(todos, "NITROUS-API-1)"); n != 1 {
		t.Fatalf("a volta do projeto não repete o aviso: %d", n)
	}
	var comecoGuardado string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT valor FROM plataforma_config WHERE chave = 'sentry_falha:nitrous-api'`).Scan(&comecoGuardado); err != nil || comecoGuardado != "" {
		t.Fatalf("a volta apaga o começo da falha: %q %v", comecoGuardado, err)
	}
	var leituraVoltou bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT resolvido_em IS NOT NULL FROM plataforma_alertas WHERE chave = 'erros|sentry-leitura'`).Scan(&leituraVoltou); err != nil || !leituraVoltou {
		t.Fatalf("o alerta da leitura some quando ela volta: %v %v", leituraVoltou, err)
	}

	// resolvido no Sentry e voltou: avisa de novo
	falso.mudar(func() { falso.projetos["nitrous-web"] = nil })
	passo(6 * time.Minute)
	var resolvido bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT resolvido_em IS NOT NULL FROM plataforma_alertas WHERE chave = 'erros|sentry:NITROUS-WEB-1'`).Scan(&resolvido); err != nil || !resolvido {
		t.Fatalf("o alerta se resolve quando o Sentry resolve: %v %v", resolvido, err)
	}
	falso.mudar(func() { falso.projetos["nitrous-web"] = []map[string]any{tela} })
	passo(6 * time.Minute)
	if n := comTexto(todos, "NITROUS-WEB-1)"); n != 2 {
		t.Fatalf("voltou depois de resolvido: %d", n)
	}

	// uma leva de problemas vira um e-mail só, com contagem
	falso.mudar(func() {
		lista := []map[string]any{tela}
		for i := 10; i < 22; i++ {
			lista = append(lista, problema(fmt.Sprintf("NITROUS-WEB-%d", i), "TypeError", "/itens/produtos"))
		}
		falso.projetos["nitrous-web"] = lista
	})
	leva := passo(6 * time.Minute)
	if len(leva) != 1 {
		t.Fatalf("a leva sai num e-mail só: %d", len(leva))
	}
	if leva[0].Assunto != "Alerta do Nitrous: 12 problemas novos no Sentry" || !strings.Contains(leva[0].Corpo, "E mais 7 problemas novos no Sentry") ||
		strings.Count(leva[0].Corpo, "Tela com erro:") != 5 {
		t.Fatalf("resumo da leva: %q\n%s", leva[0].Assunto, leva[0].Corpo)
	}
	if n := passo(6 * time.Minute); len(n) != 0 {
		t.Fatalf("a leva não repete: %+v", n)
	}

	// com muitos problemas abertos, a visão geral e o resumo do dia mostram a contagem, nunca um alerta por problema
	falso.mudar(func() {
		lista := []map[string]any{}
		for i := range 30 {
			lista = append(lista, problema(fmt.Sprintf("NITROUS-WEB-%d", 100+i), "TypeError", "/itens/produtos"))
		}
		falso.projetos["nitrous-web"], falso.projetos["nitrous-api"] = lista, nil
	})
	if n := passo(6 * time.Minute); len(n) != 1 || n[0].Assunto != "Alerta do Nitrous: 30 problemas novos no Sentry" {
		t.Fatalf("o e-mail de alerta continua: %+v", n)
	}
	var visao struct {
		Alertas []struct{ Nivel, Area, Titulo string }
	}
	dono.do("GET", "/v1/plataforma/visao-geral", nil).JSON(&visao)
	var daArea []string
	for _, a := range visao.Alertas {
		if a.Area == "erros" {
			daArea = append(daArea, a.Nivel+" "+a.Titulo)
		}
	}
	if !slices.Equal(daArea, []string{"info 30 problemas abertos no Sentry"}) {
		t.Fatalf("visão geral: %q", daArea)
	}
	memoria := h.app.Mail.(*mail.Memoria)
	expect(t, dono.do("POST", "/v1/plataforma/resumo/envio", map[string]any{"motivo": "conferir o texto"}), 200)
	resumo := memoria.Todas()[len(memoria.Todas())-1].Corpo
	if strings.Contains(resumo, "Tela com erro") || !strings.Contains(resumo, "Erros abertos no Sentry: 30") || strings.Count(resumo, "no Sentry") != 2 {
		t.Fatalf("resumo do dia:\n%s", resumo)
	}
}

func TestPlataformaAvisoDeDataNoMaximoUmPorDiaEPara(t *testing.T) {
	h := setupConsole(t)
	// relógio fixo: o vencimento é 01/03/2027 às 23:59 de Brasília
	prepararAvisos(t, h, "2027-03-01", "")
	donoComDuasEtapas(t, h)
	rodar, agora := relogio(t, h, time.Date(2027, 2, 25, 12, 0, 0, 0, br.Local()))
	type envio struct {
		em    time.Time
		corpo string
	}
	var envios []envio
	coletar := func(avanco time.Duration) {
		t.Helper()
		for _, m := range rodar(avanco) {
			if strings.Contains(m.Corpo, "Domínio") {
				t.Fatalf("data vazia não gera e-mail: %s", m.Corpo)
			}
			if strings.Contains(m.Corpo, "VPS (hospedagem)") {
				envios = append(envios, envio{agora(), m.Corpo})
			}
		}
	}
	coletar(0)
	// até uma semana depois do último aviso: passa do intervalo de 7 dias e prova o silêncio
	for agora().Before(time.Date(2027, 3, 17, 0, 0, 0, 0, br.Local())) {
		coletar(12 * time.Hour)
	}
	if len(envios) < 3 || len(envios) > 8 {
		t.Fatalf("envios da VPS em 3 semanas: %d", len(envios))
	}
	for i := 1; i < len(envios); i++ {
		if d := envios[i].em.Sub(envios[i-1].em); d < 24*time.Hour {
			t.Errorf("dois e-mails da mesma data em %v (%v)", d, envios[i].em)
		}
	}
	ultimo := envios[len(envios)-1]
	fim := time.Date(2027, 3, 8, 23, 59, 0, 0, br.Local())
	if ultimo.em.Before(fim) || ultimo.em.After(fim.Add(24*time.Hour)) || !strings.Contains(ultimo.corpo, "Confirme a data no console: este é o último aviso.") {
		t.Fatalf("o último sai passados 7 dias do vencimento e pede a conferência: %v\n%s", ultimo.em, ultimo.corpo)
	}
	for _, e := range envios[:len(envios)-1] {
		if strings.Contains(e.corpo, "último aviso") {
			t.Errorf("só o último se despede: %v", e.em)
		}
	}
	if !strings.Contains(envios[0].corpo, "«Informar datas»") {
		t.Errorf("o e-mail diz onde a data é editada:\n%s", envios[0].corpo)
	}
}

// Resolvido e voltou entre duas leituras (o console nunca o viu sumir): o Sentry marca «regressed» e o aviso sai de novo.
// E o primeiro erro de um tipo chega em até 5 minutos, mesmo com a tela do console tendo lido o Sentry há pouco.
func TestPlataformaRegressaoEErroNovoEmAteCincoMinutos(t *testing.T) {
	falso := &sentryFalso{projetos: map[string][]map[string]any{}, fora: map[string]bool{}}
	srv := httptest.NewServer(falso)
	defer srv.Close()
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.Console.SentryURL, c.Console.SentryToken, c.Console.SentryOrg, c.Console.SentryProj = srv.URL, "token-de-teste", "org", "nitrous-web"
	})
	prepararAvisos(t, h, "2030-01-10", "2030-01-10")
	dono := donoComDuasEtapas(t, h)
	rodar, agora := relogio(t, h, time.Now())
	rodar(0)

	// sem zerar o passo da rotina: o que vale é o relógio, como em produção
	svc, memoria := h.app.Plataforma, h.app.Mail.(*mail.Memoria)
	inicio := agora()
	em := inicio
	svc.Now = func() time.Time { return em }
	emails := func() (n int) {
		for _, m := range memoria.Todas() {
			if m.Para == emailDono && strings.Contains(m.Corpo, "NITROUS-WEB-1)") {
				n++
			}
		}
		return n
	}
	avisar := func() {
		t.Helper()
		if err := svc.Avisar(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	em = inicio.Add(3 * time.Minute)
	expect(t, dono.do("GET", "/v1/plataforma/erros", nil), 200) // a tela lê (vazio) e deixa em cache
	falso.mudar(func() {
		falso.projetos["nitrous-web"] = []map[string]any{problema("NITROUS-WEB-1", "TypeError", "/itens/produtos")}
	})
	for m := 3; m <= 5; m++ { // o relógio do console chama a cada minuto
		em = inicio.Add(time.Duration(m) * time.Minute)
		avisar()
	}
	if n := emails(); n != 1 {
		t.Fatalf("erro novo em até 5 minutos: %d", n)
	}

	situacao := func(substatus string) {
		falso.mudar(func() {
			p := problema("NITROUS-WEB-1", "TypeError", "/itens/produtos")
			p["substatus"] = substatus
			falso.projetos["nitrous-web"] = []map[string]any{p}
		})
	}
	rodada := func() {
		em = em.Add(5 * time.Minute)
		avisar()
	}
	situacao("regressed")
	rodada()
	rodada()
	if n := emails(); n != 2 {
		t.Fatalf("a regressão avisa uma vez: %d", n)
	}
	if !strings.Contains(memoria.Todas()[len(memoria.Todas())-1].Corpo, "voltou a acontecer depois de resolvido") {
		t.Fatal("o e-mail diz que é uma regressão")
	}
	situacao("ongoing")
	rodada()
	if n := emails(); n != 2 {
		t.Fatalf("deixar de ser regressão não avisa: %d", n)
	}
	situacao("regressed")
	rodada()
	if n := emails(); n != 3 {
		t.Fatalf("a regressão seguinte avisa de novo: %d", n)
	}
}
