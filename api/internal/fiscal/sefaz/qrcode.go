package sefaz

import (
	"crypto/sha1" // Exigência do protocolo QR Code versão 2.
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/rede"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/beevik/etree"
)

// ConfigNFCe é fornecida por empresa e ambiente. CSC é segredo: nunca registrar.
// As URLs devem vir da tabela oficial de QR/consulta da UF (não do webservice).
type ConfigNFCe struct {
	QRVersao3                   bool
	IDToken                     int
	CSC, URLQRCode, URLConsulta string
}

func (c ConfigNFCe) String() string   { return "ConfigNFCe{credenciais omitidas}" }
func (c ConfigNFCe) GoString() string { return c.String() }

// URLsConsultaNFCe contém somente endereços conferidos em fontes oficiais.
// Para outras UFs, a camada de configuração deve informar URLs explicitamente.
// Não há fallback para outro estado: o contribuinte precisa conferir sua UF.
func URLsConsultaNFCe(uf string, amb fiscal.Ambiente) (qr, consulta string, err error) {
	if amb != fiscal.Producao && amb != fiscal.Homologacao {
		return "", "", fmt.Errorf("ambiente inválido")
	}
	switch uf {
	case "BA":
		if amb == fiscal.Homologacao {
			return "http://hnfe.sefaz.ba.gov.br/servicos/nfce/qrcode.aspx", "http://hinternet.sefaz.ba.gov.br/nfce/consulta", nil
		}
		return "http://nfe.sefaz.ba.gov.br/servicos/nfce/qrcode.aspx", "http://www.sefaz.ba.gov.br/nfce/consulta", nil
	case "SP":
		host := "www.nfce.fazenda.sp.gov.br"
		if amb == fiscal.Homologacao {
			host = "www.homologacao.nfce.fazenda.sp.gov.br"
		}
		return "https://" + host + "/qrcode", "https://" + host + "/NFCeConsultaPublica", nil
	case "MG":
		host := "portalsped.fazenda.mg.gov.br"
		if amb == fiscal.Homologacao {
			host = "hportalsped.fazenda.mg.gov.br"
		}
		return "https://portalsped.fazenda.mg.gov.br/portalnfce/sistema/qrcode.xhtml", "https://" + host + "/portalnfce", nil
	case "DF":
		return "http://www.fazenda.df.gov.br/nfce/qrcode", "http://www.fazenda.df.gov.br/nfce/consulta", nil
	case "PE":
		host := "nfce.sefaz.pe.gov.br"
		if amb == fiscal.Homologacao {
			host = "nfcehomolog.sefaz.pe.gov.br"
		}
		return "http://" + host + "/nfce/consulta", "http://" + host + "/nfce/consulta", nil
	default:
		return "", "", fmt.Errorf("URLs de QR Code e consulta de %s precisam ser configuradas e homologadas", uf)
	}
}
func QRCode(chave string, amb fiscal.Ambiente, c ConfigNFCe) (string, error) {
	if err := ValidarChave(chave); err != nil {
		return "", err
	}
	if chave[20:22] != "65" || chave[34:35] != "1" {
		return "", fmt.Errorf("QR Code v2 disponível somente para NFC-e online")
	}
	return montarQR(chave+"|2|"+strconv.Itoa(int(amb))+"|"+strconv.Itoa(c.IDToken), amb, c)
}

// QRCodeOffline usa o texto base64 de DigestValue convertido para HEX (56 caracteres),
// não os 20 bytes do digest decodificado. Manual DANFE NFC-e v6, seção 4.3.5.
func QRCodeOffline(chave string, amb fiscal.Ambiente, emissao time.Time, total, digest string, c ConfigNFCe) (string, error) {
	if err := ValidarChave(chave); err != nil {
		return "", err
	}
	if chave[20:22] != "65" || chave[34:35] != "9" || emissao.IsZero() || emissao.Format("0601") != chave[2:6] {
		return "", fmt.Errorf("dados de QR offline incompatíveis com a chave")
	}
	if !totalQROffline.MatchString(total) {
		return "", fmt.Errorf("total do QR offline deve ter duas casas decimais")
	}
	decoded, err := base64.StdEncoding.DecodeString(digest)
	if err != nil || len(decoded) != 20 || len(digest) != 28 {
		return "", fmt.Errorf("DigestValue SHA1 inválido")
	}
	p := chave + "|2|" + strconv.Itoa(int(amb)) + "|" + emissao.Format("02") + "|" + total + "|" + strings.ToUpper(hex.EncodeToString([]byte(digest))) + "|" + strconv.Itoa(c.IDToken)
	return montarQR(p, amb, c)
}

