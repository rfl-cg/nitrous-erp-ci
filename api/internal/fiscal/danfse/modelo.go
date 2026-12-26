// Package danfse monta o DANFSe (Documento Auxiliar da NFS-e, NT 008 v1.02) A PARTIR DO XML DA NFS-e AUTORIZADA, a resposta da Sefin
// Nacional guardada, e não dos campos do nosso banco: o XML é a verdade fiscal. O banco só completa o que o XML não traz (a NFS-e do
// emissor simulado não tem emit, valores nem nNFSe) e dá a situação local (cancelada).
//
// O modelo do XML, a ordem dos blocos, os rótulos e os mapeamentos de códigos são adaptados do gerador oficial da Receita Federal:
// calculadora-rtc-gerador-danfse@8d79e6b (MIT, Copyright (c) 2026 Receita Federal do Brasil; veja THIRD_PARTY_NOTICES.md).
// O gerador deles escreve PDF (Folio); este escreve HTML/CSS A4 de uma página, que o navegador imprime ou salva em PDF.
package danfse

import "encoding/xml"

// nfse é o XML da NFS-e autorizada (raiz NFSe). Só tem o que o DANFSe usa; todo valor numérico fica como texto, para não
// passar por float.
type nfse struct {
	XMLName xml.Name `xml:"NFSe"`
	Inf     infNFSe  `xml:"infNFSe"`
}

type infNFSe struct {
	ID            string    `xml:"Id,attr"`
	XLocEmi       string    `xml:"xLocEmi"`
	XLocPrestacao string    `xml:"xLocPrestacao"`
	XLocIncid     string    `xml:"xLocIncid"`
	CLocIncid     string    `xml:"cLocIncid"`
	XTribNac      string    `xml:"xTribNac"`
	XTribMun      string    `xml:"xTribMun"`
	NNFSe         string    `xml:"nNFSe"`
	AmbGer        string    `xml:"ambGer"`
	DhProc        string    `xml:"dhProc"`
	CStat         string    `xml:"cStat"`
	Emit          emitente  `xml:"emit"`
	Valores       valoresNF `xml:"valores"`
	IBSCBS        *ibscbs   `xml:"IBSCBS"`
	DPS           dps       `xml:"DPS"`
}

type dps struct {
	Inf infDPS `xml:"infDPS"`
}

type infDPS struct {
	TpAmb   int    `xml:"tpAmb"`
	DhEmi   string `xml:"dhEmi"`
	Serie   string `xml:"serie"`
	NDPS    string `xml:"nDPS"`
	DCompet string `xml:"dCompet"`
	TpEmit  int    `xml:"tpEmit"`
	// No 1.02 (e na produção restrita) a finalidade e o destinatário ficam no infDPS, fora do grupo IBSCBS.
	FinNFSe *int     `xml:"finNFSe"`
	Dest    *pessoa  `xml:"dest"`
	Subst   subst    `xml:"subst"`
	Prest   *prest   `xml:"prest"`
	Toma    *pessoa  `xml:"toma"`
	Interm  *pessoa  `xml:"interm"`
	Serv    servico  `xml:"serv"`
	Valores valoresD `xml:"valores"`
	IBSCBS  *ibscbsD `xml:"IBSCBS"`
}

type subst struct {
	ChSubstda string `xml:"chSubstda"`
}

type prest struct {
	RegTrib struct {
		OpSimpNac   int `xml:"opSimpNac"`
		RegApTribSN int `xml:"regApTribSN"`
		RegEspTrib  int `xml:"regEspTrib"`
	} `xml:"regTrib"`
}

// emitente é o emit da NFS-e (o prestador, com endereço nacional).
type emitente struct {
	CNPJ     string   `xml:"CNPJ"`
	CPF      string   `xml:"CPF"`
	NIF      string   `xml:"NIF"`
	IM       string   `xml:"IM"`
	XNome    string   `xml:"xNome"`
	Fone     string   `xml:"fone"`
	Email    string   `xml:"email"`
	EnderNac endereco `xml:"enderNac"`
}

