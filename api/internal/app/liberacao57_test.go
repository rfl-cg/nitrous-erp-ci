package app_test

// liberacao-57: a aprovação da alçada fica presa ao conteúdo do documento em todos os modos e é conferida contra o que vai ficar
// gravado. O que não muda para quem, o quê, quanto e como se paga (observações, número da nota, prazo de entrega, dados de contato)
// não derruba a aprovação.

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/migrations"
)

type cen57L struct {
	h     *harness
	c, ap *client
	al    cenarioAlcada
}

// montar57L cria a empresa com o dono (que pede) e um aprovador; ativo liga os módulos da alçada em «ativo».
func montar57L(t *testing.T, nome string, ativo bool) cen57L {
	t.Helper()
	h := setup(t)
	c, _ := h.empresa(nome)
	k := cen57L{h: h, c: c, al: montarAlcada(t, c)}
	k.ap, _ = usuarioNoGrupo(t, h, c, "Aprovador 57", []string{"alcada.aprovar", "alcada.ver"})
	if ativo {
		me := c.do("GET", "/v1/auth/me", nil).M()
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE acesso_config SET modo = '{"compras":"ativo","financeiro":"ativo","vendas":"ativo"}'
			WHERE tenant_id = (SELECT tenant_id FROM users WHERE id = $1)`, me["user_id"]); err != nil {
			t.Fatal(err)
		}
	}
	return k
}

func (k cen57L) aprovar(t *testing.T, tipo, alvo string) string {
	t.Helper()
	id := solicitar(t, k.c, tipo, alvo)
	expect(t, k.ap.do("POST", "/v1/aprovacoes/"+id+"/aprovar", map[string]any{}), 200)
	return id
}

func (k cen57L) compra(t *testing.T) string {
	t.Helper()
	r := k.c.do("POST", "/v1/compras-produtos", k.al.compra(k.al.emAberto, "20"))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (k cen57L) lancar(id string) resp {
	return k.c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": k.al.confirm})
}

func (k cen57L) receber(id string, qtd string) resp {
	corpo := map[string]any{"restante": true}
	if qtd != "" {
		corpo = map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": qtd}}}
	}
	return k.c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", corpo)
}

// mudou confere a recusa que diz o que mudou e o que fazer.
func mudou(t *testing.T, r resp, passo, parte string) {
	t.Helper()
	corpo := string(r.Body)
	if r.Status != 409 || !strings.Contains(corpo, "aprovacao_necessaria") || !strings.Contains(corpo, "mudou depois da aprovação") ||
		!strings.Contains(corpo, parte) || !strings.Contains(corpo, "novamente") {
		t.Fatalf("%s: esperava a recusa com «%s», veio %d: %s", passo, parte, r.Status, r.Body)
	}
}

// outroConteudo é a mesma compra, com o mesmo total, para outro fornecedor e com outro custo e quantidade.
func (k cen57L) outroConteudo(t *testing.T, situacao string) map[string]any {
	t.Helper()
	m := k.al.compra(situacao, "20")
	m["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
	m["itens"] = []map[string]any{{"item_id": k.al.prod, "quantidade": "1", "custo_unit": "200,00"}}
	return m
}

func TestLiberacao57CompraTrocada(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Lib57 Compra "+nome, ativo)
			definirAlcada(t, k.c, "compra", "100,00", true, nil)
			outro := k.outroConteudo(t, k.al.emAberto)

			// trocar e depois lançar
			id := k.compra(t)
			k.aprovar(t, "compra", id)
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, outro), 200)
			r := k.lancar(id)
			mudou(t, r, "trocar e depois lançar", "fornecedor")
			mudou(t, r, "trocar e depois lançar", "itens")
			st := k.c.do("GET", "/v1/aprovacoes/situacao?tipo=compra&alvo_id="+id, nil)
			expect(t, st, 200)
			if st.M()["liberada"] != false || !strings.Contains(string(st.Body), "mudou depois da aprovação") {
				t.Fatalf("a caixa deveria dizer o que mudou: %s", st.Body)
			}
			// o que vale agora pode ser pedido e aprovado de novo
			k.aprovar(t, "compra", id)
			expect(t, k.lancar(id), 200)

			// trocar e lançar no mesmo salvar
			id = k.compra(t)
			k.aprovar(t, "compra", id)
			junto := map[string]any{}
			for c, v := range outro {
				junto[c] = v
			}
			junto["situacao_id"] = k.al.confirm
			mudou(t, k.c.do("PUT", "/v1/compras-produtos/"+id, junto), "trocar e lançar juntos", "fornecedor")

			// o que não muda o que foi aprovado não derruba: observações, número da nota e o cadastro de contato do fornecedor
			id = k.compra(t)
			k.aprovar(t, "compra", id)
			leve := k.al.compra(k.al.emAberto, "20")
			leve["observacoes"], leve["observacoes_internas"], leve["nfe_numero"] = "Entregar de manhã", "conferir", "12345"
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, leve), 200)
			if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET observacoes = 'ligar antes', telefone = '7133330000', updated_at = now() WHERE id = $1`, k.al.forn); err != nil {
				t.Fatal(err)
			}
			expect(t, k.lancar(id), 200)
		})
	}
}

