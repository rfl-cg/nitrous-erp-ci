package ibscbs

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// variaveisExpressao são os nomes aceitos nas expressões do tratamento (VariavelExpressao da Receita). Quem não recebe
// valor vale zero, como no Java (`entry` troca nulo por zero).
var variaveisExpressao = []string{"baseCalculo", "impostoSeletivoCalculado", "baseCalculoInformada", "impostoSeletivoInformado", "aliquotaEfetiva",
	"redutor", "ajuste", "aliquotaAdRem", "aliquotaAdValorem", "aliquotaReferencia", "aliquotaPadraoOuReferencia", "percentualReducao",
	"pRedutorCompraGov", "aliquota", "quantidade", "tributoCalculado", "percentualDiferimento", "aliquotaAdRemPrincipal", "aliquotaAdRemSecundaria",
	"variacaoPontoPercentual", "pBio"}

func novasVars() Vars {
	v := Vars{}
	for _, n := range variaveisExpressao {
		v[n] = decimal.Zero
	}
	return v
}

// calcTrib é o resultado interno de um tributo; frações onde o Java usa fração, valores já arredondados.
type calcTrib struct {
	tributo   int
	aliquota  decimal.Decimal  // fração publicada (4 casas em pontos percentuais)
	efetiva   *decimal.Decimal // fração publicada
	base      decimal.Decimal
	calculado decimal.Decimal
	devido    decimal.Decimal
	percDif   *decimal.Decimal // fração publicada
	valorDif  *decimal.Decimal
	percRed   *decimal.Decimal // fração
}

func publicarAliquota(f decimal.Decimal) decimal.Decimal {
	return percentualParaFracao(ArredondarAliquota(fracaoParaPercentual(f)))
}

var palavraAliquota = regexp.MustCompile(`\baliquota\b`)

func expressaoUsaAliquota(e string) bool {
	return strings.TrimSpace(e) != "" && palavraAliquota.MatchString(e)
}

// aliquotaReferencia: a linha de ALIQUOTA_REFERENCIA do tributo vigente na data.
func (r *Referencia) aliquotaReferencia(tributo int, data string) (aliquota, bool) {
	for _, a := range r.aliqRef {
		if a.TributoID == tributo && a.Vale(data) {
			return a, true
		}
	}
	return aliquota{}, false
}

// aliquotaPadrao porta AliquotaPadraoRepository/AliquotaResultadoDTO: referência nacional, trocada/ajustada pela alíquota
// padrão da UF (IBS UF) ou do município (IBS município) quando existir (hoje a tabela vem vazia).
func (r *Referencia) aliquotaPadrao(tributo, uf, municipio int, data string) (decimal.Decimal, error) {
	ref, ok := r.aliquotaReferencia(tributo, data)
	if !ok {
		return decimal.Zero, fmt.Errorf("alíquota de referência não encontrada para o tributo %d em %s (as de 2027 em diante devem ser informadas)", tributo, data)
	}
	for _, p := range r.padroes {
		if p.RefID != ref.ID || !p.Vale(data) || p.UF != uf || p.Municipio != municipio {
			continue
		}
		v := p.Valor
		switch strings.ToUpper(p.Forma) {
		case "ACRESCIMO":
			v = ref.Valor.Add(p.Valor)
		case "DECRESCIMO":
			v = ref.Valor.Sub(p.Valor)
		case "SUBSTITUICAO":
		default:
			return decimal.Zero, fmt.Errorf("forma de aplicação %q não tratada", p.Forma)
		}
		if v.IsNegative() {
			return decimal.Zero, fmt.Errorf("alíquota aplicável negativa")
		}
		return v, nil
	}
	return ref.Valor, nil
}

// aliquotaAdValorem: alíquota fixa/uniforme setorial por NBS (serviços) ou por classificação, vigente na data.
func (r *Referencia) aliquotaAdValorem(tributo, classID int, nbs, data string) (decimal.Decimal, bool) {
	if nbs != "" {
		for _, x := range r.adValoremNBS {
			if x.Vale(data) && strings.HasPrefix(nbs, x.Codigo) {
				for _, a := range r.adValorem {
					if a.ID == x.AdValoremID && a.TributoID == tributo && a.Vale(data) {
						return a.Valor, true
					}
				}
			}
		}
	}
	for _, a := range r.adValorem {
		if a.ClassID == classID && a.TributoID == tributo && a.Vale(data) {
			return a.Valor, true
		}
	}
	return decimal.Zero, false
}

