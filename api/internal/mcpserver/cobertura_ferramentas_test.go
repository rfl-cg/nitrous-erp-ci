package mcpserver_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"nitrous/api/internal/app"
	"nitrous/api/internal/mcpserver"
	"nitrous/api/internal/platform/arqtest"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
)

// TEST-31: o mcpparidade e o TestEscritasCatalogadas provam que a ferramenta existe e está anotada, mas não que alguém a chamou:
// uma ferramenta que quebra ao ser chamada (entrada que o service recusa, campo que o handler não preenche) só apareceria quando
// um agente a usasse. Esta guarda reprova a ferramenta cujo nome não aparece em nenhum teste Go nem spec do E2E.
//
// sem_teste.json é o teto: nome -> motivo. Ele só desce. Ferramenta nova nasce com teste; ferramenta do teto que ganhou teste
// reprova até sair da lista.

// tetoMaximo é o tamanho do sem_teste.json hoje. Baixe este número no mesmo commit que tira nomes da lista; nunca suba.
const tetoMaximo = 77

func raizDoRepositorio() string { return filepath.Join("..", "..", "..") }

const arquivoDaGuarda = "api/internal/mcpserver/cobertura_ferramentas_test.go"

// arquivosDeCatalogo listam nomes de ferramenta como dado (exceções de permissão, padrões de domínio da paridade) sem chamar
// nenhuma: citar um nome ali não prova teste de chamada, então a guarda os ignora.
var arquivosDeCatalogo = map[string]bool{
	"api/internal/mcpserver/escritas_permissao_test.go": true,
	"api/internal/mcpparidade/dominios_test.go":         true,
}

var (
	reTokenCitado    = regexp.MustCompile("[\"'`]([a-z0-9_]+)[\"'`]")
	reComentarioTS   = regexp.MustCompile(`(?m)(^|\s)//[^\n]*`)
	reComentarioBloc = regexp.MustCompile(`(?s)/\*.*?\*/`)
)

// citados devolve os nomes que o texto escreve como um texto inteiro entre aspas (`"nome"`, `'nome'` ou `nome` em crase), sem os
// comentários: `foo` não é citado por `"foo_bar"` nem por um comentário que fala de «foo». Texto Go ou TypeScript.
func citados(texto []byte, ehGo bool) map[string]bool {
	if ehGo {
		texto = arqtest.SemComentarios(texto)
	} else {
		texto = reComentarioTS.ReplaceAll(reComentarioBloc.ReplaceAll(texto, nil), []byte("$1"))
	}
	out := map[string]bool{}
	for _, m := range reTokenCitado.FindAllSubmatch(texto, -1) {
		out[string(m[1])] = true
	}
	return out
}

