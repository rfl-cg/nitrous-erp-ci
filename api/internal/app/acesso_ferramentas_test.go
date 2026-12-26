package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/mcpserver"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
)

// PERM-35: a ação (permissão) de cada ferramenta do MCP sai do que o service confere, como a das rotas (acesso_varredura_test.go): a
// ferramenta é chamada por quem não tem nenhuma permissão e o motor registra a primeira ação consultada. A tabela está em
// platform/acesso/ferramentas_acoes.go; ferramenta nova declara a dela com exigeAcao no def, ou entra na tabela por este teste.

// consultaSonda é uma ação que o service consultou durante a chamada de uma ferramenta (exigida = perms.Require; senão, só perms.Has).
type consultaSonda struct {
	acao    string
	exigida bool
}

// registroSonda guarda, por ferramenta, as ações consultadas na ordem em que apareceram.
type registroSonda struct {
	mu sync.Mutex
	po map[string][]consultaSonda
}

func (r *registroSonda) juntar(nome, acao string, exigida bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.po[nome] = append(r.po[nome], consultaSonda{acao, exigida})
}

func (r *registroSonda) tirar(nome string) []consultaSonda {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.po[nome]
	delete(r.po, nome)
	return c
}

// chamarFerramenta roda a ferramenta pelo mesmo caminho do assistente (ToolDef.Run) com os argumentos mínimos do esquema e devolve o que o
// service consultou. Uma ferramenta que entra em pânico com argumento vazio não derruba a varredura.
func chamarFerramenta(d ai.ToolDef, p authctx.Principal, reg *registroSonda) []consultaSonda {
	reg.tirar(d.Tool.Name)
	ctx, cancela := context.WithTimeout(authctx.With(context.Background(), p), 20*time.Second)
	defer cancela()
	func() {
		defer func() { _ = recover() }()
		_, _ = d.Run(ctx, argsDoEsquema(d.Schema))
	}()
	return reg.tirar(d.Tool.Name)
}

// soVer diz se toda parte da ação é de leitura (verbo «ver»): a sonda só chegou à leitura prévia do service.
func soVer(acao string) bool { return acao != "" && !acesso.TemAcaoDeEscrita(acao) }

// sondaFerramentas é o que a varredura observa de cada ferramenta do MCP.
type sondaFerramentas struct {
	// primeira é a ação que o service exigiu primeiro (perms.Require) de quem não tem permissão nenhuma e, na falta, a primeira só consultada
	// (perms.Has). É o que gera a tabela.
	primeira map[string]string
	// funda existe só para a escrita cuja primeira ação é só de leitura: o service lê o registro antes de conferir a permissão de gravar. É
	// o que o service exigiu de quem pode ver tudo e nada além (a leitura passa e a primeira permissão de gravar recusa). Quando o service
	// procura o registro primeiro, o id de teste não existe e a sonda funda também para na leitura: a tabela tem a ação à mão.
	funda   map[string][]string
	escrita map[string]bool
	nomes   []string
}

// observarFerramentas chama toda ferramenta do MCP, pelo mesmo caminho do assistente (ToolDef.Run), como quem não tem permissão nenhuma e,
// para a escrita que só mostrou a leitura prévia, como quem pode ver tudo.
func observarFerramentas(t *testing.T, h *harness) sondaFerramentas {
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
	var vers []string // toda permissão de leitura do catálogo
	for _, m := range acesso.Catalogo() {
		for _, a := range m.Acoes {
			if a.Verbo == "ver" {
				vers = append(vers, string(a.Chave))
			}
		}
	}
	reg := &registroSonda{po: map[string][]consultaSonda{}}
	acesso.Observar(func(ctx context.Context, acao string, exigida bool) {
		if nome := acesso.FerramentaDe(ctx); nome != "" {
			reg.juntar(nome, acao, exigida)
		}
	})
	defer acesso.Observar(nil)
	out := sondaFerramentas{primeira: map[string]string{}, funda: map[string][]string{}, escrita: map[string]bool{}}
	for _, d := range defs {
		nome := d.Tool.Name
		out.nomes = append(out.nomes, nome)
		out.escrita[nome] = !d.ReadOnly
		sem := authctx.Principal{TenantID: tenant, LojaID: loja, UserID: uuid.New(), Nome: "Sem nada", Tipo: "usuario", Canal: "mcp", Perms: []string{}}
		consultas := chamarFerramenta(d, sem, reg)
		for _, c := range consultas {
			if c.exigida {
				out.primeira[nome] = c.acao
				break
			}
		}
		if _, ok := out.primeira[nome]; !ok && len(consultas) > 0 {
			out.primeira[nome] = consultas[0].acao
		}
		if a, ok := out.primeira[nome]; ok && out.escrita[nome] && soVer(a) {
			vendo := authctx.Principal{TenantID: tenant, LojaID: loja, UserID: uuid.New(), Nome: "Só vê", Tipo: "usuario", Canal: "mcp", Perms: vers}
			for _, c := range chamarFerramenta(d, vendo, reg) {
				if c.exigida && !slices.Contains(out.funda[nome], c.acao) {
					out.funda[nome] = append(out.funda[nome], c.acao)
				}
			}
		}
	}
	sort.Strings(out.nomes)
	return out
}

