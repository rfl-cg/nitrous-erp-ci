package itens

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// campo-54: os casos que o servidor e o aparelho do vendedor (`apps/web/tests/campo-promocoes.test.mjs`) têm de responder igual.
func TestPromocoesCasosDoAparelho(t *testing.T) {
	bruto, err := os.ReadFile("testdata/promocoes_casos.json")
	if err != nil {
		t.Fatal(err)
	}
	var casos []struct {
		Nome      string             `json:"nome"`
		Promocoes []PromocaoAparelho `json:"promocoes"`
		Linhas    []struct {
			ItemID  uuid.UUID  `json:"item_id"`
			PaiID   *uuid.UUID `json:"pai_id"`
			GrupoID *uuid.UUID `json:"grupo_id"`
			Qtd     string     `json:"qtd"`
			Valor   string     `json:"valor"`
			Manual  string     `json:"manual"`
			Travada bool       `json:"travada"`
		} `json:"linhas"`
		Esperado []string `json:"esperado"`
	}
	if err := json.Unmarshal(bruto, &casos); err != nil {
		t.Fatal(err)
	}
	dec := func(s string) decimal.Decimal {
		if s == "" {
			return decimal.Zero
		}
		return decimal.RequireFromString(s)
	}
	for _, c := range casos {
		promos := make([]PromocaoAtiva, len(c.Promocoes))
		for i, p := range c.Promocoes {
			alvos := make([]AlvoPromocao, len(p.Alvos))
			for j, a := range p.Alvos {
				alvos[j] = AlvoPromocao{ItemID: a.ItemID, GrupoID: a.GrupoID, Qtd: dec(a.Qtd)}
			}
			promos[i] = PromocaoAtiva{ID: p.ID, Nome: p.Nome, Tipo: p.Tipo, Escopo: p.Escopo, Valor: dec(p.Valor), LeveN: p.LeveN, PagueM: p.PagueM,
				QtdMinima: dec(p.QtdMinima), ValorMinimo: dec(p.ValorMinimo), Prioridade: p.Prioridade, Alvos: alvos}
		}
		linhas := make([]LinhaPromo, len(c.Linhas))
		for i, l := range c.Linhas {
			linhas[i] = LinhaPromo{ItemID: l.ItemID, PaiID: l.PaiID, GrupoID: l.GrupoID, Qtd: dec(l.Qtd), Cheio: dec(l.Qtd).Mul(dec(l.Valor)).Round(2), Manual: dec(l.Manual), Travada: l.Travada}
		}
		for i, d := range CalcularPromocoes(linhas, promos) {
			if got := d.Promocao.StringFixed(2); got != c.Esperado[i] {
				t.Errorf("%s, linha %d: %s, queria %s", c.Nome, i, got, c.Esperado[i])
			}
		}
	}
}
