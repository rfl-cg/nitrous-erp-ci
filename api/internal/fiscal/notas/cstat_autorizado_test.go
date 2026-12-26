package notas

import (
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

// X-29 (NT 2026.002): o XML com protocolo cStat 120 (autorizado com alerta) vale como autorizado, como o 100 e o 150.
func TestLeituraXMLComProtocolo120(t *testing.T) {
	base := "3526011234567800019555001000000001100000001"
	dv, err := sefaz.DigitoVerificador(base)
	if err != nil {
		t.Fatal(err)
	}
	chave := base + strconv.Itoa(dv)
	for _, c := range []struct {
		cstat      int
		autorizada bool
	}{{100, true}, {120, true}, {150, true}, {539, false}, {110, false}} {
		xml := `<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe` + chave + `"/></NFe><protNFe><infProt><tpAmb>2</tpAmb><chNFe>` + chave + `</chNFe><dhRecbto>2026-11-24T10:00:00-03:00</dhRecbto><nProt>135260000000001</nProt><cStat>` + itoa(c.cstat) + `</cStat></infProt></protNFe></nfeProc>`
		l, err := lerNFeXML([]byte(xml))
		if err != nil {
			t.Fatalf("cStat %d: %v", c.cstat, err)
		}
		if l.autorizada() != c.autorizada {
			t.Errorf("cStat %d: autorizada() = %v, esperado %v", c.cstat, l.autorizada(), c.autorizada)
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestRetornoComAlertaGravaMotivoComAlertas(t *testing.T) {
	r := fiscal.Retorno{CStat: 120, XMotivo: "Autorizado o uso da NF-e, com alerta", Alertas: []string{"Destinatário com restrição"}}
	if !r.Autorizada() {
		t.Fatal("cStat 120 deve ser autorização")
	}
	if got := r.MotivoAutorizada(); !strings.Contains(got, "com alerta") || !strings.Contains(got, "Alerta da SEFAZ: Destinatário com restrição") {
		t.Fatalf("motivo sem o alerta: %q", got)
	}
	if got := (fiscal.Retorno{CStat: 100, XMotivo: "Autorizado o uso da NF-e"}).MotivoAutorizada(); got != "Autorizado o uso da NF-e" {
		t.Fatalf("o 100 não muda: %q", got)
	}
}
