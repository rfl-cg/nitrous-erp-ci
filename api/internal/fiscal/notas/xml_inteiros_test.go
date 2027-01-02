package notas

import (
	"os"
	"strings"
	"testing"
)

// DUP-231: a declaração da NF-e é a da nfexml (campos como texto); a importação continua recusando o que não é número,
// como recusava quando os campos eram int.
func TestLerNFeXMLRecusaNumeroInvalido(t *testing.T) {
	b, err := os.ReadFile("../testdata/nfe_compra.xml")
	if err != nil {
		t.Fatal(err)
	}
	ok := string(b)
	l, err := lerNFeXML(b)
	if err != nil || l.ide.Mod != 55 || l.ide.Serie != 1 || l.ide.NNF != 123 || len(l.nItens) != 1 || l.nItens[0] != 1 || !l.autorizada() {
		t.Fatalf("exemplo: %+v %v", l, err)
	}
	for nome, xml := range map[string]string{
		"mod":      strings.Replace(ok, "<mod>55</mod>", "<mod>cinquenta</mod>", 1),
		"nNF":      strings.Replace(ok, "<nNF>123</nNF>", "<nNF>1,5</nNF>", 1),
		"nItem":    strings.Replace(ok, `nItem="1"`, `nItem="um"`, 1),
		"cStat":    strings.Replace(ok, "<cStat>100</cStat>", "<cStat>cem</cStat>", 1),
		"modFrete": strings.Replace(ok, "</total>", "</total><transp><modFrete>x</modFrete></transp>", 1),
	} {
		if _, err := lerNFeXML([]byte(xml)); err == nil || !strings.Contains(err.Error(), "XML de NF-e válido") {
			t.Errorf("%s: esperava «XML de NF-e válido», veio %v", nome, err)
		}
	}
}
