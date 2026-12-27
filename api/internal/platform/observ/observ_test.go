package observ

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	"nitrous/api/internal/platform/authctx"
)

type transporteFake struct {
	configurado bool
	eventos     []*sentry.Event
}

func (f *transporteFake) Configure(sentry.ClientOptions)      { f.configurado = true }
func (f *transporteFake) SendEvent(e *sentry.Event)           { f.eventos = append(f.eventos, e) }
func (*transporteFake) Flush(time.Duration) bool              { return true }
func (*transporteFake) FlushWithContext(context.Context) bool { return true }
func (*transporteFake) Close()                                {}

func TestDesligadoSemDSN(t *testing.T) {
	t.Setenv("NITROUS_SENTRY_DSN", "")
	t.Setenv("SENTRY_DSN", "http://nao-usar@127.0.0.1:1/1")
	t.Setenv("NITROUS_SENTRY_TRACES_SAMPLE_RATE", "inválida")
	ctx := context.Background()
	o, err := Abrir(ctx, "test")
	if err != nil || o != nil {
		t.Fatalf("observabilidade ligada sem DSN: %v, %v", o, err)
	}
	fake := &transporteFake{}
	o, err = abrir(ctx, config{amostragem: 1}, fake)
	if err != nil || o != nil {
		t.Fatalf("observabilidade ligada sem DSN: %v, %v", o, err)
	}
	Falha(o.Contexto(ctx), "job", errors.New("falha"))
	o.HTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(500)
	})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if err := o.Fechar(); err != nil || fake.configurado || len(fake.eventos) != 0 {
		t.Fatalf("transporte usado sem DSN: %+v, %v", fake, err)
	}
}

