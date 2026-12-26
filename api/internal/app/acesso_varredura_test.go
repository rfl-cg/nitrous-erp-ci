package app_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

// PERM-01: o motor de acesso (platform/acesso) nasce em modo compatível. Estas varreduras provam que ele responde o mesmo que o legado
// (authctx.Principal.Can) e que toda rota autenticada tem a ação que exige conhecida.

type rotaComSeg struct {
	id, metodo, caminho string
	op                  *huma.Operation
}

// rotasSemFachada: rotas que respondem 403 sem passar por perms.Require/Has (a checagem usa Principal.Can direto ou uma regra do próprio
// service). O motor ainda não as vê; a lista só encolhe (cada uma migra para perms.* numa tarefa futura da família PERM).
var rotasSemFachada = map[string]bool{
	"apagar-prospeccao": true, "encerrar-primeiro-acesso": true, "executar-ia-resumo-teste": true, "ler-ia-resumo-config": true,
	"listar-sugestoes-integracao": true, "previa-ia-resumo": true, "trocar-email-confirmacao": true, "ultimo-ia-resumo": true,
	"vendedores-prospeccao": true,
	// só quem administra a empresa, no navegador (exigirAdmin / admin(ctx) com Principal.Can("*")): não há ação de catálogo a exigir
	"situacao-exportacao-empresa": true, "pedir-exportacao-empresa": true, "ver-exportacao-empresa": true, "autorizar-download-exportacao-empresa": true,
	"salvar-contingencia-svc": true, // só o administrador, no navegador (perms.ExigirAdministradorNoNavegador)
	"salvar-recursos-nfe":     true, // só o administrador, no navegador (perms.ExigirAdministradorNoNavegador)
	"encaminhar-prospeccao":   true, "salvar-config-leads": true, "gerar-link-leads": true,
	"definir-substituicao-nfse":       true, // só o administrador, no navegador (perms.ExigirAdministradorNoNavegador)
	"definir-obra-nfse":               true, // idem
	"definir-ibscbs-producao-nfse":    true, // idem (rtc-55)
	"definir-leiaute-102-nfse":        true, // idem (nfse102-56)
	"definir-ibscbs-homologacao-nfse": true, // idem (natureza-56)
	"trocar-empresa":                  true, // sessão do navegador com o e-mail confirmado; só as empresas do próprio grupo (EMP-02)
}

