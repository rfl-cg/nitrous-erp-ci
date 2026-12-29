// Package arqtest é o esqueleto comum das guardas de arquitetura que leem o código-fonte (DUP-60): percorrer as pastas,
// pular os testes e as pastas dos donos, ler (e, se preciso, analisar) cada arquivo `.go` e entender o marcador de exceção
// (`//jobs:ok motivo`, `// espera:ok motivo`…). Só os testes de outros pacotes o importam; não depende do resto do produto.
package arqtest

import (
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Opcoes diz o que Fontes percorre. Sem nada preenchido: todos os `.go` que não são de teste, sob a raiz inteira.
type Opcoes struct {
	// Pastas (relativas à raiz) a percorrer, na ordem dada; vazio percorre a raiz.
	Pastas []string
	// Testes inclui os arquivos `_test.go` (por padrão ficam de fora).
	Testes bool
	// PularPrefixos ignora tudo cujo caminho relativo à raiz (com «/») começa por um destes (a pasta e suas subpastas).
	PularPrefixos []string
	// PularPastas ignora só os arquivos que estão direto nestas pastas (relativas à raiz), sem as subpastas.
	PularPastas []string
	// SemParse só lê o texto: Fonte.Fset e Fonte.Arquivo ficam nulos (guardas de regex).
	SemParse bool
	// Comentarios mantém os comentários no Arquivo (necessário para Liberada e para ler marcadores).
	Comentarios bool
}

// Fonte é um arquivo `.go` lido.
type Fonte struct {
	Rel     string // caminho relativo à raiz, com «/»
	Caminho string // caminho para abrir o arquivo (raiz + Rel)
	Texto   []byte
	Fset    *token.FileSet
	Arquivo *ast.File
}

// Fontes devolve os arquivos que as opções pedem. Erro de leitura ou de sintaxe derruba o teste: uma guarda que não consegue
// ler o código não pode passar em silêncio.
func Fontes(t testing.TB, raiz string, o Opcoes) []Fonte {
	t.Helper()
	var out []Fonte
	pastas := o.Pastas
	if len(pastas) == 0 {
		pastas = []string{""}
	}
	for _, pasta := range pastas {
		err := filepath.WalkDir(filepath.Join(raiz, pasta), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
				return err
			}
			if !o.Testes && strings.HasSuffix(p, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(raiz, p)
			rel = filepath.ToSlash(rel)
			if pular(rel, o) {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			f := Fonte{Rel: rel, Caminho: p, Texto: b}
			if !o.SemParse {
				mode := parser.Mode(0)
				if o.Comentarios {
					mode = parser.ParseComments
				}
				f.Fset = token.NewFileSet()
				if f.Arquivo, err = parser.ParseFile(f.Fset, p, b, mode); err != nil {
					return err
				}
			}
			out = append(out, f)
			return nil
		})
		if err != nil {
			t.Fatalf("lendo %s: %v", filepath.Join(raiz, pasta), err)
		}
	}
	return out
}

func pular(rel string, o Opcoes) bool {
	for _, pre := range o.PularPrefixos {
		if strings.HasPrefix(rel, pre) {
			return true
		}
	}
	dir := filepath.ToSlash(filepath.Dir(rel))
	for _, p := range o.PularPastas {
		if dir == p {
			return true
		}
	}
	return false
}

// Marcada diz se o comentário c é o marcador de exceção `nome` com motivo: o comentário começa por «//nome» ou «// nome»
// (ex.: `//jobs:ok`, `// authctx:ok`) e traz depois, separado por espaço, texto não vazio. É a única definição de «exceção com motivo»
// das guardas (DUP-65): marcador sem motivo (só espaços, ou nada) não libera. O nome pode vir como `jobs:ok`, `//jobs:ok` ou
// `//jobs:ok ` (os espaços e o `//` do começo são ignorados).
func Marcada(c *ast.Comment, marcador string) bool {
	rest, ok := aposMarcador(c, marcador)
	return ok && strings.TrimSpace(rest) != ""
}

// aposMarcador devolve o texto depois do marcador no começo do comentário (ok falso se o comentário não é o marcador).
func aposMarcador(c *ast.Comment, marcador string) (string, bool) {
	nome := strings.TrimPrefix(strings.TrimSpace(marcador), "//")
	texto := strings.TrimLeft(strings.TrimPrefix(c.Text, "//"), " \t")
	rest, ok := strings.CutPrefix(texto, nome)
	if !ok || (rest != "" && rest[0] != ' ' && rest[0] != '\t') {
		return "", false
	}
	return rest, true
}

// SemMotivo devolve a posição de cada comentário do arquivo que é o marcador mas não traz motivo (para a guarda dizer
// «marcador sem motivo» em vez de só reprovar o achado). A Fonte precisa de Arquivo com comentários.
func SemMotivo(fset *token.FileSet, f *ast.File, marcador string) []token.Pos {
	var out []token.Pos
	for _, g := range f.Comments {
		for _, c := range g.List {
			if rest, ok := aposMarcador(c, marcador); ok && strings.TrimSpace(rest) == "" {
				out = append(out, c.Pos())
			}
		}
	}
	return out
}

// LinhasMarcadas devolve as linhas onde começa um comentário Marcada (marcador com motivo), para as guardas que olham a
// mesma linha (`mapa[linha]`) ou a mesma e a de baixo (`mapa[l] || mapa[l-1]`, o que Liberada faz).
func LinhasMarcadas(fset *token.FileSet, f *ast.File, marcador string) map[int]bool {
	linhas := map[int]bool{}
	for _, g := range f.Comments {
		for _, c := range g.List {
			if Marcada(c, marcador) {
				linhas[fset.Position(c.Pos()).Line] = true
			}
		}
	}
	return linhas
}

// Liberada diz se o achado em pos está liberado por um comentário Marcada (marcador com motivo; ex.: `//jobs:ok motivo`) na
// mesma linha ou na linha de cima. Só comentário vale: o mesmo texto dentro de uma string não libera, e marcador sem motivo
// também não. A Fonte precisa de Arquivo com comentários.
func Liberada(f Fonte, pos token.Pos, marcador string) bool {
	l := f.Fset.Position(pos).Line
	for _, g := range f.Arquivo.Comments {
		for _, c := range g.List {
			if !Marcada(c, marcador) {
				continue
			}
			if cl := f.Fset.Position(c.Pos()).Line; cl == l || cl == l-1 {
				return true
			}
		}
	}
	return false
}

// Plantada analisa um fonte escrito no próprio teste (o caso que a guarda precisa reconhecer), com comentários. Rel e Caminho
// valem nome.
func Plantada(t testing.TB, nome, src string) Fonte {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, nome, src, parser.ParseComments)
	if err != nil {
		t.Fatalf("%s: %v", nome, err)
	}
	return Fonte{Rel: nome, Caminho: nome, Texto: []byte(src), Fset: fset, Arquivo: f}
}

