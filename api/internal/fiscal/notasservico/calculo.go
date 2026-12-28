package notasservico

import (
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

var (
	cem  = decimal.NewFromInt(100)
	zero = decimal.Zero
)

// Imposto federal informado no formulário: a alíquota (%) e o valor. Informar só a alíquota calcula o valor.
type ImpostoServico struct {
	Aliquota string `json:"aliquota,omitempty" required:"false" doc:"Percentual, ex.: 1.5"`
	Valor    string `json:"valor,omitempty" required:"false" doc:"Valor em reais; vazio: calculado pela alíquota"`
}

type ImpostosServico struct {
	IR     ImpostoServico `json:"ir,omitempty" required:"false" jsonschema:"IR retido, com alíquota (%) e valor (reais)"`
	CSLL   ImpostoServico `json:"csll,omitempty" required:"false" jsonschema:"CSLL retido, com alíquota (%) e valor (reais)"`
	COFINS ImpostoServico `json:"cofins,omitempty" required:"false" jsonschema:"COFINS retido, com alíquota (%) e valor (reais)"`
	PIS    ImpostoServico `json:"pis,omitempty" required:"false" jsonschema:"PIS retido, com alíquota (%) e valor (reais)"`
	INSS   ImpostoServico `json:"inss,omitempty" required:"false" jsonschema:"INSS retido, com alíquota (%) e valor (reais)"`
}

type TotaisServico struct {
	Servicos  string `json:"servicos"`
	Deducoes  string `json:"deducoes"`
	Descontos string `json:"descontos"`
	Base      string `json:"base" doc:"Base de cálculo do ISS: serviços menos deduções e descontos"`
	ISS       string `json:"iss"`
	IR        string `json:"ir"`
	CSLL      string `json:"csll"`
	COFINS    string `json:"cofins"`
	PIS       string `json:"pis"`
	INSS      string `json:"inss"`
	Retido    string `json:"retido" doc:"Valores deduzidos do líquido: IR, CSLL e INSS e, com Descontar impostos do valor total, também PIS, COFINS e o ISS retido"`
	Liquido   string `json:"liquido" doc:"Valor que o tomador paga"`
}

type entradaCalculo struct {
	servicos, deducoes, descontos, aliquotaISS decimal.Decimal
	issRetido, descontar                       bool
	impostos                                   struct{ ir, csll, cofins, pis, inss valorImposto }
}

type valorImposto struct {
	aliquota, valor decimal.Decimal
	valorInformado  bool
}

// calcular aplica as regras da nota de serviço (sem arredondar nada além de centavos):
//   - base do ISS = serviços − deduções − descontos (nunca negativa);
//   - ISS = base × alíquota;
//   - cada imposto federal vale o que foi digitado ou, na falta, (serviços − descontos) × alíquota;
//   - retido = IR + CSLL + INSS e, com "Descontar impostos do valor total", também PIS + COFINS + ISS retido;
//   - líquido = serviços − descontos − IR − CSLL − INSS, e, com "Descontar impostos do valor total",
//     também − PIS − COFINS − ISS retido.
func calcular(e entradaCalculo) (TotaisServico, ImpostosServico) {
	base := e.servicos.Sub(e.deducoes).Sub(e.descontos)
	if base.IsNegative() {
		base = zero
	}
	iss := base.Mul(e.aliquotaISS).Div(cem).Round(2)
	liquidoBase := e.servicos.Sub(e.descontos)
	if liquidoBase.IsNegative() {
		liquidoBase = zero
	}
	resolve := func(v valorImposto) (decimal.Decimal, ImpostoServico) {
		out := ImpostoServico{}
		val := v.valor
		if !v.valorInformado {
			val = liquidoBase.Mul(v.aliquota).Div(cem)
		}
		val = val.Round(2)
		if !v.aliquota.IsZero() {
			out.Aliquota = v.aliquota.String()
		}
		if !val.IsZero() {
			out.Valor = num.S2(val)
		}
		return val, out
	}
	ir, rIR := resolve(e.impostos.ir)
	csll, rCSLL := resolve(e.impostos.csll)
	cofins, rCOFINS := resolve(e.impostos.cofins)
	pis, rPIS := resolve(e.impostos.pis)
	inss, rINSS := resolve(e.impostos.inss)
	issRet := zero
	if e.issRetido {
		issRet = iss
	}
	// O total retido é o que sai do líquido: IR, CSLL e INSS sempre; PIS, COFINS e o ISS retido só com "Descontar impostos do valor total".
	retido := ir.Add(csll).Add(inss)
	liquido := liquidoBase.Sub(retido)
	if e.descontar {
		retido = retido.Add(pis).Add(cofins).Add(issRet)
		liquido = liquidoBase.Sub(retido)
	}
	if liquido.IsNegative() {
		liquido = zero
	}
	return TotaisServico{
			Servicos: num.S2(e.servicos), Deducoes: num.S2(e.deducoes), Descontos: num.S2(e.descontos), Base: num.S2(base), ISS: num.S2(iss),
			IR: num.S2(ir), CSLL: num.S2(csll), COFINS: num.S2(cofins), PIS: num.S2(pis), INSS: num.S2(inss), Retido: num.S2(retido), Liquido: num.S2(liquido),
		},
		ImpostosServico{IR: rIR, CSLL: rCSLL, COFINS: rCOFINS, PIS: rPIS, INSS: rINSS}
}
