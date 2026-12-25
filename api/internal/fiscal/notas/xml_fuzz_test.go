package notas

import (
	"os"
	"testing"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
)

func FuzzLerNFeXML(f *testing.F) {
	xml, err := os.ReadFile("../testdata/nfe_compra.xml")
	if err != nil {
		f.Fatal(err)
	}
	if _, err := lerNFeXML(xml); err != nil {
		f.Fatal(err)
	}
	f.Add(xml)
	f.Add([]byte(`<NFe><infNFe Id="NFe35261112345678000195550010000001231123456788"/></NFe>`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64<<10 {
			return
		}
		if nota, err := lerNFeXML(data); err == nil && fiscal.ValidarChave(nota.chave) != nil {
			t.Fatal("documento aceito com chave inválida")
		}
	})
}

func FuzzInscricaoEstadual(f *testing.F) {
	for _, ie := range []string{"123456789", "ISENTO", "isento", "", "123.456.789", "１２３"} {
		f.Add(ie)
	}
	f.Fuzz(func(t *testing.T, ie string) {
		if len(ie) > 512 {
			return
		}
		// O cadastro verifica o formato da IE, sem calcular DV por UF.
		esperado := ie == "ISENTO" || (len(ie) >= 2 && len(ie) <= 14 && br.Digits(ie) == ie)
		if reIE.MatchString(ie) != esperado {
			t.Fatalf("validação do formato divergiu para %q", ie)
		}
	})
}
