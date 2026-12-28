package itens

import (
	"testing"

	"nitrous/api/internal/platform/br"
)

func FuzzEAN13(f *testing.F) {
	for _, s := range []string{"200000000001", "210000000001", "7891000100104", "96385074", "036000291452", "10012345000017", "SEM GTIN", "", "１２３"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 512 {
			return
		}
		if ValidEAN13(s) && (len(s) != 13 || br.Digits(s) != s || EAN13(s[:12]) != s) {
			t.Fatal("EAN-13 aceito não é canônico")
		}
		base := br.Digits(s)
		if br.SoDigitos(s) != (s != "" && s == base) {
			t.Fatal("classificação de código numérico divergiu dos dígitos ASCII")
		}
		switch len(base) {
		case 8, 12, 13, 14:
			soma := 0
			for i, c := range []byte(base) {
				peso := 1
				if (len(base)-i)%2 == 0 {
					peso = 3
				}
				soma += int(c-'0') * peso
			}
			if gtinOK(base) != (soma%10 == 0) {
				t.Fatal("validação do GTIN divergiu da soma ponderada incluindo o DV")
			}
		}
		if len(base) == 13 {
			base = base[:12]
		}
		if len(base) == 12 {
			c := EAN13(base)
			if len(c) != 13 || c[:12] != base || !ValidEAN13(c) {
				t.Fatal("EAN-13 gerado é inválido")
			}
			dvErrado := '0' + (c[12]-'0'+1)%10
			if ValidEAN13(base + string(dvErrado)) {
				t.Fatal("aceitou EAN-13 com DV alterado")
			}
		}
	})
}