var totalQROffline = regexp.MustCompile(`^[0-9]{1,13}\.[0-9]{2}$`)

func montarQR(p string, amb fiscal.Ambiente, c ConfigNFCe) (string, error) {
	if (amb != fiscal.Producao && amb != fiscal.Homologacao) || c.IDToken < 1 || c.IDToken > 999999 || c.CSC == "" {
		return "", fmt.Errorf("ambiente, ID do token ou CSC inválido")
	}
	hash := sha1.Sum([]byte(p + c.CSC))
	// token:ok o QR Code v2 da NFC-e exige SHA-1 (não SHA-256) em maiúsculas; formato do fisco, não o resumo do token.HashHexDe
	return urlQR(c.URLQRCode, p+"|"+strings.ToUpper(fmt.Sprintf("%x", hash)))
}

func urlQR(base, p string) (string, error) {
	u, motivo := rede.ValidarURL(base, rede.Regras{ExigeHost: true})
	if motivo != rede.URLOk {
		return "", fmt.Errorf("URL do QR Code inválida")
	}
	// O esquema oficial exige "?p=" como única query; uma URL base que já tenha "?" não é montável.
	if strings.Contains(base, "?") {
		return "", fmt.Errorf("URL do QR Code não pode ter query (?): informe só o endereço base")
	}
	// O esquema oficial do qrCode exige "?p=" e as barras verticais literais, sem %7C.
	u.RawQuery = "p=" + p
	return u.String(), nil
}

// QRCodeV3 monta o endereço da NFC-e online conforme a NT 2025.001, §04.
func QRCodeV3(chave string, amb fiscal.Ambiente, base string) (string, error) {
	p, err := parametrosQRV3(chave, amb, '1')
	if err != nil {
		return "", err
	}
	return urlQR(base, p)
}

func parametrosQRV3(chave string, amb fiscal.Ambiente, emissao byte) (string, error) {
	if err := ValidarChave(chave); err != nil {
		return "", err
	}
	if chave[20:22] != "65" || chave[34] != emissao || (amb != fiscal.Producao && amb != fiscal.Homologacao) {
		return "", fmt.Errorf("chave ou ambiente incompatível com o QR Code v3")
	}
	return chave + "|3|" + strconv.Itoa(int(amb)), nil
}

// qrCodeV3Offline usa os campos do XML assinado e o mesmo A1 da NFC-e.
func qrCodeV3Offline(chave string, amb fiscal.Ambiente, emissao time.Time, inf *etree.Element, cfg ConfigNFCe, cert *Certificado) (string, error) {
	p, err := parametrosQRV3(chave, amb, '9')
	if err != nil {
		return "", err
	}
	total := inf.FindElement("total/ICMSTot/vNF").Text()
	if emissao.IsZero() || emissao.Format("0601") != chave[2:6] || !totalQROffline.MatchString(total) {
		return "", fmt.Errorf("data ou total incompatível com o QR Code v3 offline")
	}
	tipo, doc := destinatarioQRV3(inf.SelectElement("dest"))
	p += "|" + emissao.Format("02") + "|" + total + "|" + tipo + "|" + doc
	assinatura, err := cert.assinarSHA1([]byte(p))
	if err != nil {
		return "", err
	}
	return urlQR(cfg.URLQRCode, p+"|"+base64.StdEncoding.EncodeToString(assinatura))
}

// Manual DANFE NFC-e v6.0, §4.4.2: o documento estrangeiro fica vazio no QR.
func destinatarioQRV3(dest *etree.Element) (tipo, doc string) {
	if dest != nil {
		for i, campo := range [...]string{"CNPJ", "CPF", "idEstrangeiro"} {
			if el := dest.SelectElement(campo); el != nil && el.Text() != "" {
				if i == 2 {
					return "3", ""
				}
				return strconv.Itoa(i + 1), el.Text()
			}
		}
	}
	return "", ""
}