func TestHTTP(t *testing.T) {
	fake := &transporteFake{}
	o, err := abrir(context.Background(), config{
		dsn: "http://teste@127.0.0.1:1/1", ambiente: "test", release: "teste-123",
	}, fake)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := o.Fechar(); err != nil {
			t.Error(err)
		}
	})
	p := authctx.Principal{TenantID: uuid.New(), LojaID: uuid.New(), UserID: uuid.New(), Nome: "Pessoa de Teste"}
	r := chi.NewRouter()
	r.Use(middleware.Recoverer, o.HTTP)
	r.Get("/teste/{id}", func(w http.ResponseWriter, req *http.Request) {
		IdentificarHTTP(req.Context(), p)
		switch chi.URLParam(req, "id") {
		case "panico":
			panic("Pessoa de Teste, pessoa@nitrous.test, 123.456.789-09")
		case "erro":
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"status":503,"title":"Serviço indisponível"}`))
		default:
			w.WriteHeader(422)
		}
	})
	for _, caso := range []struct {
		id              string
		status, eventos int
	}{
		{"invalido", 422, 0},
		{"panico", 500, 1},
		{"erro", 503, 2},
	} {
		req := httptest.NewRequest(http.MethodGet, "/teste/"+caso.id+"?token=segredo-query", strings.NewReader("segredo-corpo"))
		req.Header.Set("Authorization", "Bearer segredo-bearer")
		req.AddCookie(&http.Cookie{Name: "sessao", Value: "segredo-cookie"})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != caso.status || len(fake.eventos) != caso.eventos {
			t.Fatalf("%s: HTTP %d, eventos %d", caso.id, w.Code, len(fake.eventos))
		}
		if caso.id == "erro" && (w.Header().Get("Content-Type") != "application/problem+json" || w.Body.String() != `{"status":503,"title":"Serviço indisponível"}`) {
			t.Fatalf("resposta de erro alterada: %s", w.Body.String())
		}
	}
	e := fake.eventos[0]
	for tag, valor := range map[string]string{
		"tenant_id": p.TenantID.String(), "loja_id": p.LojaID.String(), "usuario_id": p.UserID.String(), "release": "teste-123",
	} {
		if e.Tags[tag] != valor {
			t.Errorf("tag %s = %q, esperava %q", tag, e.Tags[tag], valor)
		}
	}
	if e.Transaction != "HTTP pânico /teste/{id}" || e.Exception[0].Stacktrace == nil || e.Request != nil {
		t.Errorf("evento de pânico incompleto: %+v", e)
	}
	dados, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, segredo := range []string{p.Nome, "pessoa@nitrous.test", "123.456.789-09", "segredo-"} {
		if strings.Contains(string(dados), segredo) {
			t.Errorf("evento contém %q", segredo)
		}
	}
}

func TestRastroOTLP(t *testing.T) {
	rastros := make(chan []byte, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost || req.URL.Path != "/api/1/integration/otlp/v1/traces/" {
			t.Errorf("destino OTLP inesperado: %s %s", req.Method, req.URL.Path)
		}
		dados, err := io.ReadAll(req.Body)
		if err != nil {
			t.Error(err)
		}
		rastros <- dados
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	defer srv.Close()
	fake := &transporteFake{}
	o, err := abrir(context.Background(), config{
		dsn:      strings.Replace(srv.URL, "http://", "http://teste@", 1) + "/1",
		ambiente: "test", release: "teste-123", amostragem: 1,
	}, fake)
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	r.Use(o.HTTP)
	for _, rota := range []string{"/healthz", "/readyz"} {
		r.Get(rota, func(w http.ResponseWriter, req *http.Request) {
			if trace.SpanFromContext(req.Context()).IsRecording() {
				t.Error("rota de saúde abriu um rastro")
			}
			FalhaHTTP(req.Context(), errors.New("sonda indisponível"))
			w.WriteHeader(503)
		})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, rota+"?sonda=1", nil))
		if w.Code != 503 || len(fake.eventos) != 0 {
			t.Fatalf("%s: HTTP %d, eventos %d", rota, w.Code, len(fake.eventos))
		}
	}
	r.Get("/teste/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) })
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/teste/dado-privado?token=secreto", nil))
	if err := o.Fechar(); err != nil {
		t.Fatal(err)
	}
	if len(fake.eventos) != 1 {
		t.Fatalf("esperava um evento, recebi %d", len(fake.eventos))
	}
	traceID, _ := fake.eventos[0].Contexts["trace"]["trace_id"].(string)
	id, err := hex.DecodeString(traceID)
	if err != nil || len(id) != 16 {
		t.Fatalf("evento sem ID de rastro válido: %q", traceID)
	}
	select {
	case dados := <-rastros:
		if !bytes.Contains(dados, id) || !bytes.Contains(dados, []byte("/teste/{id}")) {
			t.Error("rastro OTLP sem ID vinculado ao evento ou sem rota parametrizada")
		}
		if bytes.Contains(dados, []byte("dado-privado")) || bytes.Contains(dados, []byte("secreto")) {
			t.Error("rastro OTLP contém dados da requisição")
		}
	default:
		t.Error("encerramento não enviou o rastro OTLP")
	}
}

func TestLimpeza(t *testing.T) {
	mensagem := "teste@nitrous.test 123.456.789-09 12345678909 12.345.678/0001-90 12345678000190 AB.CDE.FG1/2345-90"
	e := limpar(&sentry.Event{
		Request:   &sentry.Request{Data: "corpo", Cookies: "sessao=abc", QueryString: "token=abc", Headers: map[string]string{"Authorization": "Bearer abc"}},
		User:      sentry.User{Username: "Nome", Email: "teste@nitrous.test"},
		Contexts:  map[string]sentry.Context{"interno": {"documento": "12345678909"}},
		Message:   mensagem,
		Exception: []sentry.Exception{{Value: mensagem}},
		Tags:      map[string]string{"usuario_id": "0191f9a2-4f2b-7c3a-9d1e-2b3c4d5e6f70"},
	}, nil)
	// no lugar do usuário, só o id: é por ele que o Sentry conta quantas pessoas o problema atingiu
	if e.User.ID != "0191f9a2-4f2b-7c3a-9d1e-2b3c4d5e6f70" {
		t.Fatalf("id de quem usava: %q", e.User.ID)
	}
	if semID := limpar(&sentry.Event{User: sentry.User{ID: "maria@nitrous.test"}, Tags: map[string]string{"usuario_id": "nao-e-uuid"}}, nil); semID.User.ID != "" {
		t.Fatalf("id que não é UUID não vai: %q", semID.User.ID)
	}
	esperada := "[e-mail] [documento] [documento] [documento] [documento] [documento]"
	if e.Request != nil || e.Contexts != nil || e.User.Username != "" || e.User.Email != "" || e.Message != esperada || e.Exception[0].Value != esperada {
		t.Fatalf("evento não limpo: %+v", e)
	}
}

func TestCronCheckIn(t *testing.T) {
	fake := &transporteFake{}
	ctx := context.Background()
	o, err := abrir(ctx, config{dsn: "http://teste@127.0.0.1:1/1"}, fake)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = o.Fechar() })
	monitor := MonitorIntervalo("teste-job", time.Hour, 5, 10)
	falha := errors.New("falha de teste")
	for _, caso := range []struct {
		err    error
		status sentry.CheckInStatus
	}{
		{nil, sentry.CheckInStatusOK},
		{falha, sentry.CheckInStatusError},
	} {
		fake.eventos = nil
		if err := RodarJob(o.Contexto(ctx), monitor, func() error { return caso.err }); err != caso.err {
			t.Fatalf("resultado alterado: %v", err)
		}
		if len(fake.eventos) != 2 {
			t.Fatalf("check-ins: %d", len(fake.eventos))
		}
		inicio, fim := fake.eventos[0], fake.eventos[1]
		if inicio.CheckIn == nil || fim.CheckIn == nil || inicio.CheckIn.ID == "" ||
			inicio.CheckIn.ID != fim.CheckIn.ID || inicio.CheckIn.MonitorSlug != monitor.Slug ||
			fim.CheckIn.MonitorSlug != monitor.Slug || inicio.CheckIn.Status != sentry.CheckInStatusInProgress ||
			fim.CheckIn.Status != caso.status || inicio.MonitorConfig == nil || fim.MonitorConfig != nil {
			t.Fatalf("check-ins inesperados: %+v, %+v", inicio.CheckIn, fim.CheckIn)
		}
	}
	fake.eventos = nil
	cancelado, cancelar := context.WithCancel(o.Contexto(ctx))
	defer cancelar()
	if err := RodarJob(cancelado, monitor, func() error {
		cancelar()
		return cancelado.Err()
	}); err != context.Canceled {
		t.Fatalf("resultado após cancelamento: %v", err)
	}
	if len(fake.eventos) != 1 || fake.eventos[0].CheckIn == nil ||
		fake.eventos[0].CheckIn.Status != sentry.CheckInStatusInProgress {
		t.Fatalf("check-ins após cancelamento: %+v", fake.eventos)
	}

	fake.eventos = nil
	if err := RodarJob(ctx, monitor, func() error { return falha }); err != falha || len(fake.eventos) != 0 {
		t.Fatalf("job desligado: err=%v, eventos=%d", err, len(fake.eventos))
	}
}

func TestCronMonitoresPermitidos(t *testing.T) {
	fake := &transporteFake{}
	ctx := context.Background()
	o, err := abrir(ctx, config{dsn: "http://teste@127.0.0.1:1/1", monitores: map[string]bool{"backup-base": true}}, fake)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = o.Fechar() })
	falha := errors.New("falha de teste")
	if err := RodarJob(o.Contexto(ctx), MonitorIntervalo("fora-da-lista", time.Hour, 5, 10), func() error { return falha }); err != falha {
		t.Fatalf("resultado alterado: %v", err)
	}
	if len(fake.eventos) != 0 {
		t.Fatalf("monitor fora da lista enviou %d check-ins", len(fake.eventos))
	}
	if err := RodarJob(o.Contexto(ctx), MonitorIntervalo("backup-base", time.Hour, 5, 10), func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if len(fake.eventos) != 2 {
		t.Fatalf("monitor da lista: %d check-ins", len(fake.eventos))
	}
}

func TestURLRelatorioCSP(t *testing.T) {
	c := ConfigWebObservabilidade{DSN: "https://abc123@o9.ingest.de.sentry.io/42", Environment: "prod", Release: "r1"}
	want := "https://o9.ingest.de.sentry.io/api/42/security/?sentry_environment=prod&sentry_key=abc123&sentry_release=r1"
	if got := c.URLRelatorioCSP(); got != want {
		t.Fatalf("URLRelatorioCSP = %q, quer %q", got, want)
	}
	if got := (ConfigWebObservabilidade{}).URLRelatorioCSP(); got != "" {
		t.Fatalf("sem DSN deve ser vazio, veio %q", got)
	}
	if got := (ConfigWebObservabilidade{DSN: "http://abc@host/1"}).URLRelatorioCSP(); got != "" {
		t.Fatalf("DSN sem https deve ser vazio, veio %q", got)
	}
	sub := ConfigWebObservabilidade{DSN: "https://k@sentry.exemplo.test/sub/9"}
	if got := sub.URLRelatorioCSP(); got != "https://sentry.exemplo.test/sub/api/9/security/?sentry_key=k" {
		t.Fatalf("DSN com subcaminho: %q", got)
	}
}

func TestReleaseWebUsaSHADaImagem(t *testing.T) {
	anterior := releaseBuild
	t.Cleanup(func() { releaseBuild = anterior })
	releaseBuild = "sha-da-imagem"
	t.Setenv("NITROUS_SENTRY_RELEASE", "")
	if got := ConfigurarWeb("prod").Release; got != "sha-da-imagem" {
		t.Fatalf("release web sem variável: %q", got)
	}
	t.Setenv("NITROUS_SENTRY_RELEASE", " manual ")
	if got := ConfigurarWeb("prod").Release; got != "manual" {
		t.Fatalf("release web com variável: %q", got)
	}
}

// DUP-111: a lista única de RedigirPII faz o Sentry mascarar também telefone, IP e tokens, além de e-mail e documentos.
func TestLimpezaTiposNovos(t *testing.T) {
	for entrada, esperada := range map[string]string{
		"tel (11) 99999-0000":                          "tel [telefone]",
		"tel +55 11 98888-0000":                        "tel [telefone]",
		"ip 10.0.0.1 e 2001:db8:0:0:0:0:0:1":           "ip [ip] e [ip]",
		"jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc": "jwt [jwt]",
		"Bearer abcdefghijklmnopqrstu":                 "Bearer=[segredo]",
		"chave ghp_abcdefghijklmnop":                   "chave [segredo]",
		"cnpj 12.ABC.345/01DE-35 e 12ABC34501DE35":     "cnpj [documento] e [documento]",
		// O CNPJ alfanumérico não come pedaço de segredo (o resto vazaria).
		"token=abcdefghijkl12/restOfSecretValueXYZ":     "token=[segredo]",
		"Bearer Ab3dEfGh1jKl99+MoreSecretBytesHere":     "Bearer=[segredo]",
		"eyJhbGciOiJIUzI1NiJ9.abcdefghijkl12.sigsigsig": "[jwt]",
		"ip 2001:db8::1, fe80::1 e ::1":                 "ip [ip], [ip] e [ip]",
		"std::vector Bad:: hora 12:29:26":               "std::vector Bad:: hora 12:29:26",
	} {
		if got := mascarar(entrada); got != esperada {
			t.Errorf("mascarar(%q) = %q, esperado %q", entrada, got, esperada)
		}
	}
}

func TestRedigirPIIMarcaComCifrao(t *testing.T) {
	if got := RedigirPII("token=abcdefghijklmnop", func(string) string { return "$1" }); got != "token=$1" {
		t.Fatalf("marca com $ interpretada como grupo: %q", got)
	}
}

// DUP-175: release e ambiente do Sentry saem de um só lugar (API, web e console do dono).
func TestReleaseEAmbienteUnicos(t *testing.T) {
	anterior := releaseBuild
	t.Cleanup(func() { releaseBuild = anterior })
	casos := []struct {
		nome, build, variavel, release string
	}{
		{"variável vazia, sem build", "", "", ""},
		{"variável vazia, com build", "sha-da-imagem", "", "sha-da-imagem"},
		{"variável só com espaço", "sha-da-imagem", "   ", "sha-da-imagem"},
		{"variável preenchida", "sha-da-imagem", "manual", "manual"},
		{"variável com espaço", "sha-da-imagem", " manual ", "manual"},
		{"variável sem build", "", "manual", "manual"},
	}
	for _, c := range casos {
		t.Run("release/"+c.nome, func(t *testing.T) {
			releaseBuild = c.build
			t.Setenv("NITROUS_SENTRY_RELEASE", c.variavel)
			if got := Release(); got != c.release {
				t.Fatalf("Release() = %q, esperava %q", got, c.release)
			}
		})
	}
	ambientes := []struct{ nome, variavel, padrao, esperado string }{
		{"variável vazia", "", "prod", "prod"},
		{"variável só com espaço", "  ", "prod", "prod"},
		{"variável preenchida", "homologacao", "prod", "homologacao"},
		{"variável com espaço", " homologacao ", "prod", "homologacao"},
		{"sem variável e sem padrão", "", "", ""},
	}
	for _, c := range ambientes {
		t.Run("ambiente/"+c.nome, func(t *testing.T) {
			t.Setenv("NITROUS_SENTRY_ENV", c.variavel)
			if got := Ambiente(c.padrao); got != c.esperado {
				t.Fatalf("Ambiente(%q) = %q, esperava %q", c.padrao, got, c.esperado)
			}
		})
	}
}
