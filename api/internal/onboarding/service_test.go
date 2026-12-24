package onboarding

import (
	"slices"
	"testing"
)

func TestOndeParou(t *testing.T) {
	p := func(id, estado string, contado, permitido bool) PassoOnboarding {
		return PassoOnboarding{ID: id, Estado: estado, Contado: contado, Permitido: permitido}
	}
	casos := []struct {
		nome   string
		passos []PassoOnboarding
		quer   string
	}{
		{"sem passos", nil, "pronto"},
		{"nenhum pendente", []PassoOnboarding{p("ola", "feito", true, true), p("cnpj", "feito", true, true)}, "pronto"},
		{"o primeiro pendente", []PassoOnboarding{p("ola", "feito", true, true), p("cnpj", "pendente", true, true), p("lojas", "pendente", true, true)}, "cnpj"},
		{"pendente antes de pulado, mesmo vindo depois", []PassoOnboarding{p("ola", "pulado", true, true), p("cnpj", "pendente", true, true)}, "cnpj"},
		{"só pulado: o primeiro pulado", []PassoOnboarding{p("ola", "feito", true, true), p("cnpj", "pulado", true, true), p("lojas", "pulado", true, true)}, "cnpj"},
		{"passo não permitido é ignorado", []PassoOnboarding{p("equipe", "pendente", true, false), p("conectar", "pendente", true, true)}, "conectar"},
		{"passo não contado é ignorado", []PassoOnboarding{p("pronto", "pendente", false, true), p("tour", "pulado", true, true)}, "tour"},
		{"só pendente não permitido ou não contado: pronto", []PassoOnboarding{p("equipe", "pendente", true, false), p("pronto", "pendente", false, true)}, "pronto"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := ondeParou(c.passos); got != c.quer {
				t.Errorf("ondeParou = %q, quer %q", got, c.quer)
			}
		})
	}
}

func TestAchar(t *testing.T) {
	d, ok := achar("proteger")
	if !ok || d.id != "proteger" || !d.pessoa {
		t.Errorf("achar(proteger) = %+v, %v; quer o passo de pessoa", d, ok)
	}
	d, ok = achar("cnpj")
	if !ok || d.id != "cnpj" || d.pessoa {
		t.Errorf("achar(cnpj) = %+v, %v; quer o passo da empresa", d, ok)
	}
	if d, ok = achar("inexistente"); ok || d.id != "" {
		t.Errorf("achar(inexistente) = %+v, %v; quer vazio e false", d, ok)
	}
	if _, ok = achar(""); ok {
		t.Error("achar(\"\") achou um passo")
	}
}

func TestIdsPessoa(t *testing.T) {
	quer := []string{"foto", "proteger", "bolso", "tour"} // ONB-03: a foto do convidado é da pessoa
	if got := idsPessoa(); !slices.Equal(got, quer) {
		t.Errorf("idsPessoa = %v, quer %v (ordem de passosDef)", got, quer)
	}
	// Todo id devolvido existe em passosDef e é de pessoa.
	for _, id := range idsPessoa() {
		if d, ok := achar(id); !ok || !d.pessoa {
			t.Errorf("idsPessoa devolveu %q, que não é um passo de pessoa", id)
		}
	}
}
