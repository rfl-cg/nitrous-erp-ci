package mcpserver

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"nitrous/api/internal/assistente"
	_ "nitrous/api/internal/atendimentoia" // registra as ferramentas do atendimento no catálogo da IA
	"nitrous/api/internal/platform/acesso"
)

// PERM-35 (permissões v2, §23.8): toda ferramenta que a IA usa declara módulo e ação no catálogo comum (platform/acesso/ia_catalogo.go), e
// as listas que cada canal oferece continuam as de antes (golden). Nada aqui liga ou filtra ferramenta: é a varredura que PERM-36 usa.

// ferramentasDoNucleo são as de explicação, as únicas que usam o módulo fixo «nucleo» (§23.8, regra 3); cada tarefa PERM acrescenta a sua.
var ferramentasDoNucleo = map[string]bool{"meu_perfil_ia": true, "meus_limites": true, "meus_campos_protegidos": true, "explicar_meu_acesso": true, "simular_acesso": true, "relatorio_piloto_acesso": true} // PERM-08 (explicar_acesso e meu_perfil_ia entram com PERM-36 e PERM-42)

// TestIAFerramentasDeclaradas: ferramenta do MCP (que o Assistente e a conversa também usam), proposta de assistente.permitidas, comando de
// conversa.acoesIA e ferramenta do atendimento sem módulo válido ou sem ação reprovam.
func TestIAFerramentasDeclaradas(t *testing.T) {
	if len(acesso.Catalogo()) == 0 {
		t.Fatal("o catálogo de permissões não foi carregado: a conferência das ações não vale")
	}
	_, defs := Build(depsComTudo())
	if len(defs) < 800 {
		t.Fatalf("esperava as ferramentas do MCP inteiras, vieram %d", len(defs))
	}
	var entradas []acesso.EntradaIA
	for _, d := range defs {
		e, ok := acesso.EntradaDaIA(acesso.IATipoFerramenta, d.Tool.Name)
		if !ok {
			t.Errorf("%s não está no catálogo da IA", d.Tool.Name)
			continue
		}
		entradas = append(entradas, e)
		if e.Modulo == acesso.IANucleo && !ferramentasDoNucleo[d.Tool.Name] {
			t.Errorf("%s: o módulo nucleo é fixo e não devolve dado de negócio; só as ferramentas de explicação (meus_limites, explicar_acesso, meu_perfil_ia) o usam", d.Tool.Name)
		}
	}
	// o registro é global e outros testes do pacote registram ferramentas de brinquedo: confere só as que o MCP monta
	for _, p := range acesso.ProblemasDe(entradas...) {
		t.Error(p)
	}
	for _, p := range acesso.ProblemasIA(acesso.IATipoAtendimento, acesso.IATipoProposta, acesso.IATipoComando, acesso.IATipoConversa) {
		t.Error(p)
	}
	for _, tipo := range []acesso.TipoIA{acesso.IATipoProposta, acesso.IATipoComando, acesso.IATipoAtendimento, acesso.IATipoConversa} {
		if len(acesso.EntradasIA(tipo)) == 0 {
			t.Errorf("o catálogo não tem nenhuma entrada do tipo %s", tipo)
		}
	}
}

