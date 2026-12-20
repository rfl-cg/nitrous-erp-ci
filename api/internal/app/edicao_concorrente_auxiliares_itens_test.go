package app_test

import "testing"

func TestEdicaoConcorrenteAuxiliaresItens(t *testing.T) {
	testarEdicaoAuxiliares(t, "itens", map[string]map[string]any{
		"unidades":        {"sigla": "CX99"},
		"grades":          {"valores": []string{"Pequeno", "Grande"}},
		"grupos-produtos": {},
		"modelos-etiqueta": {"config": map[string]any{
			"padrao": "personalizado", "altura_mm": 25, "largura_mm": 63.5, "pagina": "a4",
			"colunas": 3, "linhas": 11, "margem_superior_mm": 13, "margem_lateral_mm": 7,
			"passo_vertical_mm": 25.4, "passo_horizontal_mm": 66, "fonte": "helvetica", "fonte_pt": 8,
			"campos": []map[string]any{{"campo": "nome", "x": 2, "y": 2, "largura": 59, "altura": 6}},
		}},
	})
}

func TestEdicaoConcorrenteUnidadePadrao(t *testing.T) {
	h := setup(t)
	cadastro := h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{
		"empresa": "Unidades Padrão", "nome": "Admin Unidades", "email": "versao-unidades@nitrous.test", "senha": "senha-forte-123",
	})
	expect(t, cadastro, 200)
	c := &client{h: h, token: cadastro.M()["access_token"].(string)}
	const path = "/v1/unidades"
	primeira := c.do("POST", path, map[string]any{"nome": "Caixa", "sigla": "CX99", "padrao": true})
	expect(t, primeira, 201)
	segunda := c.do("POST", path, map[string]any{"nome": "Peça", "sigla": "PC99", "padrao": true})
	expect(t, segunda, 201)
	edicao := c.do("PUT", path+"/"+primeira.M()["id"].(string), map[string]any{
		"nome": "Caixa editada", "sigla": "CX99", "padrao": true, "versao": primeira.M()["atualizado_em"],
	})
	expect(t, edicao, 409)
	if edicao.M()["type"] != "/problemas/versao_desatualizada" {
		t.Fatalf("conflito inesperado: %s", edicao.Body)
	}
	for _, unidade := range lista(t, c, path) {
		if unidade["id"] == segunda.M()["id"] && unidade["padrao"] != true {
			t.Fatalf("edição obsoleta desmarcou a unidade padrão: %v", unidade)
		}
	}
}
