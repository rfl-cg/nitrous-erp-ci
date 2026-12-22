// Package arquitetura guarda testes de arquitetura (ARQ-01): regras do AGENTS.md §2 conferidas
// sobre o código-fonte, sem banco. Estas regras só ganham exceções com justificativa de uma linha;
// a lista de exceções só encolhe (exceção que já não é violação falha o teste).
// As regras de banco (RLS, FK composta) ficam em internal/app/arquitetura_banco_test.go.
package arquitetura

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// arquivo é um arquivo .go de produção (sem _test.go) já com o AST de imports e declarações.
type arquivo struct {
	rel     string // caminho relativo a api/, com "/"
	pacote  string // diretório relativo a api/
	imports map[string]bool
	ast     *ast.File
}

func carregar(t *testing.T) []arquivo {
	t.Helper()
	raiz, err := filepath.Abs("../..") // api/
	if err != nil {
		t.Fatal(err)
	}
	var out []arquivo
	fset := token.NewFileSet()
	err = filepath.WalkDir(filepath.Join(raiz, "internal"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(raiz, p)
		rel = filepath.ToSlash(rel)
		a := arquivo{rel: rel, pacote: filepath.ToSlash(filepath.Dir(rel)), imports: map[string]bool{}, ast: f}
		for _, im := range arqtest.Imports(f, nil) {
			a.imports[im.Caminho] = true
		}
		out = append(out, a)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) < 500 {
		t.Fatalf("esperava centenas de arquivos em internal/, achei %d (caminho errado?)", len(out))
	}
	return out
}

// confere compara as violações achadas com a lista de exceções (arquivo -> justificativa).
// Violação fora da lista falha; exceção sem violação também falha (a lista só encolhe).
func confere(t *testing.T, regra string, achadas []string, excecoes map[string]string) {
	t.Helper()
	novas, obsoletas := comparaExcecoes(achadas, excecoes)
	if len(novas) > 0 {
		t.Errorf("%s: violações novas (corrija; só acrescente exceção com justificativa):\n  %s", regra, strings.Join(novas, "\n  "))
	}
	if len(obsoletas) > 0 {
		t.Errorf("%s: estas exceções já não são violação, tire-as da lista: %s", regra, strings.Join(obsoletas, ", "))
	}
}

// comparaExcecoes devolve, em ordem, as violações que nenhuma exceção cobre e as exceções que já não são violação.
func comparaExcecoes(achadas []string, excecoes map[string]string) (novas, obsoletas []string) {
	vistas := map[string]bool{}
	for _, a := range achadas {
		vistas[a] = true
		if _, ok := excecoes[a]; !ok {
			novas = append(novas, a)
		}
	}
	for k := range excecoes {
		if !vistas[k] {
			obsoletas = append(obsoletas, k)
		}
	}
	sort.Strings(novas)
	sort.Strings(obsoletas)
	return novas, obsoletas
}

const (
	modHuma    = "github.com/danielgtaylor/huma/v2"
	modNetHTTP = "net/http"
)

// Granularidade por ARQUIVO (L1): as regras olham imports de cada arquivo, não do pacote. Um pacote que mistura
// handler e service no mesmo arquivo conta como handler. Fora das regras: a raiz de composição (internal/app) e
// internal/mcpserver, que ligam tudo de propósito.
func foraDasRegras(rel string) bool {
	return strings.HasPrefix(rel, "internal/app/") || strings.HasPrefix(rel, "internal/mcpserver/")
}

func nomeHTTP(rel string) bool {
	base := filepath.Base(rel)
	return strings.HasSuffix(base, "_http.go") || strings.HasPrefix(base, "http")
}

func nomeServico(rel string) bool {
	base := strings.TrimSuffix(filepath.Base(rel), ".go")
	return strings.HasPrefix(base, "service") || strings.HasSuffix(base, "_service") ||
		strings.HasPrefix(base, "repository") || strings.HasSuffix(base, "_repository")
}

var verbosHuma = map[string]bool{"Register": true, "Get": true, "Post": true, "Put": true, "Delete": true, "Patch": true, "Head": true, "Options": true}

// registraRota: o arquivo importa Huma e chama huma.Register/Get/Post/... (é um handler de verdade).
func registraRota(f *ast.File) bool {
	nomes := arqtest.NomesImport(f, modHuma, "huma")
	if len(nomes) == 0 {
		return false
	}
	achou := false
	ast.Inspect(f, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if se, ok := c.Fun.(*ast.SelectorExpr); ok && verbosHuma[se.Sel.Name] && arqtest.EhSeletorDe(se, nomes, "") {
				achou = true
			}
		}
		return !achou
	})
	return achou
}