func (r *Referencia) calcularTributo(tributo int, ctx Contexto, it Item, cl *Classificacao, tr *Tratamento) (*calcTrib, *Erro) {
	c := &calcTrib{tributo: tributo}
	vars := novasVars()
	vars["quantidade"] = it.Quantidade
	vars["baseCalculoInformada"] = it.Base
	if tr.PossuiReducao {
		pr, ok := r.reducaoDe(cl.ID, tributo, ctx.Data)
		if !ok {
			return nil, erro("CAL-002", "Percentual de redução não encontrado", fmt.Sprintf("Sem percentual de redução vigente para o cClassTrib %s e o tributo %d.", cl.Codigo, tributo), "cClassTrib")
		}
		f := percentualParaFracao(pr)
		c.percRed = &f
		vars["percentualReducao"] = f
	}
	tipo := cl.TipoAliquota
	if cl.Codigo == "510001" { // a Receita trata o diferimento 510001 como alíquota padrão (nota no CalculoCbsIbsService)
		tipo = "Padrão"
	}
	var nominal *decimal.Decimal
	if it.Aliquotas != nil {
		switch tributo {
		case TributoCBS:
			nominal = it.Aliquotas.CBS
		case TributoIBSUF:
			nominal = it.Aliquotas.IBSUF
		case TributoIBSMun:
			nominal = it.Aliquotas.IBSMun
		}
	}
	var valorAliq decimal.Decimal
	informada := false
	uf, mun := 0, 0
	if tributo == TributoIBSUF {
		uf = r.CodigoUF(ctx.UF)
	}
	if tributo == TributoIBSMun {
		mun = ctx.Municipio
	}
	usaNominal := func() {
		valorAliq = percentualParaFracao(*nominal)
		informada = true
	}
	switch tipo {
	case "Padrão":
		if nominal != nil {
			usaNominal()
		} else {
			v, err := r.aliquotaPadrao(tributo, uf, mun, ctx.Data)
			if err != nil {
				return nil, erro("CAL-001", "Alíquota não encontrada", err.Error(), "")
			}
			valorAliq = percentualParaFracao(v)
		}
	case "Uniforme nacional (referência)":
		if nominal != nil {
			usaNominal()
		} else {
			ref, ok := r.aliquotaReferencia(tributo, ctx.Data)
			if !ok {
				return nil, erro("CAL-001", "Alíquota não encontrada", "Alíquota de referência não encontrada em "+ctx.Data+".", "")
			}
			valorAliq = percentualParaFracao(ref.Valor)
		}
	case "Uniforme setorial":
		if tr.PossuiMonofasia {
			return nil, erro("REG-NI-003", "Monofasia não implementada", "Tributação monofásica ainda não é calculada.", "cClassTrib")
		}
		if nominal != nil {
			usaNominal()
		} else {
			v, ok := r.aliquotaAdValorem(tributo, cl.ID, it.NBS, ctx.Data)
			if !ok {
				return nil, erro("CAL-001", "Alíquota não encontrada", "Alíquota uniforme setorial não encontrada em "+ctx.Data+".", "")
			}
			valorAliq = percentualParaFracao(v)
		}
	case "Fixa":
		if nominal != nil {
			usaNominal()
		} else {
			v, ok := r.aliquotaAdValorem(tributo, cl.ID, "", ctx.Data)
			if !ok {
				return nil, erro("CAL-001", "Alíquota não encontrada", "Alíquota fixa não encontrada em "+ctx.Data+".", "")
			}
			valorAliq = percentualParaFracao(v)
		}
	case "Sem alíquota":
		if nominal != nil {
			usaNominal()
		}
	default:
		return nil, erro("REG-NI-006", "Tipo de alíquota não implementado", fmt.Sprintf("O tipo de alíquota %q ainda não é calculado.", tipo), "cClassTrib")
	}
	dividida := tipo != "Sem alíquota" || nominal != nil
	vars["aliquota"] = valorAliq

	eval := func(expr string, v Vars) (decimal.Decimal, *Erro) {
		d, err := Avaliar(expr, v)
		if err != nil {
			return decimal.Zero, erro("CAL-003", "Falha ao avaliar a expressão do tratamento", fmt.Sprintf("%s (tratamento %d)", err, tr.ID), "")
		}
		return d, nil
	}
	resAliq := valorAliq
	switch {
	case informada && !expressaoUsaAliquota(tr.ExprAliquota):
		// a alíquota nominal informada prevalece sobre uma expressão fixa ("0", "2.08/100")
	case strings.TrimSpace(tr.ExprAliquota) != "":
		d, e := eval(tr.ExprAliquota, vars)
		if e != nil {
			return nil, e
		}
		resAliq = d
	}
	if dividida {
		resAliq = publicarAliquota(resAliq) // a alíquota publicada é a que segue na conta
	}
	vars["aliquota"] = resAliq
	if strings.TrimSpace(tr.ExprAliquotaEfetiva) != "" {
		d, e := eval(tr.ExprAliquotaEfetiva, vars)
		if e != nil {
			return nil, e
		}
		if dividida {
			d = publicarAliquota(d)
		}
		c.efetiva = &d
		vars["aliquotaEfetiva"] = d
	}
	c.aliquota = resAliq
	base, e := eval(tr.ExprBase, vars)
	if e != nil {
		return nil, e
	}
	if !tr.PossuiMonofasia {
		base = ArredondarValor(base) // a base é arredondada a 2 casas antes de multiplicar
	}
	if base.IsNegative() {
		base = decimal.Zero
	}
	c.base = base
	vars["baseCalculo"] = base
	exato, e := eval(tr.ExprCalculado, vars)
	if e != nil {
		return nil, e
	}
	c.calculado = ArredondarValor(exato)
	vars["tributoCalculado"] = c.calculado
	c.devido = c.calculado
	if strings.TrimSpace(tr.ExprDevido) != "" {
		d, e := eval(tr.ExprDevido, vars)
		if e != nil {
			return nil, e
		}
		c.devido = ArredondarValor(d)
	}
	if strings.TrimSpace(tr.ExprPercDif) != "" && strings.TrimSpace(tr.ExprValorDif) != "" {
		pd, e := eval(tr.ExprPercDif, vars)
		if e != nil {
			return nil, e
		}
		pd = publicarAliquota(pd)
		c.percDif = &pd
		vars["percentualDiferimento"] = pd
		vars["tributoCalculado"] = exato // o valor do diferimento sai do tributo exato; o arredondamento é um só
		vd, e := eval(tr.ExprValorDif, vars)
		if e != nil {
			return nil, e
		}
		vd = ArredondarValor(vd)
		c.valorDif = &vd
		c.devido = c.calculado.Sub(vd)
		if c.devido.IsNegative() {
			c.devido = decimal.Zero
		}
	}
	return c, nil
}