func TestLiberacao57Recebimentos(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Lib57 Receber "+nome, ativo)
			definirAlcada(t, k.c, "compra", "100,00", true, nil)
			// em partes, com a mesma aprovação
			id := k.compra(t)
			k.aprovar(t, "compra", id)
			expect(t, k.receber(id, "5"), 201)
			expect(t, k.receber(id, "5"), 201)
			expect(t, k.receber(id, ""), 201)

			// conteúdo trocado: não recebe
			id = k.compra(t)
			k.aprovar(t, "compra", id)
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, k.outroConteudo(t, k.al.emAberto)), 200)
			mudou(t, k.receber(id, ""), "receber a compra trocada", "fornecedor")
		})
	}
}

func TestLiberacao57Pagamento(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Lib57 Pagar "+nome, ativo)
			definirAlcada(t, k.c, "pagamento", "100,00", true, nil)
			fin := k.al.fin
			corpo := fin.pagar(map[string]any{"valor": "200,00", "pessoa_id": k.al.forn, "forma_pagamento_id": fin.din})
			conta := func() string {
				r := k.c.do("POST", "/v1/financeiro/contas-a-pagar", corpo)
				expect(t, r, 201)
				return r.M()["id"].(string)
			}
			editar := func(id string, extra map[string]any) {
				m := map[string]any{}
				for c, v := range corpo {
					m[c] = v
				}
				for c, v := range extra {
					m[c] = v
				}
				expect(t, k.c.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, m), 200)
			}
			paga := func(id, v string) resp {
				return k.c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/baixas", map[string]any{"valor": v})
			}

			id := conta()
			k.aprovar(t, "pagamento", id)
			editar(id, map[string]any{"pessoa_id": fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")})
			mudou(t, paga(id, "200,00"), "favorecido trocado", "favorecido")

			id = conta()
			k.aprovar(t, "pagamento", id)
			editar(id, map[string]any{"descricao": "Aluguel de dezembro", "vencimento": "2026-12-28", "observacao": "pagar cedo"})
			expect(t, paga(id, "50,00"), 200)
			expect(t, paga(id, "150,00"), 200)
		})
	}
}