// classificados separa os arquivos de produção em handlers e services.
// Handler: nome http*/_http OU registra rota Huma. Service: nome service*/repository* OU qualquer
// arquivo sem Huma de um pacote que tem handler. (internal/app e mcpserver ficam de fora.)
func classificados(t *testing.T) (handlers, services []arquivo) {
	t.Helper()
	todos := carregar(t)
	pacotesComHandler := map[string]bool{}
	ehH := map[string]bool{}
	for _, a := range todos {
		if foraDasRegras(a.rel) {
			continue
		}
		if nomeHTTP(a.rel) || registraRota(a.ast) {
			ehH[a.rel] = true
			pacotesComHandler[a.pacote] = true
		}
	}
	for _, a := range todos {
		if foraDasRegras(a.rel) {
			continue
		}
		switch {
		case ehH[a.rel]:
			handlers = append(handlers, a)
		case nomeServico(a.rel) || (pacotesComHandler[a.pacote] && !a.imports[modHuma]):
			services = append(services, a)
		}
	}
	return
}

// importaAlgum: o arquivo importa algum dos pacotes, com qualquer nome (apelido, `_` ou `.`; arqtest.Importa).
func importaAlgum(f *ast.File, caminhos []string) bool {
	for _, c := range caminhos {
		if arqtest.Importa(f, c) {
			return true
		}
	}
	return false
}

// pacotesDeBanco: o que o handler não pode importar (a regra 1 manda ir pelo service/repository).
var pacotesDeBanco = []string{"github.com/jackc/pgx/v5", "github.com/jackc/pgx/v5/pgxpool", "github.com/jackc/pgx/v5/pgconn", "nitrous/api/internal/platform/db"}

// Regra 1: o handler (http*.go, *_http.go ou arquivo que registra rota Huma) não fala com o banco;
// quem fala é o service/repository. Dívida registrada no BACKLOG como TD-RULE1-<pacote>.
func TestArquiteturaHandlerNaoImportaBanco(t *testing.T) {
	handlers, _ := classificados(t)
	var achadas []string
	for _, a := range handlers {
		if importaAlgum(a.ast, pacotesDeBanco) {
			achadas = append(achadas, a.rel)
		}
	}
	confere(t, "handler importa pgx/platform/db", achadas, excecoesHandlerBanco)
}

// Regra 1: o service não conhece o servidor HTTP (net/http só para cliente de saída ou constantes inócuas).
func TestArquiteturaServiceNaoImportaNetHTTP(t *testing.T) {
	_, services := classificados(t)
	var achadas []string
	for _, a := range services {
		if importaAlgum(a.ast, []string{modNetHTTP}) {
			achadas = append(achadas, a.rel)
		}
	}
	confere(t, "service/repository importa net/http", achadas, excecoesServiceNetHTTP)
}

// Regra 1 (OpenAPI): o nome do tipo vira o nome do schema; dois tipos exportados com o mesmo nome em schemas
// do mesmo documento fazem o Huma entrar em pânico ("duplicate name") na subida. Aqui falha no teste.
// Sem `go/types` (x/tools não é dependência direta do módulo), seguimos o grafo por AST: semente = tipos
// exportados declarados em arquivos que importam Huma; alcance = campos, slices, mapas e ponteiros que apontam
// para tipos nomeados do mesmo pacote ou de outro pacote interno (resolvido pelo import). Pega tipo de
// resposta declarado em arquivo sem Huma (caso ConfigVendas).
func TestArquiteturaNomesDeSchemaUnicos(t *testing.T) {
	onde := tiposDeSchema(carregar(t))
	confere(t, "nome de tipo de schema duplicado entre pacotes", duplicados(onde), excecoesSchemaDuplicado)
}

