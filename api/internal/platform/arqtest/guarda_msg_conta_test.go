package arqtest

import (
	"path/filepath"
	"testing"
)

// guardaMsgConta: o texto que só canais/conta_situacao.go escreve (erroDaConta), com `//conta:ok motivo` para a exceção.
var guardaMsgConta = Literal{
	Frases: map[string]string{
		"A conta está desconectada.": "recusa da conta desconectada escrita à mão: use erroDaConta (canais/conta_situacao.go, DUP-205), ou marque //conta:ok motivo",
	},
	Marcador:      "//conta:ok",
	PularPrefixos: []string{"canais/conta_situacao.go"},
	Dono:          "erroDaConta (canais/conta_situacao.go)",
}

// TestNinguemEscreveAMensagemDaContaDesconectada reprova o literal «A conta está desconectada.» fora de canais/conta_situacao.go
// (DUP-205): a recusa de uma conta de canal sem condição de agir tem dono, `erroDaConta`, e vale para todas as ações. Se o texto
// tiver mesmo de ser escrito, `//conta:ok motivo` na linha ou na de cima.
//
// Limites (TestGuardaDaContaDesconectadaReconhece prova): só o literal inteiro é visto; a frase montada por concatenação passa,
// e as outras frases («precisa ser reconectada no canal», «Vá em Canais e reconecte») não são esta. Arquivos de teste ficam de fora.
func TestNinguemEscreveAMensagemDaContaDesconectada(t *testing.T) {
	guardaMsgConta.Varrer(t, filepath.Join("..", "..")) // api/internal
}

func TestGuardaDaContaDesconectadaReconhece(t *testing.T) {
	CasosDoLiteral(t, guardaMsgConta, "A conta está desconectada.",
		Caso{"no apperr.Conflict", `return apperr.Conflict("A conta está desconectada.")`, 1},
		Caso{"literal cru", "return apperr.Conflict(`A conta está desconectada.`)", 1},
		Caso{"na atribuição", `msg := "A conta está desconectada."`, 1},
		Caso{"dois no mesmo corpo", `_ = "A conta está desconectada."` + "\n" + `_ = "A conta está desconectada."`, 2},
		Caso{"o helper passa", `return erroDaConta(situacao, "importar")`, 0},
		Caso{"outra frase passa", `return apperr.Conflict("A conta precisa ser reconectada no canal.")`, 0},
		Caso{"sem o ponto passa", `_ = "A conta está desconectada"`, 0},
	)
}
