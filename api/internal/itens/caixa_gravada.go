package itens

import (
	"slices"

	"github.com/shopspring/decimal"
)

// A linha em embalagem de um documento já gravado fica na caixa com que foi salva, mesmo que o cadastro mude (fator-61). Aqui ficam
// o casamento das linhas, usado por compras e vendas, e a conta de preço da caixa gravada.

// MsgCaixaAmbigua é a recusa quando, sem o «fator», não dá para saber qual linha é a que já estava salva.
const MsgCaixaAmbigua = "Há linhas do mesmo produto em embalagens com fatores diferentes e não dá para saber qual é qual. Informe o «fator» de cada linha."

// CasarLinhas liga cada linha da entrada à gravada de onde ela veio, do critério mais preciso ao mais geral. entrada[p][i] e
// salva[p][j] são a chave da linha na passada p («» = fora dela; a chave já leva o produto e a embalagem). valor[j] é o que não se
// adivinha: entre candidatas de valor diferente, sem como saber qual é qual, ok volta falso. Linhas iguais seguem a ordem; na última
// passada (nada em comum além do produto) só há par se houver uma candidata. par[i] é a posição gravada (-1 = linha nova).
// firmes: nas passadas a partir daí o par é um palpite; se as gravadas daquele produto e embalagem (a chave da última passada) têm
// valores diferentes, não se adivinha. len(entrada) = todas firmes. palpite[i]: a gravada de i foi um palpite e há mais linhas daquele
// produto e embalagem na entrada do que gravadas (alguma é nova, não se sabe qual): quem chama recusa se a caixa dela não é a de hoje.
func CasarLinhas(entrada, salva [][]string, valor []string, firmes int) (par []int, palpite []bool, ok bool) {
	if len(entrada) == 0 {
		return nil, nil, true
	}
	par, palpite = make([]int, len(entrada[0])), make([]bool, len(entrada[0]))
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
	sobram := map[string]int{} // linhas da entrada além das gravadas, por produto e embalagem
	for _, k := range entrada[len(entrada)-1] {
		if k != "" {
			sobram[k]++
		}
	}
	for _, k := range grupo {
		sobram[k]--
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
				return nil, nil, false
			}
			for n := range min(len(is), len(js)) {
				par[is[n]], usada[js[n]] = js[n], true
				palpite[is[n]] = p >= firmes && sobram[grupo[js[n]]] > 0
			}
		}
	}
	return par, palpite, true
}

// Reivindicar dá a cada linha que informa o «fator» uma gravada diferente da mesma chave (produto, embalagem e fator), primeiro pela
// chave mais precisa. entrada[p][i] e salva[p][j] como em CasarLinhas; quando as gravadas acabam, a linha repete uma (linha dividida em
// duas). par[i] é a posição gravada (-1 = nenhuma). usada marca as reivindicadas: elas saem do casamento das linhas sem «fator», e a
// linha nova sem ele leva a caixa de hoje.
func Reivindicar(entrada, salva [][]string) (par []int, usada []bool) {
	par, usada = make([]int, len(entrada[0])), make([]bool, len(salva[0]))
	for i := range par {
		par[i] = -1
	}
	for p := range entrada {
		for i, k := range entrada[p] {
			if par[i] >= 0 || k == "" {
				continue
			}
			for j, s := range salva[p] {
				if s == k && !usada[j] {
					par[i], usada[j] = j, true
					break
				}
			}
		}
	}
	ultima := len(entrada) - 1
	for i, k := range entrada[ultima] {
		if par[i] < 0 && k != "" {
			par[i] = slices.Index(salva[ultima], k)
		}
	}
	return par, usada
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