// Toda função de registro que chama `def(b, ...)` escolhe o módulo de IA antes do primeiro `def` (b.em(acesso.IA...)): sem isso a ferramenta
// herdaria o módulo da função registrada antes dela e iria para o módulo errado sem aviso. A conferência é por função, não por arquivo:
// um arquivo com várias funções de registro não deixa uma delas escapar só porque a vizinha escolheu.
func TestIAArquivosEscolhemOModulo(t *testing.T) {
	arqs, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	funcoes := 0
	for _, a := range arqs {
		if strings.HasSuffix(a, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, a, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			var primeiroDef, primeiroEm token.Pos
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch fun := c.Fun.(type) {
				case *ast.Ident: // def(b, ...)
					if fun.Name == "def" && (primeiroDef == 0 || c.Pos() < primeiroDef) {
						primeiroDef = c.Pos()
					}
				case *ast.IndexExpr: // def[In, Out](b, ...)
					if id, ok := fun.X.(*ast.Ident); ok && id.Name == "def" && (primeiroDef == 0 || c.Pos() < primeiroDef) {
						primeiroDef = c.Pos()
					}
				case *ast.IndexListExpr:
					if id, ok := fun.X.(*ast.Ident); ok && id.Name == "def" && (primeiroDef == 0 || c.Pos() < primeiroDef) {
						primeiroDef = c.Pos()
					}
				case *ast.SelectorExpr: // b.em(acesso.IA...)
					if fun.Sel.Name != "em" || len(c.Args) != 1 {
						return true
					}
					if m, ok := c.Args[0].(*ast.SelectorExpr); ok {
						if p, ok := m.X.(*ast.Ident); ok && p.Name == "acesso" && strings.HasPrefix(m.Sel.Name, "IA") && (primeiroEm == 0 || c.Pos() < primeiroEm) {
							primeiroEm = c.Pos()
						}
					}
				}
				return true
			})
			if primeiroDef == 0 {
				continue
			}
			funcoes++
			if primeiroEm == 0 || primeiroEm > primeiroDef {
				t.Errorf("%s: %s registra ferramentas com def e não escolhe o módulo de IA antes: comece a função com b.em(acesso.IA...)", a, fn.Name.Name)
			}
		}
	}
	if funcoes < 50 {
		t.Errorf("a varredura achou só %d funções de registro: o padrão de `def(b, ...)` mudou?", funcoes)
	}
}

// TestIAEscritasTemAcaoDeEscrita: a ferramenta que grava declara ao menos uma permissão que não é de leitura. Só «ver» quase sempre quer dizer que
// a varredura guardou a leitura prévia do service no lugar da permissão de gravar (foi o caso de emitir_nfe e cancelar_nfe). Fica de fora, com o
// motivo, o que de fato só confere leitura ou não confere permissão: os grupos «só leitura», «sem conferência» e «portal do contador» de
// excecoesDaPermissaoDoPedido (a mesma lista que o QUAL-57 mantém).
func TestIAEscritasTemAcaoDeEscrita(t *testing.T) {
	permitidas := map[string]grupoDeExcecao{}
	for _, g := range excecoesDaPermissaoDoPedido {
		switch g.tipo {
		case excecaoSoLeitura, excecaoSemConferencia, excecaoPortalContador:
			for _, n := range g.nomes {
				permitidas[n] = g
			}
		}
	}
	_, defs := Build(depsComTudo())
	escritas := 0
	for _, d := range defs {
		if d.ReadOnly {
			continue
		}
		escritas++
		nome := d.Tool.Name
		e, ok := acesso.EntradaDaIA(acesso.IATipoFerramenta, nome)
		if !ok {
			t.Errorf("%s não está no catálogo da IA", nome)
			continue
		}
		g, listada := permitidas[nome]
		switch {
		case acesso.TemAcaoDeEscrita(e.Acao) && listada && g.tipo == excecaoSoLeitura:
			t.Errorf("%s está em «%s» e declara a ação de escrita %q: tire da lista de exceção", nome, g.motivo, e.Acao)
		case acesso.TemAcaoDeEscrita(e.Acao):
		case listada && g.tipo == excecaoSoLeitura && e.Acao != g.permissao:
			t.Errorf("%s: o service só confere %q (%s) e o catálogo declara %q", nome, g.permissao, g.motivo, e.Acao)
		case listada:
		case strings.HasPrefix(nome, "contador_") && e.Acao == acesso.AcaoSemPermissao:
		default:
			t.Errorf("%s grava e declara só leitura ou nenhuma permissão (%q): declare a permissão de gravar que o service confere (exigeAcao no def ou a tabela de ferramentas_acoes.go); se o service de fato só confere leitura, entre em «só leitura» de excecoesDaPermissaoDoPedido com o motivo", nome, e.Acao)
		}
	}
	if escritas < 300 {
		t.Errorf("esperava as escritas do MCP inteiras, vieram %d", escritas)
	}
}

