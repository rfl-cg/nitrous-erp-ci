package num

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// DUP-183: texto vira decimal sem reclamar por num.DecOuZero (apara espaço, aceita «1,5», devolve zero para vazio ou lixo).
// `x, _ := decimal.NewFromString(texto)` é o mesmo efeito escrito à mão em cada ponto, sem guarda que impeça o próximo. A guarda
// conta o descarte do erro por arquivo e o teto só desce: um arquivo novo, ou um a mais num arquivo existente, reprova; um a
// menos também (baixe o teto). Texto digitado pelo usuário não entra aqui: usa num.Dec/num.Moeda e devolve o erro por campo.
// platform/num fica de fora: é o dono (DecOuZero e o leitor de número digitado).
const (
	caminhoDecimal       = "github.com/shopspring/decimal"
	motivoEstoque        = "DUP-183: estoque, depois do 685 e do 720"
	motivoFiscal         = "DUP-183: fiscal, com os golden (XML e PDF de referência)"
	motivoCNAB           = "leiaute CNAB: valor em centavos de texto fixo"
	motivoDevolucoesVend = "DUP-185: vendas/devolucoes.go é da devolução parcial, fora da 1.ª fatia do DUP-183"
)

// tetoDecDescartado é a contagem de hoje por arquivo (caminho relativo a api/internal). vendas, relatorios e (2.ª fatia, DUP-207) canais, conversa, entregas, frete, integracoes, itens e painel saíram da lista.
var tetoDecDescartado = map[string]arqtest.Excecao{
	"estoque/antecipacao.go":            {N: 1, Motivo: motivoEstoque},
	"estoque/compras.go":                {N: 9, Motivo: motivoEstoque},
	"estoque/cotacoes.go":               {N: 1, Motivo: motivoEstoque},
	"estoque/custos.go":                 {N: 1, Motivo: motivoEstoque},
	"estoque/devolucoes_compra.go":      {N: 10, Motivo: motivoEstoque},
	"estoque/financeiro.go":             {N: 1, Motivo: motivoEstoque},
	"estoque/lotes_rastreio.go":         {N: 1, Motivo: motivoEstoque},
	"estoque/recebimentos.go":           {N: 7, Motivo: motivoEstoque},
	"estoque/reposicao.go":              {N: 1, Motivo: motivoEstoque},
	"financeiro/cnab/registro.go":       {N: 1, Motivo: motivoCNAB},
	"fiscal/antecipacao/antecipacao.go": {N: 3, Motivo: motivoFiscal},
	"fiscal/notas/danfe_pdf.go":         {N: 2, Motivo: motivoFiscal},
	"fiscal/notasservico/notas.go":      {N: 1, Motivo: motivoFiscal},
	"fiscal/sefaz/xml.go":               {N: 2, Motivo: motivoFiscal},
	"vendas/devolucoes.go":              {N: 5, Motivo: motivoDevolucoesVend},
}

// descartesDec devolve a posição de cada `x, _ := decimal.NewFromString(...)` (ou `=`) do arquivo.
func descartesDec(f arqtest.Fonte) []token.Pos {
	nomes := arqtest.NomesImport(f.Arquivo, caminhoDecimal, "decimal")
	var out []token.Pos
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		a, ok := n.(*ast.AssignStmt)
		if !ok || len(a.Lhs) != 2 || len(a.Rhs) != 1 || !arqtest.EhIdent(a.Lhs[1], "_") {
			return true
		}
		if c, ok := a.Rhs[0].(*ast.CallExpr); ok && arqtest.EhSeletorDe(c.Fun, nomes, "NewFromString") {
			out = append(out, a.Pos())
		}
		return true
	})
	return out
}

func TestGuardaDecimalDescartadoTeto(t *testing.T) {
	achou := map[string]int{}
	linhas := map[string][]string{}
	raiz := filepath.Join("..", "..") // api/internal
	for _, f := range arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/num/"}}) {
		for _, p := range descartesDec(f) {
			achou[f.Rel]++
			linhas[f.Rel] = append(linhas[f.Rel], arqtest.Achado(f, p, "x, _ := decimal.NewFromString(...)"))
		}
	}
	fora := arqtest.ConfereExcecoes(t, achou, tetoDecDescartado)
	for _, rel := range fora {
		t.Errorf("%s: %d leitura(s) de decimal que descartam o erro (teto %d). Texto de coluna ou de JSON do sistema: num.DecOuZero(texto); texto digitado: num.Dec e devolva o erro por campo:\n  %s",
			rel, achou[rel], tetoDecDescartado[rel].N, strings.Join(linhas[rel], "\n  "))
	}
}

