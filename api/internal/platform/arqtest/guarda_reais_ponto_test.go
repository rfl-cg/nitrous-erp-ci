package arqtest

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// valorComPonto diz se e é um valor decimal formatado com ponto: `num.S2(x)`, `s2(x)` (os apelidos locais de num.S2),
// `x.StringFixed(2)` ou `x.String()`. É o que escreve «90.00» em vez de «90,00».
func valorComPonto(e ast.Expr) bool {
	c, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f.Name == "s2" || f.Name == "S2"
	case *ast.SelectorExpr:
		return f.Sel.Name == "S2" || f.Sel.Name == "StringFixed" || f.Sel.Name == "String"
	}
	return false
}

// textoDe devolve o valor do literal de texto e, ou "", false.
func textoDe(e ast.Expr) (string, bool) {
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(l.Value)
	return s, err == nil
}

// verbosAposReais devolve, para cada verbo de formato de fmt (na ordem dos argumentos), se ele vem logo depois de «R$ » ou «R$».
// `%%` não consome argumento; `%[n]` e `%*` não aparecem nos textos do produto (a guarda os trata como um verbo comum).
func verbosAposReais(fmtTxt string) []bool {
	var out []bool
	for i := 0; i < len(fmtTxt); i++ {
		if fmtTxt[i] != '%' {
			continue
		}
		j := i + 1
		for j < len(fmtTxt) && strings.IndexByte("+-# 0123456789.", fmtTxt[j]) >= 0 {
			j++
		}
		if j >= len(fmtTxt) {
			break
		}
		if fmtTxt[j] == '%' {
			i = j
			continue
		}
		pre := fmtTxt[:i]
		out = append(out, strings.HasSuffix(pre, "R$ ") || strings.HasSuffix(pre, "R$"))
		i = j
	}
	return out
}

// operandosDeSoma achata `a + b + c` (só texto) nos seus operandos.
func operandosDeSoma(e ast.Expr) []ast.Expr {
	if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.ADD {
		return append(operandosDeSoma(b.X), operandosDeSoma(b.Y)...)
	}
	if p, ok := e.(*ast.ParenExpr); ok {
		return operandosDeSoma(p.X)
	}
	return []ast.Expr{e}
}

// reaisComPonto devolve «arquivo:linha: msg» para cada valor em reais escrito com ponto («R$ 90.00») em f e não liberado por
// `//reais:ok motivo` (DUP-250). Reprova:
//   - `Sprintf`/`v.add`/`f.Add`… com um literal de formato em que um verbo vem depois de «R$ » e o argumento daquele verbo é
//     `num.S2(x)`, `s2(x)`, `x.StringFixed(n)` ou `x.String()`;
//   - a soma de texto `"… R$ " + num.S2(x)` (ou `s2`, `StringFixed`, `String`).
//
// Quem escreve um valor para a pessoa usa `br.Reais` (ou `br.ReaisSinalAntes`, com o sinal antes do símbolo), ou `br.Moeda` quando
// o «R$» já está no texto e o valor vem como texto. A exceção legítima é o texto que máquina lê de volta (arquivo de banco, API
// de terceiro, CSV de importação): lá o ponto é exigido, e `//reais:ok motivo` na linha ou na de cima diz por quê.
func reaisComPonto(f Fonte) []string {
	var achados []string
	achar := func(pos token.Pos, como string) {
		if !Liberada(f, pos, "reais:ok") {
			achados = append(achados, Achado(f, pos, "valor em reais com ponto ("+como+"): use br.Reais, br.ReaisSinalAntes ou br.Moeda (DUP-250), ou escreva `//reais:ok motivo`"))
		}
	}
	somas := map[*ast.BinaryExpr]bool{} // as somas de dentro de uma soma maior já foram vistas pela de fora
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			for i, a := range n.Args {
				txt, ok := textoDe(a)
				if !ok || !strings.Contains(txt, "R$") {
					continue
				}
				for k, depoisDeReais := range verbosAposReais(txt) {
					if depoisDeReais && i+1+k < len(n.Args) && valorComPonto(n.Args[i+1+k]) {
						achar(n.Args[i+1+k].Pos(), "«R$ %s» com num.S2/StringFixed")
					}
				}
				break
			}
		case *ast.BinaryExpr:
			if n.Op != token.ADD || somas[n] {
				return true
			}
			ast.Inspect(n, func(m ast.Node) bool {
				if b, ok := m.(*ast.BinaryExpr); ok && b != n && b.Op == token.ADD {
					somas[b] = true
				}
				return true
			})
			ops := operandosDeSoma(n)
			for i := 0; i+1 < len(ops); i++ {
				if txt, ok := textoDe(ops[i]); ok && (strings.HasSuffix(txt, "R$ ") || strings.HasSuffix(txt, "R$")) && valorComPonto(ops[i+1]) {
					achar(ops[i+1].Pos(), "«R$ » + num.S2/StringFixed")
				}
			}
		}
		return true
	})
	for _, p := range SemMotivo(f.Fset, f.Arquivo, "reais:ok") {
		achados = append(achados, Achado(f, p, "`//reais:ok` sem motivo (DUP-250)"))
	}
	return achados
}

