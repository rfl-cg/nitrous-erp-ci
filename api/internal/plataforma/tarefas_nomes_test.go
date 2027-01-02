package plataforma_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/app"
	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
)

// rotulosDoCodigo lê o rótulo de toda rotina periódica: jobs.Rotina{Rotulo: …} e jobs.Iniciar(ctx, intervalo, rótulo, …).
// O rótulo precisa ser um texto literal; as rotinas de retenção saem do registro.
func rotulosDoCodigo(t *testing.T) []string {
	t.Helper()
	var rotulos []string
	fset := token.NewFileSet()
	doJobs := func(e ast.Expr, nome string) bool {
		s, ok := e.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		p, ok := s.X.(*ast.Ident)
		return ok && p.Name == "jobs" && s.Sel.Name == nome
	}
	for _, raiz := range []string{"..", "../../cmd"} {
		err := filepath.WalkDir(raiz, func(caminho string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(caminho, ".go") || strings.HasSuffix(caminho, "_test.go") {
				return err
			}
			if s := filepath.ToSlash(caminho); strings.Contains(s, "platform/jobs/") || strings.HasSuffix(s, "platform/retencao/retencao.go") {
				return nil
			}
			arquivo, err := parser.ParseFile(fset, caminho, nil, 0)
			if err != nil {
				return err
			}
			anotar := func(e ast.Expr) {
				if l, ok := e.(*ast.BasicLit); ok && l.Kind == token.STRING {
					if v, err := strconv.Unquote(l.Value); err == nil {
						rotulos = append(rotulos, v)
						return
					}
				}
				t.Errorf("%s: o rótulo da rotina precisa ser um texto literal, para a guarda conferir o nome", fset.Position(e.Pos()))
			}
			ast.Inspect(arquivo, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CompositeLit:
					if doJobs(x.Type, "Rotina") {
						for _, el := range x.Elts {
							if kv, ok := el.(*ast.KeyValueExpr); ok {
								if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Rotulo" {
									anotar(kv.Value)
								}
							}
						}
					}
				case *ast.CallExpr:
					if doJobs(x.Fun, "Iniciar") && len(x.Args) == 4 {
						anotar(x.Args[2])
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return rotulos
}

// ALE-71A: toda rotina cobrada tem nome próprio na tela e no alerta (regra 15): nada de rótulo técnico.
func TestGuardaTarefasTemNome(t *testing.T) {
	conferir := func(rotulo, slug string) {
		if n := plataforma.NomeDaTarefa(rotulo); n == "Rotina «"+rotulo+"»" || strings.HasSuffix(n, ": "+slug) {
			t.Errorf("rotina %q sem nome em nomesDasTarefas (hoje: %q)", rotulo, n)
		}
	}
	rotulos := rotulosDoCodigo(t)
	if len(rotulos) < 30 {
		t.Fatalf("a guarda achou só %d rotinas", len(rotulos))
	}
	for _, r := range rotulos {
		conferir(r, r)
	}
	cfg := config.Load()
	cfg.AuditExpurgoH, cfg.AcessoLogExpurgoH = 24, 24 // ligadas, para entrarem no registro
	d := &db.DB{}
	registro, err := app.New(cfg, d).Retencao(cfg, d)
	if err != nil {
		t.Fatal(err)
	}
	retencoes := registro.Rotinas()
	if len(retencoes) < 12 {
		t.Fatalf("a guarda achou só %d rotinas de retenção", len(retencoes))
	}
	for _, r := range retencoes {
		conferir("retencao: "+r.Nome, r.Nome)
	}
}
