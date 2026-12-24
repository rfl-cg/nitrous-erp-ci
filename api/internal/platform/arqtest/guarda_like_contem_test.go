package arqtest

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"
)

// TestNinguemMontaOContemAMao reprova `"%" + db.EscaparLike(v) + "%"` (e `busca.EscaparLike`) fora de platform/db e platform/busca
// (DUP-165): o padrão «contém» tem dono, `db.Contem(v)` (= `busca.Contem`). Quem repete a conta fica para trás se um dia o «contém»
// mudar (normalizar acento, por exemplo). Outros padrões não entram: `EscaparLike(v)+"%"` (começa com), `EscaparLike(v)+".%"` etc.
// Verdade diferente, se um dia existir: `//like:ok motivo` na linha da conta ou na de cima.
//
// Limites (TestGuardaDoContemDeixaPassarOsLimites prova cada um):
//   - o pedaço escapado guardado numa variável antes (`e := db.EscaparLike(v); "%"+e+"%"`): só a chamada na própria conta é vista;
//   - `"%" + x + "%"` com x qualquer: o escape é assunto da guarda SEG-12 (platform/db), não desta;
//   - `fmt.Sprintf("%%%s%%", db.EscaparLike(v))`: a guarda só olha a soma de strings;
//   - concatenação com `strings.Join` ou `+=`: idem.
func TestNinguemMontaOContemAMao(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	var achados []string
	for _, f := range Fontes(t, raiz, Opcoes{PularPrefixos: []string{"platform/db/", "platform/busca/"}, Comentarios: true}) {
		achados = append(achados, achadosContemAMao(f)...)
	}
	for _, a := range achados {
		t.Error(a)
	}
}

const marcadorLike = "//like:ok"

// achadosContemAMao devolve «arquivo:linha: msg» para cada soma «%» + …EscaparLike(…) + «%» sem `//like:ok motivo`, e para cada
// `//like:ok` sem motivo.
func achadosContemAMao(f Fonte) []string {
	var out []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		b, ok := n.(*ast.BinaryExpr)
		if !ok || b.Op != token.ADD {
			return true
		}
		if ehContemAMao(b) && !Liberada(f, b.Pos(), marcadorLike) {
			out = append(out, Achado(f, b.Pos(), "monta o «contém» à mão (\"%\"+EscaparLike(v)+\"%\"): use db.Contem(v) (DUP-165) ou marque //like:ok motivo"))
		}
		return true
	})
	for _, p := range SemMotivo(f.Fset, f.Arquivo, marcadorLike) {
		out = append(out, Achado(f, p, "`//like:ok` sem motivo"))
	}
	return out
}

// ehContemAMao diz se b é exatamente a soma «%» + X.EscaparLike(…) + «%»: soma de três operandos (o aninhamento `("%"+x)+"%"`
// que o Go faz), sem mais nada ao redor: uma soma maior (`"a"+"%"+x+"%"+"b"`) não casa (limite documentado).
func ehContemAMao(b *ast.BinaryExpr) bool {
	esq, ok := ast.Unparen(b.X).(*ast.BinaryExpr)
	if !ok || esq.Op != token.ADD {
		return false
	}
	return ehPorcento(esq.X) && ehEscaparLike(esq.Y) && ehPorcento(b.Y)
}

func ehPorcento(e ast.Expr) bool {
	l, ok := ast.Unparen(e).(*ast.BasicLit)
	if !ok || l.Kind != token.STRING {
		return false
	}
	s, err := strconv.Unquote(l.Value)
	return err == nil && s == "%"
}

func ehEscaparLike(e ast.Expr) bool {
	c, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	switch fn := c.Fun.(type) {
	case *ast.SelectorExpr:
		return fn.Sel.Name == "EscaparLike"
	case *ast.Ident:
		return fn.Name == "EscaparLike"
	}
	return false
}

