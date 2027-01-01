package app_test

import (
	"maps"
	"testing"
)

func TestEdicaoConcorrenteFormularios(t *testing.T) {
	h := setup(t)
	cadastro := h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{
		"empresa": "Versão Formulários", "nome": "Admin Versão", "email": "versao-formularios@nitrous.test", "senha": "senha-forte-123",
	})
	expect(t, cadastro, 200)
	c := &client{h: h, token: cadastro.M()["access_token"].(string)}
	b := carregarBase(t, c)
	f := montarFin(t, c)
	forn := fornecedor(t, c, "04221987000125", "Fornecedor concorrente")
	prod := c.do("POST", "/v1/produtos", produto(b, "Produto concorrente", nil))
	expect(t, prod, 201)
	serv := c.do("POST", "/v1/servicos", map[string]any{"nome": "Serviço concorrente", "valor_venda": "50", "lojas": []map[string]any{{"loja_id": b.loja}}})
	expect(t, serv, 201)
	sit := lista(t, c, "/v1/situacoes-compra")[0]["id"]
	compra := func(item any) map[string]any {
		return map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05", "situacao_id": sit,
			"itens": []map[string]any{{"item_id": item, "quantidade": "2", "custo_unit": "20"}}}
	}
	grupo := map[string]any{"nome": "Tributação concorrente", "regras": []map[string]any{{
		"ufs": []string{}, "icms": map[string]any{"situacao": "00", "origem": 0, "aliquota": "18"},
		"ipi": map[string]any{"situacao": ""}, "pis": map[string]any{"situacao": "01", "aliquota": "0.65"},
		"cofins": map[string]any{"situacao": "01", "aliquota": "3"},
		"ibscbs": map[string]any{"situacao": "000", "classificacao": "000001", "cbs": map[string]any{"aliquota": "0.9"},
			"ibs_estadual": map[string]any{"aliquota": "0.1"}, "ibs_municipal": map[string]any{}},
	}}}
	g := c.do("POST", "/v1/fiscal/tributacoes", grupo)
	expect(t, g, 201)
	natureza := map[string]any{"nome": "Remessa concorrente", "tipo": "saida", "finalidade": 1, "consumidor_final": false,
		"atendimento": 0, "grupo_id": g.M()["id"], "cfop_interno": "5915", "cfop_interestadual": "6915", "lojas": []string{b.loja}}

	for _, caso := range []struct {
		rota, campo string
		corpo       map[string]any
		criado      int
		id          any
	}{
		{"/compras-produtos", "observacoes", compra(prod.M()["id"]), 201, nil},
		{"/compras-servicos", "observacoes", compra(serv.M()["id"]), 201, nil},
		{"/financeiro/contas-a-pagar", "descricao", f.pagar(nil), 201, nil},
		{"/financeiro/contas-a-receber", "descricao", f.receber(nil), 201, nil},
		{"/financeiro/condicoes-pagamento", "nome", cond30_60_90("Condição concorrente", nil), 200, nil},
		{"/tabelas-preco", "nome", map[string]any{"nome": "Tabela concorrente", "lojas": []string{b.loja}}, 201, nil},
		{"/fiscal/tributacoes", "nome", grupo, 201, g.M()["id"]},
		{"/fiscal/naturezas", "nome", natureza, 201, nil},
	} {
		t.Run(caso.rota, func(t *testing.T) {
			base := "/v1" + caso.rota
			id := caso.id
			var lido map[string]any
			if id == nil {
				r := c.do("POST", base, caso.corpo)
				expect(t, r, caso.criado)
				id = r.M()["id"]
			}
			path := base + "/" + id.(string)
			if caso.rota == "/tabelas-preco" {
				for _, item := range lista(t, c, base) {
					if item["id"] == id {
						lido = item
					}
				}
			} else {
				r := c.do("GET", path, nil)
				expect(t, r, 200)
				lido = r.M()
			}
			versao, ok := lido["atualizado_em"].(string)
			if !ok || versao == "" {
				t.Fatalf("registro sem versão: %v", lido)
			}
			body := maps.Clone(caso.corpo)
			body[caso.campo], body["versao"] = "Primeira edição "+caso.rota, versao
			// Nomes dos cadastros têm limites distintos; o sufixo também evita duplicidade.
			salvo := c.do("PUT", path, body)
			expect(t, salvo, 200)
			nova, ok := salvo.M()["atualizado_em"].(string)
			if !ok || nova == versao {
				t.Fatalf("resposta sem a nova versão: %s", salvo.Body)
			}
			body[caso.campo] = "Edição obsoleta"
			conflito := c.do("PUT", path, body)
			expect(t, conflito, 409)
			if conflito.M()["type"] != "/problemas/versao_desatualizada" {
				t.Fatalf("tipo incorreto: %s", conflito.Body)
			}
			delete(body, "versao")
			body[caso.campo] = "Edição sem versão"
			legado := c.do("PUT", path, body)
			expect(t, legado, 200)
			if legado.M()[caso.campo] != body[caso.campo] || legado.M()["atualizado_em"] == nova {
				t.Fatalf("edição sem versão não aplicada: %s", legado.Body)
			}
			if caso.rota == "/compras-produtos" {
				verificarVersaoAposRecebimento(t, c, path, sit, legado.M()["atualizado_em"])
			}
		})
	}
}

func verificarVersaoAposRecebimento(t *testing.T, c *client, path string, situacao, versao any) {
	t.Helper()
	r := c.do("POST", path+"/recebimentos", map[string]any{"itens": []map[string]any{qtdRec(1, "1")}})
	expect(t, r, 201)
	aposReceber := r.M()["compra_atualizado_em"]
	if aposReceber == nil || aposReceber == versao || aposReceber != c.do("GET", path, nil).M()["atualizado_em"] {
		t.Fatalf("versão após o recebimento: %v", aposReceber)
	}

	r = c.do("PUT", path+"/situacao", map[string]any{"situacao_id": situacao, "versao": versao})
	expect(t, r, 409)
	if r.M()["type"] != "/problemas/versao_desatualizada" {
		t.Fatalf("tipo incorreto: %s", r.Body)
	}

	r = c.do("PUT", path+"/situacao", map[string]any{"situacao_id": situacao, "versao": aposReceber})
	expect(t, r, 200)
	if r.M()["atualizado_em"] != aposReceber {
		t.Fatalf("uma troca para a situação atual mudou a versão: %s", r.Body)
	}
}
