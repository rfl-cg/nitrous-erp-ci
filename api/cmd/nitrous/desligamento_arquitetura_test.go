package main

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// iniciadoresDeRotina devolve os nomes das funções e métodos exportados `Iniciar*` que devolvem `<-chan struct{}` (o canal que fecha
// quando a rotina de fundo termina), declarados nas fontes dadas.
func iniciadoresDeRotina(fontes []arqtest.Fonte) map[string]bool {
	nomes := map[string]bool{}
	for _, fonte := range fontes {
		for _, decl := range fonte.Arquivo.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !fn.Name.IsExported() || !strings.HasPrefix(fn.Name.Name, "Iniciar") || fn.Type.Results == nil {
				continue
			}
			res := fn.Type.Results.List
			if len(res) != 1 || len(res[0].Names) > 1 {
				continue
			}
			if ch, ok := res[0].Type.(*ast.ChanType); ok && ch.Dir == ast.RECV {
				if st, ok := ch.Value.(*ast.StructType); ok && len(st.Fields.List) == 0 {
					nomes[fn.Name.Name] = true
				}
			}
		}
	}
	return nomes
}

// achadosDoDesligamento devolve um achado para cada chamada a um iniciador de rotina que não é o segundo argumento direto de um
// `….Adicionar(nome, …)` (o jobs.Grupo que o desligamento espera), e quantas estão no grupo.
func achadosDoDesligamento(fonte arqtest.Fonte, iniciadores map[string]bool) (achados []string, noGrupo int) {
	noAdicionar := map[ast.Node]bool{}
	ast.Inspect(fonte.Arquivo, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Adicionar" && len(c.Args) == 2 {
				noAdicionar[c.Args[1]] = true
			}
		}
		return true
	})
	ast.Inspect(fonte.Arquivo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		var nome string
		var pos token.Pos
		switch f := c.Fun.(type) {
		case *ast.SelectorExpr:
			nome, pos = f.Sel.Name, f.Sel.Pos()
		case *ast.Ident:
			nome, pos = f.Name, f.Pos()
		}
		if !iniciadores[nome] {
			return true
		}
		if noAdicionar[c] {
			noGrupo++
			return true
		}
		achados = append(achados, arqtest.Achado(fonte, pos, nome+"(…) fora do grupo do desligamento: escreva grupo.Adicionar(\"nome\", …"+nome+"(…)) para o desligamento esperar a rotina e nomeá-la se passar do prazo (ROB-26)"))
		return true
	})
	return achados, noGrupo
}

// TestArquiteturaDesligamentoEsperaAsRotinas (ROB-26): toda rotina de fundo ligada pelo servidor (um `Iniciar*` exportado que devolve
// `<-chan struct{}`) entra no jobs.Grupo que o desligamento espera. Uma rotina nova fora do grupo não seria esperada nem nomeada
// no log quando o prazo acaba.
func TestArquiteturaDesligamentoEsperaAsRotinas(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/
	iniciadores := iniciadoresDeRotina(arqtest.Fontes(t, raiz, arqtest.Opcoes{Pastas: []string{"internal"}}))
	if len(iniciadores) == 0 {
		t.Fatal("nenhum Iniciar*() <-chan struct{} achado em internal/: a guarda não está lendo o código")
	}
	total := 0
	for _, fonte := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Pastas: []string{"cmd/nitrous"}}) {
		achados, noGrupo := achadosDoDesligamento(fonte, iniciadores)
		for _, a := range achados {
			t.Error(a)
		}
		total += noGrupo
	}
	if total == 0 {
		t.Error("nenhuma rotina no grupo do desligamento em cmd/nitrous: a guarda não está achando grupo.Adicionar")
	}
}

func TestArquiteturaDesligamentoGuardaReconhece(t *testing.T) {
	decl := arqtest.Plantada(t, "decl.go", `package x
func (s *S) Iniciar(ctx context.Context) <-chan struct{} { return nil }
func IniciarExpurgo(ctx context.Context, d *db.DB) <-chan struct{} { return nil }
func IniciarOutra() error { return nil }
func IniciarCanal() chan struct{} { return nil }
func IniciarDois() (<-chan struct{}, error) { return nil, nil }
func iniciarPrivada() <-chan struct{} { return nil }
func Parar() <-chan struct{} { return nil }
`)
	iniciadores := iniciadoresDeRotina([]arqtest.Fonte{decl})
	var nomes []string
	for n := range iniciadores {
		nomes = append(nomes, n)
	}
	slices.Sort(nomes)
	if !slices.Equal(nomes, []string{"Iniciar", "IniciarExpurgo"}) {
		t.Fatalf("iniciadores: esperava [Iniciar IniciarExpurgo], vieram %v", nomes)
	}
	casos := []struct {
		nome, corpo    string
		achados, grupo int
	}{
		{"no grupo", "func f() { grupo.Adicionar(\"a\", a.Avisos.Iniciar(ctx)); grupo.Adicionar(\"b\", audit.IniciarExpurgo(ctx, d)) }", 0, 2},
		{"plantado fora do grupo", "func f() { grupo.Adicionar(\"a\", a.Avisos.Iniciar(ctx))\n\tnovaEncerrada := a.Nova.Iniciar(ctx)\n\t_ = novaEncerrada }", 1, 1},
		{"descartado", "func f() { _ = audit.IniciarExpurgo(ctx, d) }", 1, 0},
		{"chamada solta", "func f() { a.Avisos.Iniciar(ctx) }", 1, 0},
		{"embrulhado dentro do Adicionar", "func f() { grupo.Adicionar(\"a\", embrulha(a.Avisos.Iniciar(ctx))) }", 1, 0},
		{"outro nome", "func f() { a.Fiscal.PararLotesCom(ctx); a.X.IniciarOutra() }", 0, 0},
	}
	for _, c := range casos {
		achados, grupo := achadosDoDesligamento(arqtest.Plantada(t, "main.go", "package main\n"+c.corpo), iniciadores)
		if len(achados) != c.achados || grupo != c.grupo {
			t.Errorf("%s: esperava %d achado(s) e %d no grupo, vieram %v e %d", c.nome, c.achados, c.grupo, achados, grupo)
		}
	}
}
