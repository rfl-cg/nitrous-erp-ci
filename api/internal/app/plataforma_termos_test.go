package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
)

// CD-46 (SEG-77): versões dos termos e aceite por usuário. O texto é inventado; o sistema não traz texto legal.

func setupTermos(t *testing.T) (*harness, *client) {
	t.Helper()
	h := setupConsole(t)
	limpar := func() {
		if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_termos CASCADE`); err != nil {
			t.Error(err)
		}
	}
	limpar()
	t.Cleanup(limpar)
	return h, donoComDuasEtapas(t, h)
}

func publicarTermos(t *testing.T, dono *client, titulo string) string {
	t.Helper()
	r := dono.do("POST", "/v1/plataforma/termos", map[string]any{"titulo": titulo, "texto": "Texto inventado para o teste.", "motivo": "publicação de teste"})
	expect(t, r, 201)
	var out struct{ Versoes []struct{ ID string } }
	r.JSON(&out)
	return out.Versoes[0].ID
}

func pendente(t *testing.T, c *client) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/termos/pendente", nil)
	expect(t, r, 200)
	p, _ := r.M()["pendente"].(map[string]any)
	return p
}

func TestTermosSemVersaoPublicadaNadaAparece(t *testing.T) {
	h, _ := setupTermos(t)
	loja, _ := h.empresa("Loja Sem Termos")
	if p := pendente(t, loja); p != nil {
		t.Fatalf("sem versão publicada não há o que aceitar: %v", p)
	}
	expect(t, h.anon().do("GET", "/v1/termos/pendente", nil), 401)
	expect(t, loja.do("POST", "/v1/termos/00000000-0000-0000-0000-000000000001/aceitar", nil), 409)
}

func TestTermosAceitePorUsuarioEVersao(t *testing.T) {
	h, dono := setupTermos(t)
	loja, _ := h.empresa("Loja Termos")
	expect(t, loja.do("GET", "/v1/plataforma/termos", nil), 404)
	expect(t, loja.do("POST", "/v1/plataforma/termos", map[string]any{"titulo": "x", "texto": "y", "motivo": "sem ser o dono"}), 404)
	expect(t, dono.do("POST", "/v1/plataforma/termos", map[string]any{"titulo": " ", "texto": "", "motivo": "curto"}), 422)
	if p := pendente(t, loja); p != nil {
		t.Fatalf("publicação recusada não vale: %v", p)
	}

	v1 := publicarTermos(t, dono, "Termos de teste")
	p := pendente(t, loja)
	if p == nil || p["titulo"] != "Termos de teste" || p["versao"].(float64) != 1 {
		t.Fatalf("pendente: %v", p)
	}
	// o aviso não trava o uso
	expect(t, loja.do("POST", "/v1/clientes", clientePJ("42407426000104", "Antes de Aceitar")), 201)
	// agente (chave de API) não vê nem aceita por ninguém
	chave, _ := h.chaveMCP(t, loja, "Agente dos termos", "mcp:read", "mcp:write")
	agente := &client{h: h, token: chave}
	if r := agente.do("POST", "/v1/termos/"+v1+"/aceitar", nil); r.Status < 400 {
		t.Fatalf("chave de API aceitou os termos: %d", r.Status)
	}
	expect(t, loja.do("POST", "/v1/termos/"+v1+"/aceitar", nil), 204)
	expect(t, loja.do("POST", "/v1/termos/"+v1+"/aceitar", nil), 204)
	if p := pendente(t, loja); p != nil {
		t.Fatalf("já aceitou: %v", p)
	}

	v2 := publicarTermos(t, dono, "Termos de teste, revisão")
	if p := pendente(t, loja); p == nil || p["versao"].(float64) != 2 {
		t.Fatalf("versão nova pede novo aceite: %v", p)
	}
	expect(t, loja.do("POST", "/v1/termos/"+v1+"/aceitar", nil), 409)

	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM termos_aceites WHERE termo_id = $1`, v1).Scan(&n); err != nil || n != 1 {
		t.Fatalf("um aceite por usuário e versão: %d %v", n, err)
	}
	r := dono.do("GET", "/v1/plataforma/termos", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), `"aceites":1`) {
		t.Fatalf("contagem: %s", r.Body)
	}

	// retirar a versão 2 volta à 1 (já aceita); retirar a 1 deixa tudo como antes de publicar
	retirar := func(id string) {
		expect(t, dono.do("POST", "/v1/plataforma/termos/"+id+"/retirar", map[string]any{"motivo": "texto publicado por engano"}), 200)
	}
	retirar(v2)
	if p := pendente(t, loja); p != nil {
		t.Fatalf("a versão vigente voltou a ser a já aceita: %v", p)
	}
	retirar(v1)
	outra, _ := h.empresa("Loja Depois")
	if p := pendente(t, outra); p != nil {
		t.Fatalf("sem versão vigente: %v", p)
	}
}

func TestIsolamentoTermosAceites(t *testing.T) {
	h, dono := setupTermos(t)
	a, _ := h.empresa("Termos Isola A")
	h.empresa("Termos Isola B")
	v1 := publicarTermos(t, dono, "Termos de teste")
	expect(t, a.do("POST", "/v1/termos/"+v1+"/aceitar", nil), 204)
	ctx := context.Background()
	idDe := func(nome string) (id string) {
		if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = $1`, nome).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return
	}
	ea, eb := idDe("Termos Isola A"), idDe("Termos Isola B")
	vistas := func(empresa string) (n int) {
		c := authctx.With(ctx, authctx.Principal{TenantID: uuid.MustParse(empresa)})
		if err := h.api.Tx(c, func(tx pgx.Tx) error { return tx.QueryRow(c, `SELECT count(*) FROM termos_aceites`).Scan(&n) }); err != nil {
			t.Fatal(err)
		}
		return
	}
	if vistas(ea) != 1 || vistas(eb) != 0 {
		t.Fatalf("isolamento: A vê %d, B vê %d", vistas(ea), vistas(eb))
	}
	// um aceite da empresa B apontando para um usuário da empresa A é recusado pela FK composta
	var usuario string
	if err := h.db.Sys.QueryRow(ctx, `SELECT user_id::text FROM termos_aceites WHERE tenant_id = $1`, ea).Scan(&usuario); err != nil {
		t.Fatal(err)
	}
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO termos_aceites (tenant_id, user_id, termo_id, aceito_em) VALUES ($1, $2, $3, now())`, eb, usuario, v1)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("cruzamento de empresas: %v", err)
	}
	// o aceite não pode ser apagado nem alterado pela aplicação
	var pode bool
	if err := h.db.Sys.QueryRow(ctx, `SELECT has_table_privilege('nitrous_app', 'termos_aceites', 'UPDATE') OR has_table_privilege('nitrous_app', 'termos_aceites', 'DELETE')`).Scan(&pode); err != nil || pode {
		t.Fatalf("privilégio a mais: %v %v", pode, err)
	}
}
