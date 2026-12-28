package notas

import "encoding/xml"

// Dados de impressão da NT 2026.010. Uma string vazia indica campo ausente no XML.
type DanfeRTCTotais struct {
	CRT           string            `json:"crt" xml:"-"`
	Base          string            `json:"base" xml:"vBCIBSCBS"`
	IBS           string            `json:"ibs" xml:"gIBS>vIBS"`
	CBS           string            `json:"cbs" xml:"gCBS>vCBS"`
	IBSUF         string            `json:"ibs_uf" xml:"gIBS>gIBSUF>vIBSUF"`
	IBSMun        string            `json:"ibs_mun" xml:"gIBS>gIBSMun>vIBSMun"`
	IS            string            `json:"is" xml:"-"`
	IBSMono       string            `json:"ibs_mono" xml:"gMono>vIBSMono"`
	CBSMono       string            `json:"cbs_mono" xml:"gMono>vCBSMono"`
	IBSMonoReten  string            `json:"ibs_mono_reten" xml:"gMono>vIBSMonoReten"`
	CBSMonoReten  string            `json:"cbs_mono_reten" xml:"gMono>vCBSMonoReten"`
	IBSSN         string            `json:"ibs_sn,omitempty" required:"false" xml:"gTribSN>vIBSSN" doc:"Nota do Simples (gTribSN, NT 2026.005): vIBSSN do total"`
	CBSSN         string            `json:"cbs_sn,omitempty" required:"false" xml:"gTribSN>vCBSSN" doc:"Nota do Simples (gTribSN, NT 2026.005): vCBSSN do total"`
	ICMSAdicional [][]DanfeCampoRTC `json:"icms_adicional,omitempty" xml:"-"`
	ISSQN         []DanfeCampoRTC   `json:"issqn,omitempty" xml:"-"`
}

type DanfeCampoRTC struct {
	Rotulo string `json:"rotulo"`
	Valor  string `json:"valor"`
}

type DanfeRTCItem struct {
	BaseIPI       string `json:"base_ipi" xml:"IPI>IPITrib>vBC"`
	Classificacao string `json:"classificacao" xml:"IBSCBS>cClassTrib"`
	Base          string `json:"base" xml:"IBSCBS>gIBSCBS>vBC"`
	IBSUF         string `json:"ibs_uf" xml:"IBSCBS>gIBSCBS>gIBSUF>vIBSUF"`
	IBSMun        string `json:"ibs_mun" xml:"IBSCBS>gIBSCBS>gIBSMun>vIBSMun"`
	CBS           string `json:"cbs" xml:"IBSCBS>gIBSCBS>gCBS>vCBS"`
	AliqIBSUF     string `json:"aliq_ibs_uf" xml:"IBSCBS>gIBSCBS>gIBSUF>pIBSUF"`
	AliqIBSMun    string `json:"aliq_ibs_mun" xml:"IBSCBS>gIBSCBS>gIBSMun>pIBSMun"`
	AliqCBS       string `json:"aliq_cbs" xml:"IBSCBS>gIBSCBS>gCBS>pCBS"`
	BaseIS        string `json:"base_is" xml:"IS>vBCIS"`
	AliqIS        string `json:"aliq_is" xml:"IS>pIS"`
	IS            string `json:"is" xml:"IS>vIS"`
	AliqIBSSN     string `json:"aliq_ibs_sn,omitempty" required:"false" xml:"IBSCBS>gTribSN>gIBSSN>pIBSSN"`
	IBSSN         string `json:"ibs_sn,omitempty" required:"false" xml:"IBSCBS>gTribSN>gIBSSN>vIBSSN"`
	AliqCBSSN     string `json:"aliq_cbs_sn,omitempty" required:"false" xml:"IBSCBS>gTribSN>gCBSSN>pCBSSN"`
	CBSSN         string `json:"cbs_sn,omitempty" required:"false" xml:"IBSCBS>gTribSN>gCBSSN>vCBSSN"`
}

type danfeRedXML struct {
	Efetiva string `xml:"pAliqEfet"`
}

type danfeImpostoXML struct {
	DanfeRTCItem
	CST       string       `xml:"IBSCBS>CST"`
	RedIBSUF  *danfeRedXML `xml:"IBSCBS>gIBSCBS>gIBSUF>gRed"`
	RedIBSMun *danfeRedXML `xml:"IBSCBS>gIBSCBS>gIBSMun>gRed"`
	RedCBS    *danfeRedXML `xml:"IBSCBS>gIBSCBS>gCBS>gRed"`
}

type danfeRTCXML struct {
	IM   string `xml:"emit>IM"`
	ICMS struct {
		FCP         string `xml:"vFCP"`
		FCPST       string `xml:"vFCPST"`
		DIFAL       string `xml:"vICMSUFDest"`
		FCPDestino  string `xml:"vFCPUFDest"`
		BCMono      string `xml:"qBCMono"`
		Mono        string `xml:"vICMSMono"`
		BCMonoReten string `xml:"qBCMonoReten"`
		MonoReten   string `xml:"vICMSMonoReten"`
	} `xml:"total>ICMSTot"`
	ISSQN *struct {
		Servicos string `xml:"vServ"`
		Base     string `xml:"vBC"`
		Valor    string `xml:"vISS"`
	} `xml:"total>ISSQNtot"`
	CRT    string          `xml:"emit>CRT"`
	Totais *DanfeRTCTotais `xml:"total>IBSCBSTot"`
	IS     string          `xml:"total>ISTot>vIS"`
	Itens  []struct {
		Ordem   int             `xml:"nItem,attr"`
		Imposto danfeImpostoXML `xml:"imposto"`
	} `xml:"det"`
}

