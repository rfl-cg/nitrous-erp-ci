package sefaz

import "testing"

func TestTextosXML(t *testing.T) {
	trecho := []byte(`<IPI><IPITrib> <vIPI>10<!--x-->5</vIPI><pIPI><![CDATA[1]]>2.5</pIPI><vBC>3<!--a--><![CDATA[0]]><!--b-->0</vBC></IPITrib></IPI>`)
	lidos := map[string]string{}
	TextosXML(trecho, func(nome, texto string) { lidos[nome] = texto })
	for nome, esperado := range map[string]string{"vIPI": "105", "pIPI": "12.5", "vBC": "300", "IPITrib": "", "IPI": ""} {
		if lidos[nome] != esperado {
			t.Errorf("%s: esperava %q, veio %q", nome, esperado, lidos[nome])
		}
	}
}
