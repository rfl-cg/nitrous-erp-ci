package jobs

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// As guardas de arquitetura leem o código por go/ast (não por regex de linha): pegam chamadas em várias linhas, ignoram `//` dentro de
// texto e comentários, e olham o que está dentro de cada função passada a jobs.Go. A exceção rara se justifica com o comentário
// `//jobs:ok motivo` na mesma linha ou na linha de cima do achado.

// ajudantesComContexto são os jobs.X cujo primeiro argumento é o contexto que carrega o observ: com Background()/TODO() o pânico ou a
// falha de fundo só vira log e não chega ao Sentry.
var ajudantesComContexto = map[string]bool{"Go": true, "Proteger": true, "Iniciar": true, "Rodada": true, "Rodar": true, "PorEmpresa": true}

// achadosDeArquitetura devolve "arquivo:linha: mensagem" para cada violação das regras no fonte de um arquivo.
func achadosDeArquitetura(fonte arqtest.Fonte) []string {
	f := fonte.Arquivo
	var achados []string
	achar := func(pos token.Pos, msg string) {
		if !arqtest.Liberada(fonte, pos, "//jobs:ok ") {
			achados = append(achados, arqtest.Achado(fonte, pos, msg))
		}
	}
	naRotina := map[ast.Node]bool{} // MonitorIntervalo escrito dentro de um jobs.Rotina{…}: o uso certo
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CompositeLit:
			if arqtest.EhSeletor(x.Type, "jobs", "Rotina") {
				ast.Inspect(x, func(m ast.Node) bool {
					if c, ok := m.(*ast.CallExpr); ok && arqtest.EhSeletor(c.Fun, "observ", "MonitorIntervalo") {
						naRotina[c] = true
					}
					return true
				})
			}
		case *ast.GoStmt:
			achar(x.Pos(), "goroutine sem proteção contra pânico: use jobs.Go(ctx, rotulo, fn) (ou justifique com //jobs:ok motivo)")
		case *ast.CallExpr:
			if (arqtest.EhSeletor(x.Fun, "time", "NewTicker") || arqtest.EhSeletor(x.Fun, "time", "Tick")) && !strings.HasPrefix(fonte.Rel, "internal/platform/jobs/") {
				achar(x.Pos(), "ticker escrito à mão: o laço periódico é único, use jobs.Periodica(ctx, jobs.Rotina{…}, rodada) (ou justifique com //jobs:ok motivo)")
				return true
			}
			if arqtest.EhSeletor(x.Fun, "observ", "MonitorIntervalo") {
				if naRotina[x] {
					return true
				}
				achar(x.Pos(), "monitor de intervalo fora de jobs.Periodica: o laço (jobs.Go + atraso + time.After + jobs.Rodar) é único, use jobs.Periodica(ctx, jobs.Rotina{…}, rodada) (ou justifique com //jobs:ok motivo)")
				return true
			}
			if !arqtest.EhSeletor(x.Fun, "jobs", "") || len(x.Args) == 0 {
				return true
			}
			nomeFn := x.Fun.(*ast.SelectorExpr).Sel.Name
			if !ajudantesComContexto[nomeFn] {
				return true
			}
			if raizDoContexto(x.Args[0]) {
				achar(x.Args[0].Pos(), "jobs."+nomeFn+" com context.Background()/TODO() perde o observ (o pânico não chega ao Sentry): passe context.WithoutCancel(ctx) (ou justifique com //jobs:ok motivo)")
			}
			if nomeFn != "Go" {
				return true
			}
			for _, a := range x.Args {
				lit, ok := a.(*ast.FuncLit)
				if !ok {
					continue
				}
				ast.Inspect(lit.Body, func(m ast.Node) bool {
					c, ok := m.(*ast.CallExpr)
					if !ok || len(c.Args) == 0 {
						return true
					}
					for _, derivado := range []string{"WithTimeout", "WithCancel", "WithDeadline", "WithTimeoutCause", "WithCancelCause", "WithDeadlineCause"} {
						if arqtest.EhSeletor(c.Fun, "context", derivado) && raizDoContexto(c.Args[0]) {
							achar(c.Pos(), "context."+derivado+"(context.Background()/TODO()) dentro de jobs.Go joga fora o observ e o tenant: parta de context.WithoutCancel(ctx) (ou justifique com //jobs:ok motivo)")
						}
					}
					return true
				})
			}
		}
		return true
	})
	return achados
}

// raizDoContexto diz se e é context.Background() ou context.TODO().
func raizDoContexto(e ast.Expr) bool {
	c, ok := e.(*ast.CallExpr)
	return ok && (arqtest.EhSeletor(c.Fun, "context", "Background") || arqtest.EhSeletor(c.Fun, "context", "TODO"))
}

func achadosDoProduto(t *testing.T) []string {
	t.Helper()
	raiz := filepath.Join("..", "..", "..") // api/
	var out []string
	for _, fonte := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Pastas: []string{"internal", "cmd"}, Comentarios: true}) {
		out = append(out, achadosDeArquitetura(fonte)...)
	}
	return out
}

// TestArquiteturaDeFundo: toda goroutine de fundo do produto nasce em jobs.Go (ou jobs.Periodica/jobs.Iniciar), que contém o pânico (um `go` solto sem
// recover derruba a API inteira, com todas as empresas); jobs.Go e seus irmãos recebem o contexto do pedido (context.WithoutCancel(ctx)
// se o trabalho sobrevive à resposta), nunca context.Background()/TODO(); e, dentro da função de um jobs.Go, nenhum prazo nasce de
// context.Background()/TODO() (ROB-05, ROB-07); e nenhum laço periódico com monitor do Sentry é escrito à mão: só jobs.Periodica (DUP-53;
// e nenhum time.NewTicker/time.Tick fora de platform/jobs (DUP-61; exceções com //jobs:ok: marketing/fila.go e platform/eventos/despachante.go).
func TestArquiteturaDeFundo(t *testing.T) {
	for _, a := range achadosDoProduto(t) {
		t.Error(a)
	}
}

