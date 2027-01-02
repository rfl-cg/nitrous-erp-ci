package plataforma

// Quando um alerta sai de novo, o ruído do Sentry e a cópia do backup atrasada. Sem banco e sem rede.

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
)

// enviosEm roda a regra a cada 5 minutos por n dias e devolve, em horas desde o começo, quando o alerta aberto e igual saiu.
func enviosEm(a Alerta, dias int) []int {
	inicio := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	var r *registroAlerta
	var out []int
	for agora := inicio; agora.Before(inicio.Add(time.Duration(dias) * dia)); agora = agora.Add(5 * time.Minute) {
		if !deveEnviar(a, r, agora) {
			continue
		}
		out = append(out, int(agora.Sub(inicio).Hours()))
		if r == nil {
			r = &registroAlerta{nivel: a.Nivel, primeiro: agora}
		}
		r.ultimo = agora
	}
	return out
}

func TestReenvioComIntervalosCrescentes(t *testing.T) {
	comum := Alerta{Nivel: "atencao", Area: "banco", Titulo: tituloSemCopia}
	if got, quer := enviosEm(comum, 26), []int{0, 24, 96, 264, 432, 600}; !reflect.DeepEqual(got, quer) { // 0, 1 dia, +3, depois de 7 em 7
		t.Fatalf("alerta comum: %v, quer %v", got, quer)
	}
	fora := Alerta{Nivel: "critico", Area: "erros", Titulo: tituloErros5xx}
	if got, quer := enviosEm(fora, 13), []int{0, 6, 12, 18, 24, 48, 120, 288}; !reflect.DeepEqual(got, quer) { // 6 h só no primeiro dia
		t.Fatalf("queda: %v, quer %v", got, quer)
	}
	problema := Alerta{Nivel: "atencao", Area: "erros", Titulo: "Tela com erro (N-1)", codigo: "N-1"}
	if got, quer := enviosEm(problema, 40), []int{0}; !reflect.DeepEqual(got, quer) {
		t.Fatalf("problema do Sentry sai uma vez: %v", got)
	}
}

func TestReenvioNaHoraQuandoPioraOuVolta(t *testing.T) {
	agora := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	a := Alerta{Nivel: "critico", Area: "banco", Titulo: "qualquer"}
	r := &registroAlerta{nivel: "atencao", primeiro: agora.Add(-time.Hour), ultimo: agora.Add(-time.Minute)}
	if !deveEnviar(a, r, agora) {
		t.Fatal("piorou: sai na hora")
	}
	r.nivel = "critico"
	if deveEnviar(a, r, agora) {
		t.Fatal("igual e recente: não sai")
	}
	a.Nivel = "atencao"
	if deveEnviar(a, r, agora) {
		t.Fatal("melhorou: não sai")
	}
	r.resolvido = true
	if !deveEnviar(a, r, agora) || !deveEnviar(Alerta{Nivel: "atencao", codigo: "N-1"}, r, agora) {
		t.Fatal("voltou depois de resolvido: sai na hora")
	}
}

func TestRegressaoAvisaUmaVezCada(t *testing.T) {
	agora := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	r := &registroAlerta{nivel: "atencao", primeiro: agora, ultimo: agora}
	voltou := Alerta{Nivel: "atencao", codigo: "N-1", regrediu: true}
	if !deveEnviar(voltou, r, agora) {
		t.Fatal("regressão que não vimos resolver: avisa")
	}
	r.regredido = true
	if deveEnviar(voltou, r, agora.Add(30*dia)) {
		t.Fatal("a mesma regressão não repete")
	}
}

