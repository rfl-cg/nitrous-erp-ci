package sefaz

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"testing"

	"nitrous/api/internal/fiscal"
)

// Padrões copiados literalmente de leiauteNFe_v4.00.xsd (qrCode, xs:pattern),
// sem as alternativas V1 e sem o &amp; trocado por &. O XSD manda o match inteiro,
// por isso a regex é ancorada com ^ e $.
var (
	// <!--QRCODE V2 ONLINE-->
	xsdQRV2Online = regexp.MustCompile(`^((HTTPS?|https?)://.*\?p=([0-9]{34}(1|3|4)[0-9]{9})\|[2]\|[1-2]\|(0|[1-9]{1}([0-9]{1,5})?)\|[A-Fa-f0-9]{40})$`)
	// <!--QRCODE V2 OFFLINE-->
	xsdQRV2Offline = regexp.MustCompile(`^((HTTPS?|https?)://.*\?p=([0-9]{34}9[0-9]{9})\|[2]\|[1-2]\|([0]{1}[1-9]{1}|[1-2]{1}[0-9]{1}|[3]{1}[0-1]{1})\|(0|0\.[0-9]{2}|[1-9]{1}[0-9]{0,12}(\.[0-9]{2})?)\|[A-Fa-f0-9]{56}\|(0|[1-9]{1}([0-9]{1,5})?)\|[A-Fa-f0-9]{40})$`)
)

// O cIdToken do QR v2 vai sem zeros à esquerda (XSD: 0 ou 1 a 6 dígitos), por isso
// "000001" é recusado pelo padrão. Os limites 1 e 999999 cobrem o intervalo do cadastro.
func TestQRCodeAtendeXSD(t *testing.T) {
	for _, id := range []int{1, 999999} {
		cfg := ConfigNFCe{IDToken: id, CSC: "SEGREDO-TESTE", URLQRCode: "https://consulta.nitrous.test/qr"}

		n := notaTeste()
		n.Modelo = 65
		n.TipoEmissao = 1
		k, _, err := GerarChave(n)
		if err != nil {
			t.Fatal(err)
		}
		q, err := QRCode(k, fiscal.Homologacao, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !xsdQRV2Online.MatchString(q) {
			t.Fatalf("IDToken %d: QR online fora do XSD: %s", id, q)
		}
		want := fmt.Sprintf("|2|2|%d|", id)
		if !regexp.MustCompile(regexp.QuoteMeta(want)).MatchString(q) {
			t.Fatalf("IDToken %d: cIdToken incorreto no QR online: %s", id, q)
		}

		n.TipoEmissao = 9
		n.DataContingencia = n.Emissao
		n.JustificativaContingencia = "Indisponibilidade de comunicação com SEFAZ"
		k, _, err = GerarChave(n)
		if err != nil {
			t.Fatal(err)
		}
		digest := base64.StdEncoding.EncodeToString(make([]byte, 20))
		q, err = QRCodeOffline(k, fiscal.Homologacao, n.Emissao, "10.00", digest, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !xsdQRV2Offline.MatchString(q) {
			t.Fatalf("IDToken %d: QR offline fora do XSD: %s", id, q)
		}
	}
}

// Prova que o padrão do XSD não é frouxo: o mesmo QR com cIdToken de 6 dígitos (formato do gonfe) é recusado.
func TestQRCodeXSDRecusaCIdTokenComZeros(t *testing.T) {
	n := notaTeste()
	n.Modelo = 65
	n.TipoEmissao = 1
	k, _, err := GerarChave(n)
	if err != nil {
		t.Fatal(err)
	}
	cfg := ConfigNFCe{IDToken: 1, CSC: "SEGREDO-TESTE", URLQRCode: "https://consulta.nitrous.test/qr"}
	q, err := QRCode(k, fiscal.Homologacao, cfg)
	if err != nil {
		t.Fatal(err)
	}
	padded := regexp.MustCompile(`\|2\|2\|1\|`).ReplaceAllString(q, "|2|2|000001|")
	if padded == q || xsdQRV2Online.MatchString(padded) {
		t.Fatalf("padrão do XSD deveria recusar cIdToken com zeros à esquerda: %s", padded)
	}
}