func TestArquiteturaGuardaReconhece(t *testing.T) {
	casos := []struct {
		nome, corpo string
		quer        int
	}{
		{"go nu", "func f() { go func() {}() }", 1},
		{"go de método", "func f() { go s.executar(ctx) }", 1},
		{"go liberado", "func f() {\n\t//jobs:ok motivo\n\tgo g()\n}", 0},
		{"go com marcador sem motivo", "func f() {\n\t//jobs:ok\n\tgo g()\n}", 1},
		{"go com marcador só com espaços", "func f() {\n\t//jobs:ok   \n\tgo g()\n}", 1},
		{"go com // em texto antes", "func f() { x := \"a//b\"; go g(x) }", 1},
		{"go só em comentário", "func f() {\n\t// go func() {}()\n}", 0},
		{"jobs.Go com Background", "func f() { jobs.Go(context.Background(), \"x\", func() {}) }", 1},
		{"jobs.Go com TODO", "func f() { jobs.Go( context.TODO(), \"x\", fn) }", 1},
		{"jobs.Go em várias linhas", "func f() {\n\tjobs.Go(\n\t\tcontext.Background(),\n\t\t\"x\", fn)\n}", 1},
		{"jobs.Go com // em texto antes", "func f() { _ = \"//\"; jobs.Go(context.Background(), \"x\", fn) }", 1},
		{"jobs.Go liberado", "func f() {\n\t//jobs:ok motivo\n\tjobs.Go(context.Background(), \"x\", fn)\n}", 0},
		{"jobs.Proteger", "func f() { defer jobs.Proteger(context.Background(), \"x\", nil) }", 1},
		{"jobs.Rodada", "func f() { _ = jobs.Rodada(context.Background(), \"x\", fn) }", 1},
		{"jobs.Go correto", "func f() { jobs.Go(ctx, \"x\", fn); jobs.Go(context.WithoutCancel(ctx), \"x\", fn) }", 0},
		{"Seguro não leva contexto", "func f() { jobs.Seguro(\"x\", fn) }", 0},
		{"outro pacote com o mesmo nome", "func f() { Go(context.Background(), \"x\", fn) }", 0},
		{"WithTimeout de Background dentro de jobs.Go", "func f() { jobs.Go(ctx, \"x\", func() {\n\tbg, c := context.WithTimeout(context.Background(), time.Second)\n\t_, _ = bg, c\n}) }", 1},
		{"WithCancel de TODO dentro de jobs.Go", "func f() { jobs.Go(ctx, \"x\", func() { _, _ = context.WithCancel(context.TODO()) }) }", 1},
		{"WithDeadline dentro de jobs.Go", "func f() { jobs.Go(ctx, \"x\", func() { _, _ = context.WithDeadline(context.Background(), t) }) }", 1},
		{"WithTimeout liberado dentro de jobs.Go", "func f() { jobs.Go(ctx, \"x\", func() {\n\t//jobs:ok motivo\n\t_, _ = context.WithTimeout(context.Background(), time.Second)\n}) }", 0},
		{"WithTimeout de WithoutCancel dentro de jobs.Go", "func f() { jobs.Go(ctx, \"x\", func() { _, _ = context.WithTimeout(context.WithoutCancel(ctx), time.Second) }) }", 0},
		{"monitor de intervalo solto", "func f() { m := observ.MonitorIntervalo(\"x\", time.Minute, 1, 2); _ = m }", 1},
		{"monitor de intervalo na Rotina", "func f() { jobs.Periodica(ctx, jobs.Rotina{Monitor: observ.MonitorIntervalo(\"x\", time.Minute, 1, 2)}, fn) }", 0},
		{"laço escrito à mão com monitor de intervalo", "func f() { jobs.Go(ctx, \"x\", func() {\n\tm := observ.MonitorIntervalo(\"x\", time.Minute, 1, 2)\n\tfor { <-time.After(time.Second); _ = jobs.Rodar(ctx, \"x\", m, fn) }\n}) }", 1},
		{"monitor de intervalo liberado", "func f() {\n\t//jobs:ok motivo\n\tm := observ.MonitorIntervalo(\"x\", time.Minute, 1, 2)\n\t_ = m\n}", 0},
		{"ticker nu", "func f() { t := time.NewTicker(time.Minute); defer t.Stop() }", 1},
		{"time.Tick nu", "func f() { _ = time.Tick(time.Minute) }", 1},
		{"ticker liberado", "func f() {\n\t//jobs:ok motivo\n\tt := time.NewTicker(time.Minute)\n\t_ = t\n}", 0},
		{"WithTimeout de Background fora de jobs.Go", "func f() { _, _ = context.WithTimeout(context.Background(), time.Second) }", 0},
	}
	for _, c := range casos {
		if got := achadosDeArquitetura(arqtest.Plantada(t, "x.go", "package x\n"+c.corpo)); len(got) != c.quer {
			t.Errorf("%s: esperava %d achado(s), vieram %v", c.nome, c.quer, got)
		}
	}
	// o ticker dentro de platform/jobs é o próprio laço único: não é achado
	fonte := arqtest.Plantada(t, "x.go", "package x\nfunc f() { t := time.NewTicker(time.Minute); _ = t }")
	fonte.Rel = "internal/platform/jobs/x.go"
	if got := achadosDeArquitetura(fonte); len(got) != 0 {
		t.Errorf("ticker em platform/jobs: esperava 0 achado(s), vieram %v", got)
	}
}
