// Package nfexml declara UMA vez o XML da NF-e recebida (nfeProc > NFe ou NFe) e o lê, sem decidir se o XML «presta».
//
// Antes (DUP-231) o estoque (entrada de compra por XML), a contabilidade (conferência do contador) e fiscal/notas
// (importação de notas) tinham cada um a sua declaração dos mesmos grupos (emit, dest, det, total, transp, cobr, infAdic):
// quando a SEFAZ acrescentava um campo, três pacotes precisavam ser lembrados. Aqui está a união dos campos que os três leem.
// Cada pacote continua com a própria regra em cima da Lida (exigir infNFe@Id, ser leniente, conferir a chave e o protocolo).
//
// Os campos numéricos ficam como TEXTO, como o XML os traz: o estoque guarda o nNF com zeros à esquerda, e a contabilidade lê
// «mod» e «serie» como texto. Quem precisa do número converte com Int/Int64, que recusa o mesmo que o encoding/xml recusava
// quando o campo era int (assim a importação de notas segue dando «XML inválido» para um valor que não é número).
//
// O DANFE (fiscal/notas/danfe_rtc.go) NÃO usa este tipo de propósito: lê só uns 25 campos por caminho (emit>IM, total>IBSCBSTot…)
// e descarta o resto, enquanto a NFe inteira copia o innerxml dos grupos de imposto de cada item (DUP-231, decisão registrada
// em PENDENCIAS.md).
package nfexml

import (
	"bytes"
	"encoding/xml"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/fiscal"
)

// Bruto guarda o texto interno de um grupo cujo nome de folha varia (ICMS00, ICMSSN102, gIBSUF…).
type Bruto struct {
	Inner []byte `xml:",innerxml"`
}

// GrupoImposto é o grupo de um tributo (ICMS, IPI, PIS, COFINS): o texto interno (Inner) e o primeiro subgrupo já lido (Grupos),
// porque o nome do subgrupo varia com a situação (ICMS00, ICMS60, ICMSSN102, PISAliq, IPITrib…).
type GrupoImposto struct {
	Inner  []byte `xml:",innerxml"`
	Grupos []struct {
		XMLName xml.Name
		Orig    string `xml:"orig"`
		CST     string `xml:"CST"`
		CSOSN   string `xml:"CSOSN"`
		VBC     string `xml:"vBC"`
		PICMS   string `xml:"pICMS"`
		PPIS    string `xml:"pPIS"`
		PCOFINS string `xml:"pCOFINS"`
		PIPI    string `xml:"pIPI"`
		VICMS   string `xml:"vICMS"`
		VPIS    string `xml:"vPIS"`
		VCOFINS string `xml:"vCOFINS"`
		VIPI    string `xml:"vIPI"`
		VBCST   string `xml:"vBCST"`
		PICMSST string `xml:"pICMSST"`
		VICMSST string `xml:"vICMSST"`
		PRedBC  string `xml:"pRedBC"`
		VFCPST  string `xml:"vFCPST"`
	} `xml:",any"`
}

// Imposto é o grupo imposto de um item; Inner é o texto de todo o grupo (a entrada de compra soma tags dele).
type Imposto struct {
	Inner  []byte       `xml:",innerxml"`
	ICMS   GrupoImposto `xml:"ICMS"`
	IPI    GrupoImposto `xml:"IPI"`
	PIS    GrupoImposto `xml:"PIS"`
	COFINS GrupoImposto `xml:"COFINS"`
	IBSCBS *struct {
		CST           string `xml:"CST"`
		Classificacao string `xml:"cClassTrib"`
		Grupo         *struct {
			Base   string `xml:"vBC"`
			IBSUF  Bruto  `xml:"gIBSUF"`
			IBSMun Bruto  `xml:"gIBSMun"`
			CBS    Bruto  `xml:"gCBS"`
		} `xml:"gIBSCBS"`
	} `xml:"IBSCBS"`
}

// Endereco é enderEmit e enderDest.
type Endereco struct {
	Lgr    string `xml:"xLgr"`
	Nro    string `xml:"nro"`
	Cpl    string `xml:"xCpl"`
	Bairro string `xml:"xBairro"`
	CMun   string `xml:"cMun"`
	XMun   string `xml:"xMun"`
	UF     string `xml:"UF"`
	CEP    string `xml:"CEP"`
	XPais  string `xml:"xPais"`
	Fone   string `xml:"fone"`
}

// Emit é o emitente (emit) da NF-e.
type Emit struct {
	CNPJ  string   `xml:"CNPJ"`
	CPF   string   `xml:"CPF"`
	XNome string   `xml:"xNome"`
	XFant string   `xml:"xFant"`
	IE    string   `xml:"IE"`
	CRT   string   `xml:"CRT"`
	End   Endereco `xml:"enderEmit"`
}

