package contabilidade

import (
	"testing"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/fiscal/nfexml"
)

func TestParticipantesAddGravaOPrimeiroEIgnoraCodigoVazio(t *testing.T) {
	ps := participantes{}
	ps.add(sped.Participante{Cod: "123", Nome: "Primeiro"})
	ps.add(sped.Participante{Cod: "123", Nome: "Segundo"})
	ps.add(sped.Participante{Cod: "", Nome: "Sem código"})
	if len(ps) != 1 || ps["123"].Nome != "Primeiro" {
		t.Fatalf("esperava só o primeiro de cada código, veio %+v", ps)
	}
}

func TestParticipantesListaOrdenadaPorCodigo(t *testing.T) {
	ps := participantes{}
	for _, c := range []string{"30", "10", "20"} {
		ps.add(sped.Participante{Cod: c})
	}
	l := ps.lista()
	if len(l) != 3 || l[0].Cod != "10" || l[1].Cod != "20" || l[2].Cod != "30" {
		t.Fatalf("ordem: %+v", l)
	}
}

func TestDeDestinatarioSeparaCNPJeCPFEDigitaMunicipio(t *testing.T) {
	p, cod := deDestinatario(destJSON{Documento: "12.345.678/0001-95", Nome: "Empresa", IE: "12.3-4", CodigoMunicipio: "35.50308", Suframa: "S1", Logradouro: "Rua A", Numero: "1", Complemento: "c", Bairro: "B"})
	if cod != "12345678000195" || p.Cod != cod || p.CNPJ != cod || p.CPF != "" || p.IE != "1234" || p.CodMun != "3550308" || p.Suframa != "S1" || p.End != "Rua A" || p.Bairro != "B" {
		t.Fatalf("CNPJ: %+v (%s)", p, cod)
	}
	p, cod = deDestinatario(destJSON{Documento: "529.982.247-25", Nome: "Pessoa"})
	if cod != "52998224725" || p.CPF != cod || p.CNPJ != "" {
		t.Fatalf("CPF: %+v (%s)", p, cod)
	}
}

func TestDeEmitenteHerdaDocumentoENomeDoCadastro(t *testing.T) {
	// sem XML: vale o do cadastro da compra
	p := deEmitente(nfexml.Emit{}, "12.345.678/0001-95", "Fornecedor do cadastro")
	if p.Cod != "12345678000195" || p.CNPJ != p.Cod || p.Nome != "Fornecedor do cadastro" || p.IE != "" {
		t.Fatalf("sem XML: %+v", p)
	}
	// com XML: o emitente manda; o cadastro só completa o que faltar
	em := nfexml.Emit{CPF: "52998224725", XNome: "Do XML", IE: "9-8"}
	em.End.CMun = "3550308"
	em.End.Lgr = "Rua B"
	p = deEmitente(em, "12345678000195", "Do cadastro")
	if p.Cod != "52998224725" || p.CPF != p.Cod || p.CNPJ != "" || p.Nome != "Do XML" || p.IE != "98" || p.CodMun != "3550308" || p.End != "Rua B" {
		t.Fatalf("com XML: %+v", p)
	}
}
