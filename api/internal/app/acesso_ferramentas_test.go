package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/assistente"
	"nitrous/api/internal/mcpserver"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
)

// PERM-35: a ação (permissão) de cada ferramenta do MCP sai do que o service confere, como a das rotas (acesso_varredura_test.go): a
// ferramenta é chamada por quem não tem nenhuma permissão e o motor registra a primeira ação consultada. A tabela está em
// platform/acesso/ferramentas_acoes.go; ferramenta nova declara a dela com exigeAcao no def, ou entra na tabela por este teste.

// observarFerramentas chama toda ferramenta do MCP, pelo mesmo caminho do assistente (ToolDef.Run), como quem não tem permissão nenhuma.
// Devolve a primeira ação que o service exigiu (perms.Require) e, na falta, a primeira que só consultou (perms.Has).
func observarFerramentas(t *testing.T, h *harness) (acoes map[string]string, nomes []string) {
	t.Helper()
	h.empresa("Acesso Ferramentas")
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = $1`, "Acesso Ferramentas").Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	var loja uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM lojas WHERE tenant_id = $1 ORDER BY created_at LIMIT 1`, tenant).Scan(&loja); err != nil {
		t.Fatal(err)
	}
	_, defs := mcpserver.Build(h.app.MCPDeps)
	acoes = map[string]string{}
	soHas := map[string]string{}
	var mu sync.Mutex
	acesso.Observar(func(ctx context.Context, acao string, exigida bool) {
		nome := acesso.FerramentaDe(ctx)
		if nome == "" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if exigida {
			if _, ok := acoes[nome]; !ok {
				acoes[nome] = acao
			}
		} else if _, ok := soHas[nome]; !ok {
			soHas[nome] = acao
		}
	})
	defer acesso.Observar(nil)
	for _, d := range defs {
		nomes = append(nomes, d.Tool.Name)
		p := authctx.Principal{TenantID: tenant, LojaID: loja, UserID: uuid.New(), Nome: "Sem nada", Tipo: "usuario", Canal: "mcp", Perms: []string{}}
		ctx, cancela := context.WithTimeout(authctx.With(context.Background(), p), 20*time.Second)
		func() {
			defer func() { _ = recover() }() // uma ferramenta que entra em pânico com argumento vazio não derruba a varredura
			_, _ = d.Run(ctx, argsDoEsquema(d.Schema))
		}()
		cancela()
	}
	for n, a := range soHas {
		if _, ok := acoes[n]; !ok {
			acoes[n] = a
		}
	}
	sort.Strings(nomes)
	return acoes, nomes
}

// TestAcessoFerramentasAcoes: toda ferramenta do MCP tem a ação que exige declarada (opção do def ou tabela derivada do perms.Require) e
// as duas não divergem. Quando falta ou diverge, a falha traz a tabela inteira regerada (cole em platform/acesso/ferramentas_acoes.go).
func TestAcessoFerramentasAcoes(t *testing.T) {
	h := setup(t)
	obs, nomes := observarFerramentas(t, h)
	existe := map[string]bool{}
	var faltam, divergem, semAcao []string
	for _, n := range nomes {
		existe[n] = true
		e, ok := acesso.EntradaDaIA(acesso.IATipoFerramenta, n)
		if !ok {
			t.Errorf("%s não está no catálogo da IA", n)
			continue
		}
		o, observada := obs[n]
		switch {
		case e.Acao == "" && !observada:
			semAcao = append(semAcao, n)
		case e.Acao == "":
			faltam = append(faltam, n)
		case observada && !contem(acesso.PartesDaAcao(e.Acao), o) && e.Acao != o:
			divergem = append(divergem, fmt.Sprintf("%s: declarada %q, o service consulta %q", n, e.Acao, o))
		}
	}
	var velhas []string
	for _, n := range acesso.NomesDaTabelaDeFerramentas() {
		if !existe[n] {
			velhas = append(velhas, n)
		}
	}
	if len(faltam) == 0 && len(divergem) == 0 && len(velhas) == 0 && len(semAcao) == 0 {
		return
	}
	// a tabela regerada: a observada onde houve, a atual no resto
	final := map[string]string{}
	for _, n := range nomes {
		if a, ok := obs[n]; ok {
			final[n] = a
		} else if a, ok := acesso.AcaoDaFerramenta(n); ok {
			final[n] = a
		}
	}
	var b strings.Builder
	for _, n := range nomes {
		if a, ok := final[n]; ok {
			fmt.Fprintf(&b, "\t%q: %q,\n", n, a)
		}
	}
	t.Errorf("ferramentas sem ação na tabela (%d): %s\nsem ação nenhuma, nem observada (%d): %s\ndivergem (%d):\n  %s\nvelhas (%d): %s\n=== TABELA INICIO ===\n%s=== TABELA FIM ===",
		len(faltam), strings.Join(faltam, ", "), len(semAcao), strings.Join(semAcao, ", "), len(divergem), strings.Join(divergem, "\n  "), len(velhas), strings.Join(velhas, ", "), b.String())
}

