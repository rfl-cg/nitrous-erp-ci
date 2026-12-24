package app_test

import (
	"slices"
	"testing"

	"nitrous/api/internal/platform/br"
)

// Sonda da re-revisão: a liberação legítima executa em cada caminho, nos dois modos, e o documento trocado é recusado também no
// recebimento e na devolução de crédito.
func TestSondaRev56cLiberacoes(t *testing.T) {
	for _, modo := range []string{"compat", "ativo"} {
		for _, caso := range []string{"conta", "lote", "credito", "recebimento", "edicao", "recebimento trocado", "credito trocado"} {
			t.Run(modo+" "+caso, func(t *testing.T) {
				h := setup(t)
				c, email := h.empresa("Sonda Liberacoes")
				x := montarAlcada(t, c)
				outro := fornecedor(t, c, "11222333000181", "Outro Fornecedor")
				modosPERM19(t, h, tenantDe(t, h, email), `{"compras":"`+modo+`","financeiro":"`+modo+`"}`)
				aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador Sonda", append(slices.Clone(perfilAprovador), "alcada.aprovar", "alcada.ver",
					"estoque.compras.ver", "estoque.compras.editar", "financeiro.baixar", "financeiro.pagar.ver", "financeiro.pagar.criar"))
				var credito string
				if caso == "credito" || caso == "credito trocado" {
					v := montarVendas(t, c)
					r := c.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": v.cliente, "valor": "900,00", "data": br.Hoje(), "conta_bancaria_id": x.fin.conta, "forma_pagamento_id": x.fin.din})
					expect(t, r, 201)
					credito = r.M()["id"].(string)
				}
				regrasMCP(t, c, true, map[string]string{"vendas_compras": "pedir", "financeiro": "pedir", "estoque": "pedir"})
				ligarLiberacao(t, c, true)
				ag, _ := novoAgente(t, h, c, "Agente Sonda")
				compra := func() string {
					definirAlcada(t, c, "compra", "500,00", true, nil)
					r := c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, "100"))
					expect(t, r, 201)
					return r.M()["id"].(string)
				}
				conta := func(valor string) string {
					r := c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"valor": valor}))
					expect(t, r, 201)
					return r.M()["id"].(string)
				}
				var pedido, efeito, alvo, comando string
				switch caso {
				case "conta":
					definirAlcada(t, c, "pagamento", "500,00", true, nil)
					alvo = conta("1.000,00")
					pedido = pendenteDe(t, ag.chama("baixar_lancamento", map[string]any{"tipo": "pagar", "id": alvo, "campos": map[string]any{}}))
					efeito = `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1::uuid`
				case "lote":
					definirAlcada(t, c, "pagamento", "500,00", true, nil)
					alvo = conta("1.000,00")
					pedido = pendenteDe(t, ag.chama("baixar_lancamentos_em_massa", map[string]any{"tipo": "pagar", "ids": []string{alvo, conta("100,00")}}))
					efeito = `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1::uuid`
				case "credito", "credito trocado":
					definirAlcada(t, c, "pagamento", "500,00", true, nil)
					alvo = credito
					pedido = pendenteDe(t, ag.chama("devolver_adiantamento_cliente", map[string]any{"credito_id": alvo, "campos": map[string]any{}}))
					efeito = `SELECT count(*) FROM credito_devolucoes WHERE credito_id = $1::uuid`
					comando = `UPDATE creditos_cliente SET valor = valor - 100 WHERE id = NEW.alvo_id`
				case "recebimento", "recebimento trocado":
					alvo = compra()
					pedido = pendenteDe(t, ag.chama("registrar_recebimento_compra", map[string]any{"compra_id": alvo, "restante": true}))
					efeito = `SELECT count(*) FROM compra_recebimentos WHERE compra_id = $1::uuid`
					comando = `UPDATE compras SET fornecedor_id = '` + outro + `' WHERE id = NEW.alvo_id`
				case "edicao":
					alvo = compra()
					pedido = pendenteDe(t, ag.chama("atualizar_compra", map[string]any{"tipo": "produto", "id": alvo, "compra": x.compra(x.confirm, "100")}))
					efeito = `SELECT count(*) FROM lancamentos WHERE origem_id = $1::uuid AND deleted_at IS NULL`
				}
				r := aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
				expect(t, r, 200)
				if r.M()["estado"] != "falhou" {
					t.Fatalf("a alçada deveria barrar: %s", r.Body)
				}
				trocado := caso == "credito trocado" || caso == "recebimento trocado"
				if trocado {
					trocarDepoisDoClique(t, h, comando)
				}
				r = liberarMCP(aprov, pedido)
				feitos := contar8(t, h, efeito, alvo)
				t.Logf("SONDA %s %s status=%d estado=%v erro=%v efeitos=%d", modo, caso, r.Status, r.M()["estado"], r.M()["erro_execucao"], feitos)
				if trocado {
					if r.Status != 409 || feitos != 0 {
						t.Fatalf("o documento trocado deveria ser recusado: %d %s (%d)", r.Status, r.Body, feitos)
					}
					return
				}
				if r.Status != 200 || r.M()["estado"] != "aprovada" || feitos == 0 {
					t.Fatalf("a liberação legítima deveria executar: %d %s (%d)", r.Status, r.Body, feitos)
				}
			})
		}
	}
}
