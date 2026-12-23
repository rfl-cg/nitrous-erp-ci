package arqtest

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestMotivoDaPlataformaTemDono reprova, em plataforma/ fora de motivo.go, a mensagem «Informe o motivo, com pelo menos 10
// caracteres.» e a conta «tamanho do motivo < 10» (DUP-204): a regra do motivo das ações do painel tem dono, `exigirMotivo`
// (ou `motivoObrigatorio`, quando não há outros campos). Quem a escreve de novo fica para trás se o mínimo ou a mensagem mudar.
// Verdade diferente, se um dia existir: `//motivo:ok motivo` na linha ou na de cima. Teto zero: não há lista de exceções.
//
// Limites (TestGuardaDoMotivoDeixaPassarOsLimites prova cada um):
//   - a conta só é vista com um nome `Motivo`/`motivo` dentro dela (`len([]rune(in.Motivo)) < 10`); o tamanho guardado antes numa
//     variável de outro nome (`n := len(...)`; `n < 10`) passa;
//   - o mínimo escrito por outro valor (`< 12`) ou por constante (`< minimo`) é outra regra e não casa;
//   - a mensagem montada por pedaços (`"Informe o motivo, " + "..."`) não é vista, só o texto inteiro.
func TestMotivoDaPlataformaTemDono(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	var achados []string
	for _, f := range Fontes(t, raiz, Opcoes{Pastas: []string{"plataforma"}, PularPrefixos: []string{"plataforma/motivo.go"}, Comentarios: true}) {
		achados = append(achados, achadosMotivo(f)...)
	}
	for _, a := range achados {
		t.Error(a)
	}
}

const (
	marcadorMotivo  = "//motivo:ok"
	msgMotivoGuarda = "Informe o motivo, com pelo menos 10 caracteres."
)

// achadosMotivo devolve «arquivo:linha: msg» para cada literal da mensagem do motivo e cada conta «motivo < 10» sem
// `//motivo:ok motivo`, e para cada `//motivo:ok` sem motivo.
func achadosMotivo(f Fonte) []string {
	var out []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BasicLit:
			if x.Kind == token.STRING {
				if s, err := strconv.Unquote(x.Value); err == nil && strings.Contains(s, msgMotivoGuarda) && !Liberada(f, x.Pos(), marcadorMotivo) {
					out = append(out, Achado(f, x.Pos(), "escreve a mensagem do motivo à mão: use exigirMotivo (DUP-204) ou marque //motivo:ok motivo"))
				}
			}
		case *ast.BinaryExpr:
			if ehContaDoMotivo(x) && !Liberada(f, x.Pos(), marcadorMotivo) {
				out = append(out, Achado(f, x.Pos(), "confere o tamanho do motivo à mão (< 10): use exigirMotivo (DUP-204) ou marque //motivo:ok motivo"))
			}
		}
		return true
	})
	for _, p := range SemMotivo(f.Fset, f.Arquivo, marcadorMotivo) {
		out = append(out, Achado(f, p, "`//motivo:ok` sem motivo"))
	}
	return out
}

// ehContaDoMotivo diz se b compara com o literal 10 uma expressão que tem um nome Motivo/motivo (`len([]rune(in.Motivo)) < 10`,
// `len(motivo) < 10`, `10 > len(motivo)`; também a forma «>= 10»).
func ehContaDoMotivo(b *ast.BinaryExpr) bool {
	var lado, dez ast.Expr
	switch b.Op {
	case token.LSS, token.GEQ:
		lado, dez = b.X, b.Y
	case token.GTR, token.LEQ:
		lado, dez = b.Y, b.X
	default:
		return false
	}
	l, ok := ast.Unparen(dez).(*ast.BasicLit)
	if !ok || l.Kind != token.INT || l.Value != "10" {
		return false
	}
	achou := false
	ast.Inspect(lado, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident:
			achou = achou || strings.EqualFold(x.Name, "motivo")
		case *ast.SelectorExpr:
			achou = achou || strings.EqualFold(x.Sel.Name, "motivo")
		}
		return !achou
	})
	return achou
}

