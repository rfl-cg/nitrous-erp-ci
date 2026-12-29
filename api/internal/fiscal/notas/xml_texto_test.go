package notas

import "testing"

// A C14N da assinatura ignora comentários e junta CDATA ao texto: o valor lido precisa ser o mesmo que a assinatura cobre.
func TestFolhasTextoDividido(t *testing.T) {
	for nome, trecho := range map[string]string{
		"comentario": `<IPI><IPITrib><CST>5<!--x-->0</CST><vIPI>10<!--x-->5</vIPI></IPITrib></IPI>`,
		"cdata":      `<IPI><IPITrib><CST><![CDATA[5]]>0</CST><vIPI><![CDATA[10]]>5</vIPI></IPITrib></IPI>`,
	} {
		m := folhas([]byte(trecho))
		if m["vIPI"] != "105" || m["CST"] != "50" {
			t.Errorf("%s: esperava vIPI 105 e CST 50, veio %v", nome, m)
		}
	}
	if m := folhas([]byte(`<ICMS><ICMS00><orig>0</orig><orig>2</orig></ICMS00></ICMS>`)); m["orig"] != "0" {
		t.Errorf("vale a primeira ocorrência: %v", m)
	}
}
