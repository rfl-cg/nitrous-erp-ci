package app_test

import "testing"

func TestCadastrosJSONInvalidoPermiteAbrir(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Cadastros JSON")
	b := carregarBase(t, c)
	for _, caso := range []struct {
		rota    string
		entrada any
		sql     string
	}{
		{"/v1/clientes", clientePJ("04.221.987/0001-25", "Cliente JSON"), `UPDATE pessoas SET campos_extras='[]' WHERE id=$1`},
		{"/v1/produtos", produto(b, "Produto JSON", nil), `UPDATE itens SET regras_fiscais='[{},42]', campos_extras='[]' WHERE id=$1`},
	} {
		r := c.do("POST", caso.rota, caso.entrada)
		expect(t, r, 201)
		id := r.M()["id"].(string)
		if _, err := h.db.Sys.Exec(t.Context(), caso.sql, id); err != nil {
			t.Fatal(err)
		}
		r = c.do("GET", caso.rota+"/"+id, nil)
		expect(t, r, 200)
		var dados struct {
			ID     string
			Extras map[string]any `json:"campos_extras"`
			Regras []any          `json:"regras_fiscais"`
		}
		r.JSON(&dados)
		if dados.ID != id || len(dados.Extras) != 0 || len(dados.Regras) != 0 {
			t.Fatalf("cadastro parcial: %+v", dados)
		}
	}
}
