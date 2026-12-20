package arqtest

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestLimiteEmCaracteresNaoContaBytes reprova o `if len(texto) > N { ... «... caracteres ...» }` (ROB-118): quem diz «caracteres»
// ao usuário conta runas (`utf8.RuneCountInString`, `texto.Cabe`), porque o `maxLength` do schema conta caracteres e um «ã» tem
// dois bytes (151 letras acentuadas eram recusadas com «no máximo 300 caracteres»). Vale para o `if` cujo teste compara `len(x)`
// com um número e cujo corpo traz um literal com «caracteres». Limite de formato em bytes de verdade (chave, id externo, senha):
// `//bytes:ok motivo` na linha ou na de cima. Teto zero.
//
// Limites (TestGuardaDosCaracteresDeixaPassarOsLimites prova cada um): a mensagem montada fora do corpo do `if` (devolvida por
// uma função auxiliar) e o tamanho guardado antes numa variável (`n := len(x)`; `n > 300`) passam.
func TestLimiteEmCaracteresNaoContaBytes(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, f := range Fontes(t, raiz, Opcoes{Comentarios: true}) {
		for _, a := range achadosCaracteres(f) {
			t.Error(a)
		}
	}
}

const marcadorBytes = "//bytes:ok"

// achadosCaracteres devolve «arquivo:linha: msg» para cada `if len(x) > N` cujo corpo fala em «caracteres», e para cada
// `//bytes:ok` sem motivo.
func achadosCaracteres(f Fonte) []string {
	var out []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		s, ok := n.(*ast.IfStmt)
		if !ok || !temLenContraNumero(s.Cond) || !falaEmCaracteres(s.Body) || Liberada(f, s.Pos(), marcadorBytes) {
			return true
		}
		out = append(out, Achado(f, s.Pos(), "o limite diz «caracteres» mas conta bytes (len): use utf8.RuneCountInString ou texto.Cabe (ROB-118) ou marque //bytes:ok motivo"))
		return true
	})
	for _, p := range SemMotivo(f.Fset, f.Arquivo, marcadorBytes) {
		out = append(out, Achado(f, p, "`//bytes:ok` sem motivo"))
	}
	return out
}

// temLenContraNumero diz se a condição limita `len(x)` (qualquer x) por cima com um número literal, de qualquer lado.
func temLenContraNumero(e ast.Expr) bool {
	achou := false
	ast.Inspect(e, func(n ast.Node) bool {
		b, ok := n.(*ast.BinaryExpr)
		if !ok {
			return true
		}
		switch b.Op { // só o teto (len(x) > N, len(x) >= N, N < len(x)): o mínimo em bytes de um segredo não corta ninguém
		case token.GTR, token.GEQ:
			achou = achou || (ehLen(b.X) && ehNumero(b.Y))
		case token.LSS, token.LEQ:
			achou = achou || (ehNumero(b.X) && ehLen(b.Y))
		}
		return true
	})
	return achou
}

func ehLen(e ast.Expr) bool {
	c, ok := e.(*ast.CallExpr)
	if !ok || len(c.Args) != 1 {
		return false
	}
	id, ok := c.Fun.(*ast.Ident)
	if !ok || id.Name != "len" {
		return false
	}
	if conv, ok := c.Args[0].(*ast.CallExpr); ok { // len([]rune(x)) já conta caracteres
		if _, runas := conv.Fun.(*ast.ArrayType); runas {
			return false
		}
	}
	return true
}

func ehNumero(e ast.Expr) bool {
	l, ok := e.(*ast.BasicLit)
	return ok && l.Kind == token.INT
}

// falaEmCaracteres diz se algum literal de texto do corpo traz «caracteres».
func falaEmCaracteres(b *ast.BlockStmt) bool {
	achou := false
	ast.Inspect(b, func(n ast.Node) bool {
		if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
			if s, err := strconv.Unquote(l.Value); err == nil && strings.Contains(s, "caracteres") {
				achou = true
			}
		}
		return true
	})
	return achou
}

// TestGuardaDosCaracteresPegaEDeixaPassar prova o que a guarda pega e cada limite documentado.
func TestGuardaDosCaracteresPegaEDeixaPassar(t *testing.T) {
	pega := []struct{ nome, corpo string }{
		{"len > N com mensagem", "if len(obs) > 300 {\n _ = \"A observação tem no máximo 300 caracteres.\"\n}"},
		{"len >= N em condição composta", "if a || len(b.Texto) >= 10000 {\n _ = \"até 10000 caracteres\"\n}"},
		{"N < len", "if 120 < len(nome) {\n _ = \"o nome passa de 120 caracteres\"\n}"},
	}
	for _, c := range pega {
		if achados := achadosCaracteres(Plantada(t, "x.go", "package p\nfunc f() {\n"+c.corpo+"\n}\n")); len(achados) != 1 {
			t.Errorf("%s: a guarda devia achar 1, achou %v", c.nome, achados)
		}
	}
	passa := []struct{ nome, corpo string }{
		{"liberada com motivo", "//bytes:ok chave de formato, ASCII\nif len(k) > 64 {\n _ = \"a chave passa de 64 caracteres\"\n}"},
		{"mensagem sem «caracteres»", "if len(b) > 64 {\n _ = \"passa de 64 bytes\"\n}"},
		{"mínimo em bytes (senha)", "if len(s) < 8 {\n _ = \"use pelo menos 8 caracteres\"\n}"},
		{"tamanho guardado em variável (limite)", "n := len(x)\nif n > 300 {\n _ = \"até 300 caracteres\"\n}"},
		{"runas", "if utf8.RuneCountInString(x) > 300 {\n _ = \"até 300 caracteres\"\n}"},
	}
	for _, c := range passa {
		if achados := achadosCaracteres(Plantada(t, "x.go", "package p\nfunc f() {\n"+c.corpo+"\n}\n")); len(achados) != 0 {
			t.Errorf("%s: a guarda devia deixar passar, achou %v", c.nome, achados)
		}
	}
}
