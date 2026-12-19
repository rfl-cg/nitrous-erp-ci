package contabilidade

import (
	"os"
	"testing"
)

// Mesmo XML de exemplo que o estoque e a importação de notas leem (fiscal/testdata): a conferência do contador o lê igual.
func TestLerNFeDoExemplo(t *testing.T) {
	b, err := os.ReadFile("../fiscal/testdata/nfe_compra.xml")
	if err != nil {
		t.Fatal(err)
	}
	nfe, err := lerNFe(string(b))
	if err != nil || nfe == nil {
		t.Fatalf("lerNFe: %v", err)
	}
	inf := nfe.InfNFe
	if inf.Emit.CNPJ != "12345678000195" || inf.Emit.XNome != "EMPRESA DE TESTE" || inf.Total.ICMSTot.VNF != "20.00" || len(inf.Det) != 1 {
		t.Fatalf("nota lida: %+v", inf)
	}
	ic := umGrupo(inf.Det[0].Imposto.ICMS)
	if ic.CST != "102" || !ic.CSOSN || ic.Orig != "0" {
		t.Fatalf("grupo do ICMS: %+v", ic)
	}
}

func TestLerNFeLenienteELeNFeSolta(t *testing.T) {
	// sem infNFe ou com raiz qualquer a leitura não falha: a coleta decide o que fazer com a nota vazia
	if nfe, err := lerNFe(`<NFe><infNFe><emit><CNPJ>1</CNPJ></emit></infNFe></NFe>`); err != nil || nfe.InfNFe.Emit.CNPJ != "1" {
		t.Fatalf("NFe solta: %+v %v", nfe, err)
	}
	if nfe, err := lerNFe(`<qualquer/>`); err != nil || len(nfe.InfNFe.Det) != 0 {
		t.Fatalf("raiz qualquer: %+v %v", nfe, err)
	}
	if _, err := lerNFe(`não é xml`); err == nil {
		t.Fatal("texto que não é XML devia dar erro")
	}
}
