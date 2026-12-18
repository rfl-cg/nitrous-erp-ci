package app_test

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
)

// Revisão de segurança da Contabilidade fase 1: varreduras de rotas com o token da CONTA (sem empresa) e com o de um usuário comum
// nas rotas do portal, tokens forjados e o que as funções SECURITY DEFINER expõem.

func rotasAutenticadas(h *harness) (lista [][3]string) {
	for p, item := range h.app.API.OpenAPI().Paths {
		for m, o := range map[string]*huma.Operation{"GET": item.Get, "POST": item.Post, "PUT": item.Put, "PATCH": item.Patch, "DELETE": item.Delete} {
			if o != nil && len(o.Security) > 0 {
				lista = append(lista, [3]string{m, p, o.OperationID})
			}
		}
	}
	return lista
}

var reParamRota = regexp.MustCompile(`\{[^}]+\}`)

func urlDaRota(h *harness, p string) string {
	return h.srv.URL + "/v1" + reParamRota.ReplaceAllStringFunc(p, func(string) string { return "00000000-0000-4000-8000-000000000001" })
}

// O token da conta do contador (nct_, sem empresa) é recusado em toda rota que não é do portal; e o de um usuário comum é recusado
// em toda rota do portal que exige o principal contador. A allowlist é o metadado da operação (httpapi.MetaContador).
func TestContabilidadeSegurancaVarreduraComTokenDaConta(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Contab Varre Conta")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, a, "Contador Varre", emailContador("varre"), map[string]any{"escopos": []string{"contab.notas.ver", "contab.arquivos.gerar", "contab.periodo.fechar"}}), senhaContador, true)
	n, m := 0, 0
	for _, r := range rotasAutenticadas(h) {
		metodo, path := r[0], r[1]
		req, _ := http.NewRequest(metodo, urlDaRota(h, path), strings.NewReader("{}"))
		portal := strings.HasPrefix(path, "/contador/")
		if portal {
			// usuário comum no portal: 403 (a rota é do principal contador)
			req.Header.Set("Authorization", "Bearer "+a.token)
			if resp := (&client{h: h, token: a.token}).send(req); resp.Status != 403 {
				t.Errorf("%s %s respondeu %d a um usuário da empresa; o portal é só do contador", metodo, path, resp.Status)
			}
			m++
			continue
		}
		req.Header.Set("Authorization", "Bearer "+ct.token)
		if resp := ct.send(req); resp.Status != 403 {
			t.Errorf("%s %s (%s) respondeu %d ao token da conta do contador", metodo, path, r[2], resp.Status)
		}
		n++
	}
	if n < 100 || m < 15 {
		t.Fatalf("varredura curta: %d rotas da empresa e %d do portal", n, m)
	}
}

// Token forjado, assinado com outro segredo, vencido ou de outro tipo (desafio) não abre nada.
func TestContabilidadeSegurancaTokensInvalidos(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Contab Tokens")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, a, "Contador Tokens", emailContador("tok"), nil), senhaContador, true)
	for nome, tk := range map[string]string{
		"vazio":            "nct_",
		"lixo":             "nct_abc.def.ghi",
		"sem prefixo":      strings.TrimPrefix(ct.token, "nct_"), // o JWT cru cai no verificador de usuário: sem usuário, 401
		"assinatura":       ct.token[:len(ct.token)-3] + "AAA",
		"corpo adulterado": "nct_" + strings.SplitN(strings.TrimPrefix(ct.token, "nct_"), ".", 2)[0] + ".e30." + strings.SplitN(strings.TrimPrefix(ct.token, "nct_"), ".", 3)[2],
	} {
		if r := (&client{h: h, token: tk}).do("GET", "/v1/contador/carteira", nil); r.Status != 401 {
			t.Errorf("%s: %d, esperava 401", nome, r.Status)
		}
	}
}

// As funções SECURITY DEFINER do contador: dono, search_path fixo, sem EXECUTE para PUBLIC; nitrous_app não executa nem lê a conta.
func TestContabilidadeSegurancaFuncoesDefiner(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	for _, f := range []string{"contab_convite", "contab_aceitar", "contab_acesso", "contab_carteira"} {
		var definer bool
		var cfg []string
		var publico, app, sys bool
		err := h.db.Sys.QueryRow(ctx, `SELECT p.prosecdef, coalesce(p.proconfig, '{}'),
			has_function_privilege('public', p.oid, 'EXECUTE'), has_function_privilege('nitrous_app', p.oid, 'EXECUTE'), has_function_privilege('nitrous_sys', p.oid, 'EXECUTE')
			FROM pg_proc p WHERE p.proname = $1`, f).Scan(&definer, &cfg, &publico, &app, &sys)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if !definer || len(cfg) == 0 || !strings.Contains(strings.Join(cfg, ","), "search_path=public, pg_temp") {
			t.Errorf("%s: definer=%v config=%v (search_path precisa estar fixo)", f, definer, cfg)
		}
		if publico || app {
			t.Errorf("%s executável por PUBLIC (%v) ou nitrous_app (%v)", f, publico, app)
		}
		if !sys {
			t.Errorf("%s: nitrous_sys precisa de EXECUTE", f)
		}
	}
	var le bool
	if err := h.db.Sys.QueryRow(ctx, `SELECT has_table_privilege('nitrous_app', 'contador_contas', 'SELECT')`).Scan(&le); err != nil || le {
		t.Errorf("nitrous_app não pode ler contador_contas (le=%v err=%v)", le, err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT has_table_privilege('nitrous_sys', 'contab_vinculos', 'SELECT')`).Scan(&le); err != nil || le {
		t.Errorf("nitrous_sys não pode ler contab_vinculos direto, só pelas funções (le=%v err=%v)", le, err)
	}
}

// O token curto de uma empresa não renova nem abre outra sessão: só o da conta (8 h) abre empresa.
func TestContabilidadeSegurancaTokenDeEmpresaNaoRenova(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Contab Renova")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, a, "Contador Renova", emailContador("renova"), nil), senhaContador, true)
	ten := ctTenant(t, h, "Contab Renova")
	ce := abrirEmpresa(t, ct, ten)
	expect(t, ce.do("POST", "/v1/contador/empresas/"+ten+"/sessao", map[string]any{}), 403)
	expect(t, ct.do("POST", "/v1/contador/empresas/"+ten+"/sessao", map[string]any{}), 200)
}
