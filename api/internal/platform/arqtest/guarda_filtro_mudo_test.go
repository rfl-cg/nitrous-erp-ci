package arqtest

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// filtros-58: valor inválido num filtro nunca alarga o resultado. Esta guarda reprova as formas de **descartar em silêncio** um
// campo de filtro (variáveis `f`, `fl` e `filtro`, os nomes usados nos services):
//
//   - `if id, err := uuid.Parse(fl.X); err == nil {…}` sem `else` (idem br.DataISO*, strconv.Parse*/Atoi), num comando ou em dois;
//   - `if d := br.Digits(fl.X); d != "" {…}` sem `else` (idem br.Doc): o texto sem dígito tiraria o filtro;
//   - o resultado de AddIDs ou CondicoesPedido jogado fora;
//   - `db.IDFiltro(apperr.Fields{}, …)`: o erro vai para um mapa que ninguém confere.
//
// Para ler um filtro use db.IDFiltro, db.NumeroFiltro, db.OpcaoFiltro, br.PeriodoAceito/num.Data e Condicoes.Digitado. Quem já
// recusou o valor antes escreve o motivo em `//filtro:ok`.
func filtroMudo(f Fonte) []string {
	var achados []string
	anota := func(pos token.Pos, msg string) {
		if !Liberada(f, pos, "filtro:ok") {
			achados = append(achados, Achado(f, pos, msg))
		}
	}
	const usar = ": use db.IDFiltro/NumeroFiltro/OpcaoFiltro, br.PeriodoAceito ou Condicoes.Digitado, ou escreva `//filtro:ok motivo`"
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.IfStmt:
			if a, ok := x.Init.(*ast.AssignStmt); ok && x.Else == nil && leFiltro(a) && seguePorDarCerto(x.Cond, a) {
				anota(x.Pos(), "filtro ilegível descartado em silêncio"+usar)
			}
		case *ast.BlockStmt:
			for i := 1; i < len(x.List); i++ {
				a, ok := x.List[i-1].(*ast.AssignStmt)
				se, ehIf := x.List[i].(*ast.IfStmt)
				if ok && ehIf && se.Init == nil && se.Else == nil && leFiltro(a) && seguePorDarCerto(se.Cond, a) {
					anota(a.Pos(), "filtro ilegível descartado em silêncio"+usar)
				}
			}
		case *ast.ExprStmt:
			if c, ok := x.X.(*ast.CallExpr); ok {
				if nome := nomeChamado(c); nome == "AddIDs" || nome == "CondicoesPedido" {
					anota(x.Pos(), "o resultado de "+nome+" (os campos inválidos) foi jogado fora"+usar)
				}
			}
		case *ast.CallExpr:
			if len(x.Args) > 0 && slices.Contains([]string{"IDFiltro", "IDsFiltro", "NumeroFiltro", "OpcaoFiltro"}, nomeChamado(x)) {
				if _, descartavel := x.Args[0].(*ast.CompositeLit); descartavel {
					anota(x.Pos(), "o erro do filtro vai para um mapa que ninguém confere"+usar)
				}
			}
		}
		return true
	})
	return achados
}

// nomeChamado é o nome da função chamada, sem o pacote ou o receptor.
func nomeChamado(c *ast.CallExpr) string {
	switch fn := c.Fun.(type) {
	case *ast.Ident:
		return fn.Name
	case *ast.SelectorExpr:
		return fn.Sel.Name
	}
	return ""
}

// leitorDeFiltro são as funções que leem um texto e dizem se deu certo (err ou ok) ou o devolvem vazio (br.Digits, br.Doc).
var leitorDeFiltro = map[string][]string{
	"uuid":    {"Parse"},
	"br":      {"DataISO", "DataISOEm", "DataISOComErro", "Digits", "Doc"},
	"strconv": {"ParseInt", "ParseUint", "ParseFloat", "ParseBool", "Atoi"},
}

