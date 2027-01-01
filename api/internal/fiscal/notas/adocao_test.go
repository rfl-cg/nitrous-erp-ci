package notas

import (
	"strings"
	"testing"
)

// X-09d: atributo repetido no mesmo elemento (mesmo namespace e nome local) é recusado na higiene. Lido pelo caminho real
// (lerXMLAdocao): o etree, sem essa opção, fundiria os repetidos e ficaria só com o último valor.
func TestHigieneRecusaAtributoRepetido(t *testing.T) {
	for _, xml := range []string{
		`<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00" versao="4.00"/>`,
		`<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe1" versao="4.00" Id="NFe2"/></NFe></nfeProc>`,
	} {
		d, rec := lerXMLAdocao([]byte(xml))
		if rec != nil {
			t.Fatalf("o XML de teste deveria ler: %v", rec)
		}
		if r := higiene(d.Root(), true); r == nil || !strings.Contains(r.motivo, "repete o atributo") {
			t.Fatalf("atributo repetido deveria ser recusado: %v", r)
		}
	}
	d, rec := lerXMLAdocao([]byte(`<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe1" versao="4.00"/></NFe></nfeProc>`))
	if rec != nil {
		t.Fatalf("o XML de teste deveria ler: %v", rec)
	}
	if r := higiene(d.Root(), true); r != nil {
		t.Fatalf("sem atributo repetido, a higiene deveria passar: %v", r)
	}
}
