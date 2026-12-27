package app_test

import (
	"maps"
	"strings"
	"testing"
)

// X-39: diagnóstico CCC dos locais com o emissor simulado. Usa a mesma consulta de cadastro do cliente: sem login não entra, a nota de
// outra empresa não aparece e o limite por empresa vale (10 consultas por minuto, o mesmo limitador da consulta do cadastro de clientes).
func TestFiscalLocaisDiagnosticoCCC(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Locais X39 diag", nil, true)
	corpo := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
	l := maps.Clone(localArmazem())
	l["uf"], l["cidade"], l["codigo_municipio"], l["ie"] = "BA", "Salvador", "2927408", "555"
	corpo["retirada"] = l
	r := c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	path := "/v1/fiscal/nfe/" + id + "/diagnostico-locais"

	expect(t, h.anon().do("POST", path, nil), 401)
	b, _ := h.empresa("Locais X39 diag B")
	expect(t, b.do("POST", path, nil), 404)

	d := c.do("POST", path, nil)
	expect(t, d, 200)
	var out struct {
		Locais []struct {
			Tipo      string   `json:"tipo"`
			Situacao  string   `json:"situacao"`
			Simulado  bool     `json:"simulado"`
			Mensagens []string `json:"mensagens"`
		} `json:"locais"`
	}
	d.JSON(&out)
	if len(out.Locais) != 1 || out.Locais[0].Tipo != "retirada" || !out.Locais[0].Simulado || out.Locais[0].Situacao != "atencao" || !strings.Contains(strings.Join(out.Locais[0].Mensagens, " "), "não consta") {
		t.Fatalf("diagnóstico: %s", d.Body)
	}
	for i := 0; i < 9; i++ {
		expect(t, c.do("POST", path, nil), 200)
	}
	expect(t, c.do("POST", path, nil), 429)
}
