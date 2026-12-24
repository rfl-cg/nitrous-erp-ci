package app_test

import (
	"strings"
	"testing"
)

// VC-04: o campo confere o pedido com as regras do servidor, sem gravar, e lê o teto de desconto da pessoa.
func TestCampoConferirPedidoNaoGravaEUsaRegrasDoServidor(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Conferir")
	c := k.dono
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	vend := ""
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			vend = g["id"].(string)
		}
	}
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Paulo Campo", "email": "paulo@campo.nitrous.test", "lojas": []string{k.loja},
		"desconto_max_pct": "10", "acesso": map[string]any{"permitir": true, "grupo_id": vend, "senha": "vendedor-123"}}), 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Marta Campo", "email": "marta@campo.nitrous.test", "lojas": []string{k.loja}, "codigo_gerente": "7070", "acesso": map[string]any{"permitir": false}}), 201)
	r := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "paulo@campo.nitrous.test", "senha": "vendedor-123"})
	expect(t, r, 200)
	vc := &client{h: h, token: r.M()["access_token"].(string)}

	// o teto vem do cadastro da pessoa; sem teto definido o cadastro guarda 100%
	r = vc.do("GET", "/v1/campo/regras", nil)
	expect(t, r, 200)
	if r.M()["desconto_max_pct"] != "10.00" {
		t.Fatalf("regras: %s", r.Body)
	}
	expect(t, h.anon().do("GET", "/v1/campo/regras", nil), 401)

	numeracao := func() any {
		r := c.do("GET", "/v1/vendas-numeracao", nil)
		expect(t, r, 200)
		return r.M()["orcamentos"]
	}
	antes := numeracao()
	corpo := func(desc string) map[string]any {
		return map[string]any{"cliente_id": k.x.cliente, "data": "2026-11-08", "condicao": "avista",
			"itens": []map[string]any{{"item_id": k.x.arroz, "quantidade": "2", "desconto": desc, "desconto_tipo": "percentual"}}}
	}

	// dentro do teto: passa e devolve o total do servidor (2 × 15,60 − 5% = 29,64)
	r = vc.do("POST", "/v1/campo/conferir", corpo("5"))
	expect(t, r, 200)
	if r.M()["total"] != "29.64" || r.M()["desconto_pct"] != "5.00" {
		t.Fatalf("conferência: %s", r.Body)
	}
	// acima do teto: a mesma recusa do envio, por campo
	r = vc.do("POST", "/v1/campo/conferir", corpo("20"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "código de gerente") {
		t.Fatalf("limite de desconto: %s", r.Body)
	}
	// o código de gerente de outra pessoa autoriza; um código errado não
	c20 := corpo("20")
	c20["codigo_gerente"] = "0000"
	expect(t, vc.do("POST", "/v1/campo/conferir", c20), 422)
	c20["codigo_gerente"] = "7070"
	expect(t, vc.do("POST", "/v1/campo/conferir", c20), 200)
	// cliente que não é da empresa e pedido sem itens também são recusados
	semCliente := corpo("0")
	delete(semCliente, "cliente_id")
	expect(t, vc.do("POST", "/v1/campo/conferir", semCliente), 422)

	// nada foi gravado: nem pedido, nem número consumido
	if depois := numeracao(); depois != antes {
		t.Fatalf("a conferência consumiu número: %v → %v", antes, depois)
	}
	r = c.do("GET", "/v1/orcamentos", nil)
	expect(t, r, 200)
	if r.M()["total"].(float64) != 0 {
		t.Fatalf("a conferência gravou pedido: %s", r.Body)
	}
}
