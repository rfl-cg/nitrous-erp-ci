package token

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// pastasComRand são as que podem chamar crypto/rand.Read direto: o próprio pacote e a criptografia (nonce, sal, IV, TOTP).
var pastasComRand = []string{"platform/token", "platform/segredo", "platform/totp", "fiscal/pfx"}

// usosProibidos devolve as linhas, em src, que chamam crypto/rand.Read, rand.Int ou rand.Text (ou leem rand.Reader,
// como em io.ReadFull(rand.Reader, ...)) sem o comentário `//token:ok motivo` na mesma linha ou na de cima.
func usosProibidos(fset *token.FileSet, f *ast.File) []int {
	nomes := arqtest.NomesImport(f, "crypto/rand", "rand") // como o crypto/rand foi importado neste arquivo (pode ser mais de um nome)
	if len(nomes) == 0 {
		return nil
	}
	ok := map[int]bool{}
	for l := range arqtest.LinhasMarcadas(fset, f, "token:ok") {
		ok[l], ok[l+1] = true, true
	}
	proibido := map[string]bool{"Read": true, "Int": true, "Text": true, "Reader": true}
	var linhas []int
	ast.Inspect(f, func(n ast.Node) bool {
		sel, isSel := n.(*ast.SelectorExpr)
		if !isSel || !proibido[sel.Sel.Name] {
			return true
		}
		if arqtest.EhSeletorDe(sel, nomes, "") {
			if l := fset.Position(sel.Pos()).Line; !ok[l] {
				linhas = append(linhas, l)
			}
		}
		return true
	})
	return linhas
}

// TestArquiteturaSemRandSolto: todo sorteio de token, código ou nonce passa por este pacote (Bytes, URL, Hex, Codigo).
// Fora das pastas de criptografia, crypto/rand (Read, Int, Text, Reader) só com `//token:ok motivo` na mesma linha ou na de cima.
func TestArquiteturaSemRandSolto(t *testing.T) {
	raiz := filepath.Join("..", "..", "..") // api/
	var pular []string
	for _, ok := range pastasComRand {
		pular = append(pular, "internal/"+ok+"/")
	}
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Pastas: []string{"internal", "cmd"}, PularPrefixos: pular, Comentarios: true}) {
		for _, l := range usosProibidos(src.Fset, src.Arquivo) {
			t.Errorf("%s:%d: crypto/rand fora de platform/token; use token.Bytes/URL/Hex/Codigo ou justifique com //token:ok motivo", src.Rel, l)
		}
	}
}

// TestGuardaPegaRandInt: a guarda reprova rand.Int, rand.Read, rand.Text e rand.Reader (io.ReadFull) e aceita a exceção justificada.
func TestGuardaPegaRandInt(t *testing.T) {
	casos := []struct {
		nome, corpo string
		linhas      int
	}{
		{"int", "n, _ := rand.Int(rand.Reader, big.NewInt(10))", 2},
		{"read", "rand.Read(b)", 1},
		{"text", "_ = rand.Text()", 1},
		{"readfull", "io.ReadFull(rand.Reader, b)", 1},
		{"marcador sem motivo", "//token:ok \n\tn, _ := rand.Int(rand.Reader, big.NewInt(10))", 2},
		{"justificado", "//token:ok chave ECDSA\n\tn, _ := rand.Int(rand.Reader, big.NewInt(10))", 0},
	}
	for _, c := range casos {
		src := "package x\nimport \"crypto/rand\"\nfunc f() {\n\t" + c.corpo + "\n}\n"
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(usosProibidos(fset, f)); got != c.linhas {
			t.Errorf("%s: %d usos, esperava %d", c.nome, got, c.linhas)
		}
	}
	// sem importar crypto/rand (math/rand, por exemplo) a guarda não se aplica
	fset := token.NewFileSet()
	f, _ := parser.ParseFile(fset, "y.go", "package x\nimport \"math/rand\"\nvar _ = rand.Int()\n", parser.ParseComments)
	if len(usosProibidos(fset, f)) != 0 {
		t.Error("math/rand não é coberto")
	}
}

// compararSemResumo são os arquivos que podem chamar subtle.ConstantTimeCompare fora deste pacote. A lista está vazia desde
// DUP-123: comparar segredo recebido com o configurado é token.Igual, que compara os resumos e não deixa medir o tamanho.
var compararSemResumo = map[string]arqtest.Excecao{}

