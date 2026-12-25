package itens

import (
	"slices"

	"github.com/shopspring/decimal"
)

// A linha em embalagem de um documento já gravado fica na caixa com que foi salva, mesmo que o cadastro mude (fator-61). Aqui ficam
// o casamento das linhas, usado por compras e vendas, e a conta de preço da caixa gravada.

// CasarLinhas liga cada linha da entrada à gravada de onde ela veio, do critério mais preciso ao mais geral. entrada[p][i] e
// salva[p][j] são a chave da linha na passada p («» = fora dela; a chave já leva o produto e a embalagem). valor[j] é o que não se
// adivinha: entre candidatas de valor diferente, sem como saber qual é qual, ok volta falso. Linhas iguais seguem a ordem; na última
// passada (nada em comum além do produto) só há par se houver uma candidata. par[i] é a posição gravada (-1 = linha nova).
// firmes: nas passadas a partir daí o par é um palpite; se as gravadas daquele produto e embalagem (a chave da última passada) têm
// valores diferentes, não se adivinha. len(entrada) = todas firmes.
func CasarLinhas(entrada, salva [][]string, valor []string, firmes int) (par []int, ok bool) {
	if len(entrada) == 0 {
		return nil, true
	}
	par = make([]int, len(entrada[0]))
	for i := range par {
		par[i] = -1
	}
	usada := make([]bool, len(valor))
	grupo, primeiro, misturado := salva[len(salva)-1], map[string]string{}, map[string]bool{}
	for j, k := range grupo {
		if k == "" {
			continue
		}
		if v, ok := primeiro[k]; !ok {
			primeiro[k] = valor[j]
		} else if v != valor[j] {
			misturado[k] = true
		}
	}
	for p := range entrada {
		entradas := map[string][]int{}
		var ordem []string
		for i, k := range entrada[p] {
			if par[i] < 0 && k != "" {
				if entradas[k] == nil {
					ordem = append(ordem, k)
				}
				entradas[k] = append(entradas[k], i)
			}
		}
		salvas := map[string][]int{}
		for j, k := range salva[p] {
			if !usada[j] && k != "" {
				salvas[k] = append(salvas[k], j)
			}
		}
		for _, k := range ordem {
			is, js := entradas[k], salvas[k]
			if len(js) == 0 {
				continue
			}
			mesmoValor := !slices.ContainsFunc(js, func(j int) bool { return valor[j] != valor[js[0]] })
			if !mesmoValor && (len(is) != len(js) || p == len(entrada)-1 && len(js) > 1) || p >= firmes && misturado[grupo[js[0]]] {
				return nil, false
			}
			for n := range min(len(is), len(js)) {
				par[is[n]], usada[js[n]] = js[n], true
			}
		}
	}
	return par, true
}

// NaCaixaGravada é a embalagem de uma linha salva com outro fator (fator-61b): a conta volta à caixa gravada. O preço próprio da
// embalagem é o do cadastro de hoje, que pode ser o da caixa nova (fator e preço trocados juntos) ou ter ficado o da antiga (só o
// fator trocado). Vale a leitura que fica mais perto do preço da unidade na tabela. A escolha não olha o que foi vendido na linha:
// um desconto digitado não muda o preço de lista dela (nem o que pede aprovação). Sem preço próprio, é a unidade × fator gravado.
func (e EmbalagemLinha) NaCaixaGravada(fator, precoDaUnidade decimal.Decimal) EmbalagemLinha {
	if fator.Equal(e.Fator) || !fator.IsPositive() {
		return e
	}
	if e.Preco != nil {
		antiga, nova := e.Preco.Div(fator), e.Preco.Div(e.Fator)
		if nova.Sub(precoDaUnidade).Abs().LessThan(antiga.Sub(precoDaUnidade).Abs()) {
			caixa := nova.Mul(fator).Round(4)
			e.Preco = &caixa
		}
	}
	e.Fator = fator
	return e
}
