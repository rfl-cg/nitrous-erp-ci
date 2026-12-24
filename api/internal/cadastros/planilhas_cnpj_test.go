package cadastros

import "testing"

func TestPlanilhaDetectaCNPJComTresLetras(t *testing.T) {
	in := linhaParaInput([]string{"Documento"}, map[string]string{"Documento": "documento"}, []string{"12ABC345000135"})
	if in.TipoPessoa != "PJ" {
		t.Fatalf("CNPJ alfanum?rico tratado como %s", in.TipoPessoa)
	}
}
