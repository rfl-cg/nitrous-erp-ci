package app_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
)

// ROB-02: banco fora do ar não vira «chave inválida». Com o pool Sys fechado, a chave de API e o token OAuth recebem 503 com
// Retry-After (o agente tenta de novo e mantém a chave); chave inexistente e segredo errado seguem 401 com o banco de pé.
func TestROB02BancoForaNaoVira401(t *testing.T) {
	h := setup(t)
	admin, _ := oauthEmpresa(h, "ROB02")
	r := admin.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente ROB02", "escopos": []string{"mcp:read"}})
	expect(t, r, 201)
	chave := r.M()["chave"].(string)
	pedido := oauthPedido(t, admin)
	tokens := oauthAccess(t, admin, pedido)
	nko := tokens["access_token"].(string)

	mcpComo := func(h *harness, token string) resp { return (&client{h: h, token: token}).do("POST", "/mcp", nil) }

	// banco de pé: o que era 401 continua 401, o que é válido não dá 401 nem 503
	for nome, token := range map[string]string{
		"chave inexistente": "nk_inexistente_segredoqualquer",
		"hash errado":       chave[:len(chave)-3] + "xxx",
		"formato inválido":  "nk_semsegredo",
	} {
		if got := mcpComo(h, token).Status; got != 401 {
			t.Fatalf("%s: esperava 401 com o banco de pé, veio %d", nome, got)
		}
	}
	if got := mcpComo(h, chave).Status; got == 401 || got == 503 {
		t.Fatalf("chave válida: veio %d", got)
	}
	if got := mcpComo(h, nko).Status; got == 401 || got == 503 {
		t.Fatalf("token OAuth válido: veio %d", got)
	}

	// mesma API com o pool Sys fechado
	urls := dbtest.Ambiente()
	quebrado, err := db.Open(context.Background(), urls.App, urls.Sys)
	if err != nil {
		t.Fatal(err)
	}
	quebrado.Sys.Close()
	a := app.New(config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, LimiteIPPorMin: 100000}, &db.DB{App: quebrado.App, Sys: quebrado.Sys})
	srv := httptest.NewServer(a.Router)
	t.Cleanup(func() { srv.Close(); quebrado.App.Close() })
	hq := &harness{t: t, srv: srv, app: a, db: h.db}

	for nome, token := range map[string]string{"chave de API": chave, "token OAuth": nko} {
		res := mcpComo(hq, token)
		if res.Status != 503 {
			t.Fatalf("%s com o banco fora: esperava 503, veio %d (%s)", nome, res.Status, res.Body)
		}
		if res.Header.Get("Retry-After") == "" {
			t.Fatalf("%s com o banco fora: sem Retry-After", nome)
		}
	}
	// /oauth/token: código desconhecido é invalid_grant (400) com o banco de pé; com o banco fora, 503 temporarily_unavailable
	if r := oauthForm(&client{h: h}, "/oauth/token", oauthExchange(pedido, "codigo-que-nao-existe")); r.Status != 400 || r.M()["error"] != "invalid_grant" {
		t.Fatalf("código desconhecido: %d %s", r.Status, r.Body)
	}
	r2 := oauthForm(&client{h: hq}, "/oauth/token", oauthExchange(pedido, "codigo-qualquer"))
	if r2.Status != 503 || r2.M()["error"] != "temporarily_unavailable" || r2.Header.Get("Retry-After") == "" {
		t.Fatalf("/oauth/token com o banco fora: %d %s (Retry-After %q)", r2.Status, r2.Body, r2.Header.Get("Retry-After"))
	}
	// a sessão da tela também responde 503 com Retry-After (e não desloga)
	sess := (&client{h: hq, token: admin.token}).do("GET", "/v1/auth/me", nil)
	if sess.Status != 503 || sess.Header.Get("Retry-After") == "" {
		t.Fatalf("sessão com o banco fora: %d, Retry-After %q", sess.Status, sess.Header.Get("Retry-After"))
	}

	// API REST com chave (mesmo VerificarChave pelo service): erro de infraestrutura, nunca 401
	if _, err := a.IAM.VerificarChave(context.Background(), chave); err == nil {
		t.Fatal("esperava erro com o pool fechado")
	} else if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindUnavailable {
		t.Fatalf("VerificarChave devolveu %v, esperava Indisponivel", err)
	}
}
