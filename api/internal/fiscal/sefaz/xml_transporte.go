package sefaz

import (
	"github.com/beevik/etree"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
)

// retTribXML monta total/retTrib (grupo W23). Todos os campos são opcionais e não aceitam zero (TDec_1302Opc); sem nenhum
// valor o grupo não é gerado.
func retTribXML(total *etree.Element, r *fiscal.RetencoesFederaisNFe) {
	if r == nil {
		return
	}
	e := etree.NewElement("retTrib")
	for _, v := range [][2]string{{"vRetPIS", r.PIS}, {"vRetCOFINS", r.COFINS}, {"vRetCSLL", r.CSLL}, {"vBCIRRF", r.BaseIRRF},
		{"vIRRF", r.IRRF}, {"vBCRetPrev", r.BasePrevidencia}, {"vRetPrev", r.Previdencia}} {
		if d, err := decimal.NewFromString(v[1]); err == nil && d.IsPositive() {
			tag(e, v[0], d.StringFixed(2))
		}
	}
	if len(e.ChildElements()) > 0 {
		total.AddChild(e)
	}
}

// transporteExtraXML completa transp depois de transporta, na ordem do XSD: retTransp, veicTransp, reboque e vol.
func transporteExtraXML(transp *etree.Element, t fiscal.Transporte) {
	if r := t.Retencao; r != nil {
		e := transp.CreateElement("retTransp")
		tag(e, "vServ", r.Servico)
		tag(e, "vBCRet", r.Base)
		tag(e, "pICMSRet", r.Aliquota)
		tag(e, "vICMSRet", r.ICMS)
		tag(e, "CFOP", r.CFOP)
		tag(e, "cMunFG", r.CodigoMunicipio)
	}
	veiculo := func(nome string, v fiscal.VeiculoNFe) {
		e := transp.CreateElement(nome)
		tag(e, "placa", v.Placa)
		tag(e, "UF", v.UF)
		opcional(e, "RNTC", v.RNTC)
	}
	if t.Veiculo != nil {
		veiculo("veicTransp", *t.Veiculo)
	}
	for _, r := range t.Reboques {
		veiculo("reboque", r)
	}
	if v := t.Volume; v != nil {
		e := transp.CreateElement("vol")
		opcional(e, "qVol", v.Quantidade)
		opcional(e, "esp", v.Especie)
		opcional(e, "marca", v.Marca)
		opcional(e, "nVol", v.Numeracao)
		opcional(e, "pesoL", v.PesoLiquido)
		opcional(e, "pesoB", v.PesoBruto)
	}
}