// NomeDoImport devolve o nome local com que o arquivo importa o pacote de import caminho: o apelido (`rx "regexp"` → "rx") ou,
// sem apelido, o nome do caminho ("crypto/rand" → "rand"; "github.com/x/huma/v2" → "huma", pela regra do sufixo de versão do Go:
// o último elemento `vN`, com N ≥ 2, não é o nome do pacote). Devolve "" se o arquivo não importa o caminho, ou se o importa como
// `_` (só efeito) ou `.` (sem nome local). Se o mesmo caminho vier importado mais de uma vez, vale a primeira.
// Limite: sem apelido, o nome sai só do caminho. Um pacote cujo nome difere dele recebe o nome errado
// (`gopkg.in/yaml.v3` → "yaml.v3", o pacote se chama yaml). Use apelido onde o nome real importa.
func NomeDoImport(f *ast.File, caminho string) string {
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p != caminho {
			continue
		}
		if imp.Name == nil {
			return nomeDoCaminho(caminho)
		}
		if imp.Name.Name == "_" || imp.Name.Name == "." {
			return ""
		}
		return imp.Name.Name
	}
	return ""
}

// versaoMaior casa o último elemento de um caminho de módulo com sufixo de versão maior do Go: `v2`, `v10`… (N ≥ 2, sem zero à
// esquerda). `v1`, `vault` e `v` não casam.
var versaoMaior = regexp.MustCompile(`^v([2-9]|[1-9][0-9]+)$`)

