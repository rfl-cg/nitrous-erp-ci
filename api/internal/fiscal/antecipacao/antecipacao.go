// Package antecipacao calcula o ICMS de antecipação parcial das compras interestaduais para revenda (X-58).
//
// Bahia: Lei 7.014/96, art. 12-A: «Nas aquisições interestaduais de mercadorias para fins de comercialização, será exigida
// antecipação parcial do imposto, a ser efetuada pelo próprio adquirente, independentemente do regime de apuração adotado,
// mediante a aplicação da alíquota interna sobre a base de cálculo prevista no inciso III do art. 23, deduzido o valor do imposto
// destacado no documento fiscal de aquisição». Art. 23, III: a base é «o valor da operação interestadual constante no documento
// fiscal de aquisição». O § 1º exclui as mercadorias cujas operações internas sejam isentas, não tributadas ou sujeitas à
// substituição/antecipação que encerre a fase de tributação. Fonte: https://www.legisweb.com.br/legislacao/?id=120361.
// Com alíquota interestadual de 7% ou 12%, a conta equivale a (alíquota interna − alíquota interestadual) × base.
//
// Redução de 20% para microempresa e empresa de pequeno porte que recolhe no prazo (RICMS-BA, Decreto 13.780/2012, art. 274, segundo a
// Econet, https://blog.econeteditora.com.br/icms-ba-antecipacao-parcial/; texto do artigo não conferido na consolidação
// oficial: o percentual fica em RegrasUF e a redução só vale com Simples Nacional na loja).
//
// Prazo: até o dia 25 do mês subsequente à entrada, para o contribuinte credenciado (Decreto 15.715/2014, a partir de 01/01/2015,
// no art. 332, III, «g», do RICMS-BA, segundo https://www.contabeis.com.br/legislacao/69393/decreto-15715-2014/; outra fonte cita o
// art. 322, III, «b»). O número do artigo e o dia ficam em RegrasUF para troca sem mexer no cálculo. Código de receita do DAE: 2175
// (Econet), também em RegrasUF. Descredenciado paga antes da entrada: o Nitrous trata o caso comum (credenciado).
package antecipacao

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/br"
)

// RegrasUF são os parâmetros da antecipação parcial de uma UF.
type RegrasUF struct {
	VencimentoDia   int     // dia do mês seguinte à entrada
	CodigoReceita   string  // código de receita do DAE
	ReducaoMEEPP    float64 // % de redução para ME/EPP (Simples) que paga no prazo
	BaseLegal       string
	ExcecaoCSTs     []string // situações tributárias de saída que encerram a tributação ou isentam (art. 12-A, § 1º)
	AliquotaInterna string   // vazio = a da tabela de UFs do DIFAL
}

var regrasPorUF = map[string]RegrasUF{
	"BA": {
		VencimentoDia: 25, CodigoReceita: "2175", ReducaoMEEPP: 20,
		BaseLegal:   "Lei 7.014/96, art. 12-A e art. 23, III; RICMS-BA, arts. 274 e 332",
		ExcecaoCSTs: []string{"30", "40", "41", "50", "60", "300", "400", "500"},
	},
}

// Regras devolve os parâmetros da UF; ok falso = a UF não tem antecipação parcial cadastrada.
func Regras(uf string) (RegrasUF, bool) {
	r, ok := regrasPorUF[strings.ToUpper(strings.TrimSpace(uf))]
	return r, ok
}

// SituacaoExcluida diz se a situação tributária da saída (CST/CSOSN) tira a mercadoria da antecipação parcial.
func SituacaoExcluida(uf, situacao string) bool {
	r, ok := Regras(uf)
	if !ok {
		return false
	}
	for _, s := range r.ExcecaoCSTs {
		if s == strings.TrimSpace(situacao) {
			return true
		}
	}
	return false
}

// Entrada é o que o cálculo precisa de uma compra (ou de um conjunto de itens dela).
type Entrada struct {
	UFLoja, UFOrigem string
	Base             decimal.Decimal  // valor das mercadorias sujeitas, no documento de aquisição
	ICMSDestacado    *decimal.Decimal // vazio = base × alíquota interestadual padrão da origem (e o resultado sai «estimado»)
	Estimado         bool             // o ICMSDestacado informado inclui parte estimada pela alíquota padrão
	OrigemMercadoria int              // 0 nacional; 1, 2, 3 e 8 importadas (4% interestadual)
	SimplesLoja      bool             // a loja é ME/EPP do Simples: tem a redução se pagar no prazo
	Entrada          time.Time        // data da entrada: define a competência e o vencimento
}