type refTipo struct{ pacote, nome string }

// tiposDeSchema devolve nome do tipo -> pacotes, só dos tipos alcançados a partir dos arquivos com Huma.
func tiposDeSchema(todos []arquivo) map[string]map[string]bool {
	decl := map[refTipo]*ast.TypeSpec{}
	declArq := map[refTipo]arquivo{}
	for _, a := range todos {
		for _, d := range a.ast.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.TYPE {
				for _, sp := range g.Specs {
					ts := sp.(*ast.TypeSpec)
					r := refTipo{a.pacote, ts.Name.Name}
					decl[r] = ts
					declArq[r] = a
				}
			}
		}
	}
	// nomes que nunca viram schema (infraestrutura repetida de propósito em cada pacote)
	ignorados := map[string]bool{"Service": true, "Repository": true, "Handler": true, "Config": true, "Deps": true}
	vistos := map[refTipo]bool{}
	var fila []refTipo
	empilha := func(r refTipo) {
		if _, existe := decl[r]; existe && !vistos[r] && ast.IsExported(r.nome) && !ignorados[r.nome] {
			vistos[r] = true
			fila = append(fila, r)
		}
	}
	for r, a := range declArq {
		if a.imports[modHuma] {
			empilha(r)
		}
	}
	// semente 2: tipos citados em assinaturas de função e em structs (inclusive anônimas) dos arquivos com Huma; corpo de função não conta
	for _, a := range todos {
		if !a.imports[modHuma] {
			continue
		}
		ast.Inspect(a.ast, func(n ast.Node) bool {
			switch n.(type) {
			case *ast.FuncType, *ast.StructType:
				visita(a, n, a.pacote, empilha)
				return false
			}
			return true
		})
	}
	for len(fila) > 0 {
		r := fila[0]
		fila = fila[1:]
		visita(declArq[r], decl[r].Type, r.pacote, empilha)
	}
	onde := map[string]map[string]bool{}
	for r := range vistos {
		if decl[r].Assign.IsValid() {
			continue // apelido (type A = pkg.B) é o mesmo tipo, não um segundo schema; o alvo já entra na fila pela visita
		}
		if onde[r.nome] == nil {
			onde[r.nome] = map[string]bool{}
		}
		onde[r.nome][r.pacote] = true
	}
	return onde
}

// visita chama empilha para cada nome de tipo citado em `no`: identificador do próprio pacote ou pkg.Tipo de um
// pacote interno importado pelo arquivo `arq`.
func visita(arq arquivo, no ast.Node, pacote string, empilha func(refTipo)) {
	const prefixo = "nitrous/api/"
	{
		ast.Inspect(no, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.Ident:
				empilha(refTipo{pacote, x.Name})
			case *ast.SelectorExpr:
				for _, im := range arqtest.Imports(arq.ast, nil) {
					if strings.HasPrefix(im.Caminho, prefixo+"internal/") && arqtest.EhSeletor(x, im.Nome, "") {
						empilha(refTipo{strings.TrimPrefix(im.Caminho, prefixo), x.Sel.Name})
					}
				}
				return false
			}
			return true
		})
	}
}

func duplicados(onde map[string]map[string]bool) []string {
	var out []string
	for nome, pacs := range onde {
		if len(pacs) > 1 {
			var l []string
			for p := range pacs {
				l = append(l, p)
			}
			sort.Strings(l)
			out = append(out, nome+" em "+strings.Join(l, ", "))
		}
	}
	sort.Strings(out)
	return out
}