// pessoa serve ao tomador, ao intermediário e ao destinatário do IBS/CBS (o mesmo desenho no XML).
type pessoa struct {
	CNPJ  string `xml:"CNPJ"`
	CPF   string `xml:"CPF"`
	NIF   string `xml:"NIF"`
	IM    string `xml:"IM"`
	XNome string `xml:"xNome"`
	Fone  string `xml:"fone"`
	Email string `xml:"email"`
	End   struct {
		XLgr    string    `xml:"xLgr"`
		Nro     string    `xml:"nro"`
		XCpl    string    `xml:"xCpl"`
		XBairro string    `xml:"xBairro"`
		EndNac  *endereco `xml:"endNac"`
	} `xml:"end"`
}

type endereco struct {
	XLgr    string `xml:"xLgr"`
	Nro     string `xml:"nro"`
	XCpl    string `xml:"xCpl"`
	XBairro string `xml:"xBairro"`
	CMun    string `xml:"cMun"`
	XMun    string `xml:"xMun"`
	UF      string `xml:"UF"`
	CEP     string `xml:"CEP"`
}

type servico struct {
	LocPrest struct {
		CLocPrestacao  string `xml:"cLocPrestacao"`
		CPaisPrestacao string `xml:"cPaisPrestacao"`
	} `xml:"locPrest"`
	CServ struct {
		CTribNac  string `xml:"cTribNac"`
		CTribMun  string `xml:"cTribMun"`
		XDescServ string `xml:"xDescServ"`
		CNBS      string `xml:"cNBS"`
	} `xml:"cServ"`
	Obra struct {
		CObra        string `xml:"cObra"`
		InscImobFisc string `xml:"inscImobFisc"`
	} `xml:"obra"`
	AtvEvento struct {
		IDAtvEvt string `xml:"idAtvEvt"`
	} `xml:"atvEvento"`
	InfoCompl struct {
		XInfComp string   `xml:"xInfComp"`
		IDDocTec string   `xml:"idDocTec"`
		DocRef   string   `xml:"docRef"`
		XPed     string   `xml:"xPed"`
		XOutInf  string   `xml:"xOutInf"`
		ItensPed []string `xml:"gItemPed>xItemPed"`
	} `xml:"infoCompl"`
}

// valoresNF são os valores que a Sefin calculou (infNFSe/valores).
type valoresNF struct {
	VCalcDR    string `xml:"vCalcDR"`
	VAjusteISS string `xml:"vCalcAjusteBCISSQN"` // o nome do vCalcDR no 1.02
	TpBM       int    `xml:"tpBM"`
	VCalcBM    string `xml:"vCalcBM"`
	VBC        string `xml:"vBC"`
	PAliqAplic string `xml:"pAliqAplic"`
	VISSQN     string `xml:"vISSQN"`
	VTotalRet  string `xml:"vTotalRet"`
	VLiq       string `xml:"vLiq"`
}

// valoresD são os valores informados na DPS (infDPS/valores).
type valoresD struct {
	VServ string `xml:"vServPrest>vServ"`
	Desc  struct {
		VDescIncond string `xml:"vDescIncond"`
		VDescCond   string `xml:"vDescCond"`
	} `xml:"vDescCondIncond"`
	VDR  string `xml:"vDedRed>vDR"`
	VAju string `xml:"vAjusteBC>vAjusteBCISSQN"` // o mesmo valor no 1.02
	Trib struct {
		Mun *struct {
			TribISSQN   int    `xml:"tribISSQN"`
			TpRetISSQN  int    `xml:"tpRetISSQN"`
			CPaisResult string `xml:"cPaisResult"`
			TpImunidade int    `xml:"tpImunidade"`
			ExigSusp    struct {
				TpSusp    int    `xml:"tpSusp"`
				NProcesso string `xml:"nProcesso"`
			} `xml:"exigSusp"`
			BM struct {
				VRedBCBM string `xml:"vRedBCBM"`
			} `xml:"BM"`
		} `xml:"tribMun"`
		Fed *struct {
			VRetIRRF  string `xml:"vRetIRRF"`
			VRetCSLL  string `xml:"vRetCSLL"`
			VRetCP    string `xml:"vRetCP"`
			PisCofins *struct {
				VPis           string `xml:"vPis"`
				VCofins        string `xml:"vCofins"`
				TpRetPisCofins int    `xml:"tpRetPisCofins"`
			} `xml:"piscofins"`
		} `xml:"tribFed"`
		TotTrib totTrib `xml:"totTrib"`
	} `xml:"trib"`
}

