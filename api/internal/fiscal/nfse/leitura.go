package nfse

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"time"

	"nitrous/api/internal/platform/br"
	numpkg "nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
)

// Leitura do XML da NFS-e autorizada (padrão nacional, raiz NFSe) recebido de fora: serviço tomado ou nota emitida em outro sistema.
// Só lê: quem chama decide se grava. O que o ERP não confere aqui (assinatura e XSD) tem funções próprias (sefaz.VerificarNFSeRecebida
// e ValidarXSD) e entra como aviso, porque o município pode ter emitido numa versão anterior do leiaute.

// Pessoa é o prestador, o tomador ou o intermediário do XML.
type Pessoa struct {
	CNPJ, CPF, NIF, IM, Nome, Fone, Email   string
	Logradouro, Numero, Complemento, Bairro string
	CodMun, Municipio, UF, CEP              string
}

// Documento devolve o CNPJ ou o CPF só com dígitos e letras (CNPJ alfanumérico); vazio para NIF ou sem documento.
func (p Pessoa) Documento() string {
	if p.CNPJ != "" {
		return strings.ToUpper(strings.TrimSpace(p.CNPJ))
	}
	return strings.TrimSpace(p.CPF)
}

// Lida é a NFS-e lida do XML. Valores numéricos ficam como texto: quem grava converte para decimal.
type Lida struct {
	Chave          string
	NumeroNFSe     string
	Ambiente       int // 1 produção, 2 homologação
	CStat          string
	ProcessadaEm   time.Time
	EmitidaEm      time.Time
	Competencia    string // AAAA-MM-DD
	Serie          string
	NumeroDPS      string
	Substitui      string // chSubstda
	Prestador      Pessoa
	Tomador        *Pessoa
	CodMunIncid    string
	NomeMunIncid   string
	CodMunPrest    string
	CodTribNac     string
	CodTribMun     string
	NBS            string
	Descricao      string
	InfoComp       string
	VServ          string
	VDescIncond    string
	VDescCond      string
	VDeducao       string
	VBC            string
	AliquotaISS    string
	VISS           string
	VTotalRet      string
	VLiq           string
	TribISSQN      int
	TpRetISSQN     int // 1 não retido, 2 retido pelo tomador, 3 retido pelo intermediário
	TpImunidade    int
	TpSusp         int
	ProcSusp       string
	ReducaoBM      bool
	VRetIRRF       string
	VRetCSLL       string
	VRetCP         string
	VPis, VCofins  string
	TpRetPisCofins int
	Assinada       bool // há Signature no documento (a verificação em si é de sefaz.VerificarNFSeRecebida)
}

type xPessoa struct {
	CNPJ  string `xml:"CNPJ"`
	CPF   string `xml:"CPF"`
	NIF   string `xml:"NIF"`
	IM    string `xml:"IM"`
	XNome string `xml:"xNome"`
	Fone  string `xml:"fone"`
	Email string `xml:"email"`
	// emit usa enderNac; toma e interm usam end/endNac.
	EnderNac struct {
		XLgr    string `xml:"xLgr"`
		Nro     string `xml:"nro"`
		XCpl    string `xml:"xCpl"`
		XBairro string `xml:"xBairro"`
		CMun    string `xml:"cMun"`
		XMun    string `xml:"xMun"`
		UF      string `xml:"UF"`
		CEP     string `xml:"CEP"`
	} `xml:"enderNac"`
	End struct {
		XLgr    string `xml:"xLgr"`
		Nro     string `xml:"nro"`
		XCpl    string `xml:"xCpl"`
		XBairro string `xml:"xBairro"`
		EndNac  struct {
			CMun string `xml:"cMun"`
			CEP  string `xml:"CEP"`
		} `xml:"endNac"`
	} `xml:"end"`
}

func (p xPessoa) pessoa() Pessoa {
	o := Pessoa{CNPJ: strings.TrimSpace(p.CNPJ), CPF: strings.TrimSpace(p.CPF), NIF: strings.TrimSpace(p.NIF), IM: strings.TrimSpace(p.IM), Nome: strings.TrimSpace(p.XNome),
		Fone: strings.TrimSpace(p.Fone), Email: strings.TrimSpace(p.Email)}
	if e := p.EnderNac; e.XLgr != "" || e.CMun != "" {
		o.Logradouro, o.Numero, o.Complemento, o.Bairro, o.CodMun, o.Municipio, o.UF, o.CEP = e.XLgr, e.Nro, e.XCpl, e.XBairro, e.CMun, e.XMun, e.UF, e.CEP
	} else {
		o.Logradouro, o.Numero, o.Complemento, o.Bairro, o.CodMun, o.CEP = p.End.XLgr, p.End.Nro, p.End.XCpl, p.End.XBairro, p.End.EndNac.CMun, p.End.EndNac.CEP
	}
	return o
}

