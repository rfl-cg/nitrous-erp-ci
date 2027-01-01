package app_test

import (
	"strings"
	"testing"
)

// DUP-54: o segundo cadastro com o mesmo valor único volta 422 com a mensagem do campo (db.UnicaEmCampo), não 500 nem 409.
func TestUnicaVoltaErroDeCampo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Unica Campo")
	repete := func(nome, path string, body map[string]any, msg string) {
		t.Helper()
		r := c.do("POST", path, body)
		if r.Status != 422 || !strings.Contains(string(r.Body), msg) {
			t.Errorf("%s: %d %s (queria 422 com %q)", nome, r.Status, r.Body, msg)
		}
	}

	expect(t, c.do("POST", "/v1/motivos-perda-estoque", map[string]any{"nome": "Chuva"}), 201)
	repete("motivo de perda", "/v1/motivos-perda-estoque", map[string]any{"nome": "Chuva"}, "Já existe um motivo com este nome.")

	cupom := map[string]any{"codigo": "UNICO10", "tipo": "valor", "valor": "5"}
	expect(t, c.do("POST", "/v1/cupons", cupom), 201)
	repete("cupom", "/v1/cupons", cupom, "Já existe um cupom com este código.")

	var lojas, grupos []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	vend := ""
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			vend = g["id"].(string)
		}
	}
	acesso := map[string]any{"permitir": true, "grupo_id": vend, "senha": "senha-segura-123"}
	minhasLojas := []string{lojas[0]["id"].(string)}
	func1 := map[string]any{"nome": "Ana Unica", "email": "ana@unica.nitrous.test", "lojas": minhasLojas, "acesso": acesso}
	expect(t, c.do("POST", "/v1/funcionarios", func1), 201)
	func2 := map[string]any{"nome": "Bia Unica", "email": "ana@unica.nitrous.test", "lojas": minhasLojas, "acesso": acesso}
	repete("e-mail do acesso", "/v1/funcionarios", func2, "Este e-mail já está sendo usado por outro acesso.")

	novoIntermediador(t, c, "Mercado Unico", cnpjIntermediador, "UNI-1")
	repete("intermediador (nome)", "/v1/fiscal/intermediadores",
		map[string]any{"nome": "Mercado Unico", "cnpj": cnpjIntermediadorB, "id_cad_int_tran": "UNI-2"}, "Já existe um intermediador com este nome.")
	repete("intermediador (cnpj)", "/v1/fiscal/intermediadores",
		map[string]any{"nome": "Outro Nome", "cnpj": cnpjIntermediador, "id_cad_int_tran": "UNI-1"}, "Já existe um intermediador com este CNPJ e este identificador.")
}