// ibscbsD é o grupo IBS/CBS da DPS (o que o prestador informou).
type ibscbsD struct {
	FinNFSe *int   `xml:"finNFSe"`
	CIndOp  string `xml:"cIndOp"`
	Imovel  struct {
		InscImobFisc string `xml:"inscImobFisc"`
	} `xml:"imovel"`
	Dest    *pessoa `xml:"dest"`
	Valores struct {
		CST        string `xml:"trib>gIBSCBS>CST"`
		CClassTrib string `xml:"trib>gIBSCBS>cClassTrib"`
		// Nosso gerador de DPS grava CST e cClassTrib direto em trib (sem gIBSCBS): aceitamos os dois.
		CSTDireto        string `xml:"trib>CST"`
		CClassTribDireto string `xml:"trib>cClassTrib"`
	} `xml:"valores"`
}

// ibscbs é o grupo IBS/CBS que a Sefin calculou (infNFSe/IBSCBS).
type ibscbs struct {
	XLocalidadeIncid string `xml:"xLocalidadeIncid"`
	CLocalidadeIncid string `xml:"cLocalidadeIncid"`
	UF               string `xml:"uf"`
	Valores          struct {
		VBC            string `xml:"vBC"`
		VCalcReeRepRes string `xml:"vCalcReeRepRes"`
		VAjusteIBSCBS  string `xml:"vCalcAjusteBCIBSCBS"` // o nome do vCalcReeRepRes no 1.02
		PIBSUF         string `xml:"uf>pIBSUF"`
		PAliqEfetUF    string `xml:"uf>pAliqEfetUF"`
		PRedAliqUF     string `xml:"uf>pRedAliqUF"`
		PIBSMun        string `xml:"mun>pIBSMun"`
		PAliqEfetMun   string `xml:"mun>pAliqEfetMun"`
		PRedAliqMun    string `xml:"mun>pRedAliqMun"`
		PCBS           string `xml:"fed>pCBS"`
		PAliqEfetCBS   string `xml:"fed>pAliqEfetCBS"`
		PRedAliqCBS    string `xml:"fed>pRedAliqCBS"`
	} `xml:"valores"`
	Tot struct {
		VTotNF  string `xml:"vTotNF"`
		VIBSTot string `xml:"gIBS>vIBSTot"`
		VIBSMun string `xml:"gIBS>gIBSMunTot>vIBSMun"`
		VIBSUF  string `xml:"gIBS>gIBSUFTot>vIBSUF"`
		VCBS    string `xml:"gCBS>vCBS"`
	} `xml:"totCIBS"`
}

// totTrib são os totais aproximados de tributos da Lei 12.741 (em valor ou em percentual).
type totTrib struct {
	VFed string `xml:"vTotTrib>vTotTribFed"`
	VEst string `xml:"vTotTrib>vTotTribEst"`
	VMun string `xml:"vTotTrib>vTotTribMun"`
	PFed string `xml:"pTotTrib>pTotTribFed"`
	PEst string `xml:"pTotTrib>pTotTribEst"`
	PMun string `xml:"pTotTrib>pTotTribMun"`
	// Simples Nacional: percentual aproximado único (pTotTribSN) em vez de federal, estadual e municipal.
	PSN string `xml:"pTotTribSN"`
}