// comparacoesSoltas devolve as linhas, em f, que chamam subtle.ConstantTimeCompare (com o nome que o import der), e a
// linha de import com ponto (`import . "crypto/subtle"`): com ele a chamada sai sem o nome do pacote e a guarda não a vê.
func comparacoesSoltas(fset *token.FileSet, f *ast.File) []int {
	return append(arqtest.ChamadasDe(fset, f, "crypto/subtle", "subtle", "ConstantTimeCompare"), importsComPonto(fset, f, "crypto/subtle")...)
}

// hmacEqualSoltos: as chamadas a hmac.Equal e o import com ponto de crypto/hmac (mesmo motivo de comparacoesSoltas).
func hmacEqualSoltos(fset *token.FileSet, f *ast.File) []int {
	return append(arqtest.ChamadasDe(fset, f, "crypto/hmac", "hmac", "Equal"), importsComPonto(fset, f, "crypto/hmac")...)
}

// importsComPonto devolve a linha do import `. "caminho"` no arquivo (vazio se não há).
func importsComPonto(fset *token.FileSet, f *ast.File, caminho string) []int {
	if !arqtest.Importa(f, caminho) {
		return nil
	}
	var linhas []int
	for _, im := range f.Imports {
		if im.Name != nil && im.Name.Name == "." && strings.Trim(im.Path.Value, `"`) == caminho {
			linhas = append(linhas, fset.Position(im.Pos()).Line)
		}
	}
	return linhas
}

// TestArquiteturaComparacaoDeSegredo: subtle.ConstantTimeCompare só em platform/token (token.Igual) e nos arquivos de
// compararSemResumo, com a contagem exata. Comparar o texto direto sai na hora quando os tamanhos diferem e vaza o tamanho
// do segredo (era o caso do webhook do WhatsApp em atendente/webhook.go).
func TestArquiteturaComparacaoDeSegredo(t *testing.T) {
	raiz := filepath.Join("..", "..", "..") // api/
	achou := map[string]int{}
	linhas := map[string][]int{}
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Pastas: []string{"internal", "cmd"}, PularPrefixos: []string{"internal/platform/token/"}}) {
		if ls := comparacoesSoltas(src.Fset, src.Arquivo); len(ls) > 0 {
			achou[src.Rel], linhas[src.Rel] = len(ls), ls
		}
	}
	for _, rel := range arqtest.ConfereExcecoes(t, achou, compararSemResumo) {
		for _, l := range linhas[rel] {
			t.Errorf("%s:%d: subtle.ConstantTimeCompare fora de platform/token; compare segredo com token.Igual (o tamanho não vaza)", rel, l)
		}
	}
}

// hmacEqualExcecoes são os arquivos que chamam hmac.Equal, com a contagem exata e o motivo. Em todos, o que se compara é um
// MAC de tamanho fixo calculado aqui (SHA-256, 32 bytes, ou o hex dele); o tamanho esperado é público, então o tamanho do
// que veio não revela segredo. Arquivo novo com hmac.Equal entra nesta lista com motivo, ou usa outra forma.
var hmacEqualExcecoes = map[string]arqtest.Excecao{
	"internal/canais/conector/fake/fake.go":  {N: 1, Motivo: "MAC de tamanho fixo calculado aqui (Assinar do conector fake); o cabeçalho recebido só é comparado"},
	"internal/canais/shopify/avisos.go":      {N: 1, Motivo: "MAC de tamanho fixo calculado aqui (HMAC-SHA256 do ClientSecret em base64; 32 bytes conferidos antes)"},
	"internal/fiscal/pfx/mac.go":             {N: 1, Motivo: "MAC de tamanho fixo calculado aqui (doMac, digest do próprio PFX)"},
	"internal/platform/segredo/assinador.go": {N: 2, Motivo: "MAC de tamanho fixo calculado aqui (mac da chave nova e da antiga, mesma saída)"},
	"internal/platform/segredo/hmac.go":      {N: 1, Motivo: "MAC de tamanho fixo calculado aqui (HMACHexIgual: HMAC das partes, 32 bytes; é a conferência dos serviços que usam o helper)"},
	"internal/webhooks/entrega.go":           {N: 1, Motivo: "MAC de tamanho fixo calculado aqui (HMAC-SHA256 em hex do Assinar)"},
}

