package notas

import (
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

// BeneficioDIFAL declara a aplicação do benefício nas respectivas UFs, conforme
// cláusula segunda, §5º, do Convênio ICMS 236/2021. Não se deduz isenção do CST.
// A redução de origem usa ICMS.Reducao; destino e FCP têm bases independentes.
type BeneficioDIFAL struct {
	ExcecaoLegal    string `json:"excecao_legal,omitempty" required:"false" doc:"Norma que exige metodologia distinta da regra geral; bloqueia emissão até implementação específica"`
	FundamentoLegal string `json:"fundamento_legal" doc:"Norma que dá o benefício (texto livre)"`
	IsentoOrigem    bool   `json:"isento_origem" doc:"Isenção na UF de origem"`
	IsentoDestino   bool   `json:"isento_destino" doc:"Isenção na UF de destino"`
	ReducaoDestino  string `json:"reducao_destino,omitempty" required:"false" doc:"% de redução da base no destino"`
	ReducaoFCP      string `json:"reducao_fcp,omitempty" required:"false" doc:"% de redução da base do FCP"`
}

// vazia diz que nenhum dos quatro valores foi informado (o grupo opcional de ST retida sai omitido).
func (r *RetencaoST) vazia() bool {
	return strings.TrimSpace(r.Base+r.Aliquota+r.Valor+r.Substituto) == ""
}

func (r *RetencaoST) valida() bool {
	for i, s := range []string{r.Base, r.Aliquota, r.Valor, r.Substituto} {
		v, ok := num.Texto(s)
		if !ok || v.IsNegative() || (i == 1 && v.GreaterThan(decimal.NewFromInt(100))) {
			return false
		}
	}
	return true
}

func calcularDIFAL(e EntradaCalculo, base decimal.Decimal) (*DIFALItem, string) {
	r := e.Regra.ICMS
	if e.CRT == 1 {
		// Decisão X-57 (Rafael, 30/11/2026): emitente do Simples Nacional nunca calcula o DIFAL nem informa o
		// ICMSUFDest. Base: ADI 5464 e ADI 5469 (STF), que declararam inválida a cláusula nona do Convênio ICMS 93/2015
		// (cobrança do DIFAL de optante do Simples, com efeitos desde 02/2016); o Convênio ICMS 236/2021 é omisso quanto
		// ao Simples. A rejeição 694 do MOC apenas dispensa a exigência do grupo para o CRT 1. A nota segue o texto de
		// infCpl de TextoDIFALSimples.
		return nil, ""
	}
	contexto := e.CRT == 3 && e.Interestadual && e.ConsumidorFinal && e.NaoContribuinte
	if !contexto {
		if r.PartilhaInterestadual {
			return nil, "DIFAL exige venda interestadual a consumidor final não contribuinte, no regime normal."
		}
		return nil, ""
	}
	b := r.BeneficioDIFAL
	if b != nil {
		if strings.TrimSpace(b.ExcecaoLegal) != "" {
			return nil, "Exceção legal de DIFAL não suportada: a emissão exige implementação da metodologia específica prevista na norma citada."
		}
		if strings.TrimSpace(b.FundamentoLegal) == "" {
			return nil, "Informe o fundamento legal do benefício de DIFAL (norma, artigo e UF)."
		}
		for _, red := range []string{b.ReducaoDestino, b.ReducaoFCP} {
			if red != "" {
				v, ok := num.Texto(red)
				if !ok || v.IsNegative() || v.GreaterThan(decimal.NewFromInt(100)) {
					return nil, "A redução do DIFAL/FCP deve ser um percentual entre 0 e 100."
				}
			}
		}
		if b.IsentoOrigem != slices.Contains([]string{"40", "41"}, r.Situacao) {
			return nil, "Confira o CST e a isenção de origem no benefício de DIFAL."
		}
		if b.IsentoOrigem && b.IsentoDestino && !num.TextoOuZero(r.AliquotaFCP).IsPositive() {
			return nil, "" // Sem imposto em ambas as UFs: não gera ICMSUFDest.
		}
	}
	if !r.PartilhaInterestadual {
		return nil, "Configure o DIFAL no grupo de tributação."
	}
	// Alíquota interna do destino: o grupo sobrepõe; senão vale a tabela da UF.
	aliquotaDestino, aliquotaFCP, metodo := r.AliquotaDestino, r.AliquotaFCP, BaseUnica
	uf, achouUF := DadosDIFALUF(e.UFDestino)
	if achouUF {
		metodo = uf.Base
		if !num.TextoOuZero(aliquotaDestino).IsPositive() {
			aliquotaDestino = uf.Interna
		}
		if strings.TrimSpace(aliquotaFCP) == "" && r.FCPDestinoTabela {
			aliquotaFCP = uf.FCP
		}
	}
	switch MetodoBaseDIFAL(r.BaseDIFAL) {
	case BaseUnica, BaseDupla:
		metodo = MetodoBaseDIFAL(r.BaseDIFAL)
	case "":
	default:
		return nil, "A base do DIFAL deve ser «unica» ou «dupla»."
	}
	if !num.TextoOuZero(aliquotaDestino).IsPositive() {
		return nil, "Configure a alíquota interna do destino no grupo de tributação (a UF de destino não está na tabela)."
	}
	aliquotaInter := r.Aliquota
	inter := num.TextoOuZero(aliquotaInter)
	if !inter.Equal(decimal.NewFromInt(4)) && !inter.Equal(decimal.NewFromInt(7)) && !inter.Equal(decimal.NewFromInt(12)) {
		return nil, "Informe a alíquota interestadual integral (4%, 7% ou 12%) para o DIFAL; o benefício da origem não a substitui."
	}
	// Resolução do Senado 13/2012: 4% só para mercadoria importada (origens 1, 2, 3 e 8); 7% ou 12% nos demais
	// casos (rejeição 697). A regra vale também para o DIFAL antes de o XML ir à SEFAZ.
	origem := r.Origem
	if e.OrigemItem != nil {
		origem = *e.OrigemItem
	}
	if importado := slices.Contains([]int{1, 2, 3, 8}, origem); importado != inter.Equal(decimal.NewFromInt(4)) {
		if importado {
			return nil, "Mercadoria importada (origem 1, 2, 3 ou 8) usa alíquota interestadual de 4% (Resolução do Senado 13/2012, rejeição 697)."
		}
		return nil, "A alíquota interestadual de 4% só vale para mercadoria importada (origem 1, 2, 3 ou 8); use 7% ou 12% (Resolução do Senado 13/2012, rejeição 697)."
	}
	if !slices.Contains([]string{"00", "20", "40", "41"}, r.Situacao) || (r.Situacao != "00" && b == nil) {
		return nil, "O DIFAL deste CST exige enquadramento explícito do benefício nas UFs."
	}
	cem := decimal.NewFromInt(100)
	bcDestino, bcFCP := base, base
	if metodo == BaseDupla {
		// vBCUFDest = vBC × (1 − interestadual) ÷ (1 − interna): o ICMS do destino é "por dentro".
		bcDestino = r2(base.Mul(cem.Sub(inter)).Div(cem.Sub(num.TextoOuZero(aliquotaDestino))))
		bcFCP = bcDestino
	}
	if b != nil {
		bcDestino = r2(pctDec(bcDestino, cem.Sub(num.TextoOuZero(b.ReducaoDestino))))
		bcFCP = r2(pctDec(bcFCP, cem.Sub(num.TextoOuZero(b.ReducaoFCP))))
		if b.IsentoDestino {
			// NT 2020.005 v1.21, NA15-10, observação 2: o benefício
			// deve compor vBCUFDest. A isenção não altera a base do FCP.
			bcDestino = decimal.Zero
		}
	}
	// CV 153/15, cl. primeira, §2º (remissão do CV 236/21, cl. segunda,
	// §5º): benefício só na origem não aumenta o DIFAL do destino.
	// A dedução é teórica, pela alíquota interestadual integral sobre a base
	// única da operação, e não pelo ICMS próprio efetivamente destacado.
	// O benefício confirmado no destino afeta o imposto interno deste estado.
	deducaoInterestadual := r2(pct(base, aliquotaInter))
	valor := r2(pct(bcDestino, aliquotaDestino)).Sub(deducaoInterestadual)
	if valor.IsNegative() {
		valor = decimal.Zero
	}
	return &DIFALItem{Base: num.S2(bcDestino), BaseFCP: num.S2(bcFCP), AliquotaDestino: s4(num.TextoOuZero(aliquotaDestino)), AliquotaInterestadual: s4(inter), AliquotaFCP: s4(num.TextoOuZero(aliquotaFCP)), ValorDestino: num.S2(valor), ValorFCP: num.S2(pct(bcFCP, aliquotaFCP))}, ""
}
