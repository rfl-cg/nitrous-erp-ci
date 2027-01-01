package db

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// Casos plantados (QUAL-25): as duas guardas de arquitetura de platform/db (LIKE sem escape e paginação à mão) vêem o defeito num
// fonte escrito aqui, deixam passar a exceção justificada e não acusam o que só se parece (texto em comentário, chamada escapada,
// variável com nome parecido).

func TestGuardaLikePlantada(t *testing.T) {
	const cabeca = "package x\n\nfunc f(a, b string) {\n"
	const pe = "}\n"
	casos := []struct {
		nome, corpo string
		usos        int // quantas ocorrências montam LIKE sem escapar (o cru conta nas duas pontas)
	}{
		{"\"%\" + texto cru", "\tadd(\"x ILIKE ?\", \"%\"+a+\"%\")", 2},
		{"texto cru + \"%\"", "\tadd(\"x LIKE ?\", a+\".%\")", 1},
		{"'%' || $1 no SQL", "\tq := `x ILIKE '%' || $1 || '%'`", 1},
		{"escapado ao lado do cru", "\tadd(\"x ILIKE ? OR y ILIKE ?\", \"%\"+db.EscaparLike(a)+\"%\", \"%\"+b+\"%\")", 2},
		{"db.EscaparLike", "\tadd(\"x ILIKE ?\", \"%\"+db.EscaparLike(a)+\"%\")", 0},
		{"db.Contem", "\tadd(\"x ILIKE ?\", busca.Contem(a))", 0},
		{"EscaparLike + sufixo", "\tadd(\"x LIKE ?\", db.EscaparLike(a)+\".%\")", 0},
		{"+ \"%\" sem LIKE na linha", "\tx := qtd + \"%\"", 0},
		{"comentário de linha", "\t// add(\"x ILIKE ?\", \"%\"+a+\"%\")", 0},
		{"comentário no fim da linha", "\tadd(\"x\", 1) // era \"%\"+a+\"%\"", 0},
		{"comentário de bloco", "\t/* x LIKE ? \"%\"+a */", 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := arqtest.Plantada(t, "x.go", cabeca+c.corpo+"\n"+pe)
			erros, _ := achadosLike([]arqtest.Fonte{f}, nil)
			if (len(erros) == 1) != (c.usos > 0) || len(erros) > 1 {
				t.Fatalf("erros = %v, queria %d uso(s)", erros, c.usos)
			}
			if c.usos == 0 {
				return
			}
			// o mesmo trecho com a exceção da contagem exata e o motivo passa; contagem errada, ou sem motivo, não
			liberado := map[string]likeLiberado{"x.go": {c.usos, "prefixo de chave interna, não é texto digitado"}}
			if erros, _ := achadosLike([]arqtest.Fonte{f}, liberado); len(erros) != 0 {
				t.Errorf("exceção com contagem exata e motivo não liberou: %v", erros)
			}
			if erros, _ := achadosLike([]arqtest.Fonte{f}, map[string]likeLiberado{"x.go": {c.usos + 1, "motivo"}}); len(erros) != 1 {
				t.Errorf("exceção com contagem a mais deveria reprovar: %v", erros)
			}
			if erros, _ := achadosLike([]arqtest.Fonte{f}, map[string]likeLiberado{"x.go": {c.usos, " "}}); len(erros) != 1 {
				t.Errorf("exceção sem motivo deveria reprovar: %v", erros)
			}
		})
	}
	// exceção que ninguém mais usa também reprova (a lista só pode diminuir)
	f := arqtest.Plantada(t, "limpo.go", "package x\n\nfunc f() {}\n")
	if erros, _ := achadosLike([]arqtest.Fonte{f}, map[string]likeLiberado{"limpo.go": {1, "motivo"}}); len(erros) != 1 || !strings.Contains(erros[0], "exceção sem uso") {
		t.Errorf("exceção sem uso deveria reprovar: %v", erros)
	}
}

func TestGuardaPaginacaoAMaoPlantada(t *testing.T) {
	casos := []struct {
		nome, corpo string
		acha        int
	}{
		{"OFFSET %d", "func f() { q := fmt.Sprintf(`x LIMIT %d OFFSET %d`, a, b) }", 1},
		{"OFFSET $n", "func f() { tx.Query(ctx, `x LIMIT $3 OFFSET $4`, a) }", 1},
		{"OFFSET concatenado", "func f() { q := x + ` LIMIT ` + a + ` OFFSET ` + strconv.Itoa(b) }", 1},
		{"(page-1)*per", "func f() { args = append(args, per, (page-1)*per) }", 1},
		{"(f.Page-1)*PerPage", "func f() { off := (f.Page-1)*f.PerPage }", 1},
		{"(pagina - 1) * porPagina", "func f() { off := (pagina - 1) * porPagina }", 1},
		{"marcador com motivo na mesma linha", "func f() { off := (page-1)*per //janela:ok fatia em memória\n}", 0},
		{"marcador com motivo em SQL cru", "var q = `x LIMIT %s OFFSET %d -- janela:ok motor de relatórios`", 0},
		{"marcador com motivo na linha de cima", "// janela:ok lote de manutenção\nvar q = `x OFFSET $3`", 0},
		{"marcador sem motivo não vale", "func f() { off := (page-1)*per //janela:ok\n}", 1},
		{"marcador longe não vale", "//janela:ok motivo\nvar x = 1\nvar q = `x OFFSET $3`", 1},
		{"db.Janela", "func f() { rows, err := tx.Query(ctx, q+j.SQL()) }", 0},
		{"variável parecida (pageSize-1)", "func f() { n := (pageSize-1)*per }", 0},
		{"offset só na palavra", "var offsetX = 1", 0},
		{"texto em comentário", "// usa OFFSET $2 e (page-1)*per\nfunc f() {}", 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := arqtest.Plantada(t, "x.go", "package x\n\n"+c.corpo+"\n")
			if got := janelaAchadosEm(f); len(got) != c.acha {
				t.Errorf("achou %v, queria %d", got, c.acha)
			}
		})
	}
}
