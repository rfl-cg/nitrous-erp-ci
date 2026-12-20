package token

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// hashHexAMao devolve o SHA-256 em hexadecimal escrito à mão (cópia do token.HashHexDe, DUP-117 e DUP-125), sem
// `// token:ok motivo` na mesma linha ou na de cima. Na mesma função, vale para:
//   - hex.EncodeToString(h[…]) com `h := sha256.Sum256(…)` (com `:=`, `=` ou `var`);
//   - hex.EncodeToString(h.Sum(…)) com `h := sha256.New()` (ou direto em sha256.New().Sum(…));
//   - fmt.Sprintf("%x", x) com x sendo sha256.Sum256(…), h ou h[…] (de Sum256) ou h.Sum(…) (de sha256.New()).
//
// Outros algoritmos (o SHA-1 do QR Code da NFC-e) e outros formatos ("%X", "%s") não entram.
func hashHexAMao(src arqtest.Fonte) []ast.Node {
	shas := arqtest.NomesImport(src.Arquivo, "crypto/sha256", "sha256")
	hexs := arqtest.NomesImport(src.Arquivo, "encoding/hex", "hex")
	fmts := arqtest.NomesImport(src.Arquivo, "fmt", "fmt")
	if len(shas) == 0 || (len(hexs) == 0 && len(fmts) == 0) {
		return nil
	}
	chama := func(e ast.Expr, nome string) bool {
		call, ok := e.(*ast.CallExpr)
		return ok && arqtest.EhSeletorDe(call.Fun, shas, nome)
	}
	var achados []ast.Node
	for _, d := range src.Arquivo.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		somas := map[string]bool{} // variáveis desta função que receberam sha256.Sum256
		novos := map[string]bool{} // variáveis desta função que receberam sha256.New()
		marcar := func(nomes []ast.Expr, valores []ast.Expr) {
			if len(nomes) != len(valores) {
				return
			}
			for i, v := range valores {
				id, ok := nomes[i].(*ast.Ident)
				if !ok || id.Name == "_" {
					continue
				}
				if chama(v, "Sum256") {
					somas[id.Name] = true
				} else if chama(v, "New") {
					novos[id.Name] = true
				}
			}
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				marcar(n.Lhs, n.Rhs)
			case *ast.ValueSpec:
				nomes := make([]ast.Expr, len(n.Names))
				for i, id := range n.Names {
					nomes[i] = id
				}
				marcar(nomes, n.Values)
			}
			return true
		})
		if len(somas) == 0 && len(novos) == 0 && !temChamada(fn.Body, func(e ast.Expr) bool { return chama(e, "Sum256") || chama(e, "New") }) {
			continue
		}
		// resumo: o valor é o SHA-256 pronto (h[…] ou h.Sum(…) de variável conhecida, ou sha256.New().Sum(…)).
		resumo := func(e ast.Expr) bool {
			switch e := e.(type) {
			case *ast.SliceExpr:
				id, ok := e.X.(*ast.Ident)
				return ok && somas[id.Name]
			case *ast.CallExpr:
				sel, ok := e.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Sum" {
					return false
				}
				if id, ok := sel.X.(*ast.Ident); ok {
					return novos[id.Name]
				}
				return chama(sel.X, "New")
			}
			return false
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			achou := false
			switch {
			case len(call.Args) == 1 && arqtest.EhSeletorDe(call.Fun, hexs, "EncodeToString"):
				achou = resumo(call.Args[0])
			case len(call.Args) == 2 && arqtest.EhSeletorDe(call.Fun, fmts, "Sprintf"):
				if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING && lit.Value == `"%x"` {
					id, ehID := call.Args[1].(*ast.Ident)
					achou = resumo(call.Args[1]) || chama(call.Args[1], "Sum256") || (ehID && somas[id.Name])
				}
			}
			if achou && !arqtest.Liberada(src, call.Pos(), "token:ok") {
				achados = append(achados, call)
			}
			return true
		})
	}
	return achados
}