// TestAcessoFerramentasAcoes: toda ferramenta do MCP tem a ação que exige declarada (opção do def ou tabela derivada do perms.Require), a
// tabela gerada é a que a sonda produz hoje e a ação declarada não diverge do que o service consulta. Quando falta ou diverge, a falha traz a
// tabela inteira regerada (cole em platform/acesso/ferramentas_acoes.go).
func TestAcessoFerramentasAcoes(t *testing.T) {
	h := setup(t)
	obs := observarFerramentas(t, h)
	existe := map[string]bool{}
	var faltam, divergem, semAcao, atrasadas []string
	for _, n := range obs.nomes {
		existe[n] = true
		e, ok := acesso.EntradaDaIA(acesso.IATipoFerramenta, n)
		if !ok {
			t.Errorf("%s não está no catálogo da IA", n)
			continue
		}
		o, observada := obs.primeira[n]
		tab, naTabela := acesso.AcaoDaFerramenta(n)
		switch {
		case e.Acao == "" && !observada:
			semAcao = append(semAcao, n)
		case e.Acao == "":
			faltam = append(faltam, n)
		case naTabela && observada && obs.escrita[n] && soVer(o):
			// a sonda só viu a leitura prévia: a tabela tem a ação de gravar à mão e toda permissão de gravar que a sonda funda alcançou
			// (as de leitura são a leitura prévia, que a ação pode ou não repetir) precisa estar nela
			partes := acesso.PartesDaAcao(tab)
			for _, a := range obs.funda[n] {
				for _, p := range acesso.PartesDaAcao(a) {
					if acesso.TemAcaoDeEscrita(p) && !slices.Contains(partes, p) {
						divergem = append(divergem, fmt.Sprintf("%s: o service exige %q e a tabela tem %q", n, p, tab))
					}
				}
			}
		case naTabela && observada && tab != o:
			atrasadas = append(atrasadas, fmt.Sprintf("%s: tabela %q, a sonda produz %q", n, tab, o))
		case !naTabela && observada && !slices.Contains(acesso.PartesDaAcao(e.Acao), o) && e.Acao != o:
			divergem = append(divergem, fmt.Sprintf("%s: declarada %q, o service consulta %q", n, e.Acao, o))
		}
	}
	var velhas []string
	for _, n := range acesso.NomesDaTabelaDeFerramentas() {
		if !existe[n] {
			velhas = append(velhas, n)
		}
	}
	if len(faltam) == 0 && len(divergem) == 0 && len(velhas) == 0 && len(semAcao) == 0 && len(atrasadas) == 0 {
		return
	}
	// a tabela regerada: a observada onde houve (a atual, à mão, na escrita que a sonda só viu até a leitura), a atual no resto
	final := map[string]string{}
	for _, n := range obs.nomes {
		atual, naTabela := acesso.AcaoDaFerramenta(n)
		if a, ok := obs.primeira[n]; ok {
			final[n] = a
			if obs.escrita[n] && soVer(a) {
				if naTabela && acesso.TemAcaoDeEscrita(atual) {
					final[n] = atual
				} else if len(obs.funda[n]) > 0 && acesso.TemAcaoDeEscrita(strings.Join(obs.funda[n], "&")) {
					final[n] = strings.Join(obs.funda[n], "&")
				}
			}
		} else if naTabela {
			final[n] = atual
		}
	}
	var b strings.Builder
	for _, n := range obs.nomes {
		if a, ok := final[n]; ok {
			fmt.Fprintf(&b, "\t%q: %q,\n", n, a)
		}
	}
	t.Errorf("ferramentas sem ação na tabela (%d): %s\nsem ação nenhuma, nem observada (%d): %s\ntabela atrasada (%d):\n  %s\ndivergem (%d):\n  %s\nvelhas (%d): %s\n=== TABELA INICIO ===\n%s=== TABELA FIM ===",
		len(faltam), strings.Join(faltam, ", "), len(semAcao), strings.Join(semAcao, ", "), len(atrasadas), strings.Join(atrasadas, "\n  "),
		len(divergem), strings.Join(divergem, "\n  "), len(velhas), strings.Join(velhas, ", "), b.String())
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
				if modo == "ativo" {
					// PERM-36 (§23.9): fora do modo compatível o MCP lista só o que a pessoa pode fazer: as leituras e as propostas da lista curta
					// (a escrita passa pela proposta, com cartão e confirmação); quem não tem nada vê menos que quem tem tudo
					for n := range vistas {
						_, proposta := acesso.EntradaDaIA(acesso.IATipoProposta, n)
						if !proposta && !slices.Contains(leituras, n) {
							t.Errorf("%s (%s): a escrita %s apareceu na lista do MCP sem ser proposta", nome, modo, n)
						}
					}
					if nome == "admin" && (!vistas["buscar_clientes"] || len(vistas) < len(leituras)/2) {
						t.Errorf("admin (ativo): o MCP lista só %d ferramentas", len(vistas))
					}
					if nome == "sem nada" && len(vistas) >= len(todas) {
						t.Errorf("sem nada (ativo): o MCP lista %d de %d ferramentas", len(vistas), len(todas))
					}
					continue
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