// TestArquiteturaHMACEqual: hmac.Equal só nos arquivos de hmacEqualExcecoes, com a contagem exata. A guarda de
// ConstantTimeCompare não via isto (DUP-123): hmac.Equal chama a mesma comparação por baixo.
func TestArquiteturaHMACEqual(t *testing.T) {
	raiz := filepath.Join("..", "..", "..") // api/
	achou := map[string]int{}
	linhas := map[string][]int{}
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Pastas: []string{"internal", "cmd"}, PularPrefixos: []string{"internal/platform/token/"}}) {
		if ls := hmacEqualSoltos(src.Fset, src.Arquivo); len(ls) > 0 {
			achou[src.Rel], linhas[src.Rel] = len(ls), ls
		}
	}
	for _, rel := range arqtest.ConfereExcecoes(t, achou, hmacEqualExcecoes) {
		for _, l := range linhas[rel] {
			t.Errorf("%s:%d: hmac.Equal sem exceção justificada; compare com token.Igual ou liste o arquivo com motivo", rel, l)
		}
	}
}

// TestGuardaPegaComparacaoSolta: a guarda acha a comparação com o nome padrão e com outro nome no import, e ignora o
// arquivo sem crypto/subtle.
func TestGuardaPegaComparacaoSolta(t *testing.T) {
	casos := []struct {
		nome, src string
		linhas    []int
	}{
		{"padrão", "package x\nimport \"crypto/subtle\"\nfunc f(a, b string) bool {\n\treturn subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1\n}\n", []int{4}},
		{"apelido", "package x\nimport ct \"crypto/subtle\"\nvar _ = ct.ConstantTimeCompare(nil, nil)\nvar _ = ct.ConstantTimeCompare(nil, nil)\n", []int{3, 4}},
		{"import com ponto", "package x\nimport . \"crypto/subtle\"\nvar _ = ConstantTimeCompare(nil, nil)\n", []int{2}},
		{"outro pacote", "package x\nimport \"example.com/subtle\"\nvar _ = subtle.ConstantTimeCompare(nil, nil)\n", nil},
		{"token.Igual", "package x\nimport \"nitrous/api/internal/platform/token\"\nvar _ = token.Igual(\"a\", \"b\")\n", nil},
	}
	for _, c := range casos {
		f := arqtest.Plantada(t, c.nome+".go", c.src)
		if got := comparacoesSoltas(f.Fset, f.Arquivo); !slices.Equal(got, c.linhas) {
			t.Errorf("%s: linhas %v, esperava %v", c.nome, got, c.linhas)
		}
	}
}

// TestGuardaPegaHMACEqual (DUP-123): a guarda acha hmac.Equal com o nome padrão e com apelido de import, ignora subtle e
// outro pacote, e aceita o arquivo que tem exceção com a contagem exata e o motivo.
func TestGuardaPegaHMACEqual(t *testing.T) {
	casos := []struct {
		nome, src string
		linhas    []int
	}{
		{"padrão", "package x\nimport \"crypto/hmac\"\nfunc f(a, b []byte) bool {\n\treturn hmac.Equal(a, b)\n}\n", []int{4}},
		{"apelido", "package x\nimport h \"crypto/hmac\"\nvar _ = h.Equal(nil, nil)\nvar _ = h.Equal(nil, nil)\n", []int{3, 4}},
		{"subtle não é hmac", "package x\nimport \"crypto/subtle\"\nvar _ = subtle.ConstantTimeCompare(nil, nil)\n", nil},
		{"import com ponto", "package x\nimport . \"crypto/hmac\"\nvar _ = Equal(nil, nil)\n", []int{2}},
		{"outro pacote", "package x\nimport \"example.com/hmac\"\nvar _ = hmac.Equal(nil, nil)\n", nil},
		{"import com ponto", "package x\nimport . \"crypto/hmac\"\nvar _ = Equal(nil, nil)\n", []int{2}},
	}
	for _, c := range casos {
		f := arqtest.Plantada(t, c.nome+".go", c.src)
		if got := hmacEqualSoltos(f.Fset, f.Arquivo); !slices.Equal(got, c.linhas) {
			t.Errorf("%s: linhas %v, esperava %v", c.nome, got, c.linhas)
		}
	}
	// exceção justificada e contada libera; arquivo sem exceção vira achado
	if fora := arqtest.ConfereExcecoes(t, map[string]int{"x/a.go": 1}, map[string]arqtest.Excecao{"x/a.go": {N: 1, Motivo: "MAC de tamanho fixo"}}); len(fora) != 0 {
		t.Errorf("exceção justificada reprovada: %v", fora)
	}
	if fora := arqtest.ConfereExcecoes(t, map[string]int{"x/b.go": 1}, map[string]arqtest.Excecao{}); !slices.Equal(fora, []string{"x/b.go"}) {
		t.Errorf("arquivo sem exceção deveria ser achado, veio %v", fora)
	}
}
