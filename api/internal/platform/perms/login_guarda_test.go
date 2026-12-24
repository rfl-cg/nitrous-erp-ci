package perms

import (
	"go/ast"
	"path/filepath"
	"strconv"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// semLoginAMao devolve a posição de cada `apperr.Unauthorized("Faça login para continuar.")` de f que não está liberada por
// `//login:ok motivo`: a resposta de «sem principal» é perms.Principal (DUP-136), e o middleware (platform/httpapi) é o outro dono.
func semLoginAMao(f arqtest.Fonte) []string {
	var achados []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || len(c.Args) != 1 {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Unauthorized" {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "apperr" {
			return true
		}
		lit, ok := c.Args[0].(*ast.BasicLit)
		if !ok {
			return true
		}
		if s, err := strconv.Unquote(lit.Value); err != nil || s != "Faça login para continuar." {
			return true
		}
		if !arqtest.Liberada(f, c.Pos(), "login:ok") {
			achados = append(achados, arqtest.Achado(f, c.Pos(), "use perms.Principal(ctx) (ou Dono/PrincipalUsuario) em vez de repetir o 401"))
		}
		return true
	})
	return achados
}

func TestGuardaSemLoginAMaoReconheceOCasoPlantado(t *testing.T) {
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"repetido à mão", "package x\nfunc f() error {\n\treturn apperr.Unauthorized(\"Faça login para continuar.\")\n}\n", 1},
		{"outro texto", "package x\nfunc f() error {\n\treturn apperr.Unauthorized(\"Sessão expirada.\")\n}\n", 0},
		{"liberado com motivo", "package x\nfunc f() error {\n\t//login:ok o link público não tem principal\n\treturn apperr.Unauthorized(\"Faça login para continuar.\")\n}\n", 0},
		{"liberado sem motivo", "package x\nfunc f() error {\n\t//login:ok\n\treturn apperr.Unauthorized(\"Faça login para continuar.\")\n}\n", 1},
		{"só em comentário ou texto", "package x\n// apperr.Unauthorized(\"Faça login para continuar.\")\nvar s = `apperr.Unauthorized(\"Faça login para continuar.\")`\n", 0},
	}
	for _, c := range casos {
		if got := semLoginAMao(arqtest.Plantada(t, "x.go", c.src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

// TestArquiteturaSemLoginAMao reprova o 401 «Faça login para continuar.» escrito fora de platform/perms e platform/httpapi (teto zero).
func TestArquiteturaSemLoginAMao(t *testing.T) {
	raiz := filepath.Join("..", "..")
	var achados []string
	for _, f := range arqtest.Fontes(t, raiz, arqtest.Opcoes{
		Comentarios:   true,
		PularPrefixos: []string{"platform/perms/", "platform/httpapi/"},
	}) {
		achados = append(achados, semLoginAMao(f)...)
	}
	for _, a := range achados {
		t.Error(a)
	}
}
