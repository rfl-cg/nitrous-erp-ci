package app_test

import "testing"

func TestEdicaoConcorrenteAuxiliaresCadastros(t *testing.T) {
	testarEdicaoAuxiliares(t, "cadastros", map[string]map[string]any{
		"tipos-contato":  {},
		"tipos-endereco": {},
		"campos-extras":  {"entidade": "cliente", "tipo": "texto"},
	})
}

func testarEdicaoAuxiliares(t *testing.T, modulo string, recursos map[string]map[string]any) {
	t.Helper()
	h := setup(t)
	cadastro := h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{
		"empresa": "Versão Auxiliares", "nome": "Admin Auxiliares", "email": "versao-auxiliares-" + modulo + "@nitrous.test", "senha": "senha-forte-123",
	})
	expect(t, cadastro, 200)
	c := &client{h: h, token: cadastro.M()["access_token"].(string)}

	for recurso, body := range recursos {
		t.Run(recurso, func(t *testing.T) {
			base := "/v1/" + recurso
			body["nome"] = "Auxiliar original"
			criado := c.do("POST", base, body)
			expect(t, criado, 201)
			id := criado.M()["id"].(string)
			path := base + "/" + id
			var versao any
			for _, item := range lista(t, c, base) {
				if item["id"] == id {
					versao = item["atualizado_em"]
				}
			}
			if valor, ok := versao.(string); !ok || valor == "" || valor != criado.M()["atualizado_em"] {
				t.Fatalf("versão da listagem divergente da criação: %v, %s", versao, criado.Body)
			}

			body["nome"], body["versao"] = "Primeira edição", versao
			salvo := c.do("PUT", path, body)
			expect(t, salvo, 200)
			nova, ok := salvo.M()["atualizado_em"].(string)
			if !ok || nova == "" || nova == versao {
				t.Fatalf("versão não avançou: %s", salvo.Body)
			}

			body["nome"] = "Edição obsoleta"
			conflito := c.do("PUT", path, body)
			expect(t, conflito, 409)
			if conflito.M()["type"] != "/problemas/versao_desatualizada" ||
				conflito.M()["detail"] != "Este registro mudou desde que você abriu. Recarregue para ver a versão atual." {
				t.Fatalf("conflito inesperado: %s", conflito.Body)
			}
			for _, item := range lista(t, c, base) {
				if item["id"] == id && (item["nome"] != "Primeira edição" || item["atualizado_em"] != nova) {
					t.Fatalf("edição obsoleta alterou o registro: %v", item)
				}
			}

			delete(body, "versao")
			body["nome"] = "Edição sem versão"
			legado := c.do("PUT", path, body)
			expect(t, legado, 200)
			if legado.M()["nome"] != body["nome"] || legado.M()["atualizado_em"] == nova {
				t.Fatalf("edição sem versão não aplicada: %s", legado.Body)
			}
		})
	}
}