// listasDaIA monta, em texto estável, o que cada canal da IA oferece hoje: o MCP (nome, módulo e se grava), o Assistente (as de leitura e as
// propostas), a conversa (comandos) e o atendimento. A ação de cada ferramenta tem a prova própria (TestAcessoFerramentasAcoes).
func listasDaIA(t *testing.T) string {
	t.Helper()
	_, defs := Build(depsComTudo())
	var b strings.Builder
	b.WriteString("# Listas da IA (PERM-35). Regerar: apague este arquivo e rode TestIAListasIguaisAsDeAntes; o texto novo vem na falha.\n")
	b.WriteString("[mcp] nome\tmódulo\tgrava\n")
	linhas := make([]string, 0, len(defs))
	for _, d := range defs {
		e, _ := acesso.EntradaDaIA(acesso.IATipoFerramenta, d.Tool.Name)
		g := "grava"
		if d.ReadOnly {
			g = "leitura"
		}
		linhas = append(linhas, d.Tool.Name+"\t"+string(e.Modulo)+"\t"+g)
	}
	sort.Strings(linhas)
	b.WriteString(strings.Join(linhas, "\n") + "\n")

	b.WriteString("[assistente] ferramentas de leitura que o modelo recebe\n")
	var leitura []string
	for _, d := range assistente.FerramentasDeLeitura(defs) {
		leitura = append(leitura, d.Tool.Name)
	}
	sort.Strings(leitura)
	b.WriteString(strings.Join(leitura, "\n") + "\n")
	b.WriteString("[assistente] propostas\n")
	b.WriteString(strings.Join(assistente.NomesDasPropostas(), "\n") + "\n")
	b.WriteString("[assistente] propostas no catálogo: nome\tmódulo\tação\n")
	for _, e := range acesso.EntradasIA(acesso.IATipoProposta) {
		b.WriteString(e.Nome + "\t" + string(e.Modulo) + "\t" + e.Acao + "\n")
	}

	b.WriteString("[conversa] comandos e ferramenta: nome\tmódulo\tação\n")
	for _, tipo := range []acesso.TipoIA{acesso.IATipoComando, acesso.IATipoConversa} {
		for _, e := range acesso.EntradasIA(tipo) {
			b.WriteString(string(tipo) + " " + e.Nome + "\t" + string(e.Modulo) + "\t" + e.Acao + "\n")
		}
	}
	b.WriteString("[atendimento] ferramentas: nome\tmódulo\tação\n")
	for _, e := range acesso.EntradasIA(acesso.IATipoAtendimento) {
		b.WriteString(e.Nome + "\t" + string(e.Modulo) + "\t" + e.Acao + "\n")
	}
	return b.String()
}

// TestIAListasIguaisAsDeAntes: as listas do MCP, do Assistente e da conversa não mudam com o catálogo (regra 11). Ferramenta nova ou
// retirada muda o golden de propósito, no mesmo commit, com a justificativa no PR.
func TestIAListasIguaisAsDeAntes(t *testing.T) {
	novo := listasDaIA(t)
	if again := listasDaIA(t); again != novo {
		t.Fatal("a lista muda de uma montagem para outra: o golden não pode ser estável")
	}
	raw, err := os.ReadFile(filepath.Join("testdata", "ia_listas.golden"))
	if err != nil {
		t.Fatalf("sem golden (%v). Texto novo:\n=== GOLDEN INICIO ===\n%s=== GOLDEN FIM ===", err, novo)
	}
	if string(raw) != novo {
		antes, depois := conjunto(string(raw)), conjunto(novo)
		var somem, surgem []string
		for l := range antes {
			if !depois[l] {
				somem = append(somem, l)
			}
		}
		for l := range depois {
			if !antes[l] {
				surgem = append(surgem, l)
			}
		}
		sort.Strings(somem)
		sort.Strings(surgem)
		t.Fatalf("as listas da IA mudaram.\nSaíram:\n  %s\nEntraram:\n  %s\nTexto novo:\n=== GOLDEN INICIO ===\n%s=== GOLDEN FIM ===",
			strings.Join(somem, "\n  "), strings.Join(surgem, "\n  "), novo)
	}
}

