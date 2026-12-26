package app_test

// custo-escrita-59: o preço gravado numa tabela inativa fica guardado, mas não vale. Nenhuma busca que escolhe o preço sozinha (lista,
// embalagem, catálogo, simulação das regras, etiqueta, alternativo) pode pegá-lo: sem preço em tabela ativa, vale o preço de venda.

import (
	"strings"
	"testing"
)

func TestPrecoDeTabelaInativaNaoVale(t *testing.T) {
	s := montar59(t, "Tabela Inativa")
	adm := s.x.admin
	loja := s.b.loja
	antiga := s.tabelaNova(t, "Antiga", loja)
	expect(t, adm.do("PUT", "/v1/produtos/"+s.item, s.corpo(map[string]any{"codigo_barras": "7891000000595",
		"precos": []map[string]any{{"tabela_id": s.tabela, "valor": "150,00"}, {"tabela_id": antiga, "valor": "999,00"}}})), 200)
	// O produto perde o preço na tabela padrão e fica só com o da tabela que será desativada.
	for _, q := range []string{`DELETE FROM item_precos WHERE item_id = $1 AND tabela_id <> $2`,
		`UPDATE itens SET valor_venda = 42 WHERE id = $1 AND $2::uuid IS NOT NULL`} {
		if _, err := s.x.h.db.Sys.Exec(t.Context(), q, s.item, antiga); err != nil {
			t.Fatal(err)
		}
	}
	r := adm.do("POST", "/v1/produtos", produto(s.b, "Café moído 500 g", map[string]any{"precos": []map[string]any{{"tabela_id": s.tabela, "valor": "10,00"}}}))
	expect(t, r, 201)
	outro := r.M()["id"].(string)
	expect(t, adm.do("POST", "/v1/produtos/"+outro+"/alternativos", map[string]any{"alternativo_id": s.item}), 201)

	conferir := func(caso string, padraoInativa bool) {
		t.Helper()
		expect(t, adm.do("PUT", "/v1/tabelas-preco/"+antiga, map[string]any{"nome": "Antiga", "lojas": []string{loja},
			"ativo": false, "padrao": padraoInativa}), 200)

		var sugestoes []map[string]any
		adm.do("GET", "/v1/itens/sugestoes?q=Caf%C3%A9+torrado", nil).JSON(&sugestoes)
		valor := ""
		for _, x := range sugestoes {
			if x["id"] == s.item {
				valor, _ = x["valor"].(string)
			}
		}
		if valor != "42.00" {
			t.Errorf("%s, sugestões: %v", caso, sugestoes)
		}
		var lidos []map[string]any
		adm.do("GET", "/v1/itens/por-codigo?codigo=7891000000595", nil).JSON(&lidos)
		if len(lidos) != 1 || lidos[0]["valor"] != "42.00" {
			t.Errorf("%s, código de barras: %v", caso, lidos)
		}
		var lista struct {
			Items []map[string]any `json:"items"`
		}
		adm.do("GET", "/v1/produtos?sort=valor&order=desc", nil).JSON(&lista)
		if len(lista.Items) < 2 || lista.Items[0]["id"] != outro {
			t.Errorf("%s, lista ordenada pelo preço: o de 10,00 vem antes do que só tem preço inativo: %v", caso, lista.Items)
		}
		if p := adm.do("GET", "/v1/precos/resolver?item_id="+s.item, nil).M(); p["valor"] != "42.00" {
			t.Errorf("%s, simulação das regras: %v", caso, p)
		}
		k := adm.do("POST", "/v1/catalogos", map[string]any{"filtros": map[string]any{}})
		expect(t, k, 201)
		cat := s.x.h.anon().do("GET", "/v1/publico/catalogo/"+k.M()["token"].(string), nil).M()
		if i := itemDo(cat, "Café torrado 1 kg"); i == nil || i["preco"] != "42.00" {
			t.Errorf("%s, catálogo: %v", caso, i)
		}
		if p := adm.do("GET", "/v1/precos-concorrentes/itens/"+s.item, nil).M(); p["nosso_preco_centavos"] != float64(4200) {
			t.Errorf("%s, concorrentes: %v", caso, p)
		}
		if a := adm.do("GET", "/v1/produtos/"+outro+"/alternativos", nil); !strings.Contains(string(a.Body), `"preco":"42.00"`) {
			t.Errorf("%s, alternativo: %s", caso, a.Body)
		}
		if e := adm.do("GET", "/v1/etiquetas/itens", nil); strings.Contains(string(e.Body), "999.00") {
			t.Errorf("%s, etiqueta: %s", caso, e.Body)
		}
	}
	conferir("tabela inativa", false)
	conferir("padrão inativa", true)
}
