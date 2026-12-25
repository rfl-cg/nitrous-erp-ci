package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"nitrous/api/internal/iam"
)

// SEG-14 (a): o 31º cadastro de cliente OAuth do mesmo IP no dia recebe 429 (RFC 9457, com Retry-After).
func TestOAuthTetoDeRegistroPorIPNoDia(t *testing.T) {
	h := setup(t)
	reg := func() resp {
		return h.anon().do("POST", "/oauth/register", map[string]any{"client_name": "Agente", "redirect_uris": []string{"http://127.0.0.1:4321/cb"}})
	}
	// o banco de teste é compartilhado pelo pacote: conta só os clientes que este teste gravou
	var antes int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM oauth_clients`).Scan(&antes); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= iam.MaxRegistrosOAuthPorIPDia; i++ {
		if r := reg(); r.Status != 201 {
			t.Fatalf("cadastro %d deveria passar: %d %s", i, r.Status, r.Body)
		}
	}
	r := reg()
	if r.Status != 429 || r.Header.Get("Retry-After") == "" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("o 31º cadastro deveria dar 429 problem+json com Retry-After: %d %s %v", r.Status, r.Body, r.Header)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM oauth_clients`).Scan(&n); err != nil || n-antes != iam.MaxRegistrosOAuthPorIPDia {
		t.Fatalf("o 31º não deveria gravar: %d novos %v", n-antes, err)
	}
}

// SEG-14 (a): a limpeza apaga o cliente sem concessão com mais de N dias; o recente e o que já teve concessão ficam.
func TestOAuthExpurgoDeClientesSemConcessao(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := oauthEmpresa(h, "Expurgo OAuth")
	p := oauthPedido(t, c)
	comConcessao := p["client_id"].(string)
	oauthAccess(t, c, p) // cria a concessão do cliente
	novo := func(dias int) string {
		var id string
		if err := h.db.Sys.QueryRow(ctx, `INSERT INTO oauth_clients (id, nome, redirect_uris, created_at) VALUES (gen_random_uuid(), 'x', ARRAY['http://127.0.0.1/cb'], now() - make_interval(days => $1)) RETURNING id::text`, dias).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	velho, recente := novo(iam.DiasClienteOAuthSemUso+1), novo(iam.DiasClienteOAuthSemUso-1)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE oauth_clients SET created_at = now() - interval '30 days' WHERE id = $1`, comConcessao); err != nil {
		t.Fatal(err)
	}
	// roda como o nitrous_sys de verdade (h.api), que ganhou só o DELETE desta tabela
	n, err := iam.NewService(h.api, "segredo-de-teste-com-tamanho-suficiente").ExpurgarClientesOAuth(ctx, iam.DiasClienteOAuthSemUso)
	if err != nil || n != 1 {
		t.Fatalf("deveria apagar só 1 cliente: %d %v", n, err)
	}
	existe := func(id string) bool {
		var ok bool
		_ = h.db.Sys.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM oauth_clients WHERE id = $1)`, id).Scan(&ok)
		return ok
	}
	if existe(velho) || !existe(recente) || !existe(comConcessao) {
		t.Fatalf("velho=%v recente=%v comConcessao=%v", existe(velho), existe(recente), existe(comConcessao))
	}
}

// SEG-14 (c): o /mcp tem limite por IP com teto próprio. Um agente legítimo (120 chamadas por minuto) não recebe 429;
// uma enxurrada de token inválido recebe 429 (RFC 9457) a partir do teto.
func TestLimiteIPMCP(t *testing.T) {
	h := setup(t)
	c, _ := oauthEmpresa(h, "Agente legítimo")
	token := oauthAccess(t, c, oauthPedido(t, c))["access_token"].(string)
	chamar := func(tk string) resp {
		req, _ := http.NewRequest("POST", h.srv.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+tk)
		return h.anon().send(req)
	}
	for i := 1; i <= 120; i++ {
		if r := chamar(token); r.Status == 429 {
			t.Fatalf("o agente legítimo recebeu 429 na chamada %d", i)
		}
	}
	// o contador é por IP: as 120 acima já contam; a enxurrada de token inválido bate no teto logo depois
	primeiro := 0
	for i := 1; i <= 200; i++ {
		r := chamar("token-invalido-" + fmt.Sprint(i))
		if r.Status == 429 {
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/problem+json") || r.Header.Get("Retry-After") == "" {
				t.Fatalf("429 fora do formato RFC 9457: %v %s", r.Header, r.Body)
			}
			primeiro = i
			break
		}
		if r.Status != 401 && r.Status != 403 {
			t.Fatalf("token inválido deveria dar 401/403: %d", r.Status)
		}
	}
	if primeiro == 0 || primeiro > 200 {
		t.Fatal("a enxurrada de token inválido não recebeu 429")
	}
}