// Os alertas de serviço fora do ar precisam continuar sendo reconhecidos quando alguém mexer num título.
func TestAlertasDeQuedaSaoReconhecidos(t *testing.T) {
	s := &Service{Now: time.Now}
	velha := time.Now().Add(-48 * time.Hour)
	var todos []Alerta
	todos = append(todos, Erros{TaxaErro: 5}.alertas()...)
	todos = append(todos, s.alertasVPS(VPS{Agora: AmostraVPS{Disponivel: true, DiscoUsado: 99, DiscoTotal: 100}, Conteineres: []Conteiner{{Nome: "api", Saudavel: "critico"}}})...)
	todos = append(todos, s.alertasBanco(Banco{Backup: BackupStatus{Configurado: true, CopiaExterna: CopiaExterna{Configurada: true, UltimoOk: &velha}}})...)
	idade := 40
	todos = append(todos, s.alertasBanco(Banco{Backup: BackupStatus{Configurado: true, Ultimo: &ArquivoBackup{}, IdadeHoras: &idade, Atrasado: true, CopiaExterna: CopiaExterna{Configurada: true, UltimoOk: &velha}}})...)
	if len(todos) != 7 {
		t.Fatalf("alertas de queda: %+v", todos)
	}
	for _, a := range todos {
		if !queda(a) {
			t.Errorf("%q deveria insistir no primeiro dia", a.Titulo)
		}
	}
	if queda(Alerta{Titulo: tituloSemCopia}) {
		t.Error("cópia não configurada não é queda")
	}
}

func TestCopiaDoBackupAtrasada(t *testing.T) {
	agora := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		nome, status, quer string
	}{
		{"em dia", `{"copia_externa":{"configurada":true,"ultimo_ok":"2026-12-24T11:00:00Z"}}`, ""},
		{"27 h sem cópia", `{"copia_externa":{"configurada":true,"ultimo_ok":"2026-12-24T09:00:00Z"}}`, tituloCopiaAtrasada},
		{"configurada sem nenhuma cópia", `{"copia_externa":{"configurada":true}}`, tituloCopiaAtrasada},
		{"não configurada", `{}`, tituloSemCopia},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte(c.status), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "nitrous-teste.dump"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		s := &Service{cfg: config.Console{BackupDir: dir}, Now: func() time.Time { return agora }}
		b := s.backups()
		b.IdadeHoras, b.Atrasado = new(int), false // o dump acabou de ser criado; o que se confere aqui é a cópia
		var got string
		for _, a := range s.alertasBanco(Banco{Backup: b}) {
			got += a.Titulo
			if a.Titulo == tituloCopiaAtrasada && a.Nivel != "critico" {
				t.Errorf("%s: nível %s", c.nome, a.Nivel)
			}
		}
		if got != c.quer {
			t.Errorf("%s: %q, quer %q", c.nome, got, c.quer)
		}
	}
}

// O arquivo de ruído vai no binário e é o mesmo do scripts/sentry-issues.sh: regra que o Go não compila derruba a subida.
func TestRuidoDoSentry(t *testing.T) {
	if len(regrasRuido) < 5 {
		t.Fatalf("regras: %d", len(regrasRuido))
	}
	for i, r := range regrasRuido {
		if r.titulo == nil && r.culprit == nil && r.mensagem == nil {
			t.Errorf("regra %d sem critério", i)
		}
	}
	erro := func(titulo, culprit, valor string) issueSentry {
		i := issueSentry{ShortID: "N-1", Title: titulo, Culprit: culprit, Level: "error", IssueCategory: "error"}
		if valor != "" {
			i.Metadata.Value = []byte(`"` + valor + `"`)
		}
		return i
	}
	for nome, c := range map[string]struct {
		i    issueSentry
		quer bool
	}{
		"tela quebrada":      {erro("TypeError", "/vendas/vendas/$id", ""), true},
		"erro do servidor":   {erro("*pgconn.PgError: POST /v1/x", "POST /v1/x", ""), true},
		"monitor de tarefa":  {erro("Cron failure: backup-base", "", ""), false},
		"ResizeObserver":     {erro("ResizeObserver loop limit exceeded", "", ""), false},
		"rede do navegador":  {erro("TypeError: Failed to fetch", "", ""), false},
		"CSP do Cloudflare":  {erro("Blocked 'script'", "", "static.cloudflareinsights.com"), false},
		"extensão":           {erro("Error", "chrome-extension://abc", ""), false},
		"aviso operacional":  {issueSentry{ShortID: "N-1", Title: "certificado", Level: "warning"}, false},
		"desempenho":         {issueSentry{ShortID: "N-1", Title: "N+1", Level: "error", IssueCategory: "performance"}, false},
		"sem código":         {issueSentry{Title: "x"}, false},
		"valor que é objeto": {issueSentry{ShortID: "N-1", Title: "Error", Level: "fatal"}, true},
		"CSP pelo tipo":      {issueSentry{ShortID: "N-1", Title: "x", Level: "error", Type: "csp"}, false},
		"CSP pelo logger":    {issueSentry{ShortID: "N-1", Title: "x", Level: "error", Logger: "csp"}, false},
		"CSP de imagem":      {erro("Blocked 'image' from 'exemplo.test'", "", ""), false},
		"CSP de script":      {erro("Blocked unsafe inline 'script'", "", ""), false},
		"quadro bloqueado":   {erro("Blocked a frame with origin from accessing", "", ""), true},
	} {
		if nome == "valor que é objeto" {
			c.i.Metadata.Value = []byte(`{"a":1}`)
		}
		if got := avisavel(c.i); got != c.quer {
			t.Errorf("%s: avisavel = %v", nome, got)
		}
	}
}

