package app_test

import "testing"

func TestEdicaoConcorrenteAuxiliaresVendas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Edição Auxiliares Vendas")
	b := carregarBase(t, c)
	for _, caso := range []struct {
		recurso string
		campos  map[string]any
		campo   string
		novo    string
	}{
		{"canais-venda", map[string]any{"nome": "Canal original"}, "nome", "Canal atualizado"},
		{"motivos-perda", map[string]any{"nome": "Motivo original"}, "nome", "Motivo atualizado"},
		{"formas-pagamento", map[string]any{"nome": "Forma original", "tipo": "pix"}, "nome", "Forma atualizada"},
		{"mensagens-venda", map[string]any{"modelo": "venda", "assunto": "Assunto original", "corpo_email": "Mensagem"}, "assunto", "Assunto atualizado"},
		{"metas-venda", map[string]any{"mes": diaEm(0)[:7], "loja_id": b.loja, "valor": "500"}, "valor", "800"},
	} {
		t.Run(caso.recurso, func(t *testing.T) {
			base := "/v1/" + caso.recurso
			r := c.do("POST", base, caso.campos)
			expect(t, r, 201)
			id := r.M()["id"].(string)
			for _, dado := range lista(t, c, base) {
				if dado["id"] == id {
					caso.campos["versao"] = dado["atualizado_em"].(string)
					break
				}
			}
			if caso.campos["versao"] == nil {
				t.Fatal("a lista não trouxe a versão do registro")
			}
			rota := base + "/" + id
			caso.campos[caso.campo] = caso.novo
			expect(t, c.do("PUT", rota, caso.campos), 200)
			verificarConflitoEdicaoHTTP(t, c, rota, caso.campos)
			delete(caso.campos, "versao")
			expect(t, c.do("PUT", rota, caso.campos), 200)
		})
	}
}

func TestEdicaoConcorrenteAcoesPedido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Edição Ações Pedido")
	x := montarVendas(t, c)
	motivo := c.do("POST", "/v1/motivos-perda", map[string]any{"nome": "Motivo versionado"})
	expect(t, motivo, 201)
	for _, caso := range []struct {
		recurso, acao string
		campos        map[string]any
	}{
		{"orcamentos", "motivo-perda", map[string]any{"motivo_id": motivo.M()["id"]}},
		{"orcamentos", "situacao", map[string]any{"situacao_id": x.sitOrc["Concretizado"]}},
		{"vendas", "situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}},
	} {
		t.Run(caso.recurso+"/"+caso.acao, func(t *testing.T) {
			base := "/v1/" + caso.recurso
			r := c.do("POST", base, map[string]any{
				"cliente_id": x.cliente, "data": diaEm(0),
				"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}},
			})
			expect(t, r, 201)
			ficha := base + "/" + r.M()["id"].(string)
			r = c.do("GET", ficha, nil)
			expect(t, r, 200)
			caso.campos["versao"] = r.M()["atualizado_em"].(string)
			rota := ficha + "/" + caso.acao
			expect(t, c.do("PUT", rota, caso.campos), 200)
			verificarConflitoEdicaoHTTP(t, c, rota, caso.campos)
			delete(caso.campos, "versao")
			expect(t, c.do("PUT", rota, caso.campos), 200)
		})
	}
}
