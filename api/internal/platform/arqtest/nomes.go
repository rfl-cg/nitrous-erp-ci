package arqtest

import (
	"go/ast"
	"go/token"
	"path"
	"slices"
	"strconv"
)

// Import é um import do arquivo: o caminho do pacote e o nome local (o alias, inclusive `_` e `.`, ou o nome padrão quando
// o import não tem alias).
type Import struct {
	Caminho, Nome string
}

// Imports devolve os imports do arquivo, na ordem. padrao dá o nome local de um import sem alias a partir do caminho (o nome
// declarado do pacote, que nem sempre é o último pedaço do caminho, como em «github.com/danielgtaylor/huma/v2» → «huma»);
// nil usa path.Base. É a única leitura de `arq.Imports` das guardas: NomesImport e Importa partem daqui.
func Imports(arq *ast.File, padrao func(caminho string) string) []Import {
	if padrao == nil {
		padrao = path.Base
	}
	var out []Import
	for _, imp := range arq.Imports {
		c, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		nome := padrao(c)
		if imp.Name != nil {
			nome = imp.Name.Name
		}
		out = append(out, Import{Caminho: c, Nome: nome})
	}
	return out
}

// Importa diz se o arquivo importa o pacote caminho com qualquer nome, inclusive `_` e `.` (quem usa import com ponto chama
// as funções sem o `pacote.` e a guarda precisa olhar o arquivo mesmo assim).
func Importa(arq *ast.File, caminho string) bool {
	for _, imp := range Imports(arq, nil) {
		if imp.Caminho == caminho {
			return true
		}
	}
	return false
}

// NomesImport devolve os nomes locais pelos quais o arquivo importa o pacote caminho, na ordem dos imports: o alias, ou
// padrao quando o import não tem alias. Imports `_` e `.` ficam de fora (não há `nome.X` a procurar). Vazio se o arquivo não
// importa o pacote. Go deixa importar o mesmo pacote duas vezes com nomes diferentes: a guarda confere todos os nomes
// (EhSeletorDe), não só o primeiro.
func NomesImport(arq *ast.File, caminho, padrao string) []string {
	var out []string
	for _, imp := range Imports(arq, func(string) string { return padrao }) {
		if imp.Caminho == caminho && imp.Nome != "_" && imp.Nome != "." {
			out = append(out, imp.Nome)
		}
	}
	return out
}

// EhIdent diz se e é o identificador nome.
func EhIdent(e ast.Expr, nome string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == nome
}

// EhSeletorDe diz se e é `x.nome` com x um dos nomes (os nomes locais de um pacote, de NomesImport). nome vazio aceita
// qualquer seletor.
func EhSeletorDe(e ast.Expr, nomes []string, nome string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || (nome != "" && sel.Sel.Name != nome) {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && slices.Contains(nomes, id.Name)
}

// EhSeletor diz se e é `x.nome` com x um identificador (em geral o nome local de um pacote, como em `strings.Join`). nome
// vazio aceita qualquer seletor de x; x vazio nunca bate (o pacote não está importado).
func EhSeletor(e ast.Expr, x, nome string) bool {
	return x != "" && EhSeletorDe(e, []string{x}, nome)
}

// ChamadasDe devolve as linhas em que o arquivo chama `funcao` do pacote caminho, com qualquer nome local que o import der
// (NomesImport, EhSeletorDe). Usada pelas guardas de comparação de segredo (ConstantTimeCompare, hmac.Equal) e pelo que vier.
func ChamadasDe(fset *token.FileSet, arq *ast.File, caminho, padrao, funcao string) []int {
	nomes := NomesImport(arq, caminho, padrao)
	var linhas []int
	ast.Inspect(arq, func(n ast.Node) bool {
		if e, ok := n.(*ast.SelectorExpr); ok && EhSeletorDe(e, nomes, funcao) {
			linhas = append(linhas, fset.Position(e.Pos()).Line)
		}
		return true
	})
	return linhas
}