// TestGuardaDoMotivoPegaCasos prova que a guarda funciona: a mensagem e a conta à mão reprovam (nas formas do mapa, do
// apperr.Invalid e do TrimSpace na conta); o uso de exigirMotivo, outras contas e a exceção com motivo passam; a exceção sem
// motivo reprova.
func TestGuardaDoMotivoPegaCasos(t *testing.T) {
	casos := []struct {
		nome, corpo string
		quer        int
	}{
		{"mapa", "if len([]rune(in.Motivo)) < 10 {\n erros[\"motivo\"] = \"Informe o motivo, com pelo menos 10 caracteres.\"\n}", 2},
		{"apperr.Invalid", "if len([]rune(motivo)) < 10 {\n return apperr.Invalid(map[string]string{\"motivo\": \"Informe o motivo, com pelo menos 10 caracteres.\"})\n}", 2},
		{"TrimSpace na conta", "if len([]rune(strings.TrimSpace(in.Motivo))) < 10 {\n _ = 1\n}", 1},
		{"só a mensagem", `m := "Informe o motivo, com pelo menos 10 caracteres."`, 1},
		{"mensagem dentro de texto maior", `m := "Erro: Informe o motivo, com pelo menos 10 caracteres. Tente de novo."`, 1},
		{"conta com >=", "if len([]rune(motivo)) >= 10 {\n _ = 1\n}", 1},
		{"10 do outro lado", "if 10 > len([]rune(motivo)) {\n _ = 1\n}", 1},
		{"exigirMotivo passa", "in.Motivo = exigirMotivo(erros, in.Motivo)", 0},
		{"motivoObrigatorio passa", "m, err := motivoObrigatorio(in.Motivo)\n_, _ = m, err", 0},
		{"outro campo com 10 passa", "if len([]rune(in.Resposta)) < 10 {\n _ = 1\n}", 0},
		{"motivo com outro mínimo passa", "if len([]rune(in.Motivo)) < 3 {\n _ = 1\n}", 0},
		{"outra mensagem passa", `m := "Informe o motivo."`, 0},
		{"o texto no comentário não conta", "// Informe o motivo, com pelo menos 10 caracteres.\n_ = 1", 0},
		{"exceção com motivo na linha de cima", "//motivo:ok o motivo\nm := \"Informe o motivo, com pelo menos 10 caracteres.\"", 0},
		{"exceção com motivo na mesma linha", "if len([]rune(motivo)) < 10 { //motivo:ok o motivo\n _ = 1\n}", 0},
		{"exceção sem motivo reprova nos dois", "//motivo:ok\nm := \"Informe o motivo, com pelo menos 10 caracteres.\"", 2},
	}
	for _, c := range casos {
		src := "package p\nfunc f() {\n" + c.corpo + "\n}\n"
		if achados := achadosMotivo(Plantada(t, "x.go", src)); len(achados) != c.quer {
			t.Errorf("%s: achados = %d, queria %d (%v)", c.nome, len(achados), c.quer, achados)
		}
	}
}

// TestGuardaDoMotivoDeixaPassarOsLimites documenta, com casos executáveis, o que a guarda não cobre (ver os limites no comentário
// de TestMotivoDaPlataformaTemDono). Se um caso passar a dar achado, a guarda melhorou e o comentário e este teste mudam juntos.
func TestGuardaDoMotivoDeixaPassarOsLimites(t *testing.T) {
	casos := []struct{ nome, corpo string }{
		{"tamanho guardado em variável de outro nome", "n := len([]rune(in.Motivo))\nif n < 10 {\n _ = 1\n}"},
		{"outro mínimo", "if len([]rune(motivo)) < 12 {\n _ = 1\n}"},
		{"mínimo por constante", "if len([]rune(motivo)) < minimo {\n _ = 1\n}"},
		{"mensagem por pedaços", `m := "Informe o motivo, " + "com pelo menos 10 caracteres."`},
	}
	for _, c := range casos {
		src := "package p\nfunc f() {\n" + c.corpo + "\n}\n"
		if achados := achadosMotivo(Plantada(t, "x.go", src)); len(achados) != 0 {
			t.Errorf("%s: a guarda deveria deixar passar (limite documentado), achou %v", c.nome, achados)
		}
	}
}