// NFe é o elemento NFe. As tags casam pelo nome local, sem o namespace.
type NFe struct {
	InfNFe struct {
		ID  string `xml:"Id,attr"`
		Ide struct {
			NatOp  string `xml:"natOp"`
			Mod    string `xml:"mod"`
			Serie  string `xml:"serie"`
			NNF    string `xml:"nNF"`
			DhEmi  string `xml:"dhEmi"`
			DEmi   string `xml:"dEmi"`
			DhSai  string `xml:"dhSaiEnt"`
			TpNF   string `xml:"tpNF"`
			TpImp  string `xml:"tpImp"`
			IdDest string `xml:"idDest"`
			FinNFe string `xml:"finNFe"`
			Final  string `xml:"indFinal"`
			Pres   string `xml:"indPres"`
			TpAmb  string `xml:"tpAmb"`
			NFref  []struct {
				RefNFe string `xml:"refNFe"`
			} `xml:"NFref"`
		} `xml:"ide"`
		Emit Emit `xml:"emit"`
		Dest struct {
			CNPJ  string   `xml:"CNPJ"`
			CPF   string   `xml:"CPF"`
			IdEst string   `xml:"idEstrangeiro"`
			XNome string   `xml:"xNome"`
			IE    string   `xml:"IE"`
			ISUF  string   `xml:"ISUF"`
			IM    string   `xml:"IM"`
			Email string   `xml:"email"`
			IndIE string   `xml:"indIEDest"`
			End   Endereco `xml:"enderDest"`
		} `xml:"dest"`
		Det []struct {
			NItem string `xml:"nItem,attr"`
			Prod  struct {
				CProd string `xml:"cProd"`
				CEAN  string `xml:"cEAN"`
				// unidade tributável (OE-10): o GTIN e a quantidade que a nota declara para o imposto (cEANTrib, uTrib, qTrib)
				CEANTrib  string `xml:"cEANTrib"`
				UTrib     string `xml:"uTrib"`
				QTrib     string `xml:"qTrib"`
				XProd     string `xml:"xProd"`
				NCM       string `xml:"NCM"`
				CEST      string `xml:"CEST"`
				CFOP      string `xml:"CFOP"`
				UCom      string `xml:"uCom"`
				QCom      string `xml:"qCom"`
				VUnCom    string `xml:"vUnCom"`
				VProd     string `xml:"vProd"`
				VUnComLiq string `xml:"vUnComLiq"`
				VProdLiq  string `xml:"vProdLiq"`
				VFrete    string `xml:"vFrete"`
				VSeg      string `xml:"vSeg"`
				VDesc     string `xml:"vDesc"`
				VOutro    string `xml:"vOutro"`
				// rastreabilidade (NF-e 4.00, grupo I80): lote, quantidade, fabricação e validade
				Rastro []struct {
					NLote string `xml:"nLote"`
					QLote string `xml:"qLote"`
					DFab  string `xml:"dFab"`
					DVal  string `xml:"dVal"`
				} `xml:"rastro"`
			} `xml:"prod"`
			Imposto         Imposto                 `xml:"imposto"`
			DFeReferenciado *fiscal.DFeReferenciado `xml:"DFeReferenciado"`
		} `xml:"det"`
		Total struct {
			VProdLiqTot string `xml:"vProdLiqTot"`
			ICMSTot     struct {
				VBC      string `xml:"vBC"`
				VICMS    string `xml:"vICMS"`
				VBCST    string `xml:"vBCST"`
				VST      string `xml:"vST"`
				VProd    string `xml:"vProd"`
				VFrete   string `xml:"vFrete"`
				VSeg     string `xml:"vSeg"`
				VDesc    string `xml:"vDesc"`
				VIPI     string `xml:"vIPI"`
				VPIS     string `xml:"vPIS"`
				VCOFINS  string `xml:"vCOFINS"`
				VOutro   string `xml:"vOutro"`
				VNF      string `xml:"vNF"`
				VTotTrib string `xml:"vTotTrib"`
			} `xml:"ICMSTot"`
		} `xml:"total"`
		Transp struct {
			ModFrete   string `xml:"modFrete"`
			Transporta struct {
				CNPJ   string `xml:"CNPJ"`
				CPF    string `xml:"CPF"`
				XNome  string `xml:"xNome"`
				IE     string `xml:"IE"`
				XEnder string `xml:"xEnder"`
				XMun   string `xml:"xMun"`
				UF     string `xml:"UF"`
			} `xml:"transporta"`
			Vol []struct {
				QVol  string `xml:"qVol"`
				Esp   string `xml:"esp"`
				Marca string `xml:"marca"`
				NVol  string `xml:"nVol"`
				PesoL string `xml:"pesoL"`
				PesoB string `xml:"pesoB"`
			} `xml:"vol"`
		} `xml:"transp"`
		Cobr struct {
			Dup []struct {
				NDup  string `xml:"nDup"`
				DVenc string `xml:"dVenc"`
				VDup  string `xml:"vDup"`
			} `xml:"dup"`
		} `xml:"cobr"`
		Pag struct {
			Det []struct {
				TPag string `xml:"tPag"`
				VPag string `xml:"vPag"`
				Card struct {
					CAut string `xml:"cAut"`
				} `xml:"card"`
			} `xml:"detPag"`
			VTroco string `xml:"vTroco"`
		} `xml:"pag"`
		InfAdic struct {
			InfCpl    string `xml:"infCpl"`
			InfAdFisc string `xml:"infAdFisco"`
		} `xml:"infAdic"`
	} `xml:"infNFe"`
}

