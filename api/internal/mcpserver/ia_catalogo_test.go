package mcpserver

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"nitrous/api/internal/assistente"
	_ "nitrous/api/internal/atendimentoia" // registra as ferramentas do atendimento no catálogo da IA
	"nitrous/api/internal/platform/acesso"
)

// PERM-35 (permissões v2, §23.8): toda ferramenta que a IA usa declara módulo e ação no catálogo comum (platform/acesso/ia_catalogo.go), e
// as listas que cada canal oferece continuam as de antes (golden). Nada aqui liga ou filtra ferramenta: é a varredura que PERM-36 usa.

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
		if e.Modulo == acesso.IANucleo {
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

// Todo arquivo que registra ferramenta com `def(b,` escolhe o módulo de IA no começo (b.em(...)): sem isso a ferramenta herdaria o do arquivo
// registrado antes dele e iria para o módulo errado sem aviso.
func TestIAArquivosEscolhemOModulo(t *testing.T) {
	arqs, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	def := regexp.MustCompile(`(?m)^\s*def\(b,`)
	for _, a := range arqs {
		if strings.HasSuffix(a, "_test.go") || a == "server.go" {
			continue
		}
		raw, err := os.ReadFile(a)
		if err != nil {
			t.Fatal(err)
		}
		if def.Match(raw) && !strings.Contains(string(raw), "b.em(acesso.IA") {
			t.Errorf("%s registra ferramentas e não escolhe o módulo de IA: comece a função de registro com b.em(acesso.IA...)", a)
		}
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
