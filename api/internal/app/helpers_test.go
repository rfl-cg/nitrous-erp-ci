package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/migrations"
)

// Testes de integração: API real + Postgres real (banco nitrous_test do compose de dev).

type harness struct {
	t   *testing.T
	srv *httptest.Server
	app *app.App
	db  *db.DB
	api *db.DB // o DB da API sob teste: o pool Sys é o papel nitrous_sys de verdade
}

var seq atomic.Int64

func setup(t *testing.T) *harness { return setupCfg(t, nil) }

// setupCfg sobe o servidor de teste; mod ajusta a configuração. O limite por IP padrão é alto: os testes
// fazem centenas de cadastros e logins do mesmo endereço (os testes de limite fixam valores próprios).
func setupCfg(t *testing.T, mod func(*config.Config)) *harness { return setupPool(t, 0, mod) }

// setupPool é o setupCfg com o pool do papel da aplicação limitado a poolApp conexões na API sob teste (0 = padrão).
// Serve a testes que provam que nenhum fluxo segura uma conexão enquanto pede outra.
func setupPool(t *testing.T, poolApp int, mod func(*config.Config)) *harness {
	t.Helper()
	return setupTracer(t, poolApp, nil, mod)
}

func setupTracer(t *testing.T, poolApp int, tracer pgx.QueryTracer, mod func(*config.Config)) *harness {
	t.Helper()
	ctx := context.Background()
	urls := dbtest.Ambiente()
	admin, appURL, sysURL := urls.Admin, urls.App, urls.Sys
	dbtest.Travar(t, admin)
	if err := db.Migrate(ctx, admin, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.PrepararPapelSys(ctx, admin, sysURL); err != nil {
		t.Fatalf("papel sys: %v", err)
	}
	// h.db é a visão do TESTE: o pool "Sys" dele é o superusuário, para preparar e conferir dados direto no banco
	// (TRUNCATE, UPDATE, SELECT sem RLS). A API sob teste recebe outro DB, com o pool Sys de verdade (papel nitrous_sys).
	d, err := db.Open(ctx, appURL, admin)
	if err != nil {
		t.Fatal(err)
	}
	papelSys, err := db.Open(ctx, appURL, sysURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Sys.Exec(ctx, `TRUNCATE tenants, contador_contas CASCADE`); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, MapasFake: true, LimiteIPPorMin: 100000, LimiteCadastroIPHora: 100000, LimiteCadastroEmail: 100000, LimiteCadastroCNPJ: 100000,
		MCPModoPadrao: "liberar", RotasTeste: true} // os testes de agentes gravam na hora, como antes da P-01b; os da aprovação definem as regras da empresa
	if mod != nil {
		mod(&cfg)
	}
	if cfg.WhatsAppProvedor == "" && cfg.Env != "prod" {
		cfg.WhatsAppProvedor = "simulado" // WhatsApp pelo simulador; um teste que quer o WhatsApp desligado usa WhatsAppProvedor "nenhum"
	}
	apiDB := &db.DB{App: d.App, Sys: papelSys.Sys}
	if poolApp > 0 {
		pequeno, err := db.Open(ctx, appURL+"&pool_max_conns="+strconv.Itoa(poolApp), admin)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { fecharSemTravar(t, pequeno.Close) })
		apiDB = &db.DB{App: pequeno.App, Sys: papelSys.Sys}
	}
	if tracer != nil {
		pc := apiDB.App.Config()
		pc.ConnConfig.Tracer = tracer
		contado, err := pgxpool.NewWithConfig(ctx, pc)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { fecharSemTravar(t, contado.Close) })
		apiDB.App = contado
	}
	a := app.New(cfg, apiDB)
	srv := httptest.NewServer(a.Router)
	t.Cleanup(func() {
		srv.Close()
		fecharSemTravar(t, d.Close)
		fecharSemTravar(t, papelSys.Close)
	})
	return &harness{t: t, srv: srv, app: a, db: d, api: apiDB}
}

// fecharSemTravar fecha os pools do teste sem deixar a suíte inteira pendurada: o pgxpool.Close espera TODAS as conexões
// voltarem, e uma conexão que o teste pegou e não devolveu (rows sem Close, transação aberta) o faria esperar para sempre
// (o lote 38 ficou 100 minutos parado assim, depois de um t.Fatal). Passado o prazo, registra o vazamento e segue; o processo
// do teste termina de qualquer forma.
func fecharSemTravar(t testing.TB, fechar func()) {
	t.Helper()
	feito := make(chan struct{})
	go func() { defer close(feito); fechar() }()
	select {
	case <-feito:
	case <-time.After(20 * time.Second):
		t.Errorf("o pool do banco não fechou em 20 s: o teste deixou uma conexão sem devolver (rows sem Close ou transação aberta)")
	}
}