func aplicarRTC(d *Danfe, conteudo string) {
	// Aceita o XML autorizado (nfeProc) e o XML assinado da contingência offline (NFe).
	var doc struct {
		Inf        *danfeRTCXML `xml:"infNFe"`
		Autorizada *danfeRTCXML `xml:"NFe>infNFe"`
	}
	if conteudo == "" || xml.Unmarshal([]byte(conteudo), &doc) != nil {
		return
	}
	inf := doc.Autorizada
	if inf == nil {
		inf = doc.Inf
	}
	if inf == nil {
		return
	}

	temIBSCBS := inf.Totais != nil
	itens := make(map[int]*DanfeRTCItem)
	for _, det := range inf.Itens {
		imposto := det.Imposto
		temIBSCBS = temIBSCBS || imposto.CST != ""
		item := imposto.DanfeRTCItem
		if imposto.RedIBSUF != nil {
			item.AliqIBSUF = imposto.RedIBSUF.Efetiva
		}
		if imposto.RedIBSMun != nil {
			item.AliqIBSMun = imposto.RedIBSMun.Efetiva
		}
		if imposto.RedCBS != nil {
			item.AliqCBS = imposto.RedCBS.Efetiva
		}
		if item != (DanfeRTCItem{}) {
			itens[det.Ordem] = &item
		}
	}
	if !temIBSCBS {
		return
	}
	d.RTC = inf.Totais
	if d.RTC == nil {
		d.RTC = &DanfeRTCTotais{}
	}
	d.RTC.CRT, d.RTC.IS = inf.CRT, inf.IS
	ic := inf.ICMS
	for _, linha := range [][]DanfeCampoRTC{
		{{"Valor do FCP", ic.FCP}, {"Valor do FCP retido por ST", ic.FCPST},
			{"Valor do DIFAL na UF de destino", ic.DIFAL}, {"Valor do FCP na UF de destino", ic.FCPDestino}},
		{{"BC do ICMS monofásico", ic.BCMono}, {"Valor do ICMS monofásico", ic.Mono},
			{"BC do ICMS monofásico por retenção", ic.BCMonoReten}, {"Valor do ICMS monofásico por retenção", ic.MonoReten}},
	} {
		for _, c := range linha {
			if c.Valor != "" {
				d.RTC.ICMSAdicional = append(d.RTC.ICMSAdicional, linha)
				break
			}
		}
	}
	if iss := inf.ISSQN; iss != nil {
		d.RTC.ISSQN = []DanfeCampoRTC{{"Inscrição municipal", inf.IM}, {"Valor total dos serviços", iss.Servicos},
			{"Base de cálculo do ISSQN", iss.Base}, {"Valor do ISSQN", iss.Valor}}
	}
	for i := range d.Itens {
		d.Itens[i].RTC = itens[d.Itens[i].Ordem]
	}
}

func (t DanfeRTCTotais) campos() []DanfeCampoRTC {
	campos := []DanfeCampoRTC{
		{"Valor da CBS", t.CBS}, {"Valor do IBS UF", t.IBSUF},
		{"Valor do IBS Município", t.IBSMun}, {"Valor do Imposto Seletivo", t.IS},
	}
	if t.simples() {
		// Nota do Simples: o IBSCBSTot leva o gTribSN em vez do gIBS e do gCBS; as mesmas posições mostram os valores do Simples.
		campos[0] = DanfeCampoRTC{"Valor da CBS do Simples", t.CBSSN}
		if t.IBSUF == "" { // excesso de sublimite tem o gIBS do regime regular: o IBS continua nas posições dele
			campos[1] = DanfeCampoRTC{"Valor do IBS do Simples", t.IBSSN}
		}
	}
	if t.IBSMono != "" || t.CBSMono != "" || t.IBSMonoReten != "" || t.CBSMonoReten != "" {
		campos = append(campos,
			DanfeCampoRTC{"Valor do IBS Monofásico", t.IBSMono}, DanfeCampoRTC{"Valor da CBS Monofásica", t.CBSMono},
			DanfeCampoRTC{"Valor do IBS Monofásico por Retenção", t.IBSMonoReten}, DanfeCampoRTC{"Valor da CBS Monofásica por Retenção", t.CBSMonoReten})
	}
	return campos
}

func (t DanfeRTCTotais) simples() bool { return t.IBSSN != "" || t.CBSSN != "" }

func (t DanfeRTCTotais) camposCupom() []DanfeCampoRTC {
	total := DanfeCampoRTC{"Valor total do IBS", t.IBS}
	if t.simples() && t.IBSUF == "" {
		total.Valor = "" // o IBS do Simples já aparece em campos()
	}
	return append([]DanfeCampoRTC{{"Base do IBS/CBS", t.Base}, total}, t.campos()...)
}