// nomeDoCaminho devolve o nome padrão do pacote de um caminho sem apelido: o último elemento, ou o anterior quando o último é
// sufixo de versão (`huma/v2` → `huma`).
func nomeDoCaminho(caminho string) string {
	partes := strings.Split(caminho, "/")
	ultimo := partes[len(partes)-1]
	if len(partes) > 1 && versaoMaior.MatchString(ultimo) {
		return partes[len(partes)-2]
	}
	return ultimo
}

// Achado formata «caminho:linha: msg» (o caminho relativo à raiz), o formato das guardas.
func Achado(f Fonte, pos token.Pos, msg string) string {
	return f.Rel + ":" + strconv.Itoa(f.Fset.Position(pos).Line) + ": " + msg
}

// Excecao libera um arquivo numa guarda por contagem: N achados exatos, com o motivo escrito. Um achado a mais ou a menos
// reprova (a exceção não cobre o que vier depois nem fica velha sem ninguém ver).
type Excecao struct {
	N      int
	Motivo string
}

// ConfereExcecoes compara os achados por arquivo (achou) com as exceções de contagem exata (permitidas). Reprova a exceção
// sem motivo e a que não bate mais com a contagem achada; devolve, em ordem, os arquivos com achados que nenhuma exceção
// cobre (o chamador diz o que fazer com cada um). Padrão das guardas de platform/br (DUP-08) e de platform/texto (ROB-33).
func ConfereExcecoes(t testing.TB, achou map[string]int, permitidas map[string]Excecao) []string {
	t.Helper()
	var fora []string
	for rel, n := range achou {
		if n == 0 {
			continue
		}
		if ex, ok := permitidas[rel]; ok && ex.N == n && strings.TrimSpace(ex.Motivo) != "" {
			continue
		}
		fora = append(fora, rel)
	}
	sort.Strings(fora)
	rels := make([]string, 0, len(permitidas))
	for rel := range permitidas {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	for _, rel := range rels {
		ex := permitidas[rel]
		if strings.TrimSpace(ex.Motivo) == "" {
			t.Errorf("%s: exceção sem motivo; escreva por que o arquivo não é incluído", rel)
		}
		if achou[rel] != ex.N {
			t.Errorf("%s: esperava %d uso(s), achou %d; ajuste a lista de exceções", rel, ex.N, achou[rel])
		}
	}
	return fora
}

// SemComentarios devolve o texto com cada comentário (`// ...` e `/* ... */`) trocado por espaços, mantendo as quebras de linha e os
// deslocamentos (a linha e a coluna de tudo o que sobra continuam as mesmas). É para as guardas de regex lerem só o código: o
// mesmo texto dentro de uma string continua lá, e dentro de um comentário não conta (QUAL-25). Não precisa de parse completo.
func SemComentarios(texto []byte) []byte {
	out := append([]byte(nil), texto...)
	fset := token.NewFileSet()
	arq := fset.AddFile("", fset.Base(), len(texto))
	var s scanner.Scanner
	s.Init(arq, texto, nil, scanner.ScanComments)
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return out
		}
		if tok != token.COMMENT {
			continue
		}
		ini := arq.Offset(pos)
		for i := ini; i < ini+len(lit) && i < len(out); i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
}

// UsaDataDoRelogio diz se o corpo chama time.Now() e também AddDate, Truncate, YearDay ou Format de data (AAAA-MM… ou
// time.DateOnly): a conta de data que pode cruzar a virada do dia (TEST-06 / QUAL-26). Analisa pela árvore do Go, então
// comentário e string não contam.
func UsaDataDoRelogio(corpo *ast.BlockStmt) bool {
	var agora, conta bool
	ast.Inspect(corpo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if EhSeletor(sel, "time", "Now") {
			agora = true
			return true
		}
		switch sel.Sel.Name {
		case "AddDate", "Truncate", "YearDay":
			conta = true
		case "Format":
			if len(c.Args) == 1 {
				switch a := c.Args[0].(type) {
				case *ast.BasicLit:
					conta = conta || strings.Contains(a.Value, "2006-01")
				case *ast.SelectorExpr:
					conta = conta || a.Sel.Name == "DateOnly"
				}
			}
		}
		return true
	})
	return agora && conta
}
