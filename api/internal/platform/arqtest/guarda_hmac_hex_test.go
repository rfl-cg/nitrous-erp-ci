package arqtest

import (
	"go/ast"
	"path/filepath"
	"testing"
)

// hmacSha256Novo devolve «arquivo:linha: msg» para cada `hmac.New(sha256.New, …)` de f (DUP-257). O HMAC-SHA256 em hexadecimal
// estava escrito à mão em nove lugares (cada um com o seu hmac.New, Write e hex.EncodeToString); agora é segredo.HMACHex (e
// segredo.HMACHexIgual para conferir em tempo constante). Os de base64 e bytes crus usam segredo.HMAC (DUP-259): hoje o único
// hmac.New(sha256.New, …) é o dele.
func hmacSha256Novo(f Fonte) []string {
	hmacNome := NomeDoImport(f.Arquivo, "crypto/hmac")
	shaNome := NomeDoImport(f.Arquivo, "crypto/sha256")
	if hmacNome == "" || shaNome == "" {
		return nil
	}
	var achados []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || len(c.Args) < 1 {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "New" {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); !ok || id.Name != hmacNome {
			return true
		}
		arg, ok := c.Args[0].(*ast.SelectorExpr)
		if !ok || arg.Sel.Name != "New" {
			return true
		}
		if id, ok := arg.X.(*ast.Ident); ok && id.Name == shaNome {
			achados = append(achados, Achado(f, c.Pos(), "hmac.New(sha256.New, …) à mão: use segredo.HMAC (bytes), segredo.HMACHex (hexadecimal) ou segredo.HMACHexIgual (conferência) (DUP-257, DUP-259)"))
		}
		return true
	})
	return achados
}

// hmacSha256Teto é o teto por arquivo dos hmac.New(sha256.New, …): só o helper.
var hmacSha256Teto = map[string]Excecao{
	"platform/segredo/hmac.go": {N: 1, Motivo: "é o helper: HMAC"},
}

// TestHMACHexSoNoHelper percorre api/internal (sem testes: eles calculam o valor por conta própria, para não errarem junto com o código).
func TestHMACHexSoNoHelper(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	achou := map[string]int{}
	msgs := map[string][]string{}
	for _, f := range Fontes(t, raiz, Opcoes{}) {
		for _, a := range hmacSha256Novo(f) {
			achou[f.Rel]++
			msgs[f.Rel] = append(msgs[f.Rel], a)
		}
	}
	for _, rel := range ConfereExcecoes(t, achou, hmacSha256Teto) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
}

func TestGuardaDoHMACHexReconhece(t *testing.T) {
	const imp = "package x\nimport (\n\t\"crypto/hmac\"\n\t\"crypto/sha256\"\n)\n"
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"hmac.New com sha256", imp + "func f(k []byte) { _ = hmac.New(sha256.New, k) }\n", 1},
		{"duas chamadas", imp + "func f(k []byte) { _ = hmac.New(sha256.New, k); _ = hmac.New(sha256.New, k) }\n", 2},
		{"com apelido", "package x\nimport (\n\th \"crypto/hmac\"\n\ts \"crypto/sha256\"\n)\nfunc f(k []byte) { _ = h.New(s.New, k) }\n", 1},
		{"outro hash passa", "package x\nimport (\n\t\"crypto/hmac\"\n\t\"crypto/sha1\"\n)\nfunc f(k []byte) { _ = hmac.New(sha1.New, k) }\n", 0},
		{"hash variável passa", "package x\nimport \"crypto/hmac\"\nfunc f(k []byte, h func() hash.Hash) { _ = hmac.New(h, k) }\n", 0},
		{"hmac.Equal passa", imp + "func f(a, b []byte) bool { _ = sha256.Size; return hmac.Equal(a, b) }\n", 0},
		{"só em comentário", imp + "// hmac.New(sha256.New, k)\nvar _ = sha256.Size\n", 0},
	}
	for _, c := range casos {
		if got := hmacSha256Novo(Plantada(t, "x.go", c.src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}