// nomesCitadosNosTestes junta os nomes citados em todos os `_test.go` e specs do repositório, menos esta própria guarda (que cita
// nomes de propósito).
func nomesCitadosNosTestes(t testing.TB, raiz string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	junta := func(m map[string]bool) {
		for n := range m {
			out[n] = true
		}
	}
	for _, f := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Pastas: []string{"api"}, Testes: true, SemParse: true}) {
		if strings.HasSuffix(f.Rel, "_test.go") && f.Rel != arquivoDaGuarda && !arquivosDeCatalogo[f.Rel] {
			junta(citados(f.Texto, true))
		}
	}
	err := filepath.WalkDir(filepath.Join(raiz, "e2e"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "node_modules" {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(p, ".spec.ts") {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			junta(citados(b, false))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("lendo os specs do E2E: %v", err)
	}
	return out
}

// confereCobertura devolve os problemas: ferramenta sem teste fora do teto, nome do teto que já tem teste e nome do teto que
// não existe mais.
func confereCobertura(ferramentas []string, citado map[string]bool, teto map[string]string) []string {
	var erros []string
	existe := map[string]bool{}
	for _, n := range ferramentas {
		existe[n] = true
		_, noTeto := teto[n]
		switch {
		case !citado[n] && !noTeto:
			erros = append(erros, n+": nenhum teste Go nem spec chama a ferramenta; escreva o teste de chamada (não entre em sem_teste.json: ele só desce)")
		case citado[n] && noTeto:
			erros = append(erros, n+": já tem teste; tire da lista sem_teste.json (e baixe tetoMaximo)")
		}
	}
	for n := range teto {
		if !existe[n] {
			erros = append(erros, n+": está em sem_teste.json mas a ferramenta não existe mais; tire da lista")
		}
	}
	sort.Strings(erros)
	return erros
}

// nomesDasFerramentas devolve todas as ferramentas registradas, como o mcpparidade as monta, inclusive as que o código gera em laço
// (emitir_boleto_<banco>, importar_extrato_<banco>, buscar_/ver_/criar_ de cadastros).
func nomesDasFerramentas(t testing.TB) []string {
	t.Helper()
	a := app.New(config.Load(), &db.DB{})
	_, defs := mcpserver.Build(a.MCPDeps)
	var nomes []string
	for _, d := range defs {
		nomes = append(nomes, d.Tool.Name)
	}
	sort.Strings(nomes)
	return nomes
}

func TestTodaFerramentaMCPTemTeste(t *testing.T) {
	b, err := os.ReadFile("sem_teste.json")
	if err != nil {
		t.Fatal(err)
	}
	var teto map[string]string
	if err := json.Unmarshal(b, &teto); err != nil {
		t.Fatalf("sem_teste.json: %v", err)
	}
	for n, motivo := range teto {
		if strings.TrimSpace(motivo) == "" {
			t.Errorf("%s: sem motivo em sem_teste.json", n)
		}
	}
	if len(teto) > tetoMaximo {
		t.Fatalf("sem_teste.json tem %d nomes e o teto é %d: a lista só desce", len(teto), tetoMaximo)
	}
	nomes := nomesDasFerramentas(t)
	if len(nomes) < 500 {
		t.Fatalf("esperava ao menos 500 ferramentas registradas, achei %d", len(nomes))
	}
	for _, e := range confereCobertura(nomes, nomesCitadosNosTestes(t, raizDoRepositorio()), teto) {
		t.Error(e)
	}
}

// Casos plantados: a guarda reconhece cada um dos quatro desfechos.
func TestCoberturaFerramentasCasosPlantados(t *testing.T) {
	citado := citados([]byte(`s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_coisas"})
	s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_coisa"})
	s.CallTool(ctx, &mcp.CallToolParams{Name: "foo_bar"})
	// a ferramenta "so_no_comentario" ainda não tem teste
	/* nem "outra_no_bloco" */
	url := "http://x/so_no_texto"`), true)
	semTeste := map[string]string{"antiga_sem_teste": "sem teste de chamada"}
	comTeste := map[string]string{"criar_coisa": "sem teste de chamada"}
	cenarios := []struct {
		nome        string
		ferramentas []string
		teto        map[string]string
		quer        string // trecho esperado em algum erro; vazio = nenhum erro
	}{
		{"nome inventado reprova", []string{"ferramenta_inventada"}, nil, "ferramenta_inventada: nenhum teste"},
		{"nome no arquivo passa", []string{"listar_coisas"}, nil, ""},
		{"nome no teto passa", []string{"antiga_sem_teste"}, semTeste, ""},
		{"nome no teto com teste reprova", []string{"criar_coisa"}, comTeste, "criar_coisa: já tem teste"},
		{"nome do teto que sumiu reprova", []string{"listar_coisas"}, map[string]string{"fantasma": "x"}, "fantasma: está em sem_teste.json"},
		{"foo não é citado por foo_bar", []string{"foo"}, nil, "foo: nenhum teste"},
		{"foo_bar é citado por inteiro", []string{"foo_bar"}, nil, ""},
		{"comentário de linha não conta", []string{"so_no_comentario"}, nil, "so_no_comentario: nenhum teste"},
		{"comentário de bloco não conta", []string{"outra_no_bloco"}, nil, "outra_no_bloco: nenhum teste"},
		{"pedaço de texto maior não conta", []string{"so_no_texto"}, nil, "so_no_texto: nenhum teste"},
	}
	for _, c := range cenarios {
		t.Run(c.nome, func(t *testing.T) {
			erros := confereCobertura(c.ferramentas, citado, c.teto)
			if c.quer == "" {
				if len(erros) != 0 {
					t.Fatalf("não devia reprovar: %v", erros)
				}
				return
			}
			if len(erros) == 0 || !strings.Contains(strings.Join(erros, "\n"), c.quer) {
				t.Fatalf("devia reprovar com %q, veio %v", c.quer, erros)
			}
		})
	}
}

// TypeScript: o comentário não conta, o texto entre aspas simples ou duplas conta, e a URL com «//» não vira comentário.
func TestCoberturaFerramentasCitadosDoSpec(t *testing.T) {
	m := citados([]byte("// chama 'so_no_comentario'\nawait chama('listar_x', { url: \"http://h/y\" }) // \"depois\"\n/* \"bloco\" */"), false)
	if !m["listar_x"] || m["so_no_comentario"] || m["depois"] || m["bloco"] {
		t.Fatalf("citados do spec: %v", m)
	}
}

// A guarda não se conta como teste: o nome que só ela cita continua sem teste.
func TestCoberturaFerramentasIgnoraAPropriaGuarda(t *testing.T) {
	raiz := t.TempDir()
	escreve := func(rel, texto string) {
		t.Helper()
		p := filepath.Join(raiz, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(texto), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	escreve(arquivoDaGuarda, "package mcpserver_test\nvar _ = \"so_na_guarda\"\n")
	escreve("api/internal/app/x_test.go", "package app_test\nvar _ = \"no_teste_go\"\n")
	escreve("e2e/tests/a.spec.ts", "await chama('no_spec')\n")
	m := nomesCitadosNosTestes(t, raiz)
	if m["so_na_guarda"] || !m["no_teste_go"] || !m["no_spec"] {
		t.Fatalf("citados: %v", m)
	}
}
