package estoque

import (
	"os"
	"testing"
)

func FuzzLerNFeCompra(f *testing.F) {
	xml, err := os.ReadFile("../fiscal/testdata/nfe_compra.xml")
	if err != nil {
		f.Fatal(err)
	}
	if _, err := lerNFeCompra(xml); err != nil {
		f.Fatal(err)
	}
	f.Add(xml)
	f.Add([]byte(`<NFe><infNFe/></NFe>`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64<<10 {
			return
		}
		if nota, err := lerNFeCompra(data); err == nil && nota.InfNFe.ID == "" {
			t.Fatal("compra aceita sem identificador da NF-e")
		}
	})
}
