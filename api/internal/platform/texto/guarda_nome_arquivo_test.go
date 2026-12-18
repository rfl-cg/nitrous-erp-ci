package texto

import (
	"go/ast"
	"path/filepath"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// TestNinguemUsaBaseNoNomeEnviado reprova `filepath.Base(` aplicado a `.Filename` ou a um parâmetro/variável `nome` fora de
// platform/texto (DUP-128): no Linux ela não separa a barra invertida do Windows, devolve «.» para vazio e não limita o tamanho.
// Quem limpa o nome de um arquivo enviado usa texto.NomeArquivo. Exceção: `//texto:ok motivo` na linha de cima ou na mesma
// linha, ou baseExcecoes (teto com contagem exata e motivo).
func TestNinguemUsaBaseNoNomeEnviado(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	fontes := arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/texto/"}, Comentarios: true})
	achou := map[string]int{}
	msgs := map[string][]string{}
	for _, f := range fontes {
		for _, msg := range achadosBaseNome(f) {
			achou[f.Rel]++
			msgs[f.Rel] = append(msgs[f.Rel], msg)
		}
	}
	for _, rel := range arqtest.ConfereExcecoes(t, achou, baseExcecoes) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
}

// baseExcecoes: nenhuma hoje (os 4 pontos antigos viraram texto.NomeArquivo). Entrada nova exige N exato e motivo.
var baseExcecoes = map[string]arqtest.Excecao{}

// achadosBaseNome devolve a mensagem de cada `filepath.Base(...)` do arquivo cujo argumento cita `.Filename` ou o nome `nome`,
// menos os liberados por `//texto:ok motivo`.
func achadosBaseNome(f arqtest.Fonte) []string {
	var out []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || !arqtest.EhSeletor(c.Fun, "filepath", "Base") || len(c.Args) != 1 || !citaNomeEnviado(c.Args[0]) || arqtest.Liberada(f, c.Pos(), "//texto:ok ") {
			return true
		}
		out = append(out, arqtest.Achado(f, c.Pos(), "filepath.Base no nome de um arquivo enviado: use texto.NomeArquivo (DUP-128)"))
		return true
	})
	return out
}

// citaNomeEnviado diz se a expressão tem `x.Filename` ou o identificador `nome` em qualquer ponto.
func citaNomeEnviado(e ast.Expr) bool {
	achou := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.SelectorExpr:
			achou = achou || v.Sel.Name == "Filename"
		case *ast.Ident:
			achou = achou || v.Name == "nome"
		}
		return !achou
	})
	return achou
}

// TestNinguemRepeteOPadraoDoNomeEnviado reprova `texto.NomeArquivo(x, "arquivo", …)` e `texto.NomeArquivo(x, …, 120)` fora de
// platform/texto (DUP-135): o padrão e o tamanho são texto.NomeArquivoPadrao e texto.NomeArquivoMax, e o caso comum é
// texto.NomeEnviado. Exceção: `//texto:ok motivo`, como na guarda de Base.
func TestNinguemRepeteOPadraoDoNomeEnviado(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	fontes := arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/texto/"}, Comentarios: true})
	for _, f := range fontes {
		for _, msg := range achadosLiteraisNome(f) {
			t.Error(msg)
		}
	}
}

// achadosLiteraisNome devolve a mensagem de cada texto.NomeArquivo com o padrão «arquivo» ou o tamanho 120 escritos à mão.
func achadosLiteraisNome(f arqtest.Fonte) []string {
	var out []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || !arqtest.EhSeletor(c.Fun, "texto", "NomeArquivo") || len(c.Args) != 3 || arqtest.Liberada(f, c.Pos(), "//texto:ok ") {
			return true
		}
		if litEh(c.Args[1], `"arquivo"`) || litEh(c.Args[2], "120") {
			out = append(out, arqtest.Achado(f, c.Pos(), "texto.NomeArquivo com «arquivo» ou 120 escritos à mão: use texto.NomeEnviado ou texto.NomeArquivoPadrao/NomeArquivoMax (DUP-135)"))
		}
		return true
	})
	return out
}

// litEh diz se a expressão é o literal dado (ex.: `"arquivo"` ou `120`).
func litEh(e ast.Expr, valor string) bool {
	b, ok := e.(*ast.BasicLit)
	return ok && b.Value == valor
}

// TestGuardaLiteraisNomePegaOPadrao planta o defeito e confere que a guarda o vê, e que o marcador com motivo libera.
func TestGuardaLiteraisNomePegaOPadrao(t *testing.T) {
	casos := []struct {
		src  string
		quer int
	}{
		{`func f(nome string) string { return texto.NomeArquivo(nome, "arquivo", 120) }`, 1},
		{`func f(nome string) string { return texto.NomeArquivo(nome, "extrato.ofx", 120) }`, 1},
		{`func f(nome string) string { return texto.NomeArquivo(nome, pad, 120) }`, 1},
		{`func f(nome string) string { return texto.NomeArquivo(nome, pad, texto.NomeArquivoMax) }`, 0},
		{`func f(nome string) string { return texto.NomeEnviado(nome) }`, 0},
		{`func f(nome string) string { return texto.NomeArquivo(nome, "extrato.ofx", texto.NomeArquivoMax) }`, 0},
		{`func f(nome string) string { return texto.Limitar(nome, 120) }`, 0},
		{"func f(nome string) string {\n\t//texto:ok padrão próprio de um formato\n\treturn texto.NomeArquivo(nome, \"arquivo\", 120)\n}", 0},
	}
	for _, c := range casos {
		src := "package x\nimport \"nitrous/api/internal/platform/texto\"\n" + c.src + "\n"
		f := arqtest.Plantada(t, "x.go", src)
		if got := len(achadosLiteraisNome(f)); got != c.quer {
			t.Errorf("%q: %d achado(s), queria %d", c.src, got, c.quer)
		}
	}
}

// TestGuardaBaseNomePegaOPadrao planta o defeito e confere que a guarda o vê (e que o marcador com motivo libera).
func TestGuardaBaseNomePegaOPadrao(t *testing.T) {
	casos := []struct {
		src  string
		quer int
	}{
		{"func f(nome string) string { return filepath.Base(nome) }", 1},
		{"func f(h *Header) string { return filepath.Base(h.Filename) }", 1},
		{`func f(nome string) string { return filepath.Base(strings.ReplaceAll(nome, "\\", "/")) }`, 1},
		{"func f(p string) string { return filepath.Base(p) }", 0},
		{"func f(nome string) string {\n\t//texto:ok caminho local do servidor, não é arquivo enviado\n\treturn filepath.Base(nome)\n}", 0},
		{"func f(nome string) string {\n\t//texto:ok\n\treturn filepath.Base(nome)\n}", 1},
	}
	for _, c := range casos {
		src := "package x\nimport \"path/filepath\"\n" + c.src + "\n"
		f := arqtest.Plantada(t, "x.go", src)
		if got := len(achadosBaseNome(f)); got != c.quer {
			t.Errorf("%q: %d achado(s), queria %d", c.src, got, c.quer)
		}
	}
}
