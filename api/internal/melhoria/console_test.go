package melhoria

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/storage"
)

func TestStatusETipo(t *testing.T) {
	casos := []struct {
		estado string
		et     []string
		status string
		tipo   string
	}{
		{"open", nil, StatusNova, "outro"},
		{"open", []string{"ideia"}, StatusNova, "ideia"},
		{"open", []string{"bug", "em-construcao"}, StatusEmConstrucao, "bug"},
		{"open", []string{"sentry", "Em-Producao"}, StatusEmProducao, "sentry"},
		{"closed", []string{"ideia", "em-producao"}, StatusEmProducao, "ideia"},
		{"closed", []string{"em-construcao"}, StatusFechada, "outro"},
		{"closed", nil, StatusFechada, "outro"},
	}
	for _, c := range casos {
		if s := StatusDe(c.estado, c.et); s != c.status {
			t.Errorf("%v %v: status %s, queria %s", c.estado, c.et, s, c.status)
		}
		if tp := TipoDe(c.et); tp != c.tipo {
			t.Errorf("%v: tipo %s, queria %s", c.et, tp, c.tipo)
		}
	}
}

type ghConsoleFalso struct {
	ghFalso
	lidas int
}

func (g *ghConsoleFalso) ListarIssues(context.Context) ([]IssueGH, error) {
	g.lidas++
	return []IssueGH{{Numero: 1, Titulo: "Um", Estado: "open", Etiquetas: []string{"ideia"}, CriadaEm: time.Now()}}, nil
}
func (g *ghConsoleFalso) LerIssue(context.Context, int) (IssueGH, error) {
	return IssueGH{}, ErrIssueNaoEncontrada
}
func (g *ghConsoleFalso) ComentariosIssue(context.Context, int) ([]ComentarioGH, error) {
	return nil, nil
}

func novoConsole(gh ClienteConsole, dono bool) *Console {
	return NewConsole(gh, storage.Disk{Dir: ""}, "rfl-cg/nitrous-erp", "https://console.exemplo.test", func(context.Context) error {
		if dono {
			return nil
		}
		return apperr.NotFound("Recurso")
	})
}

func TestConsoleNaoDonoNaoChegaAoGitHub(t *testing.T) {
	gh := &ghConsoleFalso{}
	c := novoConsole(gh, false)
	ctx := context.Background()
	if _, err := c.Listar(ctx, Filtro{}); !isNotFound(err) {
		t.Fatalf("listar: %v", err)
	}
	if _, err := c.Detalhe(ctx, 1); !isNotFound(err) {
		t.Fatalf("detalhe: %v", err)
	}
	if _, err := c.Criar(ctx, MelhoriaNova{Tipo: "ideia", Titulo: "abc"}); !isNotFound(err) {
		t.Fatalf("criar: %v", err)
	}
	if _, _, err := c.Imagem(ctx, "x.png"); !isNotFound(err) {
		t.Fatalf("imagem: %v", err)
	}
	if gh.lidas != 0 || len(gh.issues) != 0 {
		t.Fatal("falou com o GitHub")
	}
}

func isNotFound(err error) bool {
	e, ok := apperr.As(err)
	return ok && e.Kind == apperr.KindNotFound
}

func TestConsoleCacheDe60sEExpira(t *testing.T) {
	gh := &ghConsoleFalso{}
	c := novoConsole(gh, true)
	agora := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	c.Agora = func() time.Time { return agora }
	ctx := context.Background()
	for range 3 {
		if _, err := c.Listar(ctx, Filtro{}); err != nil {
			t.Fatal(err)
		}
	}
	if gh.lidas != 1 {
		t.Fatalf("o cache devia segurar: %d leituras", gh.lidas)
	}
	agora = agora.Add(61 * time.Second)
	_, _ = c.Listar(ctx, Filtro{})
	if gh.lidas != 2 {
		t.Fatalf("passou de 60 s e devia reler: %d", gh.lidas)
	}
	if _, err := c.Detalhe(ctx, 1); !isNotFound(err) {
		t.Fatalf("issue inexistente vira 404: %v", err)
	}
}

func TestConsoleCriarSanitizaESemTokenPendente(t *testing.T) {
	gh := &ghConsoleFalso{}
	c := novoConsole(gh, true)
	c.st = storage.Disk{Dir: t.TempDir()}
	ctx := context.Background()
	png := base64.StdEncoding.EncodeToString(append([]byte("\x89PNG\r\n\x1a\n"), 1, 2, 3))
	out, err := c.Criar(ctx, MelhoriaNova{Tipo: "ideia", Titulo: "Teste a@b.com", Descricao: "fale com @alguem", ImagemBase64: png})
	if err != nil || out.Numero == 0 || out.Imagem == "" {
		t.Fatalf("criar: %+v %v", out, err)
	}
	i := gh.issues[0]
	if strings.Contains(i.titulo, "a@b.com") || strings.Contains(i.corpo, "@alguem") || !strings.Contains(i.corpo, "https://console.exemplo.test/#melhorias?anexo="+out.Imagem) {
		t.Fatalf("issue: %+v", i)
	}
	if _, _, err := c.Imagem(ctx, out.Imagem); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Imagem(ctx, "../segredo.png"); !isNotFound(err) {
		t.Fatal("nome fora do padrão deve dar 404")
	}
	// GitHub recusa: o print guardado é apagado e o erro não vaza detalhe
	gh.falhar = true
	if _, err := c.Criar(ctx, MelhoriaNova{Tipo: "bug", Titulo: "Falha do GitHub", ImagemBase64: png}); err == nil {
		t.Fatal("devia falhar")
	}
	// sem token
	sem := novoConsole(nil, true)
	_, err = sem.Criar(ctx, MelhoriaNova{Tipo: "ideia", Titulo: "abc"})
	if e, ok := apperr.As(err); !ok || e.Code != CodigoSemToken {
		t.Fatalf("sem token: %v", err)
	}
	l, err := sem.Listar(ctx, Filtro{})
	if err != nil || l.Configurado {
		t.Fatalf("lista sem token: %+v %v", l, err)
	}
}

func TestClienteGitHubListaSemPullRequestsE404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/issues":
			if r.Header.Get("Authorization") != "Bearer tk" {
				w.WriteHeader(401)
				return
			}
			_, _ = w.Write([]byte(`[{"number":1,"title":"a","state":"open","labels":[{"name":"bug"}]},{"number":2,"title":"pr","state":"open","pull_request":{}}]`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := &ClienteGitHub{Token: "tk", Repo: "o/r", Base: srv.URL, PermitirLocal: true}
	l, err := c.ListarIssues(context.Background())
	if err != nil || len(l) != 1 || l[0].Etiquetas[0] != "bug" {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := c.LerIssue(context.Background(), 9); !errors.Is(err, ErrIssueNaoEncontrada) {
		t.Fatalf("404: %v", err)
	}
	ruim := &ClienteGitHub{Token: "errado", Repo: "o/r", Base: srv.URL, PermitirLocal: true}
	if _, err := ruim.ListarIssues(context.Background()); err == nil || strings.Contains(err.Error(), "errado") {
		t.Fatalf("erro: %v", err)
	}
}
