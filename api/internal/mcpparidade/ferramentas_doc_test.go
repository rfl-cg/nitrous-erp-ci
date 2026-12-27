package mcpparidade

// docs/MCP-FERRAMENTAS.md: a lista de todas as ferramentas do MCP, gerada das que o servidor de verdade registra (montar, o mesmo
// do /mcp). Ferramenta nova, retirada ou com descrição, módulo ou aprovação diferente reprova aqui até a lista ser regerada.
//
// Regerar (na raiz do repositório):
//
//	cd api && MCP_FERRAMENTAS_GERAR=1 go test -count=1 -run TestDocFerramentasMCP ./internal/mcpparidade
//
// Duas conferências: a soma em testdata vale em qualquer cópia do código (o espelho de testes não leva a pasta docs/); o texto do
// arquivo em docs/ é comparado sempre que ele está à vista (cópia inteira, CI local).

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/mcpserver"
	"nitrous/api/internal/platform/acesso"
)

const (
	comandoGerarDoc = "cd api && MCP_FERRAMENTAS_GERAR=1 go test -count=1 -run TestDocFerramentasMCP ./internal/mcpparidade"
	maxResumo       = 200
)

var (
	codigoNoInicio = regexp.MustCompile(`^[A-Z]{1,5}(-[A-Z0-9]+)*-\d+[a-z]?: `)
	codigoNoMeio   = regexp.MustCompile(` \([A-Z]{1,5}(-[A-Z0-9]+)*-\d+[a-z]?([,/] ?[A-Z]{1,5}-\d+[a-z]?)*\)`)
	codigoNoFim    = regexp.MustCompile(`, [A-Z]{2,5}-\d{2}[a-z]?\)`)
	abreviaturas   = map[string]bool{"ex": true, "p": true, "art": true, "obs": true, "inc": true, "aprox": true, "máx": true, "mín": true}
)

// resumoDaDescricao é a primeira frase do texto que o agente lê, sem os códigos de tarefa do projeto, em uma linha.
func resumoDaDescricao(d string) string {
	d = strings.Join(strings.Fields(d), " ")
	d = codigoNoMeio.ReplaceAllString(codigoNoInicio.ReplaceAllString(d, ""), "")
	d = codigoNoFim.ReplaceAllString(d, ")")
	for i := 0; ; {
		j := strings.Index(d[i:], ". ")
		if j < 0 {
			break
		}
		fim := i + j
		antes := d[:fim]
		palavra := antes[strings.LastIndexAny(antes, " (")+1:]
		prox, _ := utf8.DecodeRuneInString(d[fim+2:])
		if !abreviaturas[strings.ToLower(palavra)] && !unicode.IsLower(prox) && !unicode.IsDigit(prox) {
			d = d[:fim+1]
			break
		}
		i = fim + 2
	}
	if r := []rune(d); len(r) > maxResumo {
		corte := string(r[:maxResumo])
		if k := strings.LastIndex(corte, " "); k > 0 {
			corte = corte[:k]
		}
		d = strings.TrimRight(corte, " ,;:(«") + "…"
	}
	return strings.NewReplacer("|", `\|`, "<", "&lt;", ">", "&gt;", "*", `\*`).Replace(d)
}

// aprovacaoPadrao é o que acontece com a chamada de um agente (chave de API ou OAuth) nas regras de fábrica da empresa.
func aprovacaoPadrao(t *testing.T, nome string) string {
	e, catalogada, isenta := mcpserver.EscritaCatalogada(nome)
	if isenta {
		return "não (já é um pedido de aprovação)"
	}
	if !catalogada {
		t.Fatalf("%s grava e não está no catálogo de escritas", nome)
	}
	for _, c := range aprovacaomcp.Classes {
		if c.Chave != e.Classe {
			continue
		}
		switch {
		case c.Padrao == aprovacaomcp.ModoBloquear:
			return "bloqueada"
		case e.ExigeAprovacao:
			return "sempre pede"
		case c.Padrao == aprovacaomcp.ModoPedir:
			return "pede"
		}
		return "liberada"
	}
	t.Fatalf("%s: classe de aprovação desconhecida %q", nome, e.Classe)
	return ""
}

