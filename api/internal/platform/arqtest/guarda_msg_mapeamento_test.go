package arqtest

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestNinguemEscreveAsFrasesDoMapeamento reprova, fora de platform/planilha, o literal «Cada campo só pode ser ligado a uma
// coluna.» e o começo «Vincule uma coluna ao campo » (DUP-218): a conferência do mapeamento «coluna → campo» das importações é
// `planilha.LimparMapeamento`, que é dono das frases (`planilha.MsgCampoRepetido`, `planilha.MsgLigueColuna`).
func TestNinguemEscreveAsFrasesDoMapeamento(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, f := range Fontes(t, raiz, Opcoes{PularPrefixos: []string{"platform/planilha/"}}) {
		for _, a := range achadosMsgMapeamento(f) {
			t.Error(a)
		}
	}
}

func achadosMsgMapeamento(f Fonte) []string {
	var out []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		l, ok := n.(*ast.BasicLit)
		if !ok || l.Kind != token.STRING {
			return true
		}
		s, err := strconv.Unquote(l.Value)
		if err == nil && (s == "Cada campo pode ser vinculado a apenas uma coluna." || strings.HasPrefix(s, "Vincule uma coluna ao campo ")) {
			out = append(out, Achado(f, l.Pos(), "frase do mapeamento escrita à mão: use planilha.LimparMapeamento (DUP-218)"))
		}
		return true
	})
	return out
}

func TestGuardaDoMapeamentoReconhece(t *testing.T) {
	casos := []struct {
		nome, corpo string
		quer        int
	}{
		{"campo repetido escrito à mão", `_ = "Cada campo pode ser vinculado a apenas uma coluna."`, 1},
		{"ligue coluna escrito à mão", `_ = "Vincule uma coluna ao campo Nome."`, 1},
		{"ligue coluna montado por concatenação", `_ = "Vincule uma coluna ao campo " + nome + "."`, 1},
		{"a constante passa", `_ = planilha.MsgCampoRepetido`, 0},
		{"o helper passa", `_ = planilha.MsgLigueColuna("Nome")`, 0},
		{"outra frase passa", `_ = "Ligue uma coluna ao código interno ou ao código de barras do produto."`, 0},
		{"texto no comentário não é literal", "// \"Cada campo pode ser vinculado a apenas uma coluna.\"\n_ = 1", 0},
	}
	for _, c := range casos {
		src := "package p\nfunc f() {\nvar nome string\n_ = nome\n" + c.corpo + "\n}\n"
		if achados := achadosMsgMapeamento(Plantada(t, "x.go", src)); len(achados) != c.quer {
			t.Errorf("%s: achados = %d, queria %d (%v)", c.nome, len(achados), c.quer, achados)
		}
	}
}