type xNFSe struct {
	XMLName   xml.Name
	Signature *struct{} `xml:"Signature"`
	Inf       struct {
		ID       string  `xml:"Id,attr"`
		NNFSe    string  `xml:"nNFSe"`
		AmbGer   string  `xml:"ambGer"`
		CStat    string  `xml:"cStat"`
		DhProc   string  `xml:"dhProc"`
		CLocIncd string  `xml:"cLocIncid"`
		XLocInc  string  `xml:"xLocIncid"`
		Emit     xPessoa `xml:"emit"`
		Valores  struct {
			VBC        string `xml:"vBC"`
			PAliqAplic string `xml:"pAliqAplic"`
			VISSQN     string `xml:"vISSQN"`
			VTotalRet  string `xml:"vTotalRet"`
			VLiq       string `xml:"vLiq"`
		} `xml:"valores"`
		DPS struct {
			Inf struct {
				TpAmb   string `xml:"tpAmb"`
				DhEmi   string `xml:"dhEmi"`
				Serie   string `xml:"serie"`
				NDPS    string `xml:"nDPS"`
				DCompet string `xml:"dCompet"`
				Subst   struct {
					Ch string `xml:"chSubstda"`
				} `xml:"subst"`
				Prest *xPessoa `xml:"prest"`
				Toma  *xPessoa `xml:"toma"`
				Serv  struct {
					CLocPrestacao string `xml:"locPrest>cLocPrestacao"`
					CTribNac      string `xml:"cServ>cTribNac"`
					CTribMun      string `xml:"cServ>cTribMun"`
					XDescServ     string `xml:"cServ>xDescServ"`
					CNBS          string `xml:"cServ>cNBS"`
					XInfComp      string `xml:"infoCompl>xInfComp"`
				} `xml:"serv"`
				Valores struct {
					VServ       string `xml:"vServPrest>vServ"`
					VDescIncond string `xml:"vDescCondIncond>vDescIncond"`
					VDescCond   string `xml:"vDescCondIncond>vDescCond"`
					VDR         string `xml:"vDedRed>vDR"`
					VAjusteISS  string `xml:"vAjusteBC>vAjusteBCISSQN"` // o mesmo valor no 1.02 e na produção restrita
					Mun         *struct {
						TribISSQN   int    `xml:"tribISSQN"`
						TpRetISSQN  int    `xml:"tpRetISSQN"`
						TpImunidade int    `xml:"tpImunidade"`
						TpSusp      int    `xml:"exigSusp>tpSusp"`
						NProcesso   string `xml:"exigSusp>nProcesso"`
						VRedBCBM    string `xml:"BM>vRedBCBM"`
					} `xml:"trib>tribMun"`
					VRetIRRF       string `xml:"trib>tribFed>vRetIRRF"`
					VRetCSLL       string `xml:"trib>tribFed>vRetCSLL"`
					VRetCP         string `xml:"trib>tribFed>vRetCP"`
					VPis           string `xml:"trib>tribFed>piscofins>vPis"`
					VCofins        string `xml:"trib>tribFed>piscofins>vCofins"`
					TpRetPisCofins int    `xml:"trib>tribFed>piscofins>tpRetPisCofins"`
				} `xml:"valores"`
			} `xml:"infDPS"`
		} `xml:"DPS"`
	} `xml:"infNFSe"`
}