func conjunto(s string) map[string]bool {
	m := map[string]bool{}
	for _, l := range strings.Split(s, "\n") {
		m[l] = true
	}
	return m
}

// PERM-36: com o perfil de IA em modo ativo, a escrita do MCP só passa se estiver no catálogo de propostas (ExigirFerramentaIA nega a que não
// está). Toda proposta do catálogo precisa ser uma ferramenta de escrita real do MCP (nome morto no catálogo libera nada e confunde a tela), e
// a escrita fora do catálogo continua negada a quem tem perfil: o teste fixa as duas pontas.
func TestIAEscritaDoMCPSoPeloCatalogoDePropostas(t *testing.T) {
	escritas := map[string]bool{}
	for n := range construir(depsComTudo()).escritas {
		escritas[n] = true
	}
	for _, p := range acesso.EntradasIA(acesso.IATipoProposta) {
		if _, ok := acesso.EntradaDaIA(acesso.IATipoFerramenta, p.Nome); ok && !escritas[p.Nome] {
			t.Errorf("a proposta %s existe no MCP como ferramenta de leitura", p.Nome)
		}
	}
	fora := 0
	for n := range escritas {
		if _, ok := acesso.EntradaDaIA(acesso.IATipoProposta, n); !ok {
			fora++
		}
	}
	if len(escritas) == 0 || fora == 0 {
		t.Fatalf("esperava escritas do MCP, com e sem proposta (escritas=%d, fora do catálogo=%d)", len(escritas), fora)
	}
}

// IA-V2-01: todo nome listado à mão nas listas do núcleo (nucleoUniversal, nucleoGeral e nucleoPorModulo) precisa existir
// como ferramenta de leitura real no MCP e no catálogo PERM-35 (no módulo correspondente), para qualquer renomeação falhar alto.
func TestIANucleoSobDemandaNoCatalogoReal(t *testing.T) {
	_, defs := Build(depsComTudo())
	leitura := assistente.FerramentasDeLeitura(defs)
	leituraPorNome := make(map[string]bool, len(leitura))
	for _, d := range leitura {
		leituraPorNome[d.Tool.Name] = true
	}

	universal, geral, porModulo := assistente.NucleoCurado()
	if len(universal) == 0 || len(geral) == 0 || len(porModulo) == 0 {
		t.Fatalf("listas curadas do núcleo vazias: universal=%d geral=%d porModulo=%d", len(universal), len(geral), len(porModulo))
	}

	conferirLista := func(lista string, modEsperado acesso.ModuloIA, nomes []string) {
		vistos := make(map[string]bool, len(nomes))
		for _, nome := range nomes {
			if vistos[nome] {
				t.Errorf("%s: ferramenta duplicada %q", lista, nome)
			}
			vistos[nome] = true
			if !leituraPorNome[nome] {
				t.Errorf("%s: ferramenta %q não existe entre as ferramentas de leitura reais do MCP", lista, nome)
			}
			e, ok := acesso.EntradaDaIA(acesso.IATipoFerramenta, nome)
			if !ok {
				t.Errorf("%s: ferramenta %q não está no catálogo da IA (PERM-35)", lista, nome)
				continue
			}
			if modEsperado != "" && e.Modulo != modEsperado {
				t.Errorf("%s: ferramenta %q pertence ao módulo %q, não a %q", lista, nome, e.Modulo, modEsperado)
			}
		}
	}

	conferirLista("nucleoUniversal", "", universal)
	conferirLista("nucleoGeral", "", geral)
	for _, m := range acesso.ModulosIA() {
		nomes := porModulo[m.Chave]
		if len(nomes) == 0 {
			t.Errorf("nucleoPorModulo sem ferramentas curadas para o módulo %q", m.Chave)
			continue
		}
		conferirLista("nucleoPorModulo["+string(m.Chave)+"]", m.Chave, nomes)
	}
	for mod := range porModulo {
		if !mod.Valido() {
			t.Errorf("nucleoPorModulo tem módulo inválido %q", mod)
		}
	}
}
