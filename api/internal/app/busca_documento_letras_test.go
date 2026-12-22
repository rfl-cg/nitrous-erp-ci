package app_test

import (
	"net/url"
	"testing"
)

// ROB-137: dois clientes com os mesmos números no CNPJ e letras diferentes. A lista põe primeiro o do documento digitado e a
// consulta de garantia não acha, juntando os números em volta das letras, um CNPJ que não foi procurado.
func TestBuscaDocumentoComLetras(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Busca documento com letras")
	x := montarVendas(t, c)
	const procurado, gemeo = "12FFF34501GN35", "12ABC34501DE35" // ambos 123450135 sem as letras
	cliente := func(doc, nome, email string) string {
		corpo := clientePJ(doc, nome)
		corpo["email"] = email
		r := c.do("POST", "/v1/clientes", corpo)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	// o gêmeo vem antes pelo nome e também casa com as palavras da busca (o e-mail traz o CNPJ do outro)
	cliente(gemeo, "Alfa Gemeo", "12fff34501gn35@nitrous.test")
	id := cliente(procurado, "Zulu Procurado", "zulu@nitrous.test")

	var lista paginaBusca
	c.do("GET", "/v1/clientes?q="+procurado, nil).JSON(&lista)
	if len(lista.Items) != 2 || lista.Items[0]["id"] != id {
		t.Fatalf("o CNPJ digitado vem primeiro: %v", lista.Items)
	}

	// documento só com números continua como antes: a palavra com letras e números puxa o que termina nesses números
	cliente("11444777000161", "Alfa Loja2024", "alfaloja@nitrous.test")
	numerico := cliente("30000182002024", "Zulu Loja2024", "zululoja@nitrous.test")
	var mistas paginaBusca
	c.do("GET", "/v1/clientes?q=loja2024", nil).JSON(&mistas)
	if len(mistas.Items) < 2 || mistas.Items[0]["id"] != numerico {
		t.Fatalf("o documento terminado em 2024 continua primeiro: %v", mistas.Items)
	}

	expect(t, c.do("POST", "/v1/vendas", map[string]any{"cliente_id": id, "data": diaRelogio(0), "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}), 201)
	// trecho corrido do documento e documento inteiro continuam achando; números juntados por cima das letras, não
	for q, want := range map[string]int{"34501": 1, "12.FFF.345/01GN-35": 1, procurado: 1, "123450135": 0, "12.ABC.345/01DE-35": 0} {
		var pg struct {
			Total int `json:"total"`
		}
		r := c.do("GET", "/v1/garantias?q="+url.QueryEscape(q), nil)
		expect(t, r, 200)
		r.JSON(&pg)
		if pg.Total != want {
			t.Errorf("garantia %q: %d, esperado %d", q, pg.Total, want)
		}
	}
}