// Ler lê o XML de uma NFS-e do padrão nacional. Recusa DTD e entidades, raiz que não seja NFSe do namespace nacional, Id fora do
// formato «NFS» + chave de 50 caracteres e situação (cStat) diferente de 100 quando informada.
func Ler(b []byte) (*Lida, error) {
	b = texto.SemBOMBytes(bytes.TrimSpace(b))
	if len(b) == 0 {
		return nil, fmt.Errorf("arquivo vazio")
	}
	if bytes.Contains(bytes.ToUpper(b), []byte("<!DOCTYPE")) || bytes.Contains(bytes.ToUpper(b), []byte("<!ENTITY")) {
		return nil, fmt.Errorf("DTD e entidades não são permitidos em XML fiscal")
	}
	var n xNFSe
	dec := xml.NewDecoder(bytes.NewReader(b))
	dec.Strict = true
	if err := dec.Decode(&n); err != nil {
		return nil, fmt.Errorf("o arquivo não é um XML válido de NFS-e: %v", simplificar(err))
	}
	// Depois da raiz só pode haver espaço, comentário ou instrução: uma segunda raiz ou texto solto recusa o arquivo.
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("o arquivo não é um XML válido de NFS-e: %v", simplificar(err))
		}
		switch t := tok.(type) {
		case xml.Comment, xml.ProcInst:
		case xml.CharData:
			if len(bytes.TrimSpace(t)) == 0 {
				continue
			}
			return nil, fmt.Errorf("o arquivo tem conteúdo depois da NFS-e")
		default:
			return nil, fmt.Errorf("o arquivo tem conteúdo depois da NFS-e")
		}
	}
	if n.XMLName.Local != "NFSe" || n.XMLName.Space != Namespace {
		return nil, fmt.Errorf("o XML não é uma NFS-e do padrão nacional (raiz NFSe do namespace %s)", Namespace)
	}
	inf := n.Inf
	if !strings.HasPrefix(inf.ID, "NFS") || !chaveValida(inf.ID[3:], LeiauteDoXML(b)) {
		return nil, fmt.Errorf("a NFS-e não traz a chave de acesso de 50 caracteres no Id de infNFSe")
	}
	if c := strings.TrimSpace(inf.CStat); c != "" && c != "100" {
		return nil, fmt.Errorf("a NFS-e não está autorizada (cStat %s)", c)
	}
	d := inf.DPS.Inf
	l := &Lida{
		Chave: inf.ID[3:], NumeroNFSe: strings.TrimSpace(inf.NNFSe), CStat: strings.TrimSpace(inf.CStat), Assinada: n.Signature != nil,
		Serie: strings.TrimSpace(d.Serie), NumeroDPS: strings.TrimSpace(d.NDPS), Substitui: strings.TrimSpace(d.Subst.Ch), Prestador: inf.Emit.pessoa(),
		CodMunIncid: strings.TrimSpace(inf.CLocIncd), NomeMunIncid: strings.TrimSpace(inf.XLocInc), CodMunPrest: strings.TrimSpace(d.Serv.CLocPrestacao),
		CodTribNac: strings.TrimSpace(d.Serv.CTribNac), CodTribMun: strings.TrimSpace(d.Serv.CTribMun), NBS: strings.TrimSpace(d.Serv.CNBS),
		Descricao: strings.TrimSpace(d.Serv.XDescServ), InfoComp: strings.TrimSpace(d.Serv.XInfComp),
		VServ: strings.TrimSpace(d.Valores.VServ), VDescIncond: strings.TrimSpace(d.Valores.VDescIncond), VDescCond: strings.TrimSpace(d.Valores.VDescCond), VDeducao: strings.TrimSpace(texto.Primeiro(d.Valores.VDR, d.Valores.VAjusteISS)),
		VBC: strings.TrimSpace(inf.Valores.VBC), AliquotaISS: strings.TrimSpace(inf.Valores.PAliqAplic), VISS: strings.TrimSpace(inf.Valores.VISSQN),
		VTotalRet: strings.TrimSpace(inf.Valores.VTotalRet), VLiq: strings.TrimSpace(inf.Valores.VLiq),
		VRetIRRF: strings.TrimSpace(d.Valores.VRetIRRF), VRetCSLL: strings.TrimSpace(d.Valores.VRetCSLL), VRetCP: strings.TrimSpace(d.Valores.VRetCP),
		VPis: strings.TrimSpace(d.Valores.VPis), VCofins: strings.TrimSpace(d.Valores.VCofins), TpRetPisCofins: d.Valores.TpRetPisCofins,
	}
	if l.Prestador.Documento() == "" {
		return nil, fmt.Errorf("a NFS-e não informa o CNPJ ou o CPF do prestador (emit)")
	}
	if d.Toma != nil {
		t := d.Toma.pessoa()
		l.Tomador = &t
	}
	if m := d.Valores.Mun; m != nil {
		l.TribISSQN, l.TpRetISSQN, l.TpImunidade, l.TpSusp, l.ProcSusp = m.TribISSQN, m.TpRetISSQN, m.TpImunidade, m.TpSusp, strings.TrimSpace(m.NProcesso)
		l.ReducaoBM = strings.TrimSpace(m.VRedBCBM) != ""
	}
	switch strings.TrimSpace(inf.AmbGer) {
	case "1":
		l.Ambiente = 1
	case "2":
		l.Ambiente = 2
	default:
		if d.TpAmb == "1" {
			l.Ambiente = 1
		} else {
			l.Ambiente = 2
		}
	}
	l.ProcessadaEm = lerData(inf.DhProc)
	l.EmitidaEm = lerData(d.DhEmi)
	if l.EmitidaEm.IsZero() {
		l.EmitidaEm = l.ProcessadaEm
	}
	if l.EmitidaEm.IsZero() {
		return nil, fmt.Errorf("a NFS-e não informa a data de emissão (dhEmi ou dhProc) em formato válido")
	}
	if l.ProcessadaEm.IsZero() {
		l.ProcessadaEm = l.EmitidaEm
	}
	l.Competencia = strings.TrimSpace(d.DCompet)
	if _, ok := br.DataISO(l.Competencia); !ok {
		l.Competencia = l.EmitidaEm.Format("2006-01-02")
	}
	if l.VServ == "" || !valorOK(l.VServ) {
		return nil, fmt.Errorf("a NFS-e não informa o valor dos serviços (vServ) em formato válido")
	}
	return l, nil
}

func lerData(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func valorOK(s string) bool {
	_, ok := numpkg.Texto(s)
	return ok && !strings.ContainsAny(s, "eE+-,")
}

// simplificar corta a mensagem do decodificador a uma linha curta, sem trechos do arquivo.
func simplificar(err error) string {
	m := err.Error()
	m = texto.LimitarBytes(m, 160)
	return m
}
