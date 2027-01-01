package app_test

import "testing"

func TestEdicaoConcorrenteConfiguracoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Edição Configurações")
	for _, rota := range []string{"/v1/estoque/configuracoes", "/v1/vendas-config", "/v1/financeiro/configuracoes", "/v1/campo/config"} {
		t.Run(rota, func(t *testing.T) {
			r := c.do("GET", rota, nil)
			expect(t, r, 200)
			campos := r.M()
			versao := campos["atualizado_em"]
			delete(campos, "atualizado_em")
			testarEdicaoVersionadaHTTP(t, c, rota, versao, campos)
		})
	}

	vendas := c.do("GET", "/v1/vendas-config", nil).M()
	estoque := c.do("GET", "/v1/estoque/configuracoes", nil).M()
	vendas["versao"] = vendas["atualizado_em"]
	estoque["versao"] = estoque["atualizado_em"]
	delete(vendas, "atualizado_em")
	delete(estoque, "atualizado_em")
	estoque["estoque_negativo"] = false
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", estoque), 200)
	verificarConflitoEdicaoHTTP(t, c, "/v1/vendas-config", vendas)
	if c.do("GET", "/v1/vendas-config", nil).M()["vender_sem_estoque"] != false {
		t.Fatal("a regra de estoque negativo ficou diferente em vendas")
	}
}

func TestEdicaoConcorrenteModelosEmail(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Edição Modelos Email")
	for _, base := range []string{"/v1/modelos-email", "/v1/financeiro/modelos-email"} {
		for _, m := range lista(t, c, base) {
			rota := base + "/" + m["modelo"].(string)
			t.Run(rota, func(t *testing.T) {
				testarEdicaoVersionadaHTTP(t, c, rota, m["atualizado_em"], map[string]any{
					"assunto": "Assunto versionado", "corpo": "Texto versionado",
				})
			})
		}
	}
}

func TestEdicaoConcorrentePerfilPercentuais(t *testing.T) {
	h := setup(t)
	x := montarCampo(t, h, "Edição Perfis")
	const rota = "/v1/campo/perfis-percentuais"
	campos := map[string]any{
		"nome": "Perfil versionado", "versao": "1970-01-01T00:00:00Z",
		"itens": []map[string]any{{"nome": "ICMS", "percentual": "10"}},
	}
	expect(t, x.gerente.do("POST", rota, campos), 201)
	r := x.gerente.do("POST", rota, campos)
	expect(t, r, 409)
	if r.M()["type"] != "/problemas/versao_desatualizada" {
		t.Fatalf("conflito inesperado: %s", r.Body)
	}
	perfil := lista(t, x.gerente, rota)[0]
	campos["versao"] = perfil["atualizado_em"].(string)
	campos["nome"] = "Perfil Versionado"
	campos["itens"] = []map[string]any{{"nome": "ICMS", "percentual": "12"}}
	r = x.gerente.do("POST", rota, campos)
	expect(t, r, 201)
	if r.M()["id"] != perfil["id"] {
		t.Fatal("o nome equivalente criou outro perfil")
	}
	r = x.gerente.do("POST", rota, campos)
	expect(t, r, 409)
	if r.M()["type"] != "/problemas/versao_desatualizada" {
		t.Fatalf("conflito inesperado: %s", r.Body)
	}
	delete(campos, "versao")
	expect(t, x.gerente.do("POST", rota, campos), 201)
}