func TestLiberacao57Venda(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Lib57 Venda "+nome, ativo)
			x := montarVendas(t, k.c)
			expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
			orcamento := func(id, qtd, unit string, extra map[string]any) string {
				m := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd, "valor_unit": unit}},
					"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "78,00", "forma_id": x.formaDinheiro}}}
				for c, v := range extra {
					m[c] = v
				}
				if id == "" {
					r := k.c.do("POST", "/v1/orcamentos", m)
					expect(t, r, 201)
					return r.M()["id"].(string)
				}
				expect(t, k.c.do("PUT", "/v1/orcamentos/"+id, m), 200)
				return id
			}

			id := orcamento("", "5", "15,60", nil)
			k.aprovar(t, "venda", id)
			orcamento(id, "1", "78,00", nil) // mesmo total, outra quantidade e outro preço
			mudou(t, gerarVendaAlcada(k.c, x, id), "itens trocados", "itens")

			id = orcamento("", "5", "15,60", nil)
			k.aprovar(t, "venda", id)
			orcamento(id, "5", "15,60", map[string]any{"observacoes": "entregar à tarde", "observacoes_internas": "cliente antigo"})
			expect(t, gerarVendaAlcada(k.c, x, id), 200)
		})
	}
}

// Pelo agente (MCP) é o mesmo serviço: a mesma recusa, com o que mudou.
func TestLiberacao57MCP(t *testing.T) {
	k := montar57L(t, "Lib57 MCP", false)
	definirAlcada(t, k.c, "compra", "100,00", true, nil)
	id := k.compra(t)
	k.aprovar(t, "compra", id)
	expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, k.outroConteudo(t, k.al.emAberto)), 200)
	out, err := chamarMCP(k.h.sessaoMCP(t, k.c, "mcp:read", "mcp:write"), "trocar_situacao_compra", map[string]any{"id": id, "situacao_id": k.al.confirm})
	if err == nil || !strings.Contains(err.Error(), "mudou depois da aprovação") {
		t.Fatalf("o agente deveria receber o que mudou: %v %v", out, err)
	}
}

