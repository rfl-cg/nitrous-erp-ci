package texto

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// TestNinguemPoeReticenciasNaMao reprova o corte com «…» escrito à mão fora do texto.go (DUP-81): `string(r[:n]) + "…"`,
// `s[:n] + "…"` ou `string(r) + "…"`. Quem corta texto com reticências usa texto.Reticencias (no máximo n runas; para quem
// mostrava n runas e o «…», Reticencias(s, n+1)). As exceções ficam em reticenciasPermitidas, com motivo e contagem exata.
func TestNinguemPoeReticenciasNaMao(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	fontes := arqtest.Fontes(t, raiz, arqtest.Opcoes{})
	achou := map[string]int{}
	msgs := map[string][]string{}
	for _, a := range achadosReticencias(fontes) {
		achou[a.rel]++
		msgs[a.rel] = append(msgs[a.rel], a.msg)
	}
	for _, rel := range arqtest.ConfereExcecoes(t, achou, reticenciasPermitidas) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
}

// reticenciasPermitidas são os arquivos que montam o «…» à mão de propósito, com a contagem exata.
var reticenciasPermitidas = map[string]arqtest.Excecao{
	"platform/pix/pix.go": {N: 1, Motivo: "máscara da chave aleatória (ROB-31): começo, «…» e fim da chave; não é corte de texto"},
	"platform/planilha/pdf.go": {N: 2, Motivo: "corte pela largura impressa (milímetros na fonte do PDF), não por número de runas: " +
		"mede string(r)+\"…\" e devolve o que coube"},
}

// achadoReticencias é um achado da guarda: o arquivo e a mensagem.
type achadoReticencias struct{ rel, msg string }

// achadosReticencias acha `X + "…"` em que X é um corte (`s[:n]`, `s[a:b]`) ou uma conversão `string(…)` (com ou sem
// corte dentro). O texto.go, dono do corte, fica de fora; os testes também (Fontes já os pula).
func achadosReticencias(fontes []arqtest.Fonte) []achadoReticencias {
	var out []achadoReticencias
	for _, f := range fontes {
		if f.Rel == "platform/texto/texto.go" {
			continue
		}
		ast.Inspect(f.Arquivo, func(n ast.Node) bool {
			b, ok := n.(*ast.BinaryExpr)
			if !ok || b.Op != token.ADD || !ehReticencias(b.Y) || !ehCorteOuString(b.X) {
				return true
			}
			out = append(out, achadoReticencias{f.Rel, arqtest.Achado(f, b.Pos(),
				"corte com «…» escrito à mão: use texto.Reticencias(s, n) (para mostrar n runas e o «…», Reticencias(s, n+1)) (DUP-81)")})
			return true
		})
	}
	return out
}

// ehReticencias diz se e é o literal "…" (com aspas ou crases).
func ehReticencias(e ast.Expr) bool {
	l, ok := e.(*ast.BasicLit)
	return ok && l.Kind == token.STRING && (l.Value == `"…"` || l.Value == "`…`")
}

// ehCorteOuString diz se e é `x[:n]`/`x[a:b]` ou `string(...)`, olhando dentro de parênteses.
func ehCorteOuString(e ast.Expr) bool {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			break
		}
		e = p.X
	}
	switch v := e.(type) {
	case *ast.SliceExpr:
		return true
	case *ast.CallExpr:
		id, ok := v.Fun.(*ast.Ident)
		return ok && id.Name == "string" && len(v.Args) == 1
	}
	return false
}

// TestGuardaDeReticenciasPegaCasos prova que a guarda funciona: cada forma escrita à mão é reprovada; Reticencias, texto
// sem corte e o «…» na frente (texto.Final) passam.
func TestGuardaDeReticenciasPegaCasos(t *testing.T) {
	casos := []struct {
		nome, corpo string
		quer        int
	}{
		{"forma n-1 (string(r[:n-1]))", `r := []rune(s); return string(r[:n-1]) + "…"`, 1},
		{"forma n (string(r[:200]))", `r := []rune(s); return string(r[:200]) + "…"`, 1},
		{"conversão direta ([]rune(s)[:n])", `return string([]rune(s)[:140]) + "…"`, 1},
		{"corte por byte (s[:20])", `return s[:20] + "…"`, 1},
		{"string(r) depois de encurtar", `r := []rune(s); return string(r) + "…"`, 1},
		{"entre parênteses", `return (string([]rune(s)[:9])) + "…"`, 1},
		{"com crases", "return s[:20] + `…`", 1},
		{"no meio de uma soma", `return s[:4] + "…" + s[len(s)-4:]`, 1},
		{"Reticencias passa", `return texto.Reticencias(s, 80)`, 0},
		{"«…» na frente passa (texto.Final)", `return "…" + s[len(s)-4:]`, 0},
		{"variável + «…» passa (não é corte)", `return s + "…"`, 0},
		{"três pontos não é a reticência", `return s[:20] + "..."`, 0},
		{"«…» dentro de frase passa", `return s[:20] + "… e mais"`, 0},
	}
	for _, c := range casos {
		src := "package p\nfunc f(s string, n int) string {\n\t" + c.corpo + "\n}\n"
		achados := achadosReticencias([]arqtest.Fonte{arqtest.Plantada(t, "x/x.go", src)})
		if len(achados) != c.quer {
			t.Errorf("%s: achados = %d, queria %d (%v)", c.nome, len(achados), c.quer, achados)
		}
	}
	// o dono do corte fica de fora
	if a := achadosReticencias([]arqtest.Fonte{arqtest.Plantada(t, "platform/texto/texto.go",
		"package texto\nfunc f(r []rune, n int) string { return string(r[:n-1]) + \"…\" }\n")}); len(a) != 0 {
		t.Errorf("texto.go não deveria ser achado: %v", a)
	}
}
