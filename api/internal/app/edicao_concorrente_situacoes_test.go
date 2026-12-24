package app_test

import "testing"

func TestEdicaoConcorrenteSituacoes(t *testing.T) {
	h := setup(t)
	cadastro := h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{
		"empresa": "Versão Situações", "nome": "Admin Versão", "email": "versao-situacoes@nitrous.test", "senha": "senha-forte-123",
	})
	expect(t, cadastro, 200)
	c := &client{h: h, token: cadastro.M()["access_token"].(string)}

	for _, caso := range []struct {
		rota, consulta string
	}{
		{"/situacoes-compra", "/situacoes-compra"},
		{"/situacoes-pedido/orcamento", "/situacoes-pedido?etapa=orcamento"},
		{"/situacoes-pedido/venda", "/situacoes-pedido?etapa=venda"},
		{"/financeiro/situacoes", "/financeiro/situacoes"},
	} {
		t.Run(caso.rota, func(t *testing.T) {
			base := "/v1" + caso.rota
			corpo := map[string]any{"nome": "Situação concorrente", "cor": "cinza"}
			if caso.rota == "/situacoes-compra" {
				corpo["lancamento"] = "nao"
			}
			criado := c.do("POST", base, corpo)
			expect(t, criado, 201)
			id := criado.M()["id"].(string)
			versao := criado.M()["atualizado_em"]
			if versao == nil {
				t.Fatal("criação sem versão")
			}
			path := base + "/" + id

			corpo["nome"], corpo["versao"] = "Edição com versão", versao
			atual := c.do("PUT", path, corpo)
			expect(t, atual, 200)
			nova := atual.M()["atualizado_em"]
			if nova == nil || nova == versao {
				t.Fatalf("edição sem nova versão: %s", atual.Body)
			}
			corpo["nome"] = "Edição obsoleta"
			conflito := c.do("PUT", path, corpo)
			expect(t, conflito, 409)
			if conflito.M()["type"] != "/problemas/versao_desatualizada" {
				t.Fatalf("tipo incorreto: %s", conflito.Body)
			}
			delete(corpo, "versao")
			corpo["nome"] = "Edição sem versão"
			legado := c.do("PUT", path, corpo)
			expect(t, legado, 200)
			versao = legado.M()["atualizado_em"]
			if versao == nil || versao == nova {
				t.Fatalf("edição legada sem nova versão: %s", legado.Body)
			}

			registros := lista(t, c, "/v1"+caso.consulta)
			ids := make([]string, 0, len(registros))
			versoes := map[string]any{}
			ordens := map[string]any{}
			for _, item := range registros {
				chave := item["id"].(string)
				ids = append(ids, chave)
				versoes[chave] = item["atualizado_em"]
				ordens[chave] = item["ordem"]
			}
			ordem := map[string]any{"ids": ids, "versoes": versoes, "ordens": ordens}
			ids[0], ids[len(ids)-1] = ids[len(ids)-1], ids[0]
			expect(t, c.do("PUT", base+"/ordem", ordem), 200)
			for i, item := range lista(t, c, "/v1"+caso.consulta) {
				if item["id"] != ids[i] || item["atualizado_em"] != versoes[ids[i]] {
					t.Fatalf("ordenação deveria mudar só as posições: %v", item)
				}
			}
			conflito = c.do("PUT", base+"/ordem", ordem)
			expect(t, conflito, 409)
			if conflito.M()["type"] != "/problemas/versao_desatualizada" {
				t.Fatalf("tipo incorreto na ordenação: %s", conflito.Body)
			}
			corpo["versao"], corpo["nome"] = versao, "Edição após reordenação"
			expect(t, c.do("PUT", path, corpo), 200)
			// Tornar outra situação padrão muda a ficha do padrão anterior.
			var anterior map[string]any
			for _, item := range lista(t, c, "/v1"+caso.consulta) {
				if item["padrao"] == true && item["quitado"] != true {
					anterior = item
					break
				}
			}
			if anterior == nil {
				t.Fatal("sem situação padrão")
			}
			delete(corpo, "versao")
			corpo["padrao"] = true
			expect(t, c.do("PUT", path, corpo), 200)
			for _, item := range lista(t, c, "/v1"+caso.consulta) {
				if item["id"] == anterior["id"] && (item["padrao"] != false || item["atualizado_em"] == anterior["atualizado_em"]) {
					t.Fatalf("o padrão anterior deveria perder a marcação e avançar a versão: %v", item)
				}
			}

		})
	}
}

func TestEdicaoConcorrenteGrupos(t *testing.T) {
	h := setup(t)
	cadastro := h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{
		"empresa": "Versão Grupos", "nome": "Admin Versão", "email": "versao-grupos@nitrous.test", "senha": "senha-forte-123",
	})
	expect(t, cadastro, 200)
	c := &client{h: h, token: cadastro.M()["access_token"].(string)}
	corpo := map[string]any{"nome": "Grupo concorrente", "permissoes": []string{}}
	criado := c.do("POST", "/v1/grupos-acesso", corpo)
	expect(t, criado, 201)
	path := "/v1/grupos-acesso/" + criado.M()["id"].(string)
	versao := criado.M()["atualizado_em"]
	if versao == nil {
		t.Fatal("criação sem versão")
	}
	corpo["versao"], corpo["permissoes"] = versao, []string{"cadastros.clientes.ver"}
	editado := c.do("PUT", path, corpo)
	expect(t, editado, 200)
	atual := editado.M()["atualizado_em"]
	if atual == nil || atual == versao {
		t.Fatalf("mudança das permissões sem nova versão: %s", editado.Body)
	}
	corpo["nome"] = "Grupo renomeado"
	obsoleto := c.do("PUT", path, corpo)
	expect(t, obsoleto, 409)
	if obsoleto.M()["type"] != "/problemas/versao_desatualizada" {
		t.Fatalf("tipo incorreto: %s", obsoleto.Body)
	}
	delete(corpo, "versao")
	expect(t, c.do("PUT", path, corpo), 200)
}
