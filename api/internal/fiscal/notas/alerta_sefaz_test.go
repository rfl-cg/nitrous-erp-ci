package notas

import (
	"strings"
	"testing"
)

func TestAlertasDoProc(t *testing.T) {
	msgs := ""
	for _, m := range []string{"Um", "Dois", "Três", "Quatro", "Cinco", "Seis"} {
		msgs += "<cMsg>1</cMsg><xMsg> " + m + " </xMsg>"
	}
	proc := `<?xml version="1.0" encoding="UTF-8"?><nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe/></NFe><protNFe versao="4.00"><infProt><cStat>120</cStat>` + msgs + `</infProt></protNFe></nfeProc>`
	if got := alertasDoProc(proc); strings.Join(got, "|") != "Um|Dois|Três|Quatro|Cinco" {
		t.Fatalf("alertas = %q", got)
	}
	for _, x := range []string{"", "não é xml", `<nfeProc><protNFe><infProt><cStat>100</cStat></infProt></protNFe></nfeProc>`} {
		if got := alertasDoProc(x); got == nil || len(got) != 0 {
			t.Fatalf("%q: alertas = %q", x, got)
		}
	}
	c120, c100 := 120, 100
	if !comAlertaSefaz("autorizada", &c120) || comAlertaSefaz("cancelada", &c120) || comAlertaSefaz("autorizada", &c100) || comAlertaSefaz("autorizada", nil) {
		t.Fatal("comAlertaSefaz")
	}
}
