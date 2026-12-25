package arq

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

const (
	iamImport       = "nitrous/api/internal/iam"
	senhaHashFalso  = "senha-que-ninguem-tem"
	prefixoIam      = "internal/iam/"
	motivoHashFalso = "o hash falso do login é iam.HashFalso() (SEG-26); não escreva outra cópia nem calcule HashSenha de texto fixo"
)

// hashFalsoFora devolve, num arquivo de fora de `iam`, os usos que repetem o hash falso do login (SEG-26): o literal da senha
// do hash falso e qualquer HashSenha(ctx, "texto") com texto fixo. Hash de senha de verdade vem de variável, nunca de literal.
func hashFalsoFora(src arqtest.Fonte) []token.Pos {
	var achados []token.Pos
	nomesIam := arqtest.NomesImport(src.Arquivo, iamImport, "iam")
	ast.Inspect(src.Arquivo, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BasicLit:
			if n.Kind == token.STRING && strings.Contains(n.Value, senhaHashFalso) {
				achados = append(achados, n.Pos())
			}
		case *ast.CallExpr:
			if !arqtest.EhSeletorDe(n.Fun, nomesIam, "HashSenha") || len(n.Args) < 2 {
				return true
			}
			if lit, ok := n.Args[1].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				achados = append(achados, n.Pos())
			}
		}
		return true
	})
	return achados
}

// TestArquiteturaHashFalsoUnico: fora de `iam`, ninguém escreve a senha do hash falso nem chama iam.HashSenha com texto fixo.
func TestArquiteturaHashFalsoUnico(t *testing.T) {
	raiz := filepath.Join("..", "..", "..") // api/
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Pastas: []string{"internal", "cmd"}, PularPrefixos: []string{prefixoIam}}) {
		for _, p := range hashFalsoFora(src) {
			t.Error(arqtest.Achado(src, p, motivoHashFalso))
		}
	}
}

// TestGuardaPegaHashFalsoCopiado: a guarda acha a terceira cópia (o literal, com apelido do import, em variável ou em chamada) e
// deixa passar iam.HashFalso() e o hash de uma senha que vem de variável.
func TestGuardaPegaHashFalsoCopiado(t *testing.T) {
	casos := []struct {
		nome, src string
		quer      int
	}{
		{"literal", `package x
var h, _ = "senha-que-ninguem-tem", 1
`, 1},
		{"chamada com literal", `package x
import ("context"; "nitrous/api/internal/iam")
func f() { iam.HashSenha(context.Background(), "qualquer-texto") }
`, 1},
		{"apelido do import", `package x
import ("context"; auth "nitrous/api/internal/iam")
func f() { auth.HashSenha(context.Background(), "outro") }
`, 1},
		{"copia completa", `package x
import ("context"; "nitrous/api/internal/iam")
func f() string { h, _ := iam.HashSenha(context.Background(), "senha-que-ninguem-tem"); return h }
`, 2},
		{"usa o compartilhado", `package x
import "nitrous/api/internal/iam"
func f() string { return iam.HashFalso() }
`, 0},
		{"senha de variável", `package x
import ("context"; "nitrous/api/internal/iam")
func f(senha string) { iam.HashSenha(context.Background(), senha) }
`, 0},
		{"outro pacote com HashSenha", `package x
import "outro/pacote"
func f() { pacote.HashSenha(nil, "texto") }
`, 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := len(hashFalsoFora(arqtest.Plantada(t, "x.go", c.src))); got != c.quer {
				t.Errorf("achados = %d, quer %d", got, c.quer)
			}
		})
	}
}
