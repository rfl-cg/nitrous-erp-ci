package estoque

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
)

// PERM-17: quem não vê o custo grava a compra sem trocar o custo de uma linha pelo de outra.
func TestAcessoPERM17CustoDaCompra(t *testing.T) {
	ctx := authctx.With(context.Background(), authctx.Principal{Campos: map[string]string{acesso.ClasseCusto: acesso.CampoOcultar}})
	item := uuid.New()
	um := 1
	dois := 2
	linha := func(qtd string, nitem *int) CompraItemInput {
		return CompraItemInput{ItemID: item, Quantidade: qtd, NItemXML: nitem}
	}
	salva := func(qtd, custo string, nitem *int) CompraItem {
		return CompraItem{ItemID: item, Quantidade: qtd, CustoUnit: custo, NItemXML: nitem}
	}
	grava := func(entrada []CompraItemInput, gravada ...CompraItem) ([]string, error) {
		in := CompraInput{Itens: entrada}
		if err := preservarCustoCompra(ctx, &in, Compra{Itens: gravada}); err != nil {
			return nil, err
		}
		var out []string
		for _, l := range in.Itens {
			out = append(out, l.CustoUnit)
		}
		return out, nil
	}
	casos := []struct {
		nome    string
		entrada []CompraItemInput
		gravada []CompraItem
		quer    []string // nil = recusa
	}{
		{"a primeira de duas foi tirada", []CompraItemInput{linha("3", nil)}, []CompraItem{salva("1", "10", nil), salva("3", "20", nil)}, []string{"20"}},
		{"o item da nota manda", []CompraItemInput{linha("9", &dois)}, []CompraItem{salva("1", "10", &um), salva("1", "20", &dois)}, []string{"20"}},
		{"iguais na ordem", []CompraItemInput{linha("1", nil), linha("1", nil)}, []CompraItem{salva("1", "10", nil), salva("1", "20", nil)}, []string{"10", "20"}},
		{"tirou uma de duas iguais", []CompraItemInput{linha("1", nil)}, []CompraItem{salva("1", "10", nil), salva("1", "20", nil)}, nil},
		{"mudou a quantidade das duas", []CompraItemInput{linha("5", nil), linha("6", nil)}, []CompraItem{salva("1", "10", nil), salva("3", "20", nil)}, nil},
		{"mudou a quantidade de uma", []CompraItemInput{linha("1", nil), linha("6", nil)}, []CompraItem{salva("1", "10", nil), salva("3", "20", nil)}, []string{"10", "20"}},
		{"mesmo custo não é ambíguo", []CompraItemInput{linha("7", nil)}, []CompraItem{salva("1", "10", nil), salva("3", "10", nil)}, []string{"10"}},
		{"linha nova fica como veio", []CompraItemInput{linha("1", nil), {ItemID: uuid.New(), Quantidade: "1", CustoUnit: ""}}, []CompraItem{salva("1", "10", nil)}, []string{"10", ""}},
	}
	for _, c := range casos {
		got, err := grava(c.entrada, c.gravada...)
		if c.quer == nil {
			if err == nil {
				t.Errorf("%s: deveria recusar, ficou %v", c.nome, got)
			}
			continue
		}
		if err != nil || len(got) != len(c.quer) {
			t.Errorf("%s: %v %v", c.nome, got, err)
			continue
		}
		for i := range got {
			if got[i] != c.quer[i] {
				t.Errorf("%s: linha %d ficou %q, quer %q", c.nome, i, got[i], c.quer[i])
			}
		}
	}
}
