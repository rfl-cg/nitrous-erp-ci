package nfse

import (
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
)

// As três formas de identificar a obra passam no XSD oficial dos dois ambientes; sem obra, a DPS não muda.
func TestDPSObraXSD(t *testing.T) {
	sem, _, err := GerarDPS(dpsTeste())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sem), "<obra>") {
		t.Fatalf("sem obra não há grupo: %s", sem)
	}
	formas := map[string]*fiscal.ObraNFSe{
		"<cObra>900000000000</cObra>": {CodigoObra: "900000000000", InscricaoImobiliaria: "12.345-6"},
		"<cCIB>AB12CD34</cCIB>":       {CIB: "AB12CD34"},
		"<end><CEP>01001000</CEP>":    {Endereco: &fiscal.Endereco{CEP: "01001000", Logradouro: "Praça da Sé", Numero: "1", Complemento: "Fundos", Bairro: "Sé"}},
	}
	for trecho, obra := range formas {
		for _, amb := range []fiscal.Ambiente{fiscal.Homologacao, fiscal.Producao} {
			n := dpsTeste()
			n.Ambiente = amb
			n.Servico.CodigoTributacaoNacional = "070202"
			n.Servico.Obra = obra
			n.Servico.InformacoesComplementares = "Obra da loja"
			b, _, err := GerarDPS(n)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), trecho) {
				t.Fatalf("%v: falta %s em %s", amb, trecho, b)
			}
			if err := ValidarXSD(t.Context(), amb, "DPS_v1.01.xsd", b, ""); err != nil {
				t.Fatalf("%v %s: %v", amb, trecho, err)
			}
		}
	}
}
