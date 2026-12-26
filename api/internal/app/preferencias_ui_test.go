package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
)

type prefsUI struct {
	Dock *struct {
		Modo    string `json:"modo"`
		Posicao string `json:"posicao"`
		Rotulos string `json:"rotulos"`
	} `json:"dock"`
}

func lerPrefsUI(t *testing.T, c *client) prefsUI {
	t.Helper()
	r := c.do("GET", "/v1/eu/preferencias", nil)
	expect(t, r, 200)
	var p prefsUI
	r.JSON(&p)
	return p
}

// RV-09: preferências de tela na conta (validação, gravar e trocar, voltar ao padrão, cada pessoa só as suas).
func TestPreferenciasUI(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Prefs UI")
	a, b := x.admin, x.soA

	// sem nada gravado: o padrão (chave ausente)
	if p := lerPrefsUI(t, a); p.Dock != nil {
		t.Fatalf("deveria vir sem dock: %+v", p.Dock)
	}

	// validação
	expect(t, a.do("PUT", "/v1/eu/preferencias/dock", map[string]any{"modo": "flutuante", "posicao": "esquerda"}), 422)
	expect(t, a.do("PUT", "/v1/eu/preferencias/dock", map[string]any{"modo": "fixo", "posicao": "cima"}), 422)
	expect(t, a.do("PUT", "/v1/eu/preferencias/dock", map[string]any{"modo": "fixo"}), 422)
	expect(t, a.do("PUT", "/v1/eu/preferencias/dock", map[string]any{"modo": "fixo", "posicao": "esquerda", "extra": 1}), 422)
	expect(t, a.do("PUT", "/v1/eu/preferencias/dock", map[string]any{"modo": 1, "posicao": "esquerda"}), 422)
	expect(t, a.do("PUT", "/v1/eu/preferencias/dock", map[string]any{"modo": "fixo", "posicao": "esquerda", "rotulos": "grandes"}), 422)
	if r := a.do("PUT", "/v1/eu/preferencias/tema", map[string]any{"x": 1}); r.Status != 422 && r.Status != 404 {
		t.Fatalf("chave fora da lista: esperava 422 ou 404, veio %d %s", r.Status, r.Body)
	}
	expect(t, a.do("DELETE", "/v1/eu/preferencias/tema", nil), 422)

	// grava e troca (upsert)
	r := a.do("PUT", "/v1/eu/preferencias/dock", map[string]any{"modo": "fixo", "posicao": "direita"})
	expect(t, r, 200)
	var p prefsUI
	r.JSON(&p)
	if p.Dock == nil || p.Dock.Modo != "fixo" || p.Dock.Posicao != "direita" {
		t.Fatalf("resposta do PUT: %+v", p.Dock)
	}
	expect(t, a.do("PUT", "/v1/eu/preferencias/dock", map[string]any{"modo": "esconde", "posicao": "embaixo"}), 200)
	if p := lerPrefsUI(t, a); p.Dock == nil || p.Dock.Modo != "esconde" || p.Dock.Posicao != "embaixo" {
		t.Fatalf("depois de trocar: %+v", p.Dock)
	}
	if n := contar(t, h, `SELECT count(*) FROM usuario_preferencias_ui WHERE chave = 'dock'`); n != 1 {
		t.Fatalf("o upsert deveria manter uma linha, tem %d", n)
	}

	// MENU-62: «rotulos» (nomes ao lado dos ícones) é opcional; ausente continua valendo, e gravado volta igual
	for _, v := range []string{"icones", "nomes"} {
		expect(t, a.do("PUT", "/v1/eu/preferencias/dock", map[string]any{"modo": "esconde", "posicao": "embaixo", "rotulos": v}), 200)
		if p := lerPrefsUI(t, a); p.Dock == nil || p.Dock.Rotulos != v {
			t.Fatalf("rotulos %q: %+v", v, p.Dock)
		}
	}
	expect(t, a.do("PUT", "/v1/eu/preferencias/dock", map[string]any{"modo": "esconde", "posicao": "embaixo"}), 200)
	if p := lerPrefsUI(t, a); p.Dock == nil || p.Dock.Rotulos != "" {
		t.Fatalf("sem rotulos deveria voltar vazio: %+v", p.Dock)
	}

	// vale em outra sessão da mesma pessoa (outro aparelho): a sessão da loja B é do mesmo admin
	if p := lerPrefsUI(t, x.adminB); p.Dock == nil || p.Dock.Modo != "esconde" {
		t.Fatalf("outra sessão da mesma pessoa não vê a preferência: %+v", p.Dock)
	}

	// outra pessoa da mesma empresa não vê nem apaga a do admin
	if p := lerPrefsUI(t, b); p.Dock != nil {
		t.Fatalf("a pessoa B vê o dock do admin: %+v", p.Dock)
	}
	expect(t, b.do("PUT", "/v1/eu/preferencias/dock", map[string]any{"modo": "sempre_embaixo", "posicao": "embaixo"}), 200)
	expect(t, b.do("DELETE", "/v1/eu/preferencias/dock", nil), 200)
	if p := lerPrefsUI(t, a); p.Dock == nil || p.Dock.Modo != "esconde" {
		t.Fatalf("apagar a de B mexeu na do admin: %+v", p.Dock)
	}

	// volta ao padrão (e apagar de novo não é erro)
	r = a.do("DELETE", "/v1/eu/preferencias/dock", nil)
	expect(t, r, 200)
	p = prefsUI{}
	r.JSON(&p)
	if p.Dock != nil {
		t.Fatalf("depois de restaurar: %+v", p.Dock)
	}
	expect(t, a.do("DELETE", "/v1/eu/preferencias/dock", nil), 200)

	// chave de API não tem tela (e nem entra no HTTP: é só do MCP)
	r = a.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, r, 201)
	chave := &client{h: h, token: r.M()["chave"].(string)}
	if r := chave.do("PUT", "/v1/eu/preferencias/dock", map[string]any{"modo": "fixo", "posicao": "esquerda"}); r.Status != 401 && r.Status != 403 {
		t.Fatalf("chave de API gravou preferência de tela: %d %s", r.Status, r.Body)
	}

	// sem login
	expect(t, h.anon().do("GET", "/v1/eu/preferencias", nil), 401)
}

