package httpapi

import (
	"go/ast"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/arqtest"
)

// DUP-108: a operação que declara a resposta de arquivo binário vive só em OperacaoArquivo (este pacote). Quem monta a
// resposta na mão fora daqui (atribuição a X.Responses, a X.Responses[k] ou campo Responses: num literal) e declara um
// schema binário é cópia da função e reprova. QUAL-19: a leitura é por AST e vale para qualquer nome de variável.
const pacoteHuma = "github.com/danielgtaylor/huma/v2"

func TestOperacaoArquivoEUnicaNoPacote(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/httpapi/"}}) {
		for _, achado := range achadosRespostaNaMao(src) {
			t.Error(achado + ": monta a resposta de arquivo na mão; use httpapi.OperacaoArquivo")
		}
	}
}

// achadosRespostaNaMao devolve as linhas onde a resposta montada à mão declara um schema binário (Format: "binary"). Uma
// resposta que não é binária (ex.: text/calendar, text/html) passa, e o corpo de requisição binário também: só a resposta
// é olhada.
func achadosRespostaNaMao(f arqtest.Fonte) []string {
	if f.Arquivo == nil {
		return nil
	}
	if !arqtest.Importa(f.Arquivo, pacoteHuma) {
		return nil // sem o pacote do Huma (com qualquer nome, inclusive `.`) não há operação nem resposta a declarar
	}
	var out []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range x.Lhs {
				if i < len(x.Rhs) && ehResponsesAtribuido(lhs) && ehBinario(x.Rhs[i]) {
					out = append(out, arqtest.Achado(f, x.Pos(), "atribuição de resposta binária"))
				}
			}
		case *ast.CompositeLit:
			for _, e := range x.Elts {
				kv, ok := e.(*ast.KeyValueExpr)
				if ok && arqtest.EhIdent(kv.Key, "Responses") && ehBinario(kv.Value) {
					out = append(out, arqtest.Achado(f, kv.Pos(), "campo Responses binário num literal"))
				}
			}
		}
		return true
	})
	return out
}

// ehResponsesAtribuido diz se o alvo é X.Responses ou X.Responses[k].
func ehResponsesAtribuido(e ast.Expr) bool {
	if ix, ok := e.(*ast.IndexExpr); ok {
		e = ix.X
	}
	sel, ok := e.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Responses"
}

// ehBinario diz se alguma expressão dentro de e declara um schema com Format: "binary".
func ehBinario(e ast.Expr) bool {
	achou := false
	ast.Inspect(e, func(n ast.Node) bool {
		c, ok := n.(*ast.CompositeLit)
		if !ok || achou {
			return !achou
		}
		for _, el := range c.Elts {
			kv, ok := el.(*ast.KeyValueExpr)
			if !ok || !arqtest.EhIdent(kv.Key, "Format") {
				continue
			}
			if bl, ok := kv.Value.(*ast.BasicLit); ok {
				if s, err := strconv.Unquote(bl.Value); err == nil && s == "binary" {
					achou = true
				}
			}
		}
		return !achou
	})
	return achou
}

// O caso plantado: a guarda reconhece as formas da cópia (qualquer receptor, literal, índice, alias do import) quando a
// resposta é binária, e deixa passar o que não é a cópia da função.
func TestGuardaDeOperacaoArquivoPlantada(t *testing.T) {
	const binario = `map[string]*huma.Response{"200": {Content: map[string]*huma.MediaType{"application/pdf": {Schema: &huma.Schema{Type: "string", Format: "binary"}}}}}`
	const calendario = `map[string]*huma.Response{"200": {Content: map[string]*huma.MediaType{"text/calendar": {Schema: &huma.Schema{Type: "string"}}}}}`
	const imp = "import \"" + pacoteHuma + "\"\n"
	casos := map[string]struct {
		src    string
		achado int
	}{
		"o.Responses binário":           {"package x\n" + imp + "func f(o huma.Operation) huma.Operation {\n\to.Responses = " + binario + "\n\treturn o\n}\n", 1},
		"operacao.Responses binário":    {"package x\n" + imp + "func f(operacao huma.Operation) huma.Operation {\n\toperacao.Responses = " + binario + "\n\treturn operacao\n}\n", 1},
		"literal Responses binário":     {"package x\n" + imp + "func f() huma.Operation {\n\treturn huma.Operation{OperationID: \"x\", Responses: " + binario + "}\n}\n", 1},
		"op.Responses[\"200\"] binário": {"package x\n" + imp + "func f(op huma.Operation) {\n\top.Responses[\"200\"] = &huma.Response{Content: map[string]*huma.MediaType{\"application/pdf\": {Schema: &huma.Schema{Type: \"string\", Format: \"binary\"}}}}\n}\n", 1},
		"alias do import":               {"package x\nimport h \"" + pacoteHuma + "\"\nfunc f(o h.Operation) h.Operation {\n\to.Responses = map[string]*h.Response{\"200\": {Content: map[string]*h.MediaType{\"application/pdf\": {Schema: &h.Schema{Format: \"binary\"}}}}}\n\treturn o\n}\n", 1},
		"import com ponto":              {"package x\nimport . \"" + pacoteHuma + "\"\nfunc f(o Operation) Operation {\n\to.Responses = map[string]*Response{\"200\": {Content: map[string]*MediaType{\"application/pdf\": {Schema: &Schema{Format: \"binary\"}}}}}\n\treturn o\n}\n", 1},
		"atribuição text/calendar":      {"package x\n" + imp + "func f(op huma.Operation) {\n\top.Responses = " + calendario + "\n}\n", 0},
		"literal text/calendar":         {"package x\n" + imp + "func f() huma.Operation {\n\treturn huma.Operation{Responses: " + calendario + "}\n}\n", 0},
		"RequestBody binário":           {"package x\n" + imp + "func f() huma.Operation {\n\treturn huma.Operation{RequestBody: &huma.RequestBody{Content: map[string]*huma.MediaType{\"application/octet-stream\": {Schema: &huma.Schema{Type: \"string\", Format: \"binary\"}}}}}\n}\n", 0},
		"chamada certa":                 {"package x\n" + imp + "func f(api huma.API, op huma.Operation, f func()) {\n\thuma.Register(api, httpapi.OperacaoArquivo(op, \"application/pdf\", \"PDF\"), f)\n}\n", 0},
	}
	for nome, c := range casos {
		f := arqtest.Plantada(t, "x.go", c.src)
		if got := len(achadosRespostaNaMao(f)); got != c.achado {
			t.Errorf("%s: achados=%d, quer %d", nome, got, c.achado)
		}
	}
}

func TestOperacaoArquivoDeclaraBinario(t *testing.T) {
	op := OperacaoArquivo(huma.Operation{OperationID: "x"}, "application/zip", "Arquivo ZIP")
	r := op.Responses["200"]
	if r == nil || r.Description != "Arquivo ZIP" {
		t.Fatalf("resposta 200: %+v", r)
	}
	m := r.Content["application/zip"]
	if m == nil || m.Schema == nil || m.Schema.Type != "string" || m.Schema.Format != "binary" {
		t.Fatalf("mídia: %+v", m)
	}
	if len(r.Content) != 1 || len(op.Responses) != 1 {
		t.Fatalf("só o mime dado: %+v", op.Responses)
	}
	if op.OperationID != "x" {
		t.Fatal("a operação de entrada se perdeu")
	}
}