type client struct {
	h     *harness
	token string
}

type resp struct {
	Status int
	Body   []byte
	Header http.Header
	t      testing.TB
}

func (r resp) JSON(v any) {
	if err := json.Unmarshal(r.Body, v); err != nil {
		if r.t != nil {
			r.t.Helper()
			r.t.Fatalf("decodificar resposta HTTP %d: %v: %s", r.Status, err, r.Body)
		}
		panic(fmt.Sprintf("json: %v: %s", err, r.Body))
	}
}

// M lê um objeto JSON e destaca uma sessão perdida antes de o teste acessar seus campos.
func (r resp) M() map[string]any {
	if r.t != nil && r.Status == http.StatusUnauthorized && bytes.Contains(r.Body, []byte("Sua sessão expirou")) {
		r.t.Helper()
		r.t.Fatalf("a sessão do teste caiu (401 %s): outra execução usando o mesmo banco de teste? (veja dbtest.Travar)", r.Body)
	}
	var m map[string]any
	_ = json.Unmarshal(r.Body, &m)
	return m
}

func (c *client) do(method, path string, body any) resp {
	c.h.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.h.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return c.send(req)
}

func (c *client) send(req *http.Request) resp {
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.h.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{Status: res.StatusCode, Body: b, Header: res.Header, t: c.h.t}
}

func (c *client) upload(path, filename string, data []byte) resp {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("arquivo", filename)
	fw.Write(data)
	w.Close()
	req, _ := http.NewRequest(http.MethodPost, c.h.srv.URL+path, &buf)
	if strings.HasSuffix(req.URL.Path, "/foto") || strings.HasSuffix(req.URL.Path, "/logo") {
		req.Method = http.MethodPut
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.token)
	return c.send(req)
}

func (h *harness) anon() *client { return &client{h: h} }

// empresa cadastra uma empresa nova e devolve o cliente HTTP logado como administrador.
func (h *harness) empresa(nome string) (*client, string) {
	h.t.Helper()
	email := fmt.Sprintf("admin%d@%s.com.br", seq.Add(1), strings.ToLower(strings.ReplaceAll(nome, " ", "")))
	r := h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{"empresa": nome, "nome": "Admin " + nome, "email": email, "senha": "senha-forte-123"})
	if r.Status != 200 {
		h.t.Fatalf("cadastro: %d %s", r.Status, r.Body)
	}
	return &client{h: h, token: r.M()["access_token"].(string)}, email
}

// chaveMCP cria uma chave de API da empresa de `c` com os escopos dados (sem escopos, `mcp:read`), confere o 201 e devolve a chave em
// texto e o id dela. Quem só precisa da sessão usa sessaoMCP. DUP-229: o preparo de todo teste de ferramenta MCP.
func (h *harness) chaveMCP(t *testing.T, c *client, nome string, escopos ...string) (chave, id string) {
	t.Helper()
	if len(escopos) == 0 {
		escopos = []string{"mcp:read"}
	}
	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": nome, "escopos": escopos})
	expect(t, r, 201)
	return r.M()["chave"].(string), r.M()["id"].(string)
}

// sessaoMCPNome cria a chave `nome` com os escopos (sem escopos, `mcp:read`) e abre a sessão MCP dela; `t.Fatal` no erro e
// `t.Cleanup(Close)` no fim do teste. Use sessaoMCP quando o nome da chave não importa.
func (h *harness) sessaoMCPNome(t *testing.T, c *client, nome string, escopos ...string) *mcp.ClientSession {
	t.Helper()
	chave, _ := h.chaveMCP(t, c, nome, escopos...)
	s, err := mcpSession(t, h, chave)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// sessaoMCP é sessaoMCPNome com o nome «Agente de teste».
func (h *harness) sessaoMCP(t *testing.T, c *client, escopos ...string) *mcp.ClientSession {
	t.Helper()
	return h.sessaoMCPNome(t, c, "Agente de teste", escopos...)
}

func expect(t *testing.T, r resp, status int) {
	t.Helper()
	if r.Status != status {
		t.Fatalf("esperava %d, veio %d: %s", status, r.Status, r.Body)
	}
}