func TestGuardaDosReaisComPontoReconheceOCasoPlantado(t *testing.T) {
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"Sprintf com num.S2", "package x\nvar s = fmt.Sprintf(\"valor de R$ %s\", num.S2(v))\n", 1},
		{"Sprintf com s2 local", "package x\nvar s = fmt.Sprintf(\"valor de R$ %s\", s2(v))\n", 1},
		{"Sprintf com StringFixed", "package x\nvar s = fmt.Sprintf(\"R$ %s\", v.StringFixed(2))\n", 1},
		{"Sprintf com String", "package x\nvar s = fmt.Sprintf(\"R$ %s\", v.String())\n", 1},
		{"dois valores, os dois com ponto", "package x\nvar s = fmt.Sprintf(\"somam R$ %s e o total é R$ %s\", num.S2(a), num.S2(b))\n", 2},
		{"o argumento certo: o percentual com S2 passa", "package x\nvar s = fmt.Sprintf(\"R$ %s com desconto de %s%%\", br.Moeda(a), num.S2(p))\n", 0},
		{"o valor com S2 depois do percentual reprova", "package x\nvar s = fmt.Sprintf(\"%s%% e R$ %s\", br.Moeda(p), num.S2(a))\n", 1},
		{"%% não consome argumento", "package x\nvar s = fmt.Sprintf(\"%d%% e R$ %s\", n, num.S2(a))\n", 1},
		{"formato que não é o primeiro argumento (v.add)", "package x\nfunc f() { v.add(\"A nota passa de R$ %s\", num.S2(a)) }\n", 1},
		{"br.Reais passa", "package x\nvar s = fmt.Sprintf(\"valor de %s\", br.Reais(v))\n", 0},
		{"br.Moeda depois de R$ passa", "package x\nvar s = fmt.Sprintf(\"valor de R$ %s\", br.Moeda(v))\n", 0},
		{"texto já formatado passa", "package x\nvar s = fmt.Sprintf(\"valor de R$ %s\", moedaCentavos(v))\n", 0},
		{"S2 fora de R$ passa", "package x\nvar s = fmt.Sprintf(\"margem de %s%%\", num.S2(m))\n", 0},
		{"soma de texto com num.S2", "package x\nvar s = \"Total R$ \" + num.S2(v)\n", 1},
		{"soma de texto no meio", "package x\nvar s = a + \" · R$ \" + num.S2(v) + \" cada\"\n", 1},
		{"soma sem espaço depois de R$", "package x\nvar s = \"R$\" + num.S2(v)\n", 1},
		{"soma com br.Moeda passa", "package x\nvar s = \"R$ \" + br.Moeda(v)\n", 0},
		{"soma com br.Reais passa", "package x\nvar s = \"Total \" + br.Reais(v)\n", 0},
		{"soma com o literal depois passa", "package x\nvar s = num.S2(v) + \" em R$\"\n", 0},
		{"só em comentário", "package x\n// fmt.Sprintf(\"R$ %s\", num.S2(v))\nvar s = 1\n", 0},
		{"liberado (linha de cima)", "package x\nfunc f() string {\n\t//reais:ok arquivo do banco lê com ponto\n\treturn fmt.Sprintf(\"R$ %s\", num.S2(v))\n}\n", 0},
		{"liberado (mesma linha)", "package x\nvar s = \"R$ \" + num.S2(v) //reais:ok CSV de importação\n", 0},
		{"liberado sem motivo reprova", "package x\nfunc f() string {\n\t//reais:ok\n\treturn \"R$ \" + num.S2(v)\n}\n", 2},
	}
	for _, c := range casos {
		if got := reaisComPonto(Plantada(t, "x.go", c.src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

// TestNinguemEscreveReaisComPonto percorre api/internal (menos testes e a própria platform/br, dona do formato) e reprova o valor
// em reais escrito com ponto («R$ 90.00») num texto que a pessoa lê (DUP-250). O resto do produto escreve «R$ 90,00». Sem teto.
//
// Limites: só enxerga `num.S2`/`s2`/`StringFixed`/`String` como argumento direto do verbo (ou da soma) depois de «R$ »; um valor
// guardado antes numa variável de texto, ou um campo que já veio com ponto (`r.Total`), passa e depende de revisão.
func TestNinguemEscreveReaisComPonto(t *testing.T) {
	for _, f := range Fontes(t, "../..", Opcoes{Comentarios: true, PularPrefixos: []string{"platform/br/"}}) {
		for _, m := range reaisComPonto(f) {
			t.Error(m)
		}
	}
}
