package notas

import (
	"context"
	"nitrous/api/internal/fiscal"
	"testing"
)

func TestDistribuicaoSimuladaPorCNPJ(t *testing.T) {
	e := &destinatarioSimulado{estado: novasCiencias()}
	ctx := context.Background()
	a, err := e.Distribuir(ctx, "11222333000181", "000000000000000")
	if err != nil || len(a.Documentos) != 1 {
		t.Fatalf("resumo: %+v %v", a, err)
	}
	_, err = e.Manifestar(ctx, fiscal.Evento{CNPJ: "11222333000181"}, "210210")
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.Distribuir(ctx, "11222333000181", a.UltNSU)
	if err != nil || len(b.Documentos) != 1 {
		t.Fatalf("XML: %+v %v", b, err)
	}
	l, err := lerNFeXML(b.Documentos[0].XML)
	if err != nil || l.nfe.InfNFe.Dest.CNPJ != "11222333000181" || !l.temProc {
		t.Fatalf("XML importável: %+v %v", l, err)
	}
	outra, _ := e.Distribuir(ctx, "11444777000161", a.UltNSU)
	if len(outra.Documentos) != 0 {
		t.Fatal("ciência vazou entre CNPJs")
	}
}