// Os pedidos abertos antes desta versão não têm a impressão: seguem valendo como antes (a migration prende os que existem ao documento
// daquele momento; sem impressão só fica o que a versão anterior criar).
func TestLiberacao57AprovacaoAntiga(t *testing.T) {
	k := montar57L(t, "Lib57 Antiga", false)
	definirAlcada(t, k.c, "compra", "100,00", true, nil)
	id := k.compra(t)
	ap := k.aprovar(t, "compra", id)
	antiga := func(expira string) {
		if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE aprovacoes SET hash_alvo = NULL, partes = NULL, expira_em = `+expira+` WHERE id = $1`, ap); err != nil {
			t.Fatal(err)
		}
	}
	antiga("now() - interval '1 minute'")
	expect(t, k.lancar(id), 409)
	antiga("NULL")
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE aprovacoes SET decidida_em = now() - interval '73 hours', solicitada_em = now() - interval '74 hours' WHERE id = $1`, ap); err != nil {
		t.Fatal(err)
	}
	expect(t, k.lancar(id), 409)
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE aprovacoes SET decidida_em = now() - interval '71 hours' WHERE id = $1`, ap); err != nil {
		t.Fatal(err)
	}
	expect(t, k.lancar(id), 200)
}

// Trocar e lançar no mesmo salvar é recusado e nada é gravado: fazer o que a mensagem manda precisa funcionar.
func TestLiberacao57SeguirAMensagem(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Lib57 Seguir "+nome, ativo)
			definirAlcada(t, k.c, "compra", "100,00", true, nil)
			outro := k.outroConteudo(t, k.al.emAberto)
			id := k.compra(t)
			k.aprovar(t, "compra", id)
			junto := map[string]any{}
			for c, v := range outro {
				junto[c] = v
			}
			junto["situacao_id"] = k.al.confirm
			r := k.c.do("PUT", "/v1/compras-produtos/"+id, junto)
			mudou(t, r, "trocar e lançar juntos", "salve sem lançar")
			// antes de salvar, o que está gravado ainda é o que foi aprovado
			r = k.c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "compra", "alvo_id": id})
			if r.Status != 409 || !strings.Contains(string(r.Body), "já está aprovada") {
				t.Fatalf("pedir sem salvar: %d %s", r.Status, r.Body)
			}
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, outro), 200)
			k.aprovar(t, "compra", id)
			expect(t, k.lancar(id), 200)

			// o pedido pendente de um documento que mudou não é decidido, e quem decide sabe o que dizer a quem pediu
			id = k.compra(t)
			ap := solicitar(t, k.c, "compra", id)
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, outro), 200)
			r = k.ap.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{})
			if r.Status != 409 || !strings.Contains(string(r.Body), "solicitar a aprovação novamente") {
				t.Fatalf("decidir o que mudou: %d %s", r.Status, r.Body)
			}

			// venda salva e concretizada no mesmo pedido
			x := montarVendas(t, k.c)
			expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
			venda := func(qtd, unit string, situacao string) map[string]any {
				m := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd, "valor_unit": unit}},
					"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "78,00", "forma_id": x.formaDinheiro}}}
				if situacao != "" {
					m["situacao_id"] = x.sitVen[situacao]
				}
				return m
			}
			r = k.c.do("POST", "/v1/vendas", venda("5", "15,60", "Em aberto"))
			expect(t, r, 201)
			vid := r.M()["id"].(string)
			k.aprovar(t, "venda", vid)
			r = k.c.do("PUT", "/v1/vendas/"+vid, venda("1", "78,00", "Concretizada"))
			mudou(t, r, "venda trocada e concretizada juntas", "salve sem concretizar")
			expect(t, k.c.do("PUT", "/v1/vendas/"+vid, venda("1", "78,00", "")), 200)
			k.aprovar(t, "venda", vid)
			expect(t, k.c.do("PUT", "/v1/vendas/"+vid+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
		})
	}
}

// Compra lançada e paga no ato: trocar o fornecedor não paga o outro, e a saída que a mensagem aponta funciona.
func TestLiberacao57FornecedorDeCompraPagaNoAto(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Lib57 No Ato "+nome, ativo)
			pix := formasPorTipo(t, k.c)["pix"]
			expect(t, k.c.do("PUT", "/v1/financeiro/formas-pagamento/"+pix, map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
			definirAlcada(t, k.c, "compra", "500,00", true, nil)
			definirAlcada(t, k.c, "pagamento", "500,00", true, nil)
			r := k.c.do("POST", "/v1/compras-produtos", k.al.compraAuto(k.al.emAberto, "100"))
			expect(t, r, 201)
			id := r.M()["id"].(string)
			k.aprovar(t, "compra", id)
			expect(t, k.lancar(id), 200)

			m := k.al.compraAuto(k.al.confirm, "100")
			m["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
			// edicao-58: a troca de fornecedor em compra lançada é recusada já na alçada de compra, com o pedido da alteração como saída
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), "trocar o fornecedor da compra paga", "fornecedor")
			r = pedirAlteracao(k.c, "compra", id)
			expect(t, r, 201)
			expect(t, k.decidir(r.M()["id"].(string)), 200)
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), 200) // a aprovação cobre o pagamento feito no ato
			// voltar a situação continua valendo como antes
			m["fornecedor_id"] = k.al.forn
			m["situacao_id"] = k.al.emAberto
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), 200)
			k.aprovar(t, "compra", id)
			expect(t, k.lancar(id), 200)
		})
	}
}

// Só mudar a ordem não muda o que foi aprovado; juntar duas linhas iguais em uma muda.
func TestLiberacao57Ordem(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Lib57 Ordem "+nome, ativo)
			definirAlcada(t, k.c, "compra", "100,00", true, nil)
			r := k.c.do("POST", "/v1/produtos", produto(carregarBase(t, k.c), "Feijão Alçada", nil))
			expect(t, r, 201)
			arroz := map[string]any{"item_id": k.al.prod, "quantidade": "10", "custo_unit": "10,00"}
			feijao := map[string]any{"item_id": r.M()["id"], "quantidade": "5", "custo_unit": "20,00"}
			primeira := map[string]any{"vencimento": "2026-11-20", "valor": "150,00", "forma": "boleto"}
			segunda := map[string]any{"vencimento": "2026-12-20", "valor": "50,00", "forma": "boleto"}
			compra := func(itens, parcelas []map[string]any) map[string]any {
				m := k.al.compra(k.al.emAberto, "1")
				m["itens"], m["forma_pagamento"], m["parcelas"] = itens, "parcelado", parcelas
				return m
			}
			r = k.c.do("POST", "/v1/compras-produtos", compra([]map[string]any{arroz, feijao}, []map[string]any{primeira, segunda}))
			expect(t, r, 201)
			id := r.M()["id"].(string)
			k.aprovar(t, "compra", id)
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, compra([]map[string]any{feijao, arroz}, []map[string]any{segunda, primeira})), 200)
			expect(t, k.lancar(id), 200)

			// duas linhas iguais não são uma
			r = k.c.do("POST", "/v1/compras-produtos", compra([]map[string]any{arroz, arroz}, []map[string]any{primeira, segunda}))
			expect(t, r, 201)
			id = r.M()["id"].(string)
			k.aprovar(t, "compra", id)
			junta := map[string]any{"item_id": k.al.prod, "quantidade": "20", "custo_unit": "10,00"}
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, compra([]map[string]any{junta}, []map[string]any{primeira, segunda})), 200)
			mudou(t, k.lancar(id), "duas linhas em uma", "itens")

			x := montarVendas(t, k.c)
			expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
			quatro := map[string]any{"item_id": x.arroz, "quantidade": "4", "valor_unit": "15,60"}
			uma := map[string]any{"item_id": x.arroz, "quantidade": "1", "valor_unit": "17,60"}
			orcamento := func(itens []map[string]any) map[string]any {
				return map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": itens,
					"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "80,00", "forma_id": x.formaDinheiro}}}
			}
			r = k.c.do("POST", "/v1/orcamentos", orcamento([]map[string]any{quatro, uma}))
			expect(t, r, 201)
			vid := r.M()["id"].(string)
			k.aprovar(t, "venda", vid)
			expect(t, k.c.do("PUT", "/v1/orcamentos/"+vid, orcamento([]map[string]any{uma, quatro})), 200)
			expect(t, gerarVendaAlcada(k.c, x, vid), 200)
		})
	}
}

// Nome fantasia, a nossa conta pagadora e a data da compra à vista não mudam quem recebe, o quê nem quanto.
func TestLiberacao57NaoConta(t *testing.T) {
	k := montar57L(t, "Lib57 Nao Conta", false)
	definirAlcada(t, k.c, "compra", "100,00", true, nil)
	definirAlcada(t, k.c, "pagamento", "100,00", true, nil)

	id := k.compra(t) // à vista, sem parcelas informadas
	k.aprovar(t, "compra", id)
	m := k.al.compra(k.al.emAberto, "20")
	m["data_emissao"] = "2026-11-20"
	expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), 200)
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET nome = 'Espumil Colchões' WHERE id = $1`, k.al.forn); err != nil {
		t.Fatal(err)
	}
	expect(t, k.lancar(id), 200)

	fin := k.al.fin
	corpo := fin.pagar(map[string]any{"valor": "200,00", "pessoa_id": k.al.forn, "forma_pagamento_id": fin.din})
	r := k.c.do("POST", "/v1/financeiro/contas-a-pagar", corpo)
	expect(t, r, 201)
	conta := r.M()["id"].(string)
	k.aprovar(t, "pagamento", conta)
	corpo["conta_bancaria_id"] = fin.conta2
	expect(t, k.c.do("PUT", "/v1/financeiro/contas-a-pagar/"+conta, corpo), 200)
	expect(t, k.c.do("POST", "/v1/financeiro/contas-a-pagar/"+conta+"/baixas", map[string]any{"valor": "200,00"}), 200)
}