// publica monta o TributoItem (grupos gRed/gDif) e a memória de cálculo.
func (c *calcTrib) publica(gRed, _ bool, r *Referencia, cl *Classificacao, tr *Tratamento, ctx Contexto, it Item) *TributoItem {
	t := &TributoItem{Aliquota: fracaoParaPercentual(c.aliquota), Calculado: c.calculado, Valor: c.devido}
	if gRed && c.percRed != nil && c.efetiva != nil {
		t.Reducao = &Reducao{PRedAliq: fracaoParaPercentual(*c.percRed), PAliqEfet: fracaoParaPercentual(*c.efetiva)}
	}
	if c.percDif != nil && c.valorDif != nil {
		t.Diferimento = &Diferimento{PDif: fracaoParaPercentual(*c.percDif), VDif: *c.valorDif}
	}
	t.Memoria = r.memoria(cl, tr, ctx, it, c.base, t)
	return t
}

// ---------- memória de cálculo ----------

var placeholder = regexp.MustCompile(`\[([a-z_]+)\]`)

// FormatarMoeda é "#,##0.00" em pt-BR (HALF_EVEN), como a memória de cálculo da Receita.
func FormatarMoeda(d decimal.Decimal) string {
	s := d.RoundBank(2).StringFixed(2)
	p := strings.SplitN(s, ".", 2)
	return br.Milhar(p[0]) + "," + p[1]
}

// FormatarPercentual é "#,##0.00##" em pt-BR (HALF_EVEN): de 2 a 4 casas.
func FormatarPercentual(d decimal.Decimal) string {
	s := d.RoundBank(4).StringFixed(4)
	p := strings.SplitN(s, ".", 2)
	frac := strings.TrimRight(p[1], "0")
	for len(frac) < 2 {
		frac += "0"
	}
	return br.Milhar(p[0]) + "," + frac
}

func (r *Referencia) memoria(cl *Classificacao, tr *Tratamento, ctx Contexto, it Item, base decimal.Decimal, t *TributoItem) string {
	if strings.TrimSpace(cl.Memoria) == "" {
		return "Texto de memória de cálculo não encontrado"
	}
	norma := ""
	if f := r.fundamentoDe(cl.ID, ctx.Data); f != nil {
		norma = f.Curto
	}
	pRed, pDif, vDif := decimal.Zero, decimal.Zero, decimal.Zero
	if t.Reducao != nil {
		pRed = t.Reducao.PRedAliq
	}
	if t.Diferimento != nil {
		pDif, vDif = t.Diferimento.PDif, t.Diferimento.VDif
	}
	val := map[string]string{
		"norma": norma, "tratamento": tr.Descricao, "base_calculo": FormatarMoeda(base), "aliquota_ad_valorem": FormatarPercentual(t.Aliquota),
		"aliquota_ad_rem": FormatarPercentual(decimal.Zero), "quantidade": it.Quantidade.String(), "unidade": "",
		"percentual_reducao": FormatarPercentual(pRed), "percentual_diferimento": FormatarPercentual(pDif), "valor_diferimento": FormatarMoeda(vDif),
		"aliquota_desoneracao": FormatarPercentual(decimal.Zero), "montante_desoneracao": FormatarMoeda(decimal.Zero),
	}
	return placeholder.ReplaceAllStringFunc(cl.Memoria, func(m string) string {
		if v, ok := val[m[1:len(m)-1]]; ok {
			return v
		}
		return m
	})
}
