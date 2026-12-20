package endereco

import (
	"strings"
	"testing"
)

func TestOrdemPrincipalEhDeterministica(t *testing.T) {
	// O marcado primeiro, depois a ordem do cadastro e, por fim, o id (desempate fixo). Mudar isto muda o «principal» de todo o produto.
	if OrdemPrincipal != "ORDER BY principal DESC, ordem, id" {
		t.Fatalf("OrdemPrincipal = %q", OrdemPrincipal)
	}
}

func TestLateralMontaAJuncao(t *testing.T) {
	got := Lateral("e", "p.cliente_id", Bairro, Cidade)
	want := "LEFT JOIN LATERAL (SELECT bairro, cidade FROM pessoa_enderecos WHERE pessoa_id = p.cliente_id ORDER BY principal DESC, ordem, id LIMIT 1) e ON true"
	if got != want {
		t.Fatalf("Lateral =\n%s\nquer\n%s", got, want)
	}
	todas := Lateral("en", "pe.id", CEP, Logradouro, Numero, Complemento, Bairro, Cidade, UF, CodigoIBGE)
	if !strings.Contains(todas, "SELECT cep, logradouro, numero, complemento, bairro, cidade, uf, codigo_ibge FROM") || !strings.HasSuffix(todas, ") en ON true") {
		t.Fatalf("Lateral com todas as colunas = %s", todas)
	}
}

func TestLateralRecusaTextoForaDoConjunto(t *testing.T) {
	casos := []struct {
		nome  string
		chama func()
	}{
		{"coluna fora do conjunto", func() { Lateral("e", "p.id", Coluna("senha_hash")) }},
		{"coluna com injeção", func() { Lateral("e", "p.id", Coluna("cidade; DROP TABLE x")) }},
		{"sem colunas", func() { Lateral("e", "p.id") }},
		{"alias com injeção", func() { Lateral("e ON true; --", "p.id", Cidade) }},
		{"alias vazio", func() { Lateral("", "p.id", Cidade) }},
		{"pessoa sem tabela", func() { Lateral("e", "id", Cidade) }},
		{"pessoa com injeção", func() { Lateral("e", "p.id OR true", Cidade) }},
	}
	for _, c := range casos {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: esperava panic", c.nome)
				}
			}()
			c.chama()
		}()
	}
}