// A devolução de crédito paga quem foi aprovado.
func TestLiberacao57DevolucaoDeCredito(t *testing.T) {
	k := montar57L(t, "Lib57 Credito", false)
	definirAlcada(t, k.c, "pagamento", "100,00", true, nil)
	fin := k.al.fin
	r := k.c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Cliente Credor"))
	expect(t, r, 201)
	cliente := r.M()["id"]
	r = k.c.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": cliente, "valor": "200,00", "data": "2026-11-08",
		"conta_bancaria_id": fin.conta, "forma_pagamento_id": fin.din})
	expect(t, r, 201)
	credito := r.M()["id"].(string)
	k.aprovar(t, "pagamento", credito)
	razao := func(nome string) {
		if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET razao_social = $2 WHERE id = $1`, cliente, nome); err != nil {
			t.Fatal(err)
		}
	}
	devolve := func() resp {
		return k.c.do("POST", "/v1/financeiro/creditos-cliente/"+credito+"/devolver", map[string]any{"valor": "150,00"})
	}
	razao("Outra Empresa LTDA")
	mudou(t, devolve(), "devolver a outro", "cliente")
	razao("Cliente Credor LTDA")
	expect(t, devolve(), 200)
}

// A migration prende os pedidos abertos ao documento daquele momento; a venda editada depois do pedido ganha 72 horas na regra antiga.
func TestLiberacao57Migracao(t *testing.T) {
	k := montar57L(t, "Lib57 Migracao", false)
	ctx := context.Background()
	definirAlcada(t, k.c, "compra", "100,00", true, nil)
	x := montarVendas(t, k.c)
	expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
	sql := func(q string, args ...any) {
		t.Helper()
		if _, err := k.h.db.Sys.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	compra := k.compra(t)
	apCompra := k.aprovar(t, "compra", compra)
	sql(`UPDATE aprovacoes SET hash_alvo = NULL, partes = NULL WHERE id = $1`, apCompra)
	venda := orcamentoAlcadaVenda(t, k.c, x, "5", "", "78,00")
	apVenda := k.aprovar(t, "venda", venda)
	sql(`UPDATE aprovacoes SET hash_alvo = app_hash_aprovacao_v2(tipo, alvo_id), partes = NULL WHERE id = $1`, apVenda)
	editada := orcamentoAlcadaVenda(t, k.c, x, "5", "", "78,00")
	apEditada := k.aprovar(t, "venda", editada)
	sql(`UPDATE aprovacoes SET hash_alvo = NULL, partes = NULL WHERE id = $1`, apEditada)
	sql(`UPDATE pedidos SET updated_at = now() WHERE id = $1`, editada)

	arquivo, err := migrations.FS.ReadFile("2170_liberacao_conteudo.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, resto, _ := strings.Cut(string(arquivo), "-- aprovacoes-abertas:inicio")
	trecho, _, ok := strings.Cut(resto, "-- aprovacoes-abertas:fim")
	if !ok {
		t.Fatal("a migration não tem o trecho dos pedidos abertos")
	}
	sql(trecho)

	for nome, ap := range map[string]string{"compra": apCompra, "venda de 33 bytes": apVenda} {
		if contar(t, k.h, `SELECT count(*) FROM aprovacoes WHERE id = $1 AND octet_length(hash_alvo) = 34 AND partes IS NOT NULL`, ap) != 1 {
			t.Fatalf("%s: não passou para a impressão nova", nome)
		}
	}
	if contar(t, k.h, `SELECT count(*) FROM aprovacoes WHERE id = $1 AND hash_alvo IS NULL AND expira_em BETWEEN now() + interval '71 hours' AND now() + interval '73 hours'`, apEditada) != 1 {
		t.Fatal("a venda editada depois do pedido deveria seguir a regra antiga por 72 horas")
	}
	expect(t, k.lancar(compra), 200)
	expect(t, gerarVendaAlcada(k.c, x, venda), 200)
	expect(t, gerarVendaAlcada(k.c, x, editada), 200)
}