// YT-06: a visão (lista ou quadro) das telas de pedidos, por pessoa.
func TestPreferenciaVisaoPedidos(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Prefs Visao")
	a, b := x.admin, x.soA
	ler := func(c *client) *struct{ Vendas, Orcamentos string } {
		r := c.do("GET", "/v1/eu/preferencias", nil)
		expect(t, r, 200)
		var p struct {
			V *struct {
				Vendas     string `json:"vendas"`
				Orcamentos string `json:"orcamentos"`
			} `json:"visao_pedidos"`
		}
		r.JSON(&p)
		if p.V == nil {
			return nil
		}
		return &struct{ Vendas, Orcamentos string }{p.V.Vendas, p.V.Orcamentos}
	}
	if ler(a) != nil {
		t.Fatal("sem nada gravado deveria vir ausente")
	}
	expect(t, a.do("PUT", "/v1/eu/preferencias/visao_pedidos", map[string]any{"vendas": "grade", "orcamentos": "lista"}), 422)
	expect(t, a.do("PUT", "/v1/eu/preferencias/visao_pedidos", map[string]any{"vendas": "quadro"}), 422)
	expect(t, a.do("PUT", "/v1/eu/preferencias/visao_pedidos", map[string]any{"vendas": "quadro", "orcamentos": "lista", "x": 1}), 422)
	expect(t, a.do("PUT", "/v1/eu/preferencias/visao_pedidos", map[string]any{"vendas": "quadro", "orcamentos": "lista"}), 200)
	if v := ler(a); v == nil || v.Vendas != "quadro" || v.Orcamentos != "lista" {
		t.Fatalf("depois de gravar: %+v", v)
	}
	if ler(b) != nil {
		t.Fatal("outra pessoa vê a visão do admin")
	}
	expect(t, a.do("DELETE", "/v1/eu/preferencias/visao_pedidos", nil), 200)
	if ler(a) != nil {
		t.Fatal("depois de restaurar deveria vir ausente")
	}
	// o «quem sou eu» traz o grupo (a tela do quadro confere as situações que bloqueiam o grupo)
	r := a.do("GET", "/v1/auth/me", nil)
	expect(t, r, 200)
	if g, _ := r.M()["grupo_id"].(string); len(g) != 36 {
		t.Fatalf("grupo_id do /auth/me: %v", r.M()["grupo_id"])
	}
}

// A-01: o tamanho da tela (zoom de acessibilidade), lista fechada de percentuais, por pessoa. Ausente = automático no aparelho
// (TAMANHO-62); 100% escolhido é gravado como qualquer outro, para não virar automático numa tela grande.
func TestPreferenciaTamanhoTela(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Prefs Tamanho")
	a, b := x.admin, x.soA
	ler := func(c *client) int {
		r := c.do("GET", "/v1/eu/preferencias", nil)
		expect(t, r, 200)
		var p struct {
			T *struct {
				Percentual int `json:"percentual"`
			} `json:"tamanho_tela"`
		}
		r.JSON(&p)
		if p.T == nil {
			return 0
		}
		return p.T.Percentual
	}
	if ler(a) != 0 {
		t.Fatal("sem nada gravado deveria vir ausente (automático)")
	}
	for _, ruim := range []any{80, 101, 200, 0, -150, "150", 150.5, nil} {
		expect(t, a.do("PUT", "/v1/eu/preferencias/tamanho_tela", map[string]any{"percentual": ruim}), 422)
	}
	expect(t, a.do("PUT", "/v1/eu/preferencias/tamanho_tela", map[string]any{}), 422)
	expect(t, a.do("PUT", "/v1/eu/preferencias/tamanho_tela", map[string]any{"percentual": 150, "extra": 1}), 422)
	for _, ok := range []int{90, 100, 110, 125, 150, 175} {
		expect(t, a.do("PUT", "/v1/eu/preferencias/tamanho_tela", map[string]any{"percentual": ok}), 200)
		if got := ler(a); got != ok {
			t.Fatalf("gravou %d, leu %d", ok, got)
		}
	}
	expect(t, a.do("PUT", "/v1/eu/preferencias/tamanho_tela", map[string]any{"percentual": 100}), 200)
	if got := ler(a); got != 100 {
		t.Fatalf("100%% escolhido tem de ficar gravado, veio %d", got)
	}
	if ler(b) != 0 {
		t.Fatal("outra pessoa vê o tamanho do admin")
	}
	expect(t, a.do("DELETE", "/v1/eu/preferencias/tamanho_tela", nil), 200)
	if ler(a) != 0 {
		t.Fatal("depois de restaurar deveria vir ausente")
	}
}

