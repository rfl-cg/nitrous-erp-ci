package estoque

import (
	"context"
	"encoding/json"
	"testing"
)

// ValorCompra é o dinheiro que a proposta de compra do Assistente lança: o perfil de IA confere o teto de proposta com ele.
func TestAcessoPERM38ValorCompra(t *testing.T) {
	valor := func(compra string) string {
		v, err := ValorCompra(context.Background(), nil, json.RawMessage(`{"compra":`+compra+`}`))
		if err != nil {
			t.Fatal(err)
		}
		return v.StringFixed(2)
	}
	itens := `"itens":[{"item_id":"00000000-0000-0000-0000-000000000001","quantidade":"10","custo_unit":"12,50"},{"item_id":"00000000-0000-0000-0000-000000000002","quantidade":"2","custo_unit":"5","desconto":"1,00"}]`
	if got := valor(`{` + itens + `}`); got != "134.00" {
		t.Fatalf("itens menos o desconto da linha: %s", got)
	}
	if got := valor(`{"frete":"10,00",` + itens + `}`); got != "144.00" {
		t.Fatalf("o frete soma por padrão: %s", got)
	}
	if got := valor(`{"frete":"10,00","frete_soma":false,` + itens + `}`); got != "134.00" {
		t.Fatalf("frete que não soma: %s", got)
	}
	if got := valor(`{"impostos":"8,00","impostos_soma":true,"desconto":"10","desconto_tipo":"percentual",` + itens + `}`); got != "128.60" {
		t.Fatalf("impostos somam e o desconto percentual é sobre os itens: %s", got)
	}
	if _, err := ValorCompra(context.Background(), nil, json.RawMessage(`{"compra":{"itens":[{"quantidade":"x","custo_unit":"1"}]}}`)); err == nil {
		t.Fatal("quantidade que não é número não passa")
	}
}