func contem(l []string, x string) bool {
	for _, y := range l {
		if y == x {
			return true
		}
	}
	return false
}

// TestAcessoPERM35: o catálogo da IA só descreve. Em modo compatível e em modo ativo, a lista de ferramentas do MCP é a mesma para quem tem
// tudo e para quem não tem nada (o filtro por perfil é do PERM-36), a chamada permitida funciona e a negada é recusada pelo service, tanto
// pelo transporte MCP quanto pelo caminho do Assistente (ToolDef.Run).
func TestAcessoPERM35(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Acesso P35")
	nada, _ := usuarioNoGrupo(t, h, admin, "Sem nada p35", []string{"config.chaves_api"}) // só o que cria a chave; o resto é negado
	tenant := uuid.MustParse(h.tenantDe(t, "Acesso P35"))
	_, defs := mcpserver.Build(h.app.MCPDeps)
	todas := map[string]bool{}
	var leituras []string
	for _, d := range defs {
		todas[d.Tool.Name] = true
		if d.ReadOnly {
			leituras = append(leituras, d.Tool.Name)
		}
	}
	for _, modo := range []string{"compat", "ativo"} {
		t.Run(modo, func(t *testing.T) {
			if _, err := h.db.Sys.Exec(context.Background(), `UPDATE acesso_config SET modo = $2::jsonb WHERE tenant_id = $1`, tenant, fmt.Sprintf(`{"*":%q}`, modo)); err != nil {
				t.Fatal(err)
			}
			sa := h.sessaoMCP(t, admin, "mcp:read", "mcp:write")
			sn := h.sessaoMCP(t, nada, "mcp:read", "mcp:write")
			for nome, s := range map[string]*mcp.ClientSession{"admin": sa, "sem nada": sn} {
				lista, err := s.ListTools(context.Background(), nil)
				if err != nil {
					t.Fatal(err)
				}
				vistas := map[string]bool{}
				for _, x := range lista.Tools {
					vistas[x.Name] = true
					if _, ok := acesso.EntradaDaIA(acesso.IATipoFerramenta, x.Name); !ok {
						t.Errorf("%s: %s listada e fora do catálogo", nome, x.Name)
					}
				}
				for n := range todas {
					if !vistas[n] {
						t.Errorf("%s (%s): a ferramenta %s sumiu da lista do MCP", nome, modo, n)
					}
				}
				if len(vistas) != len(todas) {
					t.Errorf("%s (%s): o MCP lista %d ferramentas, o catálogo tem %d", nome, modo, len(vistas), len(todas))
				}
			}
			if _, err := chamarMCP(sa, "buscar_clientes", map[string]any{}); err != nil {
				t.Errorf("admin deveria listar clientes (%s): %v", modo, err)
			}
			if _, err := chamarMCP(sn, "buscar_clientes", map[string]any{}); err == nil {
				t.Errorf("quem não tem permissão não pode listar clientes (%s)", modo)
			}
			// o caminho do Assistente: a mesma definição, o mesmo service, a mesma recusa
			var run func(context.Context, json.RawMessage) (any, error)
			for _, d := range defs {
				if d.Tool.Name == "buscar_clientes" {
					run = d.Run
				}
			}
			var loja uuid.UUID
			if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM lojas WHERE tenant_id = $1 ORDER BY created_at LIMIT 1`, tenant).Scan(&loja); err != nil {
				t.Fatal(err)
			}
			tid := tenant
			ctxSem := authctx.With(context.Background(), authctx.Principal{TenantID: tid, LojaID: loja, UserID: uuid.New(), Tipo: "usuario", Canal: "ia", Perms: []string{}})
			if _, err := run(ctxSem, json.RawMessage(`{}`)); err == nil {
				t.Errorf("o Assistente sem permissão não pode listar clientes (%s)", modo)
			}
			ctxTudo := authctx.With(context.Background(), authctx.Principal{TenantID: tid, LojaID: loja, UserID: uuid.New(), Tipo: "usuario", Canal: "ia", Perms: []string{"*"}, TodasLojas: true})
			if _, err := run(ctxTudo, json.RawMessage(`{}`)); err != nil {
				t.Errorf("o Assistente com permissão lista clientes (%s): %v", modo, err)
			}
		})
	}
	// o Assistente oferece ao modelo as de leitura menos as de semRede: a lista não depende do catálogo
	if len(assistente.FerramentasDeLeitura(defs)) == 0 || len(assistente.FerramentasDeLeitura(defs)) >= len(defs) || len(leituras) == 0 {
		t.Errorf("a lista de leitura do Assistente está errada: %d de %d", len(assistente.FerramentasDeLeitura(defs)), len(defs))
	}
}

const idDeEsquema = "0198a7d2-0000-7000-8000-000000000001"

// argsDoEsquema monta argumentos que passam da validação do esquema (só os campos obrigatórios, com valores plausíveis) para que o service
// chegue ao perms.Require: sem isso, mais da metade das ferramentas recusa o `{}` antes de consultar a permissão e a ação não é observada.
func argsDoEsquema(raw json.RawMessage) json.RawMessage {
	var raiz map[string]any
	if json.Unmarshal(raw, &raiz) != nil {
		return json.RawMessage(`{}`)
	}
	v := valorDoEsquema(raiz, raiz, "", 0)
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}

func valorDoEsquema(raiz, s map[string]any, nome string, prof int) any {
	if ref, ok := s["$ref"].(string); ok {
		if def, ok := resolverRef(raiz, ref); ok {
			s = def
		}
	}
	if alts, ok := s["anyOf"].([]any); ok {
		for _, a := range alts {
			if m, ok := a.(map[string]any); ok && m["type"] != "null" {
				return valorDoEsquema(raiz, m, nome, prof)
			}
		}
	}
	if en, ok := s["enum"].([]any); ok && len(en) > 0 {
		return en[0]
	}
	tipo, _ := s["type"].(string)
	if ts, ok := s["type"].([]any); ok {
		for _, x := range ts {
			if str, _ := x.(string); str != "null" {
				tipo = str
				break
			}
		}
	}
	desc, _ := s["description"].(string)
	switch tipo {
	case "object":
		out := map[string]any{}
		if prof > 4 {
			return out
		}
		props, _ := s["properties"].(map[string]any)
		req, _ := s["required"].([]any)
		for _, r := range req {
			k, _ := r.(string)
			if p, ok := props[k].(map[string]any); ok {
				out[k] = valorDoEsquema(raiz, p, k, prof+1)
			}
		}
		return out
	case "array":
		it, _ := s["items"].(map[string]any)
		if prof > 4 || it == nil {
			return []any{}
		}
		return []any{valorDoEsquema(raiz, it, nome, prof+1)}
	case "integer", "number":
		n := 1.0
		if m, ok := s["minimum"].(float64); ok && m > n {
			n = m
		}
		if m, ok := s["maximum"].(float64); ok && m < n {
			n = m
		}
		return n
	case "boolean":
		return false
	case "string":
		f, _ := s["format"].(string)
		l := strings.ToLower(nome + " " + desc)
		switch {
		case f == "uuid" || strings.HasSuffix(nome, "_id") || nome == "id" || strings.Contains(l, "(uuid)"):
			return idDeEsquema
		case f == "date" || f == "date-time" || strings.Contains(l, "aaaa-mm-dd"):
			return "2026-01-15"
		case strings.Contains(l, "aaaa-mm") && !strings.Contains(l, "dd"):
			return "2026-01"
		}
		x := "x"
		if m, ok := s["minLength"].(float64); ok && m > 1 {
			x = strings.Repeat("x", int(m))
		}
		return x
	}
	return nil
}

func resolverRef(raiz map[string]any, ref string) (map[string]any, bool) {
	caminho := strings.Split(strings.TrimPrefix(ref, "#/"), "/")
	var atual any = raiz
	for _, c := range caminho {
		m, ok := atual.(map[string]any)
		if !ok {
			return nil, false
		}
		atual = m[c]
	}
	r, ok := atual.(map[string]any)
	return r, ok
}
