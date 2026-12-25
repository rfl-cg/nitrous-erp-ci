package br

import "testing"

func FuzzDocumentosBrasileiros(f *testing.F) {
	for _, s := range []string{"", "529.982.247-25", "11.444.777/0001-61", "12.abc.345/01de-35", "+55 (11) 91234-5678", "01001-000", "１２３"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 512 {
			return
		}
		doc, digitos, cep := Doc(s), Digits(s), FormatCEP(s)
		if Doc(doc) != doc || Digits(digitos) != digitos || FormatCEP(cep) != cep {
			t.Fatal("normalização não idempotente")
		}
		if ValidCPF(s) != ValidCPF(digitos) || ValidCNPJ(s) != ValidCNPJ(doc) {
			t.Fatal("validação mudou após normalização")
		}
		if ValidCPF(s) && !ValidCPF(FormatDoc(digitos)) {
			t.Fatal("CPF formatado perdeu a validade")
		}
		if ValidCNPJ(s) && !ValidCNPJ(FormatDoc(doc)) {
			t.Fatal("CNPJ formatado perdeu a validade")
		}
	})
}
