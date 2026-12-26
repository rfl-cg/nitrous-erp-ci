package cadastros

import (
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/endereco"
)

func regiao(nome, tipo string, vend uuid.UUID, f func(r *RegiaoCarteira)) RegiaoCarteira {
	ativa := true
	r := RegiaoCarteira{ID: uuid.New(), RegiaoCarteiraEntrada: RegiaoCarteiraEntrada{Nome: nome, Tipo: tipo, VendedorID: vend, Ativa: &ativa}}
	f(&r)
	return r
}

// CRM-G02: a região mais específica vence — bairro, depois faixa de CEP (a mais estreita), depois cidade; empate: ordem e nome.
func TestCasarRegiaoMaisEspecifica(t *testing.T) {
	ana, bia, caio, duda := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	cidade := regiao("Campinas", RegiaoCidade, ana, func(r *RegiaoCarteira) { r.UF, r.Cidade = "SP", "Campinas" })
	bairro := regiao("Cambuí", RegiaoBairro, bia, func(r *RegiaoCarteira) { r.UF, r.Cidade, r.Bairro = "SP", "Campinas", "Cambuí" })
	cepLargo := regiao("CEP 13000", RegiaoCEP, caio, func(r *RegiaoCarteira) { r.CEPInicio, r.CEPFim = "13000000", "13099999" })
	cepEstreito := regiao("CEP 13015", RegiaoCEP, duda, func(r *RegiaoCarteira) { r.CEPInicio, r.CEPFim = "13015000", "13015999" })
	todas := []RegiaoCarteira{cidade, bairro, cepLargo, cepEstreito}

	casos := []struct {
		nome string
		e    endereco.Endereco
		quer *uuid.UUID
	}{
		{"bairro vence faixa e cidade (sem acento nem caixa)", endereco.Endereco{Cidade: "CAMPINAS", UF: "sp", Bairro: "cambui", CEP: "13015-100"}, &bia},
		{"faixa mais estreita vence a larga e a cidade", endereco.Endereco{Cidade: "Campinas", UF: "SP", Bairro: "Taquaral", CEP: "13015-500"}, &duda},
		{"faixa larga vence a cidade", endereco.Endereco{Cidade: "Campinas", UF: "SP", Bairro: "Taquaral", CEP: "13050-000"}, &caio},
		{"só a cidade", endereco.Endereco{Cidade: "Campinas", UF: "SP", Bairro: "Taquaral", CEP: "14000-000"}, &ana},
		{"outro estado não casa a cidade", endereco.Endereco{Cidade: "Campinas", UF: "MG", CEP: "37000-000"}, nil},
		{"sem endereço não casa", endereco.Endereco{}, nil},
		{"CEP incompleto não casa faixa", endereco.Endereco{CEP: "13015"}, nil},
	}
	for _, c := range casos {
		got := CasarRegiao(todas, c.e)
		switch {
		case c.quer == nil && got != nil:
			t.Errorf("%s: casou %s, queria nenhuma", c.nome, got.Nome)
		case c.quer != nil && (got == nil || got.VendedorID != *c.quer):
			t.Errorf("%s: vendedor errado (%v)", c.nome, got)
		}
	}
}

func TestCasarRegiaoIgnoraInativaEDesempata(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	ligadas := regiao("B Centro", RegiaoCidade, b, func(r *RegiaoCarteira) { r.UF, r.Cidade, r.Ordem = "RJ", "Niterói", 2 })
	primeira := regiao("A Centro", RegiaoCidade, a, func(r *RegiaoCarteira) { r.UF, r.Cidade, r.Ordem = "RJ", "Niterói", 1 })
	end := endereco.Endereco{Cidade: "Niteroi", UF: "RJ"}
	if got := CasarRegiao([]RegiaoCarteira{ligadas, primeira}, end); got == nil || got.VendedorID != a {
		t.Fatalf("a menor ordem deveria vencer: %v", got)
	}
	nao := false
	primeira.Ativa = &nao
	if got := CasarRegiao([]RegiaoCarteira{ligadas, primeira}, end); got == nil || got.VendedorID != b {
		t.Fatalf("região inativa não vale: %v", got)
	}
	// mesma ordem: o nome decide, sempre o mesmo resultado
	x := regiao("Zeta", RegiaoCidade, a, func(r *RegiaoCarteira) { r.UF, r.Cidade = "RJ", "Niterói" })
	y := regiao("Alfa", RegiaoCidade, b, func(r *RegiaoCarteira) { r.UF, r.Cidade = "RJ", "Niterói" })
	for _, ordem := range [][]RegiaoCarteira{{x, y}, {y, x}} {
		if got := CasarRegiao(ordem, end); got == nil || got.Nome != "Alfa" {
			t.Fatalf("empate deveria ir para o nome: %v", got)
		}
	}
}

func TestNormalizarRegiao(t *testing.T) {
	ok := RegiaoCarteiraEntrada{Nome: " Faixa ", Tipo: RegiaoCEP, CEPInicio: "13015-000", CEPFim: "13015999", UF: "sp", Cidade: "x"}
	if err := normalizarRegiao(&ok); err != nil {
		t.Fatal(err)
	}
	if ok.Nome != "Faixa" || ok.CEPInicio != "13015000" || ok.UF != "" || ok.Cidade != "" {
		t.Fatalf("a faixa de CEP não deve guardar cidade nem UF: %+v", ok)
	}
	invertida := RegiaoCarteiraEntrada{Nome: "x", Tipo: RegiaoCEP, CEPInicio: "13015999", CEPFim: "13015000"}
	if normalizarRegiao(&invertida) == nil {
		t.Fatal("faixa invertida deveria ser recusada")
	}
	semBairro := RegiaoCarteiraEntrada{Nome: "x", Tipo: RegiaoBairro, UF: "sp", Cidade: "Campinas"}
	if normalizarRegiao(&semBairro) == nil {
		t.Fatal("bairro sem nome de bairro deveria ser recusado")
	}
	cidade := RegiaoCarteiraEntrada{Nome: "x", Tipo: RegiaoCidade, UF: "sp", Cidade: "Campinas", Bairro: "Cambuí", CEPInicio: "13015000"}
	if err := normalizarRegiao(&cidade); err != nil || cidade.UF != "SP" || cidade.Bairro != "" || cidade.CEPInicio != "" {
		t.Fatalf("cidade: %v %+v", err, cidade)
	}
	if normalizarRegiao(&RegiaoCarteiraEntrada{Nome: "x", Tipo: "pais"}) == nil {
		t.Fatal("tipo desconhecido deveria ser recusado")
	}
}