// Casos plantados: a guarda vê o descarte (`:=` e `=`, com qualquer nome local do import) e deixa passar o que trata o erro ou
// só se parece (outro pacote, outro método, erro guardado).
func TestGuardaDecimalDescartadoPlantada(t *testing.T) {
	const cabeca = "package x\nimport \"github.com/shopspring/decimal\"\nfunc f(s string) {\n\tvar d decimal.Decimal\n\t_ = d\n"
	casos := []struct {
		nome, corpo string
		quer        int
	}{
		{"descarte com :=", "x, _ := decimal.NewFromString(s)\n\t_ = x", 1},
		{"descarte com =", "d, _ = decimal.NewFromString(s)", 1},
		{"campo no lado esquerdo", "var r struct{ V decimal.Decimal }\n\tr.V, _ = decimal.NewFromString(s)", 1},
		{"três descartes (o 80.º entre os de hoje)", "a, _ := decimal.NewFromString(s)\n\tb, _ := decimal.NewFromString(s)\n\tc, _ := decimal.NewFromString(s)\n\t_, _, _ = a, b, c", 3},
		{"erro tratado", "x, err := decimal.NewFromString(s)\n\t_, _ = x, err", 0},
		{"erro propagado no if", "if _, err := decimal.NewFromString(s); err != nil {\n\t\treturn\n\t}", 0},
		{"valor descartado e erro guardado", "_, err := decimal.NewFromString(s)\n\t_ = err", 0},
		{"num.DecOuZero", "x := num.DecOuZero(s)\n\t_ = x", 0},
		{"outro método do decimal", "x, _ := decimal.NewFromFloat(1), 0\n\t_ = x", 0},
		{"o texto numa string não conta", "_ = \"x, _ := decimal.NewFromString(s)\"", 0},
		{"em comentário não conta", "// x, _ := decimal.NewFromString(s)", 0},
	}
	for _, c := range casos {
		f := arqtest.Plantada(t, "plantada.go", cabeca+"\t"+c.corpo+"\n}\n")
		if got := len(descartesDec(f)); got != c.quer {
			t.Errorf("%s: achou %d, quer %d", c.nome, got, c.quer)
		}
	}
	// com apelido do import
	f := arqtest.Plantada(t, "plantada.go", "package x\nimport dd \"github.com/shopspring/decimal\"\nfunc f(s string) { x, _ := dd.NewFromString(s); _ = x }\n")
	if got := len(descartesDec(f)); got != 1 {
		t.Errorf("import com apelido: achou %d, quer 1", got)
	}
	// outro pacote com o mesmo nome local não é o decimal
	f = arqtest.Plantada(t, "plantada.go", "package x\nimport \"outro/decimal\"\nfunc f(s string) { x, _ := decimal.NewFromString(s); _ = x }\n")
	if got := len(descartesDec(f)); got != 0 {
		t.Errorf("outro pacote decimal: achou %d, quer 0", got)
	}
	// o teto reprova um arquivo novo e o 80.º de um arquivo que já tem teto
	achou := map[string]int{"vendas/novo.go": 1, "estoque/compras.go": 10}
	tb := &tbRegistra{TB: t}
	if fora := arqtest.ConfereExcecoes(tb, achou, tetoDecDescartado); len(fora) != 2 {
		t.Errorf("o arquivo novo e o a mais deviam reprovar, fora = %v", fora)
	}
	if tb.erros == 0 {
		t.Error("o teto de estoque/compras.go (9) não reprovou ao achar 10")
	}
}

// tbRegistra guarda os erros em vez de reprovar o teste, para provar que a guarda reprova.
type tbRegistra struct {
	testing.TB
	erros int
}

func (r *tbRegistra) Helper()               {}
func (r *tbRegistra) Errorf(string, ...any) { r.erros++ }
