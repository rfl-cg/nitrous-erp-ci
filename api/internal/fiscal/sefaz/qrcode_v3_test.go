package sefaz

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha1"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/beevik/etree"

	"nitrous/api/internal/fiscal"
)

func TestQRCodeV3PL010h(t *testing.T) {
	const base = "https://consulta.nitrous.test/qr"
	cfg := ConfigNFCe{QRVersao3: true, URLQRCode: base, URLConsulta: "https://consulta.nitrous.test/chave"}
	c, _ := clienteOficial(t, 65, cfg)

	for _, tc := range []struct {
		nome, documento, sufixo string
		tipoEmissao             int
	}{
		{"online", "", "", 1},
		{"offline anônimo", "", "|08|10.00||", 9},
		{"offline CPF", "01234567890", "|08|10.00|2|01234567890", 9},
		{"offline CNPJ", "01234567000189", "|08|10.00|1|01234567000189", 9},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			n := notaTeste()
			n.Modelo, n.TipoEmissao, n.Destinatario = 65, tc.tipoEmissao, nil
			if tc.documento != "" {
				n.Destinatario = &fiscal.Destinatario{Documento: tc.documento, Nome: "Consumidor Teste", IndicadorIE: 9}
			}
			ctx := context.Background()
			var xml []byte
			var chave string
			if n.TipoEmissao == 9 {
				n.DataContingencia, n.JustificativaContingencia = n.Emissao, "Indisponibilidade de comunicação com SEFAZ"
				doc, err := c.PrepararOffline(ctx, n) // valida em PL 010h antes de devolver o XML
				if err != nil {
					t.Fatal(err)
				}
				xml, chave = doc.XML, doc.Chave
			} else {
				var err error
				xml, chave, err = c.AssinarNota(n)
				if err != nil {
					t.Fatal(err)
				}
				if err := c.validarXSD(ctx, "nfe_v4.00.xsd", xml); err != nil {
					t.Fatal(err)
				}
			}
			d := etree.NewDocument()
			if err := d.ReadFromBytes(xml); err != nil {
				t.Fatal(err)
			}
			qr := d.Root().FindElement("infNFeSupl/qrCode").Text()
			p := chave + "|3|2" + tc.sufixo
			if n.TipoEmissao == 1 {
				if qr != base+"?p="+p {
					t.Fatalf("QR online incorreto: %s", qr)
				}
				return
			}

			// Confere os bytes do payload e a assinatura com a chave pública da NFC-e.
			sig64, ok := strings.CutPrefix(qr, base+"?p="+p+"|")
			if !ok {
				t.Fatalf("parâmetros offline incorretos: %s", qr)
			}
			sig, err := base64.StdEncoding.Strict().DecodeString(sig64)
			if err != nil {
				t.Fatal(err)
			}
			h := sha1.Sum([]byte(p))
			pub := c.cfg.Certificado.Folha().PublicKey.(*rsa.PublicKey)
			if err := rsa.VerifyPKCS1v15(pub, crypto.SHA1, h[:], sig); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestQRCodeV3IdentificacaoEstrangeira(t *testing.T) {
	dest := etree.NewElement("dest")
	dest.CreateElement("idEstrangeiro").SetText("PASSAPORTE123")
	tipo, doc := destinatarioQRV3(dest)
	if tipo != "3" || doc != "" {
		t.Fatalf("destinatário estrangeiro deve ter tipo 3 e documento vazio: %q, %q", tipo, doc)
	}
}