// Resultado é a memória de cálculo.
type Resultado struct {
	Aplicavel       bool            `json:"aplicavel"`
	Motivo          string          `json:"motivo,omitempty"`
	UF              string          `json:"uf"`
	Base            decimal.Decimal `json:"base"`
	AliquotaInterna decimal.Decimal `json:"aliquota_interna"`
	Interestadual   decimal.Decimal `json:"aliquota_interestadual"`
	ICMSDestacado   decimal.Decimal `json:"icms_destacado"`
	Apurado         decimal.Decimal `json:"apurado"`
	Estimado        bool            `json:"estimado" doc:"O ICMS destacado não veio do documento de aquisição: foi estimado pela alíquota interestadual padrão"`
	ReducaoPct      decimal.Decimal `json:"reducao_pct"`
	Devido          decimal.Decimal `json:"devido"`
	Competencia     time.Time       `json:"competencia"`
	Vencimento      time.Time       `json:"vencimento"`
	CodigoReceita   string          `json:"codigo_receita"`
	BaseLegal       string          `json:"base_legal"`
}

// Competencia é o primeiro dia do mês da entrada.
func Competencia(t time.Time) time.Time {
	return br.InicioMesEm(t, time.UTC)
}

// Vencimento é o dia VencimentoDia do mês seguinte à entrada. Se o mês não tem esse dia, vai ao último. Não desloca fim de semana
// nem feriado: a norma citada não prevê prorrogação, então o pagamento se antecipa ao dia útil anterior só se o usuário quiser.
func Vencimento(entrada time.Time, uf string) time.Time {
	r, _ := Regras(uf)
	dia := r.VencimentoDia
	if dia == 0 {
		dia = 25
	}
	primeiro := br.FimMesEm(entrada, time.UTC).AddDate(0, 0, 1) // primeiro dia do mês seguinte
	ultimo := br.FimMes(primeiro).Day()
	return time.Date(primeiro.Year(), primeiro.Month(), min(dia, ultimo), 0, 0, 0, 0, time.UTC)
}

// Calcular aplica o art. 12-A. Fora da UF com regra, de compra na própria UF ou de base zero, devolve Aplicavel = false com o motivo.
func Calcular(e Entrada) Resultado {
	uf := strings.ToUpper(strings.TrimSpace(e.UFLoja))
	origem := strings.ToUpper(strings.TrimSpace(e.UFOrigem))
	r, ok := Regras(uf)
	out := Resultado{UF: uf, Base: e.Base.Round(2), Competencia: Competencia(e.Entrada), BaseLegal: r.BaseLegal}
	switch {
	case !ok:
		out.Motivo = "A UF da loja não tem antecipação parcial cadastrada."
		return out
	case origem == "" || origem == "EX":
		out.Motivo = "Informe o estado do fornecedor para apurar a antecipação parcial."
		return out
	case origem == uf:
		out.Motivo = "Compra dentro do estado: não há antecipação parcial."
		return out
	case !e.Base.IsPositive():
		out.Motivo = "Nenhuma mercadoria da compra está sujeita à antecipação parcial."
		return out
	}
	interna := r.AliquotaInterna
	if interna == "" {
		d, ok := notas.DadosDIFALUF(uf)
		if !ok {
			out.Motivo = "Alíquota interna da UF não cadastrada."
			return out
		}
		interna = d.Interna
	}
	out.AliquotaInterna, _ = decimal.NewFromString(interna)
	out.Interestadual, _ = decimal.NewFromString(notas.AliquotaInterestadualPadrao(origem, uf, e.OrigemMercadoria))
	cem := decimal.NewFromInt(100)
	if e.ICMSDestacado != nil {
		out.ICMSDestacado = e.ICMSDestacado.Round(2)
		out.Estimado = e.Estimado
	} else {
		out.ICMSDestacado = e.Base.Mul(out.Interestadual).Div(cem).Round(2)
		out.Estimado = true
	}
	out.Apurado = e.Base.Mul(out.AliquotaInterna).Div(cem).Round(2).Sub(out.ICMSDestacado)
	if out.Apurado.IsNegative() {
		out.Apurado = decimal.Zero
	}
	out.Devido = out.Apurado
	if e.SimplesLoja && r.ReducaoMEEPP > 0 {
		out.ReducaoPct = decimal.NewFromFloat(r.ReducaoMEEPP)
		out.Devido = out.Apurado.Mul(cem.Sub(out.ReducaoPct)).Div(cem).Round(2)
	}
	out.Aplicavel = out.Devido.IsPositive()
	if !out.Aplicavel {
		out.Motivo = "O imposto destacado cobre a alíquota interna: não há antecipação a recolher."
	}
	out.Vencimento = Vencimento(e.Entrada, uf)
	out.CodigoReceita = r.CodigoReceita
	return out
}

// InterestadualPadrao é a alíquota interestadual presumida da origem para a UF da loja (7%, 12% ou 4% de importado), em %.
func InterestadualPadrao(ufOrigem, ufLoja string, origemMercadoria int) decimal.Decimal {
	d, _ := decimal.NewFromString(notas.AliquotaInterestadualPadrao(ufOrigem, ufLoja, origemMercadoria))
	return d
}
