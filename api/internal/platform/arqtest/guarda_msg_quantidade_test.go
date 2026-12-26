package arqtest

import (
	"path/filepath"
	"testing"
)

// guardaMsgQuantidade: as três frases que só platform/num escreve (num.MsgQuantidadePositiva, num.MsgValorPositivo e
// num.MsgPrecoPositivo; DUP-201 e DUP-206), cada uma com o que usar no lugar; `//qtd:ok motivo` para a exceção.
var guardaMsgQuantidade = Literal{
	Frases: map[string]string{
		"Informe uma quantidade maior que zero.": "mensagem da quantidade positiva escrita à mão: use num.QuantidadePositiva, Precisao.QuantidadePositiva ou num.MsgQuantidadePositiva (DUP-201), ou marque //qtd:ok motivo",
		"Informe um valor maior que zero.":       "mensagem do valor positivo escrita à mão: use num.ValorPositivo, num.MoedaPositiva ou num.MsgValorPositivo (DUP-206), ou marque //qtd:ok motivo",
		"Informe um preço maior que zero.":       "mensagem do preço positivo escrita à mão: use num.MsgPrecoPositivo (DUP-206), ou marque //qtd:ok motivo",
	},
	Marcador:      "//qtd:ok",
	PularPrefixos: []string{"platform/num/"},
	Dono:          "platform/num",
}

// TestNinguemEscreveAMensagemDaQuantidadePositiva reprova o literal «Informe uma quantidade maior que zero.» fora de
// platform/num (DUP-201), e o de «Informe um valor maior que zero.» e «Informe um preço maior que zero.» (DUP-206): a mensagem
// tem dono, `num.MsgQuantidadePositiva` (e `MsgValorPositivo`, `MsgPrecoPositivo`), e a regra comum vai por
// `num.QuantidadePositiva`, `Precisao.QuantidadePositiva`, `num.ValorPositivo` ou `num.MoedaPositiva`. Quem tem regra própria em
// volta (a contagem cega do recebimento, em que zero vale; a baixa, que também confere o saldo) usa a constante, sem literal. Se
// o texto tiver mesmo de ser escrito, `//qtd:ok motivo` na linha ou na de cima.
//
// Limites (TestGuardaDaQuantidadePositivaReconhece prova): só o literal inteiro é visto (a mensagem montada por Sprintf ou por
// concatenação passa), e as outras frases («Use uma quantidade maior que zero.», «nenhuma linha teve quantidade maior que zero»)
// não são estas mensagens. Arquivos de teste ficam de fora: eles conferem o texto que sai.
func TestNinguemEscreveAMensagemDaQuantidadePositiva(t *testing.T) {
	guardaMsgQuantidade.Varrer(t, filepath.Join("..", "..")) // api/internal
}

func TestGuardaDaQuantidadePositivaReconhece(t *testing.T) {
	CasosDoLiteral(t, guardaMsgQuantidade, "Informe uma quantidade maior que zero.",
		Caso{"f.Add com o literal", `f.Add("quantidade", "Informe uma quantidade maior que zero.")`, 1},
		Caso{"literal cru", "f.Add(\"quantidade\", `Informe uma quantidade maior que zero.`)", 1},
		Caso{"no apperr.Invalid", `_ = apperr.Invalid(map[string]string{"quantidade": "Informe uma quantidade maior que zero."})`, 1},
		Caso{"na atribuição", `msg := "Informe uma quantidade maior que zero."`, 1},
		Caso{"dois no mesmo corpo", `f.Add("a", "Informe uma quantidade maior que zero.")` + "\n" + `f.Add("b", "Informe uma quantidade maior que zero.")`, 2},
		Caso{"a constante passa", `f.Add("quantidade", num.MsgQuantidadePositiva)`, 0},
		Caso{"o helper passa", `num.QuantidadePositiva(f, "quantidade", q)`, 0},
		Caso{"outra frase passa", `f.Add("componentes", "Use uma quantidade maior que zero.")`, 0},
		Caso{"frase da contagem passa", `_ = "Nenhuma linha teve quantidade maior que zero."`, 0},
		Caso{"a mensagem com ponto diferente passa", `f.Add("quantidade", "Informe uma quantidade maior que zero")`, 0},
		Caso{"valor: f.Add com o literal", `f.Add("valor", "Informe um valor maior que zero.")`, 1},
		Caso{"valor: no apperr.Invalid", `_ = apperr.Invalid(map[string]string{"valor": "Informe um valor maior que zero."})`, 1},
		Caso{"preço: f.Add com o literal", `f.Add("preco", "Informe um preço maior que zero.")`, 1},
		Caso{"preço: atribuição no mapa", `v.Campos["preco"] = "Informe um preço maior que zero."`, 1},
		Caso{"as três frases no mesmo corpo", `f.Add("a", "Informe uma quantidade maior que zero.")` + "\n" + `f.Add("b", "Informe um valor maior que zero.")` + "\n" + `f.Add("c", "Informe um preço maior que zero.")`, 3},
		Caso{"valor: a constante passa", `f.Add("valor", num.MsgValorPositivo)`, 0},
		Caso{"preço: a constante passa", `f.Add("preco", num.MsgPrecoPositivo)`, 0},
		Caso{"valor: o helper passa", `num.MoedaPositiva(f, "valor", s)`, 0},
		Caso{"valor: outra frase passa", `f.Add("valor", "Informe um valor entre 1 e 10.")`, 0},
		Caso{"valor: sem ponto final passa", `f.Add("valor", "Informe um valor maior que zero")`, 0},
		Caso{"valor: exceção com motivo", `f.Add("valor", "Informe um valor maior que zero.") //qtd:ok teto de meta, frase própria`, 0},
		Caso{"preço: exceção sem motivo reprova nos dois", "//qtd:ok\nf.Add(\"p\", \"Informe um preço maior que zero.\")", 2},
	)
}
