package ibscbs

import "github.com/shopspring/decimal"

// AliquotaOficial é a alíquota geral vigente na data, da tabela de referência (rtc_aliquota_referencia), ajustada pela alíquota padrão
// da UF (IBS da UF) ou do município quando houver. ok=false quando ela ainda não foi publicada para a data.
func (r *Referencia) AliquotaOficial(tributo int, uf string, municipio int, data string) (decimal.Decimal, bool) {
	codigoUF, mun := 0, 0
	if tributo == TributoIBSUF {
		codigoUF = r.CodigoUF(uf)
	}
	if tributo == TributoIBSMun {
		mun = municipio
	}
	v, err := r.aliquotaPadrao(tributo, codigoUF, mun, data)
	return v, err == nil
}

// UsaAliquotaGeral diz se o cClassTrib é calculado com a alíquota geral (com ou sem redução). As classes de alíquota própria
// (uniforme setorial ou fixa) não recebem a geral.
func (r *Referencia) UsaAliquotaGeral(classificacao, data string) bool {
	cl := r.classificacaoVigente(classificacao, data, 0)
	return cl == nil || cl.Codigo == "510001" || cl.TipoAliquota == "Padrão" || cl.TipoAliquota == "Uniforme nacional (referência)"
}

// SemAliquota diz se o cClassTrib não tem alíquota própria nem geral (suspensão, exclusão de base): o cálculo leva zero.
func (r *Referencia) SemAliquota(classificacao, data string) bool {
	cl := r.classificacaoVigente(classificacao, data, 0)
	return cl != nil && cl.TipoAliquota == "Sem alíquota"
}