// temChamada diz se algum nó do bloco satisfaz o teste (as chamadas diretas, sem variável, entram na busca).
func temChamada(corpo ast.Node, ok func(ast.Expr) bool) bool {
	achou := false
	ast.Inspect(corpo, func(n ast.Node) bool {
		if e, eh := n.(ast.Expr); eh && ok(e) {
			achou = true
		}
		return !achou
	})
	return achou
}

// TestArquiteturaHashHexAMao: fora de platform/token, o SHA-256 em hexadecimal é token.HashHex (texto) ou
// token.HashHexDe (bytes), cortado com [:2n] quando o resumo é curto. Reprovam, na mesma função, `h := sha256.Sum256(x)` +
// `hex.EncodeToString(h[:])`, `h := sha256.New()` + `hex.EncodeToString(h.Sum(nil))` e `fmt.Sprintf("%x", …)` do resumo;
// a exceção é `// token:ok motivo` na mesma linha ou na de cima.
func TestArquiteturaHashHexAMao(t *testing.T) {
	raiz := filepath.Join("..", "..", "..") // api/
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Pastas: []string{"internal", "cmd"}, PularPrefixos: []string{"internal/platform/token/"}, Comentarios: true}) {
		for _, n := range hashHexAMao(src) {
			t.Error(arqtest.Achado(src, n.Pos(), "SHA-256 em hexadecimal escrito à mão; use token.HashHex(s) ou token.HashHexDe(b) (cortado: [:2n]) ou justifique com // token:ok motivo"))
		}
	}
}

