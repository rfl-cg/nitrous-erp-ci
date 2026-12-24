package notas

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal/ibscbs"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// Alíquotas nominais do IBS e da CBS da nota datada de 2027 em diante (V27-02). Muitas regras guardam as alíquotas de teste de 2026
// (CBS 0,9, IBS da UF 0,1 e IBS municipal zero): essas contam como não informadas e dão lugar à oficial da data. Uma alíquota que a
// loja informou diferente disso continua valendo; a diferença para a oficial vira aviso (a SEFAZ confere: UB18-10, UB37-10 e UB56-20).

type tributoNominal struct {
	tributo   int
	nome, do  string // nome do tributo e «da»/«do» + nome
	teste     string
	informada string
	alvo      **decimal.Decimal
}

// aliquotasNominais devolve as alíquotas do item (nil se faltar alguma: o motor responde REG-037), o que falta informar e os alertas.
// O que falta segue o modo da loja, como os erros do motor; o alerta (alíquota da loja diferente da oficial) nunca impede emitir.
func aliquotasNominais(ref *ibscbs.Referencia, r RegraIBSCBS, classificacao, uf string, municipio int, data string, cbsZerada bool) (*ibscbs.AliquotasNominais, []string, []string) {
	a := &ibscbs.AliquotasNominais{}
	geral, sem := ref.UsaAliquotaGeral(classificacao, data), ref.SemAliquota(classificacao, data)
	var faltam, alertas []string
	completas := true
	for _, t := range []tributoNominal{
		{ibscbs.TributoCBS, "CBS", "da CBS", "0.9", r.CBS.Aliquota, &a.CBS},
		{ibscbs.TributoIBSUF, "IBS da UF", "do IBS da UF", "0.1", r.IBSEstadual.Aliquota, &a.IBSUF},
		{ibscbs.TributoIBSMun, "IBS municipal", "do IBS municipal", "0", r.IBSMunicipal.Aliquota, &a.IBSMun},
	} {
		if cbsZerada && t.tributo == ibscbs.TributoCBS { // excesso de sublimite: a CBS fica no Simples (NT 2026.005 §2.3)
			zero := decimal.Zero
			*t.alvo = &zero
			continue
		}
		v := num.DecOuZero(t.informada)
		deTeste := strings.TrimSpace(t.informada) == "" || v.Equal(num.DecOuZero(t.teste))
		oficial, publicada := ref.AliquotaOficial(t.tributo, uf, municipio, data)
		publicada = publicada && geral
		switch {
		case deTeste && publicada:
			v = oficial
		case deTeste && sem: // suspensão, exclusão de base: zero, como no cálculo de 2026 (NT 2025.002, UB56-20, exceção 1)
			v = decimal.Zero
		case deTeste:
			completas = false
			if geral {
				faltam = append(faltam, "a alíquota oficial "+t.do+" de "+data[:4]+" ainda não está no Nitrous; informe-a na regra do grupo de tributação.")
			} else {
				faltam = append(faltam, "a classificação "+classificacao+" usa alíquota própria: informe a alíquota "+t.do+" na regra do grupo de tributação.")
			}
			continue
		case publicada && !v.Equal(oficial):
			alertas = append(alertas, "IBS/CBS: a alíquota "+t.do+" informada na regra ("+percentual(v)+") é diferente da oficial de "+data[:4]+" ("+percentual(oficial)+"); com a loja em «Emitir», a SEFAZ pode rejeitar a nota. Apague a alíquota da regra para usar a oficial.")
		}
		*t.alvo = &v
	}
	if !completas {
		return nil, faltam, alertas
	}
	return a, faltam, alertas
}

func percentual(v decimal.Decimal) string { return br.Virgula(v.String()) + "%" }

// dataRTC é a data do fato gerador do IBS/CBS: no regime normal, a do dhEmi (fuso da loja), que decide o ano das alíquotas; no
// Simples segue o horário de Brasília, como o InicioIBSCBSSimples.
func dataRTC(cfg FiscalConfig, emissao time.Time) time.Time {
	if cfg.CRT == 3 {
		return emissao.In(fusoUF(cfg.UF))
	}
	return emissao.In(brt)
}

// completarComOficiais faz o mesmo na explicação de um cálculo: de 2027 em diante, a alíquota deixada em branco é a oficial da data, ou
// zero na classificação sem alíquota.
func completarComOficiais(ref *ibscbs.Referencia, a *ibscbs.AliquotasNominais, in ExplicarIBSCBSInput, classificacao string, municipio int, data string) *ibscbs.AliquotasNominais {
	sem := ref.SemAliquota(classificacao, data)
	if data < "2027-01-01" || !sem && !ref.UsaAliquotaGeral(classificacao, data) {
		return a
	}
	out := ibscbs.AliquotasNominais{}
	if a != nil {
		out = *a
	}
	uf := strings.ToUpper(strings.TrimSpace(in.UF))
	for _, t := range []struct {
		tributo   int
		informada string
		alvo      **decimal.Decimal
	}{{ibscbs.TributoCBS, in.AliquotaCBS, &out.CBS}, {ibscbs.TributoIBSUF, in.AliquotaIBSUF, &out.IBSUF}, {ibscbs.TributoIBSMun, in.AliquotaIBSMun, &out.IBSMun}} {
		if strings.TrimSpace(t.informada) != "" {
			continue
		}
		*t.alvo = nil
		if sem {
			zero := decimal.Zero
			*t.alvo = &zero
		} else if v, ok := ref.AliquotaOficial(t.tributo, uf, municipio, data); ok {
			*t.alvo = &v
		}
	}
	if out.CBS == nil && out.IBSUF == nil && out.IBSMun == nil {
		return nil
	}
	return &out
}
