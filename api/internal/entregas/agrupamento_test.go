package entregas

import (
	"reflect"
	"testing"
)

func pt(lat, lng float64) (*float64, *float64) { return &lat, &lng }

func cand(cidade, bairro string, ponto ...float64) Candidata {
	c := Candidata{Cidade: cidade, Bairro: bairro}
	if len(ponto) == 2 {
		c.Lat, c.Lng = pt(ponto[0], ponto[1])
	}
	return c
}

func TestAgruparRegioesPorNomeSemPontos(t *testing.T) {
	cs := []Candidata{cand("Salvador", "Pituba"), cand("Salvador", "Barra"), cand("Lauro de Freitas", "Centro"), cand("Salvador", "Barra"), cand("Salvador", "pituba "), cand("", "")}
	g := AgruparRegioes(cs, 2)
	if len(g) != 2 {
		t.Fatalf("grupos: %v", g)
	}
	// o bairro nunca é partido, mesmo com caixa e espaço diferentes
	onde := map[int]int{}
	for k, grupo := range g {
		for _, i := range grupo {
			onde[i] = k
		}
	}
	if onde[0] != onde[4] || onde[1] != onde[3] {
		t.Fatalf("bairro partido: %v", g)
	}
	if len(onde) != len(cs) {
		t.Fatalf("venda perdida ou repetida: %v", g)
	}
}

func TestAgruparRegioesDeterministico(t *testing.T) {
	var cs []Candidata
	for i := 0; i < 40; i++ {
		lat, lng := -12.9+float64(i%5)*0.03, -38.5+float64(i%7)*0.02
		cs = append(cs, cand("Salvador", string(rune('A'+i%9)), lat, lng))
	}
	a := AgruparRegioes(cs, 3)
	for i := 0; i < 5; i++ {
		if b := AgruparRegioes(cs, 3); !reflect.DeepEqual(a, b) {
			t.Fatalf("resultado muda entre chamadas:\n%v\n%v", a, b)
		}
	}
	total := 0
	for _, g := range a {
		total += len(g)
	}
	if len(a) != 3 || total != len(cs) {
		t.Fatalf("grupos=%d total=%d", len(a), total)
	}
}

func TestAgruparRegioesPorProximidade(t *testing.T) {
	// dois polos distantes (norte e sul) com bairros de nomes misturados na ordem alfabética
	cs := []Candidata{
		cand("X", "Alfa", -12.00, -38.50), cand("X", "Beta", -13.50, -38.50), cand("X", "Gama", -12.01, -38.51),
		cand("X", "Delta", -13.51, -38.49), cand("X", "Épsilon", -12.02, -38.50), cand("X", "Sem ponto"),
	}
	g := AgruparRegioes(cs, 2)
	if len(g) != 2 {
		t.Fatalf("grupos: %v", g)
	}
	onde := map[int]int{}
	for k, grupo := range g {
		for _, i := range grupo {
			onde[i] = k
		}
	}
	if onde[0] != onde[2] || onde[0] != onde[4] || onde[1] != onde[3] || onde[0] == onde[1] {
		t.Fatalf("polos misturados: %v", g)
	}
}

func TestAgruparRegioesMaisCargasQueRegioes(t *testing.T) {
	g := AgruparRegioes([]Candidata{cand("A", "Um"), cand("A", "Um")}, 5)
	if len(g) != 1 || len(g[0]) != 2 {
		t.Fatalf("sem grupos vazios: %v", g)
	}
	if AgruparRegioes(nil, 3) != nil {
		t.Fatal("sem vendas, sem grupos")
	}
}
