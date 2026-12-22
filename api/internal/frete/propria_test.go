package frete

import (
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func dp(s string) *decimal.Decimal { d := decimal.RequireFromString(s); return &d }

func pedidoPeso(cep, cidade, bairro, kg string) Pedido {
	return Pedido{CEPDestino: cep, CidadeIBGE: cidade, Bairro: bairro, Volumes: []Volume{{PesoKg: decimal.RequireFromString(kg), Quantidade: 1}}}
}

func TestEscolherRegraEspecificidade(t *testing.T) {
	cidade := regra{ID: uuid.New(), Nome: "Cidade", Tipo: "cidade", CidadeIBGE: "2910800", Valor: decimal.NewFromInt(20)}
	faixaGrande := regra{ID: uuid.New(), Nome: "Faixa grande", Tipo: "cep", CEPDe: "44000000", CEPAte: "44999999", Valor: decimal.NewFromInt(15)}
	faixaMenor := regra{ID: uuid.New(), Nome: "Faixa menor", Tipo: "cep", CEPDe: "44001000", CEPAte: "44001999", Valor: decimal.NewFromInt(10)}
	bairro := regra{ID: uuid.New(), Nome: "Centro", Tipo: "bairro", CidadeIBGE: "2910800", Bairro: "Centro", Valor: decimal.NewFromInt(5)}
	todas := []regra{cidade, faixaGrande, faixaMenor, bairro}

	for _, c := range []struct {
		nome string
		ped  Pedido
		want string
	}{
		{"bairro vence tudo (sem acento nem caixa)", pedidoPeso("44001500", "2910800", "CENTRO", "1"), "Centro"},
		{"a menor faixa de CEP vence a maior", pedidoPeso("44001500", "2910800", "Outro", "1"), "Faixa menor"},
		{"faixa de CEP vence a cidade", pedidoPeso("44500000", "2910800", "", "1"), "Faixa grande"},
		{"cidade quando o CEP está fora das faixas", pedidoPeso("45000000", "2910800", "", "1"), "Cidade"},
		{"sem cidade informada, cidade não vale", pedidoPeso("45000000", "", "Centro", "1"), ""},
		{"CEP e cidade fora de toda regra", pedidoPeso("01310100", "3550308", "", "1"), ""},
	} {
		r, ok := EscolherRegra(todas, c.ped)
		if c.want == "" && ok || c.want != "" && (!ok || r.Nome != c.want) {
			t.Errorf("%s: achou %q (ok=%v), queria %q", c.nome, r.Nome, ok, c.want)
		}
	}
}

func TestEscolherRegraPesoOrdemEGratis(t *testing.T) {
	leve := regra{ID: uuid.New(), Nome: "Leve", Tipo: "cidade", CidadeIBGE: "3304557", PesoAte: dp("5"), Valor: decimal.NewFromInt(20), Ordem: 2}
	pesado := regra{ID: uuid.New(), Nome: "Pesado", Tipo: "cidade", CidadeIBGE: "3304557", PesoAte: dp("20"), Valor: decimal.NewFromInt(35), Ordem: 1}
	livre := regra{ID: uuid.New(), Nome: "Qualquer peso", Tipo: "cidade", CidadeIBGE: "3304557", Valor: decimal.NewFromInt(90), Ordem: 0}
	for _, c := range []struct{ kg, want string }{{"3", "Leve"}, {"5", "Leve"}, {"5.001", "Pesado"}, {"20", "Pesado"}, {"20.5", "Qualquer peso"}} {
		r, ok := EscolherRegra([]regra{livre, pesado, leve}, pedidoPeso("20040020", "3304557", "", c.kg))
		if !ok || r.Nome != c.want {
			t.Errorf("peso %s: %q (ok=%v), queria %q", c.kg, r.Nome, ok, c.want)
		}
	}
	// peso fora de toda faixa: nenhuma regra, não inventa preço
	if _, ok := EscolherRegra([]regra{pesado, leve}, pedidoPeso("20040020", "3304557", "", "25")); ok {
		t.Error("peso acima de todas as faixas não deveria ter regra")
	}
	// empate total: a de menor ordem
	a := regra{ID: uuid.New(), Nome: "A", Tipo: "cidade", CidadeIBGE: "3304557", Valor: decimal.NewFromInt(1), Ordem: 3}
	b := regra{ID: uuid.New(), Nome: "B", Tipo: "cidade", CidadeIBGE: "3304557", Valor: decimal.NewFromInt(2), Ordem: 1}
	if r, _ := EscolherRegra([]regra{a, b}, pedidoPeso("20040020", "3304557", "", "1")); r.Nome != "B" {
		t.Errorf("empate: %q, queria B (menor ordem)", r.Nome)
	}
	// quantidade multiplica o peso
	p := Pedido{CidadeIBGE: "3304557", Volumes: []Volume{{PesoKg: decimal.NewFromInt(3), Quantidade: 2}}}
	if r, _ := EscolherRegra([]regra{leve, pesado}, p); r.Nome != "Pesado" {
		t.Errorf("2 × 3 kg = 6 kg: %q", r.Nome)
	}
	// grátis acima de X: no valor exato já é grátis; sem valor informado cobra
	g := regra{Valor: decimal.NewFromInt(12), GratisAcima: dp("100")}
	for valor, want := range map[string]string{"99.99": "12", "100": "0", "250": "0", "0": "12"} {
		if got := g.PrecoPara(decimal.RequireFromString(valor)); !got.Equal(decimal.RequireFromString(want)) {
			t.Errorf("pedido de %s: frete %s, queria %s", valor, got, want)
		}
	}
	// loja de origem: regra de outra loja não serve; a da loja vence a de todas
	lojaA, lojaB := uuid.New(), uuid.New()
	daB := regra{ID: uuid.New(), Nome: "Loja B", Tipo: "cidade", CidadeIBGE: "3304557", LojaID: &lojaB, Valor: decimal.NewFromInt(1)}
	daA := regra{ID: uuid.New(), Nome: "Loja A", Tipo: "cidade", CidadeIBGE: "3304557", LojaID: &lojaA, Valor: decimal.NewFromInt(2), Ordem: 9}
	ped := pedidoPeso("20040020", "3304557", "", "1")
	ped.LojaID = lojaA
	if r, _ := EscolherRegra([]regra{daB, livre, daA}, ped); r.Nome != "Loja A" {
		t.Errorf("loja de origem: %q", r.Nome)
	}
	ped.LojaID = uuid.New()
	if r, _ := EscolherRegra([]regra{daB, daA, livre}, ped); r.Nome != "Qualquer peso" {
		t.Errorf("outra loja cai na regra de todas: %q", r.Nome)
	}
}