// ProtNFe é o protocolo de autorização que acompanha a NFe dentro do nfeProc.
type ProtNFe struct {
	InfProt struct {
		TpAmb    string `xml:"tpAmb"`
		ChNFe    string `xml:"chNFe"`
		DhRecbto string `xml:"dhRecbto"`
		NProt    string `xml:"nProt"`
		CStat    string `xml:"cStat"`
	} `xml:"infProt"`
}

// Proc é o nfeProc: a NFe e o protocolo.
type Proc struct {
	XMLName xml.Name `xml:"nfeProc"`
	NFe     NFe      `xml:"NFe"`
	ProtNFe ProtNFe  `xml:"protNFe"`
}

// Lida é o que Ler devolve. Não diz se o XML é uma NF-e válida: cada pacote aplica a própria regra (infNFe@Id, chave, protocolo).
type Lida struct {
	NFe  NFe
	Raiz string // nome local do elemento raiz (nfeProc, NFe ou outro: Ler não recusa raiz nenhuma)

	Protocolo      string // nProt; vazio sem o nfeProc
	ChaveProtocolo string // chNFe do protocolo
	CStat          int
	Recebida       time.Time // dhRecbto; zero se faltar ou não for RFC 3339
	TemProc        bool      // o nfeProc traz protocolo (nProt)
	// ErroProtocolo é preenchido quando cStat ou tpAmb do protocolo não são números: quem exige o protocolo (a importação de
	// notas) recusa o XML; quem só lê a nota ignora.
	ErroProtocolo error
}

// Ler lê o XML recebido: nfeProc > NFe, NFe solta ou qualquer outra raiz decodificada como NFe (a conferência do contador é
// leniente). Devolve o erro do encoding/xml (XML truncado, charset não suportado, vazio); não confere infNFe nem a chave.
func Ler(conteudo []byte) (Lida, error) {
	d := xml.NewDecoder(bytes.NewReader(conteudo))
	for {
		token, err := d.Token()
		if err != nil {
			return Lida{}, err
		}
		raiz, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		out := Lida{Raiz: raiz.Name.Local}
		if out.Raiz == "nfeProc" {
			var proc Proc
			if err := d.DecodeElement(&proc, &raiz); err != nil {
				return Lida{}, err
			}
			out.NFe = proc.NFe
			inf := proc.ProtNFe.InfProt
			out.ChaveProtocolo, out.Protocolo = inf.ChNFe, inf.NProt
			out.TemProc = out.Protocolo != ""
			out.Recebida, _ = time.Parse(time.RFC3339, inf.DhRecbto)
			if out.CStat, err = Int(inf.CStat); err != nil {
				out.ErroProtocolo = err
			} else if _, err = Int(inf.TpAmb); err != nil {
				out.ErroProtocolo = err
			}
			return out, nil
		}
		if err := d.DecodeElement(&out.NFe, &raiz); err != nil {
			return Lida{}, err
		}
		return out, nil
	}
}

// Chave é a chave de acesso da NFe: o infNFe@Id sem o prefixo «NFe».
func (n NFe) Chave() string { return strings.TrimPrefix(n.InfNFe.ID, "NFe") }

// Int converte um campo numérico do XML como o encoding/xml convertia um campo int: vazio vale 0 e o resto precisa ser um
// inteiro (espaços nas pontas são aceitos).
func Int(texto string) (int, error) {
	n, err := Int64(texto)
	return int(n), err
}

// Int64 é o Int de 64 bits.
func Int64(texto string) (int64, error) {
	if texto == "" {
		return 0, nil
	}
	return strconv.ParseInt(strings.TrimSpace(texto), 10, 64)
}