// rotasComSeguranca lista as operações com segurança, em ordem estável.
func rotasComSeguranca(doc *huma.OpenAPI) []rotaComSeg {
	var out []rotaComSeg
	for p, item := range doc.Paths {
		for _, x := range []struct {
			m  string
			op *huma.Operation
		}{{"GET", item.Get}, {"POST", item.Post}, {"PUT", item.Put}, {"PATCH", item.Patch}, {"DELETE", item.Delete}} {
			if x.op != nil && len(x.op.Security) > 0 {
				out = append(out, rotaComSeg{x.op.OperationID, x.m, p, x.op})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

// observarRotas chama toda rota autenticada como quem não tem nenhuma permissão e devolve, por operação, a primeira ação que o service
// consultou (perms.Require) e o status.
func observarRotas(t *testing.T, h *harness) (acoes map[string]string, status map[string]int) {
	t.Helper()
	admin, _ := h.empresa("Acesso Rotas")
	nada, _ := usuarioNoGrupo(t, h, admin, "Sem nada rotas", []string{})
	prepararFixturesVarredura(t, h, admin)
	doc := h.app.API.OpenAPI()
	acoes, status = map[string]string{}, map[string]int{}
	var mu sync.Mutex
	soHas := map[string]string{}
	acesso.Observar(func(ctx context.Context, acao string, exigida bool) {
		id := acesso.RotaDe(ctx)
		mu.Lock()
		defer mu.Unlock()
		if id == "" {
			return
		}
		if m := acoes; exigida {
			if _, ok := m[id]; !ok {
				m[id] = acao
			}
		} else if _, ok := soHas[id]; !ok {
			soHas[id] = acao
		}
	})
	defer acesso.Observar(nil)
	for _, r := range rotasComSeguranca(doc) {
		status[r.id] = nada.send(requisicaoDaRota(h, doc, r.metodo, r.caminho, r.op, nada.token)).Status
	}
	for id, a := range soHas { // rota que só consulta com perms.Has: vale a primeira consulta (fallback do perms.Require)
		if _, ok := acoes[id]; !ok {
			acoes[id] = a
		}
	}
	return acoes, status
}

// TestAcessoGerarRotas regrava platform/acesso/rotas_acoes.go. Só roda com NITROUS_GERAR_ROTAS=1.
func TestAcessoGerarRotas(t *testing.T) {
	if os.Getenv("NITROUS_GERAR_ROTAS") != "1" {
		t.Skip("gerador: use NITROUS_GERAR_ROTAS=1")
	}
	h := setup(t)
	acoes, _ := observarRotas(t, h)
	ids := make([]string, 0, len(acoes))
	for id := range acoes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var b strings.Builder
	b.WriteString(`package acesso

// rotasAcoes: operationID → ação exigida («a|b» = qualquer uma). GERADA por
//
//	NITROUS_GERAR_ROTAS=1 bash scripts/test-api.sh -run TestAcessoGerarRotas ./internal/app/
//
// a partir da primeira permissão que cada rota consulta (perms.Require) numa chamada sem nenhuma permissão. Não edite à mão: para
// declarar de forma explícita use acesso.Declarar na própria rota (vence a tabela) ou rode o gerador de novo.
var rotasAcoes = map[string]string{
`)
	for _, id := range ids {
		fmt.Fprintf(&b, "\t%q: %q,\n", id, acoes[id])
	}
	b.WriteString("}\n")
	if err := os.WriteFile("../platform/acesso/rotas_acoes.go", []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d rotas com ação", len(ids))
}

// TestAcessoRotasDeclaradas: toda operação autenticada tem a ação que exige declarada (metadado explícito ou a tabela derivada do
// perms.Require). Rota nova que o service protege com perms.Require passa sozinha (e entra na lista de «derivadas» do log, para a
// tabela ser regerada); rota sem nenhuma ação e que não é «da própria pessoa» reprova.
func TestAcessoRotasDeclaradas(t *testing.T) {
	h := setup(t)
	acoes, status := observarRotas(t, h)
	semProva := map[string]bool{}
	for _, id := range semProvaIDs {
		semProva[id] = true
	}
	// «a&b» (o service exige todas) é declaração à mão: a varredura só enxerga a primeira consulta, que tem de ser uma das partes. Cada rota
	// assim entra aqui com o texto exato, para uma declaração composta não passar sozinha; o 403 de cada parte tem teste próprio
	compostas := map[string]string{"danfe-pdf-nota-compra": "fiscal.compras.ver&fiscal.notas.ver"}
	existe := map[string]bool{}
	var faltam, divergem, derivadas []string
	for _, r := range rotasComSeguranca(h.app.API.OpenAPI()) {
		existe[r.id] = true
		decl, _ := r.op.Metadata[acesso.MetaAcao].(string)
		obs, observada := acoes[r.id]
		switch {
		case decl != "" && observada && decl != obs && !(decl == compostas[r.id] && slices.Contains(acesso.PartesDaAcao(decl), obs)):
			divergem = append(divergem, fmt.Sprintf("%s: declarada %q, o service consulta %q", r.id, decl, obs))
		case decl != "":
		case observada:
			derivadas = append(derivadas, r.id)
		case r.op.Metadata[httpapi.MetaContador] == true: // portal do contador: o 403 vem do tipo de principal, não de permissão
		case status[r.id] >= 200 && status[r.id] < 300: // da própria pessoa: a varredura de permissão já a vetou
		case semProva[r.id], rotasSemFachada[r.id], rotasLivres[r.id]:
		default:
			faltam = append(faltam, fmt.Sprintf("%s %s (%s) -> %d", r.metodo, r.caminho, r.id, status[r.id]))
		}
	}
	var velhas []string
	for _, id := range acesso.IDsDaTabela() {
		if !existe[id] {
			velhas = append(velhas, id)
		}
	}
	if len(derivadas) > 0 {
		t.Logf("rotas sem ação na tabela (derivadas do perms.Require; regere com TestAcessoGerarRotas): %s", strings.Join(derivadas, ", "))
	}
	if len(divergem) > 0 {
		t.Errorf("a tabela rotas_acoes.go está desatualizada (regere com NITROUS_GERAR_ROTAS=1):\n  %s", strings.Join(divergem, "\n  "))
	}
	if len(velhas) > 0 {
		t.Errorf("a tabela cita operações que não existem mais: %s", strings.Join(velhas, ", "))
	}
	if len(faltam) > 0 {
		t.Errorf("rotas autenticadas sem nenhuma ação (nem perms.Require, nem declaração):\n  %s", strings.Join(faltam, "\n  "))
	}
}

// TestAcessoVarreduraEquivalencia (portão do PERM-01): o motor e o legado decidem igual.
//  1. HTTP: toda rota × grupos (Administração, Vendedor, Leitura, sem nada) → «403 ou não» igual nos dois modos.
//  2. Tipos de principal (pessoa, chave de API, OAuth): para todo o vocabulário de ações, motor == Principal.Can.
func TestAcessoVarreduraEquivalencia(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Acesso Equivalencia")
	var grupos []map[string]any
	admin.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	padrao := map[string][]string{"Leitura": perms.Escopos["mcp:read"], "Sem nada": {}}
	for _, g := range grupos {
		var ps []string
		for _, x := range g["permissoes"].([]any) {
			ps = append(ps, x.(string))
		}
		padrao[g["nome"].(string)] = ps
	}
	if len(padrao["Administração"]) == 0 || len(padrao["Vendedor"]) == 0 {
		t.Fatalf("grupos padrão não encontrados: %v", padrao)
	}
	nomes := make([]string, 0, len(padrao))
	for n := range padrao {
		nomes = append(nomes, n)
	}
	sort.Strings(nomes)

	doc := h.app.API.OpenAPI()
	pula := func(id string) bool { // derrubam a sessão de quem chama (a varredura ficaria sem token)
		for _, s := range []string{"logout", "sessao", "sessoes", "senha", "duas-etapas", "conta", "email"} {
			if strings.Contains(id, s) {
				return true
			}
		}
		return false
	}
	for _, nome := range nomes {
		cli, _ := usuarioNoGrupo(t, h, admin, "Eq "+nome, padrao[nome])
		comparadas, ignoradas := 0, 0
		for _, r := range rotasComSeguranca(doc) {
			if pula(r.id) {
				ignoradas++
				continue
			}
			acesso.ForcarLegado(false)
			motor := cli.send(requisicaoDaRota(h, doc, r.metodo, r.caminho, r.op, cli.token)).Status
			acesso.ForcarLegado(true)
			antigo := cli.send(requisicaoDaRota(h, doc, r.metodo, r.caminho, r.op, cli.token)).Status
			acesso.ForcarLegado(false)
			if motor == http.StatusUnauthorized || antigo == http.StatusUnauthorized {
				ignoradas++
				continue
			}
			comparadas++
			if (motor == http.StatusForbidden) != (antigo == http.StatusForbidden) {
				t.Errorf("grupo %q, %s %s (%s): motor=%d legado=%d", nome, r.metodo, r.caminho, r.id, motor, antigo)
			}
		}
		t.Logf("grupo %q: %d rotas comparadas, %d ignoradas", nome, comparadas, ignoradas)
	}

	// Vocabulário: catálogo, escopos, ações vistas nas rotas e curingas.
	vocab := map[string]bool{"*": true, "cadastros.*": true, "x": true}
	for _, chave := range todasPermissoesCatalogo() {
		vocab[chave] = true
	}
	for _, l := range perms.Escopos {
		for _, p := range l {
			vocab[p] = true
		}
	}
	for _, id := range acesso.IDsDaTabela() {
		a, _ := acesso.AcaoDaRota(id)
		for _, alt := range strings.Split(a, "|") {
			vocab[alt] = true
		}
	}
	for _, nome := range nomes {
		for _, tipo := range []string{"usuario", "chave_api", "oauth"} {
			base := authctx.Principal{Perms: padrao[nome], Tipo: tipo}
			p := base
			if tipo != "usuario" { // escopo ∩ permissões da pessoa, como o iam monta
				p.Perms = nil
				for _, esc := range []string{"mcp:read", "mcp:write"} {
					for _, perm := range perms.Escopos[esc] {
						if base.Can(perm) {
							p.Perms = append(p.Perms, perm)
						}
					}
				}
			}
			p = acesso.Anexar(p)
			for a := range vocab {
				if got, want := acesso.TemPerm(p, a), (authctx.Principal{Perms: p.Perms}).Can(a); got != want {
					t.Errorf("%s/%s ação %q: motor=%v legado=%v", nome, tipo, a, got, want)
				}
			}
		}
	}
}

// As versões da política sobem sozinhas (gatilhos da 1600) e o acesso_config respeita o isolamento entre empresas.
func TestAcessoVersoesEIsolamento(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	adminA, emailA := h.empresa("Acesso Versao A")
	_, emailB := h.empresa("Acesso Versao B")
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	pv := func() (v int64) {
		h.db.Sys.QueryRow(ctx, `SELECT politica_versao FROM tenant_config WHERE tenant_id = $1`, tenantA).Scan(&v)
		return
	}
	av := func(email string) (v int64) {
		h.db.Sys.QueryRow(ctx, `SELECT acesso_versao FROM users WHERE lower(email) = lower($1)`, email).Scan(&v)
		return
	}
	pv0 := pv()
	_, _ = usuarioNoGrupo(t, h, adminA, "Versao 1", []string{"agenda.ver"})
	var email string
	if err := h.db.Sys.QueryRow(ctx, `SELECT email FROM users WHERE nome = 'Usuário Versao 1' AND tenant_id = $1`, tenantA).Scan(&email); err != nil {
		t.Fatal(err)
	}
	gid := grupoID(t, adminA, "Versao 1")
	if pv() <= pv0 {
		t.Fatalf("criar grupo deveria subir a versão da empresa (%d → %d)", pv0, pv())
	}
	pv1, av1 := pv(), av(email)
	expect(t, adminA.do("PUT", "/v1/grupos-acesso/"+gid, map[string]any{"nome": "Versao 1", "permissoes": []string{"agenda.ver", "agenda.editar"}}), 200)
	if pv() <= pv1 {
		t.Fatal("editar permissões do grupo deveria subir a versão da empresa")
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE users SET grupo_id = (SELECT id FROM grupos_acesso WHERE tenant_id = $1 AND sistema) WHERE lower(email) = lower($2)`, tenantA, email); err != nil {
		t.Fatal(err)
	}
	if av(email) <= av1 {
		t.Fatal("trocar o grupo da pessoa deveria subir a versão dela")
	}
	// a pessoa passa a ver a nova política na próxima requisição (versão e lista chaveiam o cache)
	login(t, h, email, "senha-do-grupo-123").do("GET", "/v1/auth/me", nil)

	for _, tabela := range []string{"acesso_config"} {
		txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
			var outras int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
				return err
			}
			if outras != 0 {
				t.Fatalf("a empresa B enxerga %d linha(s) de %s da A", outras, tabela)
			}
			return nil
		})
	}
	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE acesso_config SET rede_rls = true WHERE tenant_id = $1`, tenantA); err != nil {
			return err
		}
		var rede bool
		h.db.Sys.QueryRow(ctx, `SELECT rede_rls FROM acesso_config WHERE tenant_id = $1`, tenantA).Scan(&rede)
		if rede {
			t.Fatal("B alterou o acesso_config da A")
		}
		return nil
	})
	// nitrous_sys lê só a versão da empresa
	var v int64
	if err := h.api.Sys.QueryRow(ctx, `SELECT politica_versao FROM tenant_config WHERE tenant_id = $1`, tenantA).Scan(&v); err != nil || v < 1 {
		t.Fatalf("sys deveria ler politica_versao: %v %d", err, v)
	}
	if err := h.api.Sys.QueryRow(ctx, `SELECT registros_por_pagina FROM tenant_config LIMIT 1`).Scan(&v); err == nil {
		t.Fatal("sys não pode ler as outras colunas de tenant_config")
	}
}
