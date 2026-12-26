package acesso

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// PERM-07: o valor da variável da rede em RLS tem de ser o que as funções app_rede_ids da migration 1605 sabem ler.
func TestValorRede(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	casos := []struct {
		nome         string
		funcs, users []uuid.UUID
		quer         string
	}{
		{"nenhum dono: «|» sozinho, nunca vazio", nil, nil, "|"},
		{"só funcionário", []uuid.UUID{a}, nil, a.String() + "|"},
		{"só usuário", nil, []uuid.UUID{b}, "|" + b.String()},
		{"os dois, na ordem dada", []uuid.UUID{a, b}, []uuid.UUID{c}, a.String() + "," + b.String() + "|" + c.String()},
		{"repetidos e nulo somem", []uuid.UUID{a, a, uuid.Nil}, []uuid.UUID{b, b}, a.String() + "|" + b.String()},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got := ValorRede(c.funcs, c.users)
			if got != c.quer {
				t.Fatalf("ValorRede = %q, quer %q", got, c.quer)
			}
			if got == "" {
				t.Fatal("o valor nunca pode ser vazio: vazio quer dizer «sem rede»")
			}
		})
	}
}

// Cada tabela da rede tem os domínios dela; o domínio de registro de pedidos cobre orçamento e venda, e a variável tem o nome que a policy lê.
func TestTabelasRede(t *testing.T) {
	quer := map[string]bool{"pedidos": true, "pessoas": true, "lancamentos": true, "agenda_itens": true}
	for _, n := range TabelasRede() {
		if !quer[n] {
			t.Errorf("tabela inesperada na rede: %s", n)
		}
		delete(quer, n)
		if !strings.HasPrefix(VariavelRede(n), "app.rede_") {
			t.Errorf("variável de %s fora do padrão: %s", n, VariavelRede(n))
		}
	}
	if len(quer) > 0 {
		t.Errorf("tabelas sem rede: %v", quer)
	}
	// os domínios com dono declarado têm de estar numa tabela da rede com a mesma tabela do dono (donos.go), ou a rede cortaria a tabela errada
	for _, d := range DominiosComEscopo() {
		dono, _ := DonoDe(d)
		if t2, ok := tabelaDoDominio(d); ok && t2.Nome != dono.Tabela {
			t.Errorf("domínio %s: a rede o põe em %s, mas o dono é de %s", d, t2.Nome, dono.Tabela)
		}
	}
}
