package sefaz

import (
	"archive/zip"
	"bytes"
	"crypto/x509"
	_ "embed"
	"encoding/pem"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/beevik/etree"

	"nitrous/api/internal/platform/br"
	textopkg "nitrous/api/internal/platform/texto"
)

// VerificacaoXML registra a avaliação do XML guardado. Ausência do objeto indica que ainda não houve avaliação.
type VerificacaoXML struct {
	Status string `json:"status" enum:"valida,invalida,sem_assinatura,cadeia_nao_confiavel,identidade_nao_verificada"`
	Motivo string `json:"motivo"`
}

//go:embed icpbrasil/ACcompactadox.zip
var arquivoICP []byte

var nomeRaizICP = regexp.MustCompile(`^(Certificado_AC_Raiz|ICP-Brasil(v[0-9]+)?)\.crt$`)
var cadeiaICP = sync.OnceValues(func() (x509.VerifyOptions, error) {
	return lerCadeiaICP(arquivoICP)
})

func lerCadeiaICP(arquivo []byte) (x509.VerifyOptions, error) {
	op := x509.VerifyOptions{
		Roots: x509.NewCertPool(), Intermediates: x509.NewCertPool(),
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}
	err := percorrerICP(arquivo, func(cert *x509.Certificate, raiz bool) {
		if raiz {
			op.Roots.AddCert(cert)
		} else {
			op.Intermediates.AddCert(cert)
		}
	})
	return op, err
}

// percorrerICP visita as AC do pacote do ITI; raiz indica AC-Raiz autoassinada.
func percorrerICP(arquivo []byte, visitar func(cert *x509.Certificate, raiz bool)) error {
	z, err := zip.NewReader(bytes.NewReader(arquivo), int64(len(arquivo)))
	if err != nil {
		return err
	}
	raizes := 0
	for _, f := range z.File {
		dados, err := fs.ReadFile(z, f.Name)
		if err != nil {
			return err
		}
		if bloco, _ := pem.Decode(dados); bloco != nil {
			dados = bloco.Bytes
		}
		cert, err := x509.ParseCertificate(dados)
		if err != nil {
			// O Go não carrega os parâmetros explícitos Brainpool destes quatro certificados.
			switch f.Name {
			case "AC_MRE.crt", "AC-MRE-V1.crt", "ICP-Brasilv4.crt", "ICP-Brasilv13.crt":
				continue
			}
			return fmt.Errorf("%s: %w", f.Name, err)
		}
		if nomeRaizICP.MatchString(f.Name) && cert.IsCA && bytes.Equal(cert.RawSubject, cert.RawIssuer) {
			visitar(cert, true)
			raizes++
		} else if cert.IsCA {
			visitar(cert, false)
		}
	}
	if raizes == 0 {
		return fmt.Errorf("arquivo ICP-Brasil sem certificados raiz")
	}
	return nil
}

// intermediariasICP são as AC intermediárias do pacote do ITI: completam a cadeia do A1 no TLS (completarCadeia).
var intermediariasICP = sync.OnceValues(func() ([]*x509.Certificate, error) {
	var out []*x509.Certificate
	err := percorrerICP(arquivoICP, func(cert *x509.Certificate, raiz bool) {
		if !raiz {
			out = append(out, cert)
		}
	})
	return out, err
})

// raizesTLS confia nas raízes do sistema e nas AC-Raiz da ICP-Brasil. Os webservices
// da SEFAZ-BA (hnfe/nfe.sefaz.ba.gov.br) usam certificado SSL emitido sob a AC-Raiz
// v10, que não está no repositório do sistema operacional.
var raizesTLS = sync.OnceValues(func() (*x509.CertPool, error) {
	return poolTLS(arquivoICP)
})

func poolTLS(arquivo []byte) (*x509.CertPool, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	err = percorrerICP(arquivo, func(cert *x509.Certificate, raiz bool) {
		if raiz {
			pool.AddCert(cert)
		}
	})
	return pool, err
}

// VerificarNFeRecebida avalia a assinatura da NF-e ou NFC-e, inclusive dentro de nfeProc.
func VerificarNFeRecebida(xml []byte) *VerificacaoXML {
	return verificarRecebida(xml, false, cadeiaICP)
}

// VerificarNFSeRecebida avalia a assinatura da NFS-e devolvida pela Sefin.
func VerificarNFSeRecebida(xml []byte) *VerificacaoXML {
	if len(bytes.TrimSpace(xml)) == 0 {
		return nil
	}
	return verificarRecebida(xml, true, cadeiaICP)
}