func TestComoPararDizOCaminhoDaData(t *testing.T) {
	s := &Service{cfg: config.Console{Host: "console.nitrous.test"}}
	got := s.comoParar(Alerta{Area: "vps", Titulo: "VPS (hospedagem) vencido"}, true)
	for _, quer := range []string{"«VPS e serviços»", "«Vencimentos»", "«Informar datas»", "https://console.nitrous.test/#vps"} {
		if !strings.Contains(got, quer) {
			t.Errorf("falta %q em %q", quer, got)
		}
	}
}

// Em produção, ficar sem a configuração do Sentry aparece como alerta; em desenvolvimento e teste, não.
func TestSemConfiguracaoDoSentryAvisaSoEmProducao(t *testing.T) {
	for _, env := range []string{"dev", "test", "ci"} {
		if e := (&Service{env: env}).sentryProblemas(context.Background()); len(e.avisos) != 0 {
			t.Errorf("%s: %+v", env, e.avisos)
		}
	}
	s := &Service{env: "prod", cfg: config.Console{SentryOrg: "org"}}
	e := s.sentryProblemas(context.Background())
	if e.Configurado || len(e.avisos) != 1 || e.avisos[0].Nivel != "atencao" || e.avisos[0].Titulo != tituloAvisoSemSetup ||
		!strings.Contains(e.avisos[0].Detalhe, "NITROUS_SENTRY_API_TOKEN, NITROUS_SENTRY_PROJECT.") || strings.Contains(e.avisos[0].Detalhe, "NITROUS_SENTRY_ORG") {
		t.Fatalf("produção: %+v", e.avisos)
	}
}

func TestComoPararDizATelaDoDominio(t *testing.T) {
	got := (&Service{}).comoParar(Alerta{Area: "dominio", Titulo: "SPF do domínio de e-mail ausente"}, false)
	if !strings.Contains(got, "«Domínio e certificados»") {
		t.Fatalf("%q", got)
	}
}

// Cópia antes de deploy e cópia sob demanda aparecem como último e nos recentes, com a origem; a idade é só da agendada (AVISO-78).
func TestCopiaDeDeployESobDemandaContamNoConsole(t *testing.T) {
	dir := t.TempDir()
	agora := time.Now()
	for nome, horas := range map[string]time.Duration{"nitrous-20260101-034000.dump": 50, "nitrous-manual-20260102-100000.dump": 20, "nitrous-deploy-20260103-100000.dump": 2} {
		p := filepath.Join(dir, nome)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, agora.Add(-horas*time.Hour), agora.Add(-horas*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{cfg: config.Console{BackupDir: dir}, Now: func() time.Time { return agora }}
	b := s.backups()
	if len(b.Recentes) != 3 || b.Ultimo == nil || b.Ultimo.Nome != "nitrous-deploy-20260103-100000.dump" || b.Ultimo.Origem != origemDeploy ||
		b.UltimoAgendado == nil || b.Recentes[1].Origem != origemSobDemanda || *b.IdadeHoras != 50 || !b.Atrasado {
		t.Fatalf("backups: %+v", b)
	}
}