// clienteHTTPNovo devolve onde o arquivo cria cliente HTTP à mão: http.Client{}, http.Transport{}, http.DefaultClient,
// http.DefaultTransport e os atalhos http.Get/Post/PostForm/Head. Resolve todos os nomes do import (o apelido, ou dois
// imports do mesmo pacote); variável local chamada `http` sem o import não conta.
func clienteHTTPNovo(f *ast.File) []token.Pos {
	nomes := arqtest.NomesImport(f, modNetHTTP, "http")
	if len(nomes) == 0 {
		return nil
	}
	var pos []token.Pos
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CompositeLit:
			if se, isSel := x.Type.(*ast.SelectorExpr); isSel && (se.Sel.Name == "Client" || se.Sel.Name == "Transport") && arqtest.EhSeletorDe(se, nomes, "") {
				pos = append(pos, x.Pos())
			}
		case *ast.SelectorExpr:
			switch x.Sel.Name {
			case "DefaultClient", "DefaultTransport", "Get", "Post", "PostForm", "Head":
				if arqtest.EhSeletorDe(x, nomes, "") {
					pos = append(pos, x.Pos())
				}
			}
		}
		return true
	})
	return pos
}

// pastaDoClienteHTTP: onde o cliente HTTP é de casa. rede: cliente central; fiscal: mTLS com certificado A1.
func pastaDoClienteHTTP(rel string) bool {
	return slices.ContainsFunc([]string{"internal/platform/rede/", "internal/fiscal/"}, func(p string) bool { return strings.HasPrefix(rel, p) })
}

// Rede de saída: cliente HTTP novo usa platform/rede (anti-SSRF); veja clienteHTTPNovo.
func TestArquiteturaClienteHTTPCentralizado(t *testing.T) {
	var achadas []string
	for _, a := range carregar(t) {
		if pastaDoClienteHTTP(a.rel) {
			continue
		}
		if len(clienteHTTPNovo(a.ast)) > 0 {
			achadas = append(achadas, a.rel)
		}
	}
	confere(t, "cliente HTTP fora de platform/rede e fiscal", achadas, excecoesClienteHTTP)
}

// Content-Disposition de download: o cabeçalho sai de httpapi.Disposicao (aspas, CR/LF e acento escapados, filename* em
// UTF-8). Literal "attachment; filename=" ou "inline; filename=" fora de platform/httpapi é montagem à mão (SEG-15).
func TestArquiteturaDisposicaoCentralizada(t *testing.T) {
	var achadas []string
	for _, a := range carregar(t) {
		if strings.HasPrefix(a.rel, "internal/platform/httpapi/") {
			continue
		}
		achou := false
		ast.Inspect(a.ast, func(n ast.Node) bool {
			if bl, ok := n.(*ast.BasicLit); ok && bl.Kind == token.STRING {
				if v, err := strconv.Unquote(bl.Value); err == nil && (strings.Contains(v, "attachment; filename") || strings.Contains(v, "inline; filename") || strings.Contains(v, "filename*=")) {
					achou = true
				}
			}
			return !achou
		})
		if achou {
			achadas = append(achadas, a.rel)
		}
	}
	confere(t, "Content-Disposition montado à mão fora de httpapi.Disposicao", achadas, map[string]string{})
}

// parseFloatUsos devolve onde o arquivo chama (ou pega como valor) strconv.ParseFloat, com todos os nomes do import.
func parseFloatUsos(f *ast.File) []token.Pos {
	nomes := arqtest.NomesImport(f, "strconv", "strconv")
	if len(nomes) == 0 {
		return nil
	}
	var pos []token.Pos
	ast.Inspect(f, func(n ast.Node) bool {
		if e, ok := n.(ast.Expr); ok && arqtest.EhSeletorDe(e, nomes, "ParseFloat") {
			pos = append(pos, e.Pos())
		}
		return true
	})
	return pos
}

// MONEY-01: dinheiro e quantidade nunca passam por float64. strconv.ParseFloat novo em pacote de negócio
// reprova; leia com platform/num (Texto, Dec, Moeda). Exceções só para o que não é valor (veja excecoesParseFloat).
func TestArquiteturaSemParseFloatEmNegocio(t *testing.T) {
	var achadas []string
	for _, a := range carregar(t) {
		if len(parseFloatUsos(a.ast)) > 0 {
			achadas = append(achadas, a.rel)
		}
	}
	confere(t, "strconv.ParseFloat em pacote de negócio", achadas, excecoesParseFloat)
}