func verificarRecebida(xml []byte, nfse bool, cadeia func() (x509.VerifyOptions, error)) *VerificacaoXML {
	documento := etree.NewDocument()
	documento.ReadSettings.ValidateInput = true
	if err := documento.ReadFromBytes(textopkg.SemBOMBytes(xml)); err != nil || documento.Root() == nil {
		return &VerificacaoXML{"invalida", "XML ilegível."}
	}
	raiz := documento.Root()
	for _, token := range documento.Child {
		switch dado := token.(type) {
		case *etree.Element:
			if dado == raiz {
				continue
			}
		case *etree.CharData:
			if strings.TrimSpace(dado.Data) == "" {
				continue
			}
		case *etree.Comment, *etree.ProcInst:
			continue
		}
		return &VerificacaoXML{"invalida", "O XML deve conter um único documento, sem DTD ou texto fora da raiz."}
	}
	pai := raiz
	if !nfse && raiz.Tag == "nfeProc" {
		pai = filhoUnico(raiz, "NFe")
		if pai == nil {
			return &VerificacaoXML{"invalida", "O nfeProc deve conter uma única NF-e."}
		}
	}
	tipo, info, espaco := "NFe", "infNFe", "http://www.portalfiscal.inf.br/nfe"
	if nfse {
		tipo, info, espaco = "NFSe", "infNFSe", "http://www.sped.fazenda.gov.br/nfse"
	}

	if !nfse && pai.Tag == "NFe" && !estruturaNFeRecebida(pai) {
		return &VerificacaoXML{"invalida", "A estrutura da NF-e contém um elemento inesperado ou uma NF-e aninhada."}
	}

	// A assinatura da DPS, se presente, é interna e não cobre os dados da NFS-e.
	if len(pai.SelectElements("Signature")) == 0 {
		if !nfse && raiz.Tag == "resNFe" {
			return &VerificacaoXML{"sem_assinatura", "O resumo da distribuição ainda não contém o XML assinado da NF-e."}
		}
		return &VerificacaoXML{"sem_assinatura", "O XML não contém a assinatura do documento fiscal."}
	}
	el := filhoUnico(pai, info)
	if pai.Tag != tipo || pai.NamespaceURI() != espaco || el == nil || el.NamespaceURI() != espaco {
		return &VerificacaoXML{"invalida", "Estrutura do documento fiscal assinado inválida."}
	}
	cert, err := verificarElementoAssinado(el, nil, perfilRecebido, "")
	if err != nil {
		return &VerificacaoXML{"invalida", err.Error()}
	}

	// Os leiautes não têm um carimbo de tempo assinado da assinatura. Use o
	// instante do documento no conteúdo coberto pelo digest, nunca o do envelope.
	data := filhoUnico(filhoUnico(el, "ide"), "dhEmi")
	if nfse {
		data = filhoUnico(el, "dhProc")
	}
	instante, err := time.Parse(time.RFC3339, textoFiscal(data, espaco))
	if err != nil {
		return &VerificacaoXML{"invalida", "O XML assinado não informa um instante fiscal válido."}
	}
	if instante.Before(cert.NotBefore) || instante.After(cert.NotAfter) {
		return &VerificacaoXML{"invalida", "O certificado do assinante estava fora da validade no instante fiscal do XML."}
	}
	if cert.IsCA || (cert.KeyUsage != 0 && cert.KeyUsage&(x509.KeyUsageDigitalSignature|x509.KeyUsageContentCommitment) == 0) {
		return &VerificacaoXML{"invalida", "O certificado não é de um assinante de documentos."}
	}
	op, err := cadeia()
	if err != nil {
		return &VerificacaoXML{"cadeia_nao_confiavel", "Não foi possível carregar os certificados oficiais da ICP-Brasil."}
	}
	op.CurrentTime = instante
	if _, err := cert.Verify(op); err != nil {
		return &VerificacaoXML{"cadeia_nao_confiavel", "Não foi possível validar a cadeia do certificado até uma raiz da ICP-Brasil no instante fiscal do XML."}
	}
	if nfse {
		return &VerificacaoXML{"valida", "A assinatura sobre infNFSe e a cadeia ICP-Brasil conferem no instante fiscal do XML. Isso confirma que o XML veio da Sefin e não foi alterado; não confirma a identidade do prestador."}
	}
	return verificarEmitenteNFe(el, espaco, DocumentoICP(cert))
}

func estruturaNFeRecebida(nfe *etree.Element) bool {
	for _, filho := range nfe.ChildElements() {
		switch filho.Tag {
		case "infNFe", "infNFeSupl", "Signature":
			if filho.FindElement(".//NFe") != nil {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func verificarEmitenteNFe(info *etree.Element, espaco, documento string) *VerificacaoXML {
	emit := filhoUnico(info, "emit")
	cnpj := textoFiscal(filhoUnico(emit, "CNPJ"), espaco)
	cpf := textoFiscal(filhoUnico(emit, "CPF"), espaco)
	switch {
	case cpf != "" && cnpj == "" && br.ValidCPF(cpf):
		if len(documento) != 11 {
			return &VerificacaoXML{"identidade_nao_verificada", "A assinatura sobre infNFe e a cadeia ICP-Brasil conferem, mas o CPF do titular do e-CPF não pôde ser identificado."}
		}
		if documento != cpf {
			return &VerificacaoXML{"invalida", "O CPF do titular do e-CPF não corresponde ao CPF do emitente."}
		}
	case cnpj != "" && cpf == "" && len(cnpj) == 14 && br.ValidCNPJ(cnpj):
		if len(documento) != 14 || documento[:8] != cnpj[:8] {
			return &VerificacaoXML{"invalida", "A raiz do CNPJ do certificado não corresponde à raiz do CNPJ do emitente."}
		}
	default:
		return &VerificacaoXML{"invalida", "O XML assinado não identifica o emitente por um CNPJ ou CPF válido."}
	}
	return &VerificacaoXML{"valida", "A assinatura do emitente sobre infNFe e a cadeia ICP-Brasil conferem no instante fiscal do XML. O protocolo protNFe e o cStat ficam fora dessa assinatura."}
}

func filhoUnico(pai *etree.Element, nome string) *etree.Element {
	if pai == nil {
		return nil
	}
	filhos := pai.SelectElements(nome)
	if len(filhos) != 1 {
		return nil
	}
	return filhos[0]
}

func textoFiscal(el *etree.Element, espaco string) string {
	if el == nil || el.NamespaceURI() != espaco || len(el.ChildElements()) != 0 {
		return ""
	}
	return strings.TrimSpace(el.Text())
}