// TestGuardaPegaHashHexAMao: a guarda acha a cópia (inteira, cortada, com apelido, com var e com atribuição dupla; em
// streaming com sha256.New(); e com fmt.Sprintf("%x")) e aceita a exceção justificada; o mesmo resumo em base64, a chave
// de mapa [32]byte, o hex de outra variável e o SHA-1 (QR Code da NFC-e) passam.
func TestGuardaPegaHashHexAMao(t *testing.T) {
	const cab = "package x\nimport (\n\t\"crypto/sha1\"\n\t\"crypto/sha256\"\n\t\"encoding/base64\"\n\t\"encoding/hex\"\n\t\"fmt\"\n)\nvar _ = sha1.Sum\nvar _ = fmt.Sprint\n"
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"inteiro", cab + "func f(b []byte) string {\n\th := sha256.Sum256(b)\n\treturn hex.EncodeToString(h[:])\n}\n", 1},
		{"cortado", cab + "func f(s string) string {\n\th := sha256.Sum256([]byte(s))\n\treturn \"a:\" + hex.EncodeToString(h[:8])\n}\n", 1},
		{"var", cab + "func f(b []byte) string {\n\tvar h = sha256.Sum256(b)\n\treturn hex.EncodeToString(h[:])\n}\n", 1},
		{"duplo", cab + "func f(a, b []byte) string {\n\tha, hb := sha256.Sum256(a), sha256.Sum256(b)\n\treturn hex.EncodeToString(ha[:]) + hex.EncodeToString(hb[:16])\n}\n", 2},
		{"em closure", cab + "func f(b []byte) func() string {\n\treturn func() string {\n\t\th := sha256.Sum256(b)\n\t\treturn hex.EncodeToString(h[:])\n\t}\n}\n", 1},
		{"apelidos", "package x\nimport (\n\ts \"crypto/sha256\"\n\th16 \"encoding/hex\"\n)\nfunc f(b []byte) string {\n\th := s.Sum256(b)\n\treturn h16.EncodeToString(h[:])\n}\n", 1},
		{"marcador sem motivo", cab + "func f(b []byte) string {\n\th := sha256.Sum256(b)\n\t// token:ok\n\treturn hex.EncodeToString(h[:])\n}\n", 1},
		{"justificado", cab + "func f(b []byte) string {\n\th := sha256.Sum256(b)\n\t// token:ok formato exigido pelo banco X\n\treturn hex.EncodeToString(h[:])\n}\n", 0},
		{"base64", cab + "func f(b []byte) string {\n\th := sha256.Sum256(b)\n\treturn base64.StdEncoding.EncodeToString(h[:])\n}\n", 0},
		{"outra variável", cab + "func f(b []byte) string {\n\t_ = sha256.Sum256(b)\n\treturn hex.EncodeToString(b[:])\n}\n", 0},
		{"outra função", cab + "func f(b []byte) [32]byte {\n\th := sha256.Sum256(b)\n\treturn h\n}\nfunc g(h []byte) string {\n\treturn hex.EncodeToString(h[:])\n}\n", 0},
		{"chave de mapa", "package x\nimport \"crypto/sha256\"\nvar m = map[[32]byte]int{}\nfunc f(s string) { m[sha256.Sum256([]byte(s))] = 1 }\n", 0},
		{"streaming", cab + "func f(a, b string) string {\n\th := sha256.New()\n\th.Write([]byte(a))\n\tfmt.Fprintf(h, \"|%s\", b)\n\treturn hex.EncodeToString(h.Sum(nil))\n}\n", 1},
		{"streaming com var", cab + "func f(a string) string {\n\tvar h = sha256.New()\n\th.Write([]byte(a))\n\treturn \"x:\" + hex.EncodeToString(h.Sum(nil))[:16]\n}\n", 1},
		{"streaming direto", cab + "func f() string {\n\treturn hex.EncodeToString(sha256.New().Sum([]byte(\"a\")))\n}\n", 1},
		{"streaming justificado", cab + "func f(a string) string {\n\th := sha256.New()\n\th.Write([]byte(a))\n\t// token:ok formato exigido pelo banco X\n\treturn hex.EncodeToString(h.Sum(nil))\n}\n", 0},
		{"streaming em base64", cab + "func f(a string) string {\n\th := sha256.New()\n\th.Write([]byte(a))\n\treturn base64.RawURLEncoding.EncodeToString(h.Sum(nil))\n}\n", 0},
		{"streaming devolvendo bytes", cab + "func f(a string) []byte {\n\th := sha256.New()\n\th.Write([]byte(a))\n\treturn h.Sum(nil)\n}\n", 0},
		{"Sprintf direto", cab + "func f(b []byte) string {\n\treturn fmt.Sprintf(\"%x\", sha256.Sum256(b))\n}\n", 1},
		{"Sprintf da fatia", cab + "func f(b []byte) string {\n\th := sha256.Sum256(b)\n\treturn fmt.Sprintf(\"%x\", h[:])\n}\n", 1},
		{"Sprintf da variável", cab + "func f(b []byte) string {\n\th := sha256.Sum256(b)\n\treturn fmt.Sprintf(\"%x\", h)\n}\n", 1},
		{"Sprintf do streaming", cab + "func f(b []byte) string {\n\th := sha256.New()\n\th.Write(b)\n\treturn fmt.Sprintf(\"%x\", h.Sum(nil))\n}\n", 1},
		{"Sprintf justificado", cab + "func f(b []byte) string {\n\t// token:ok formato exigido pelo banco X\n\treturn fmt.Sprintf(\"%x\", sha256.Sum256(b))\n}\n", 0},
		{"Sprintf maiúsculo", cab + "func f(b []byte) string {\n\treturn fmt.Sprintf(\"%X\", sha256.Sum256(b))\n}\n", 0},
		{"Sprintf de outro valor", cab + "func f(n int, b []byte) string {\n\t_ = sha256.Sum256(b)\n\treturn fmt.Sprintf(\"%x\", n)\n}\n", 0},
		{"SHA-1 do QR Code", cab + "func f(p string) string {\n\th := sha1.Sum([]byte(p))\n\treturn fmt.Sprintf(\"%x\", h)\n}\n", 0},
		{"SHA-1 em hex", cab + "func f(p string) string {\n\th := sha1.Sum([]byte(p))\n\treturn hex.EncodeToString(h[:])\n}\n", 0},
		{"a forma certa", "package x\nimport \"nitrous/api/internal/platform/token\"\nfunc f(b []byte) string { return token.HashHexDe(b)[:16] }\n", 0},
	}
	for _, c := range casos {
		src := arqtest.Plantada(t, strings.ReplaceAll(c.nome, " ", "_")+".go", c.src)
		if got := len(hashHexAMao(src)); got != c.achados {
			t.Errorf("%s: %d achados, esperava %d", c.nome, got, c.achados)
		}
	}
}