// leFiltro diz se a atribuição lê um campo de `f`, `fl` ou `filtro` por uma dessas funções (com ou sem strings.TrimSpace).
func leFiltro(a *ast.AssignStmt) bool {
	if len(a.Rhs) != 1 {
		return false
	}
	c, ok := a.Rhs[0].(*ast.CallExpr)
	if !ok || len(c.Args) == 0 {
		return false
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pacote, ok := sel.X.(*ast.Ident)
	if !ok || !slices.Contains(leitorDeFiltro[pacote.Name], sel.Sel.Name) {
		return false
	}
	arg := c.Args[0]
	if t, ok := arg.(*ast.CallExpr); ok && nomeChamado(t) == "TrimSpace" && len(t.Args) == 1 {
		arg = t.Args[0]
	}
	campo, ok := arg.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	base, ok := campo.X.(*ast.Ident)
	return ok && (base.Name == "f" || base.Name == "fl" || base.Name == "filtro")
}

// seguePorDarCerto diz se a condição só entra quando a leitura deu certo: `err == nil`, `ok` ou `texto != ""`, sozinho ou num `&&`.
func seguePorDarCerto(cond ast.Expr, a *ast.AssignStmt) bool {
	var nomes []string
	for _, e := range a.Lhs {
		if id, ok := e.(*ast.Ident); ok && id.Name != "_" {
			nomes = append(nomes, id.Name)
		}
	}
	switch c := cond.(type) {
	case *ast.Ident:
		return slices.Contains(nomes, c.Name)
	case *ast.BinaryExpr:
		if c.Op == token.LAND {
			return seguePorDarCerto(c.X, a) || seguePorDarCerto(c.Y, a)
		}
		id, ok := c.X.(*ast.Ident)
		if !ok || !slices.Contains(nomes, id.Name) {
			return false
		}
		switch y := c.Y.(type) {
		case *ast.Ident:
			return c.Op == token.EQL && y.Name == "nil"
		case *ast.BasicLit:
			return c.Op == token.NEQ && y.Value == `""`
		}
	}
	return false
}

func TestGuardaFiltroMudoReconheceOCasoPlantado(t *testing.T) {
	func_ := func(corpo string) string { return "package x\nfunc f() {\n" + corpo + "\n}\n" }
	casos := []struct {
		nome, corpo string
		achados     int
	}{
		{"id descartado", "if id, err := uuid.Parse(fl.ID); err == nil { usa(id) }", 1},
		{"data descartada", "if d, ok := br.DataISOEm(f.De, br.Fuso); ok { usa(d) }", 1},
		{"número com TrimSpace e outra condição", "if n, e := strconv.Atoi(strings.TrimSpace(filtro.N)); e == nil && n > 0 { usa(n) }", 1},
		{"em dois comandos", "id, err := uuid.Parse(fl.ID)\nif err == nil { usa(id) }", 1},
		{"texto sem dígito", `if d := br.Digits(f.Telefone); d != "" { usa(d) }`, 1},
		{"AddIDs jogado fora", "c.AddIDs(db.ColID{})", 1},
		{"CondicoesPedido jogado fora", "vendas.CondicoesPedido(fl, c.Add)", 1},
		{"mapa descartável", `db.IDFiltro(apperr.Fields{}, "id", fl.ID)`, 1},
		{"com else", "if id, err := uuid.Parse(fl.ID); err == nil { usa(id) } else { recusa() }", 0},
		{"recusa o erro", "id, err := uuid.Parse(fl.ID)\nif err != nil { return }\nusa(id)", 0},
		{"leitor comum", `if id, ok := db.IDFiltro(campos, "id", fl.ID); ok { usa(id) }`, 0},
		{"digitado", "if d := br.Digits(f.Telefone); c.Digitado(f.Telefone, d) { usa(d) }", 0},
		{"não é filtro", "if id, err := uuid.Parse(in.ID); err == nil { usa(id) }", 0},
		{"liberado com motivo", "//filtro:ok recusado antes\nif id, err := uuid.Parse(fl.ID); err == nil { usa(id) }", 0},
		{"liberado sem motivo", "//filtro:ok\nif id, err := uuid.Parse(fl.ID); err == nil { usa(id) }", 1},
	}
	for _, c := range casos {
		if got := filtroMudo(Plantada(t, "x.go", func_(c.corpo))); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

// TestArquiteturaNenhumFiltroDescartadoEmSilencio percorre api/internal (menos testes, arquivos `*fake*` e a própria platform/db).
func TestArquiteturaNenhumFiltroDescartadoEmSilencio(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, f := range Fontes(t, raiz, Opcoes{Comentarios: true}) {
		if strings.Contains(f.Rel, "fake") || strings.HasPrefix(f.Rel, "platform/db/") {
			continue
		}
		for _, a := range filtroMudo(f) {
			t.Error(a)
		}
	}
}