func docFerramentas(t *testing.T, tools []*mcp.Tool) string {
	porModulo := map[acesso.ModuloIA][]*mcp.Tool{}
	leituras := 0
	aprovacoes := map[string]int{}
	aprovacaoDe := map[string]string{}
	contador := 0
	for _, tl := range tools {
		e, ok := acesso.EntradaDaIA(acesso.IATipoFerramenta, tl.Name)
		if !ok || !e.Modulo.Valido() {
			t.Fatalf("%s está sem módulo no catálogo da IA", tl.Name)
		}
		porModulo[e.Modulo] = append(porModulo[e.Modulo], tl)
		if strings.HasPrefix(tl.Name, "contador_") {
			contador++
		}
		if tl.Annotations != nil && tl.Annotations.ReadOnlyHint {
			leituras++
			continue
		}
		a := aprovacaoPadrao(t, tl.Name)
		aprovacaoDe[tl.Name] = a
		aprovacoes[a]++
	}

	var b strings.Builder
	b.WriteString("# Ferramentas do MCP do Nitrous ERP\n\n")
	b.WriteString("<!-- Arquivo gerado: não edite à mão. Regerar: " + comandoGerarDoc + " -->\n\n")
	b.WriteString("Lista gerada das ferramentas que o servidor MCP registra. Como conectar um agente: [GUIA-MCP.md](GUIA-MCP.md).\n\n")
	fmt.Fprintf(&b, "**Total: %d ferramentas** (%d só leem, %d gravam).\n\n", len(tools), leituras, len(tools)-leituras)
	var partes []string
	for a, n := range aprovacoes {
		partes = append(partes, fmt.Sprintf("%s: %d", a, n))
	}
	sort.Strings(partes)
	b.WriteString("Das que gravam, nas regras de fábrica: " + strings.Join(partes, "; ") + ".\n\n")
	b.WriteString("- **Tipo**: «lê» só consulta; «grava» cria, altera, cancela ou apaga (chaves de API e aplicativos conectados precisam do escopo `mcp:write`).\n")
	b.WriteString("- **Aprovação**: o que acontece quando um agente chama a ferramenta, nas regras de fábrica. «pede»: espera uma pessoa aprovar. ")
	b.WriteString("«sempre pede»: espera mesmo que a empresa libere o tipo de ação. «bloqueada»: o agente não executa. «liberada»: executa na hora. ")
	b.WriteString("A empresa muda «pede», «bloqueada» e «liberada» em Configurações › Aprovações de agentes › Regras.\n")
	fmt.Fprintf(&b, "- Aparecer na lista não dá direito de usar: valem as permissões de quem criou a chave ou autorizou o aplicativo, os escopos, o perfil de IA e a loja. As %d ferramentas `contador_*` são só do acesso do contador.\n\n", contador)

	b.WriteString("| Módulo | Ferramentas |\n|---|---:|\n")
	for _, m := range acesso.ModulosIA() {
		if n := len(porModulo[m.Chave]); n > 0 {
			fmt.Fprintf(&b, "| %s | %d |\n", m.Nome, n)
		}
	}
	for _, m := range acesso.ModulosIA() {
		lista := porModulo[m.Chave]
		if len(lista) == 0 {
			continue
		}
		sort.Slice(lista, func(i, j int) bool { return lista[i].Name < lista[j].Name })
		fmt.Fprintf(&b, "\n## %s (%d)\n\n| Ferramenta | O que faz | Tipo | Aprovação |\n|---|---|---|---|\n", m.Nome, len(lista))
		for _, tl := range lista {
			tipo, a := "lê", "—"
			if v, grava := aprovacaoDe[tl.Name]; grava {
				tipo, a = "grava", v
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", tl.Name, resumoDaDescricao(tl.Description), tipo, a)
		}
	}
	return b.String()
}

func TestResumoDaDescricao(t *testing.T) {
	casos := map[string]string{
		"OE-24: o preço do item. Só leitura.":                 "o preço do item.",
		"Busca códigos (ex.: 'xampu'). Útil no fiscal.":       "Busca códigos (ex.: 'xampu').",
		"Lista as promoções (OE-22) por loja.\nNão grava.":    "Lista as promoções por loja.",
		"Contagem sugerida (contagem cíclica, EST-01).":       "Contagem sugerida (contagem cíclica).",
		"Emite a NF-e a|b <id>":                               `Emite a NF-e a\|b &lt;id&gt;`,
		"Mostra o teto (1.000.000 = US$ 1,00). Resta quanto.": "Mostra o teto (1.000.000 = US$ 1,00).",
	}
	for entrada, quer := range casos {
		if got := resumoDaDescricao(entrada); got != quer {
			t.Errorf("resumoDaDescricao(%q) = %q, quero %q", entrada, got, quer)
		}
	}
	if got := resumoDaDescricao(strings.Repeat("palavra ", 60)); utf8.RuneCountInString(got) > maxResumo+1 || !strings.HasSuffix(got, "…") {
		t.Errorf("texto longo deveria ser cortado com reticências: %q", got)
	}
}

func TestDocFerramentasMCP(t *testing.T) {
	_, tools := montar(t)
	novo := docFerramentas(t, tools)
	soma := sha256.Sum256([]byte(novo))
	atualSoma := hex.EncodeToString(soma[:])
	{
		var z bytes.Buffer
		w := gzip.NewWriter(&z)
		_, _ = w.Write([]byte(novo))
		_ = w.Close()
		b := base64.StdEncoding.EncodeToString(z.Bytes())
		for len(b) > 0 {
			n := min(len(b), 150)
			fmt.Printf("DOCB64:%s:FIM\n", b[:n])
			b = b[n:]
		}
		t.Error("temporário: só imprime a lista")
	}
	doc := filepath.Join("..", "..", "..", "docs", "MCP-FERRAMENTAS.md")
	golden := filepath.Join("testdata", "mcp_ferramentas.sha256")

	if os.Getenv("MCP_FERRAMENTAS_GERAR") == "1" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		for caminho, texto := range map[string]string{doc: novo, golden: atualSoma + "\n"} {
			if err := os.WriteFile(caminho, []byte(texto), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		t.Logf("%d ferramentas gravadas em %s", len(tools), doc)
		return
	}

	raw, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("sem %s (%v). Gere com: %s", golden, err, comandoGerarDoc)
	}
	if strings.TrimSpace(string(raw)) != atualSoma {
		t.Errorf("a lista de ferramentas do MCP mudou (agora são %d): docs/MCP-FERRAMENTAS.md está desatualizado. Regere com:\n  %s", len(tools), comandoGerarDoc)
	}
	conferirGuia(t, tools)
	arquivo, err := os.ReadFile(doc)
	if errors.Is(err, fs.ErrNotExist) {
		t.Logf("sem docs/MCP-FERRAMENTAS.md nesta cópia do código: vale só a soma de %s", golden)
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if string(arquivo) != novo {
		a, b := strings.Split(string(arquivo), "\n"), strings.Split(novo, "\n")
		i := 0
		for i < len(a) && i < len(b) && a[i] == b[i] {
			i++
		}
		linha := func(l []string) string {
			if i < len(l) {
				return l[i]
			}
			return "(fim do arquivo)"
		}
		t.Errorf("docs/MCP-FERRAMENTAS.md está desatualizado (primeira diferença na linha %d).\n  no arquivo: %s\n  no servidor: %s\nRegere com:\n  %s", i+1, linha(a), linha(b), comandoGerarDoc)
	}
}

// nomeCitado é um nome de ferramenta entre crases (minúsculas com «_»).
var nomeCitado = regexp.MustCompile("`([a-z0-9]+(?:_[a-z0-9]+)+)`")

// conferirGuia: toda ferramenta citada nos exemplos de docs/GUIA-MCP.md existe no servidor (renomear ou retirar uma reprova).
func conferirGuia(t *testing.T, tools []*mcp.Tool) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "GUIA-MCP.md"))
	if errors.Is(err, fs.ErrNotExist) {
		return // cópia sem docs/ (espelho de testes)
	}
	if err != nil {
		t.Fatal(err)
	}
	_, exemplos, ok := strings.Cut(string(raw), "## Exemplos de pedidos")
	if !ok {
		t.Fatal("docs/GUIA-MCP.md sem a seção «Exemplos de pedidos»")
	}
	exemplos, _, _ = strings.Cut(exemplos, "\n## ")
	existe := map[string]bool{}
	for _, tl := range tools {
		existe[tl.Name] = true
	}
	citadas := nomeCitado.FindAllStringSubmatch(exemplos, -1)
	if len(citadas) == 0 {
		t.Fatal("nenhuma ferramenta citada nos exemplos de docs/GUIA-MCP.md")
	}
	for _, c := range citadas {
		if !existe[c[1]] {
			t.Errorf("docs/GUIA-MCP.md cita a ferramenta %s, que o servidor não registra", c[1])
		}
	}
}