// TestGuardaDoContemPegaCasos prova que a guarda funciona: a conta à mão é reprovada (com db., busca. ou sem pacote, com espaços,
// em var ou em argumento); db.Contem, outros padrões e a exceção com motivo passam; a exceção sem motivo reprova.
func TestGuardaDoContemPegaCasos(t *testing.T) {
	casos := []struct {
		nome, corpo string
		quer        int
	}{
		{"db.EscaparLike no argumento", `add("x ILIKE ?", "%"+db.EscaparLike(v)+"%")`, 1},
		{"busca.EscaparLike", `add("x ILIKE ?", "%"+busca.EscaparLike(v)+"%")`, 1},
		{"com espaços e em var", `like := "%" + db.EscaparLike(q) + "%"`, 1},
		{"sem pacote (dentro de platform/busca copiado)", `like := "%" + EscaparLike(q) + "%"`, 1},
		{"chamada aninhada", `add("x", "%"+db.EscaparLike(strings.TrimSpace(v))+"%")`, 1},
		{"duas contas na mesma chamada", `add("x", "%"+db.EscaparLike(a)+"%", "%"+db.EscaparLike(b)+"%")`, 2},
		{"entre parênteses", `like := ("%" + db.EscaparLike(q)) + "%"`, 1},
		{"db.Contem passa", `add("x ILIKE ?", db.Contem(v))`, 0},
		{"começa com passa", `add("x ILIKE ?", db.EscaparLike(v)+"%")`, 0},
		{"termina com passa", `add("x ILIKE ?", "%"+db.EscaparLike(v))`, 0},
		{"depois do ponto passa", `add("x LIKE ?", db.EscaparLike(v)+".%")`, 0},
		{"texto cru fica com a guarda do SEG-12", `add("x ILIKE ?", "%"+v+"%")`, 0},
		{"outra função passa", `add("x ILIKE ?", "%"+outro.Escapa(v)+"%")`, 0},
		{"exceção com motivo na mesma linha", `add("x", "%"+db.EscaparLike(v)+"%") //like:ok o motivo`, 0},
		{"exceção com motivo na linha de cima", "//like:ok o motivo\nadd(\"x\", \"%\"+db.EscaparLike(v)+\"%\")", 0},
		{"exceção sem motivo reprova nos dois", "//like:ok\nadd(\"x\", \"%\"+db.EscaparLike(v)+\"%\")", 2},
		{"o texto na string não é conta", `add("\"%\"+db.EscaparLike(v)+\"%\"")`, 0},
		{"o texto no comentário não é conta", `// "%"+db.EscaparLike(v)+"%"` + "\n_ = 1", 0},
	}
	for _, c := range casos {
		src := "package p\nfunc f() {\n" + c.corpo + "\n}\n"
		if achados := achadosContemAMao(Plantada(t, "x.go", src)); len(achados) != c.quer {
			t.Errorf("%s: achados = %d, queria %d (%v)", c.nome, len(achados), c.quer, achados)
		}
	}
}

// TestGuardaDoContemDeixaPassarOsLimites documenta, com casos executáveis, o que a guarda não cobre (ver os limites no comentário
// de TestNinguemMontaOContemAMao). Se um caso passar a dar achado, a guarda melhorou e o comentário e este teste mudam juntos.
func TestGuardaDoContemDeixaPassarOsLimites(t *testing.T) {
	casos := []struct{ nome, corpo string }{
		{"escape guardado numa variável", "e := db.EscaparLike(v)\nadd(\"x\", \"%\"+e+\"%\")"},
		{"Sprintf", `add("x", fmt.Sprintf("%%%s%%", db.EscaparLike(v)))`},
		{"concatenação com +=", "p := \"%\"\np += db.EscaparLike(v)\np += \"%\""},
		{"soma maior que a conta", `add("x", "a"+"%"+db.EscaparLike(v)+"%"+"b")`},
	}
	for _, c := range casos {
		src := "package p\nfunc f() {\n" + c.corpo + "\n}\n"
		if achados := achadosContemAMao(Plantada(t, "x.go", src)); len(achados) != 0 {
			t.Errorf("%s: a guarda deveria deixar passar (limite documentado), achou %v", c.nome, achados)
		}
	}
}