func TestPreferenciaAvisoNotificacao(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Prefs Aviso")
	a, b := x.admin, x.soA
	ler := func(c *client) *bool {
		r := c.do("GET", "/v1/eu/preferencias", nil)
		expect(t, r, 200)
		var p struct {
			A *struct {
				Ativo bool `json:"ativo"`
			} `json:"aviso_notificacao"`
		}
		r.JSON(&p)
		if p.A == nil {
			return nil
		}
		return &p.A.Ativo
	}
	if ler(a) != nil {
		t.Fatal("sem nada gravado deveria vir ausente (ligado)")
	}
	expect(t, a.do("PUT", "/v1/eu/preferencias/aviso_notificacao", map[string]any{"ativo": "sim"}), 422)
	expect(t, a.do("PUT", "/v1/eu/preferencias/aviso_notificacao", map[string]any{"ativo": false, "extra": 1}), 422)
	expect(t, a.do("PUT", "/v1/eu/preferencias/aviso_notificacao", map[string]any{"ativo": false}), 200)
	if g := ler(a); g == nil || *g {
		t.Fatal("deveria ter gravado desligado")
	}
	if ler(b) != nil {
		t.Fatal("outra pessoa vê a preferência do admin")
	}
	expect(t, a.do("DELETE", "/v1/eu/preferencias/aviso_notificacao", nil), 200)
	if ler(a) != nil {
		t.Fatal("depois de restaurar deveria vir ausente")
	}
}

func TestIsolamentoPreferenciasUI(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Prefs Iso A")
	b, emailB := h.empresa("Prefs Iso B")
	expect(t, a.do("PUT", "/v1/eu/preferencias/dock", map[string]any{"modo": "fixo", "posicao": "direita"}), 200)
	if p := lerPrefsUI(t, b); p.Dock != nil {
		t.Fatal("a empresa B vê a preferência da A")
	}
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM usuario_preferencias_ui`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("RLS: a empresa B enxerga %d linha(s) da A", n)
		}
		return nil
	})
	// um usuário real da A: sem RLS o INSERT passaria pela FK, então a recusa prova o WITH CHECK da policy
	var userA string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM users WHERE tenant_id=$1 LIMIT 1`, tA).Scan(&userA); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO usuario_preferencias_ui (tenant_id, user_id, chave, valor) VALUES ($1, $2, 'dock', '{}')`, tA, userA); err == nil {
			return fmt.Errorf("a empresa B gravou com o tenant da A")
		}
		return nil
	})
}

// LX-07b: a visão (lista ou quadro) da tela de Entregas, por pessoa.
func TestPreferenciaVisaoEntregas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Prefs Visao Ent")
	a, b := x.admin, x.soA
	ler := func(c *client) string {
		r := c.do("GET", "/v1/eu/preferencias", nil)
		expect(t, r, 200)
		var p struct {
			V *struct {
				Visao string `json:"visao"`
			} `json:"visao_entregas"`
		}
		r.JSON(&p)
		if p.V == nil {
			return ""
		}
		return p.V.Visao
	}
	if ler(a) != "" {
		t.Fatal("sem nada gravado deveria vir ausente")
	}
	expect(t, a.do("PUT", "/v1/eu/preferencias/visao_entregas", map[string]any{"visao": "grade"}), 422)
	expect(t, a.do("PUT", "/v1/eu/preferencias/visao_entregas", map[string]any{"visao": "quadro", "x": 1}), 422)
	expect(t, a.do("PUT", "/v1/eu/preferencias/visao_entregas", map[string]any{"visao": "quadro"}), 200)
	if v := ler(a); v != "quadro" {
		t.Fatalf("depois de gravar: %q", v)
	}
	if ler(b) != "" {
		t.Fatal("outra pessoa vê a visão do admin")
	}
	expect(t, a.do("DELETE", "/v1/eu/preferencias/visao_entregas", nil), 200)
	if ler(a) != "" {
		t.Fatal("depois de restaurar deveria vir ausente")
	}
}
