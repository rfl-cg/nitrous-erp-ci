package sefaz

import (
	"bytes"
	"compress/gzip"
	"crypto"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/beevik/etree"

	"nitrous/api/internal/fiscal"
)

func FuzzDistribuicaoDFe(f *testing.F) {
	// Mesmo lote de resumo usado pelo teste de distribuição nacional.
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, err := gz.Write([]byte(`<resNFe><chNFe>35261112345678000195550010000001231123456788</chNFe></resNFe>`))
	if err != nil {
		f.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		f.Fatal(err)
	}
	lote := func(z string) string {
		return fmt.Sprintf(`<retDistDFeInt><cStat>138</cStat><loteDistDFeInt><docZip NSU="000000000000001" schema="resNFe_v1.01.xsd">%s</docZip></loteDistDFeInt></retDistDFeInt>`, z)
	}
	f.Add(false, []byte(lote(base64.StdEncoding.EncodeToString(buf.Bytes()))))
	f.Add(true, buf.Bytes())
	f.Add(false, []byte(lote("!")))
	f.Fuzz(func(t *testing.T, compactado bool, data []byte) {
		if len(data) > 64<<10 {
			return
		}
		if compactado {
			// Mantém o envelope válido para chegar à descompactação com bytes mutados.
			data = []byte(lote(base64.StdEncoding.EncodeToString(data)))
		}
		doc := etree.NewDocument()
		if doc.ReadFromBytes(data) != nil || doc.Root() == nil {
			return
		}
		var dist fiscal.Distribuicao
		if err := lerLote(doc.Root(), &dist); err != nil {
			return
		}
		if compactado && len(dist.Documentos) != 1 {
			t.Fatal("o envelope contém exatamente um documento")
		}
		for _, d := range dist.Documentos {
			if len(d.XML) > 5<<20 {
				t.Fatal("documento distribuído acima do limite")
			}
			if compactado && (d.NSU != "000000000000001" || d.Schema != "resNFe_v1.01.xsd") {
				t.Fatal("metadados do documento mudaram")
			}
		}
	})
}

func FuzzAssinaturaFiscalRecebida(f *testing.F) {
	cert := certificadoTeste(f)
	c := Cliente{cfg: Config{Certificado: cert, NFCe: ConfigNFCe{
		IDToken: 1, CSC: "ABCDEF123456", URLQRCode: "https://www.sefaz.exemplo.test/nfce/qrcode", URLConsulta: "https://www.sefaz.exemplo.test/nfce/consulta",
	}}}
	for _, modelo := range []int{55, 65} {
		n := notaTeste()
		n.Modelo = modelo
		if modelo == 65 {
			n.Destinatario = nil
		}
		xml, _, err := c.prepararNota(n)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(false, xml)
	}
	nfse, err := os.ReadFile("../danfse/testdata/nfse_autorizada.xml")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(true, nfse)
	f.Add(true, assinarFiscalTeste(f, cert.chave, nfse, cert.Folha(), "infNFSe", crypto.SHA256))
	f.Add(true, []byte{})
	f.Add(false, []byte{})
	f.Fuzz(func(t *testing.T, servico bool, xml []byte) {
		if len(xml) > 64<<10 {
			return
		}
		elemento := "infNFe"
		var ver *VerificacaoXML
		if servico {
			elemento = "infNFSe"
			ver = VerificarNFSeRecebida(xml)
			if len(bytes.TrimSpace(xml)) == 0 {
				if ver != nil {
					t.Fatal("NFS-e vazia recebeu resultado de verificação")
				}
				return
			}
		} else {
			ver = VerificarNFeRecebida(xml)
		}
		if ver == nil || ver.Status == "" {
			t.Fatal("verificação de XML sem resultado")
		}
		switch ver.Status {
		case "invalida", "sem_assinatura", "cadeia_nao_confiavel":
		case "valida", "identidade_nao_verificada":
			// O certificado de teste é autoassinado, fora da ICP-Brasil: nenhuma
			// mutação pode fazer a cadeia ser aceita.
			t.Fatalf("XML fora da ICP-Brasil aceito como %q", ver.Status)
		default:
			t.Fatalf("status desconhecido: %q", ver.Status)
		}
		if err := VerificarAssinatura(xml, elemento, nil); err != nil && !errors.Is(err, ErrAssinatura) {
			t.Fatalf("erro sem classificação da assinatura: %v", err)
		}
	})
}
