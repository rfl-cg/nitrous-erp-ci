package arqtest

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"testing"
)

// corposLocais devolve a posição de cada tipo genérico que é só `struct{ Body T }`: o invólucro de saída que o
// httpapi já oferece como httpapi.Corpo[T] (DUP-252). Ele estava escrito 15 vezes (`body`, `corpo`, `respostaMarketing`), cada uma com o
// seu `ok`. O apelido `type corpo[T any] = struct{ Body T }` (contabilidade, fiscal/pacote) não é alvo: o Huma dá ao corpo anônimo o nome
// da operação (`Contador-…Request`), e trocá-lo por httpapi.Corpo renomearia esses esquemas no OpenAPI. Quem precisa de cabeçalho ou status junto escreve outro tipo, com mais campos (httpapi.ListaOut, portal.publicoBody), e não é alvo.
func corposLocais(f Fonte) []token.Pos {
	var achados []token.Pos
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok || ts.Assign.IsValid() || ts.TypeParams == nil || len(ts.TypeParams.List) != 1 || len(ts.TypeParams.List[0].Names) != 1 {
			return true
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok || len(st.Fields.List) != 1 || len(st.Fields.List[0].Names) != 1 || st.Fields.List[0].Names[0].Name != "Body" {
			return true
		}
		if t, ok := st.Fields.List[0].Type.(*ast.Ident); ok && t.Name == ts.TypeParams.List[0].Names[0].Name {
			achados = append(achados, ts.Pos())
		}
		return true
	})
	return achados
}

func TestGuardaCorpoUnicoReconheceOCasoPlantado(t *testing.T) {
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"body local", "package x\ntype body[T any] struct{ Body T }\n", 1},
		{"com outro nome", "package x\ntype respostaMarketing[T any] struct{ Body T }\n", 1},
		{"apelido (contabilidade) não é alvo", "package x\ntype corpo[T any] = struct{ Body T }\n", 0},
		{"dentro de função", "package x\nfunc f() {\n\ttype corpo[T any] struct{ Body T }\n}\n", 1},
		{"com outro nome do parâmetro", "package x\ntype c[V any] struct{ Body V }\n", 1},
		{"com cabeçalho junto não é alvo", "package x\ntype publicoBody[T any] struct {\n\tCache string `header:\"Cache-Control\"`\n\tBody  T\n}\n", 0},
		{"corpo fixo (sem parâmetro) não é alvo", "package x\ntype saida struct{ Body Lista }\n", 0},
		{"Body de outro tipo não é alvo", "package x\ntype c[T any] struct{ Body []T }\n", 0},
		{"campo com outro nome", "package x\ntype c[T any] struct{ Dados T }\n", 0},
	}
	for _, c := range casos {
		if n := len(corposLocais(Plantada(t, "x.go", c.src))); n != c.achados {
			t.Errorf("%s: achou %d, queria %d", c.nome, n, c.achados)
		}
	}
}

// TestGuardaCorpoUnico percorre api/internal (fora dos testes e do próprio httpapi, onde Corpo mora). Teto zero, sem exceção:
// use httpapi.Corpo[T] e httpapi.Ok(ctx, v, err).
func TestGuardaCorpoUnico(t *testing.T) {
	raiz := filepath.Join("..", "..")
	for _, f := range Fontes(t, raiz, Opcoes{PularPrefixos: []string{"platform/httpapi/"}}) {
		for _, p := range corposLocais(f) {
			t.Error(Achado(f, p, "invólucro `struct{ Body T }` local: use httpapi.Corpo[T] e httpapi.Ok(ctx, v, err) (DUP-252)"))
		}
	}
}
