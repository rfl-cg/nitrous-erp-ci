package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// edicao-58 (decisão do Rafael, 24/12/2026): compra lançada ou venda concretizada que troca de fornecedor, cliente ou itens volta a
// pedir aprovação, mesmo sem o valor subir. O pedido vale para a alteração recusada: aprovada, basta salvar a mesma alteração.

// pedirAlteracao pede a aprovação da alteração que acabou de ser recusada.
func pedirAlteracao(c *client, tipo, alvo string) resp {
	return c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": tipo, "alvo_id": alvo, "alteracao": true, "motivo": "Correção do pedido"})
}

func recusaAlteracao(t *testing.T, r resp, passo, parte string) {
	t.Helper()
	corpo := string(r.Body)
	if r.Status != 409 || !strings.Contains(corpo, "aprovacao_necessaria") || !strings.Contains(corpo, parte) || !strings.Contains(corpo, "aprovação desta alteração") {
		t.Fatalf("%s: esperava a recusa da alteração com «%s», veio %d: %s", passo, parte, r.Status, r.Body)
	}
}

func (k cen57L) pedidoDaAlteracao(t *testing.T, tipo, alvo, parte string) string {
	t.Helper()
	r := pedirAlteracao(k.c, tipo, alvo)
	expect(t, r, 201)
	m := r.M()
	if m["estado"] != "pendente" || !strings.Contains(m["alvo_descricao"].(string), "Alteração") || !strings.Contains(m["alvo_descricao"].(string), parte) {
		t.Fatalf("o pedido deveria dizer a alteração («%s»): %s", parte, r.Body)
	}
	return m["id"].(string)
}

func (k cen57L) decidir(ap string) resp {
	return k.ap.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{})
}

// compraLancada: R$ 200,00 aprovada e lançada, com alçada de compra de R$ 100,00.
func (k cen57L) compraLancada(t *testing.T) string {
	t.Helper()
	definirAlcada(t, k.c, "compra", "100,00", true, nil)
	id := k.compra(t)
	k.aprovar(t, "compra", id)
	expect(t, k.lancar(id), 200)
	return id
}

func TestEdicao58Compra(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Ed58 Compra "+nome, ativo)
			id := k.compraLancada(t)

			// o que a lista de conteúdo ignora não pede
			m := k.al.compra(k.al.confirm, "20")
			m["observacoes"] = "entregar pela manhã"
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), 200)

			// outro fornecedor, mesmo valor: pede, e nada muda na compra
			outro := k.al.compra(k.al.confirm, "20")
			outro["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, outro), "trocar o fornecedor", "fornecedor")
			v := k.c.do("GET", "/v1/compras-produtos/"+id, nil).M()
			if v["fornecedor_id"] != k.al.forn || v["estoque_lancado"] != true {
				t.Fatalf("a recusa não pode gravar nem desfazer o lançamento: %v", v)
			}

			// o pedido é o da alteração; observação não o derruba; antes de aprovado a gravação continua recusada
			ap := k.pedidoDaAlteracao(t, "compra", id, "fornecedor")
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), 200)
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, outro), "antes de decidir", "fornecedor")
			expect(t, k.decidir(ap), 200)
			r := pedirAlteracao(k.c, "compra", id)
			if r.Status != 409 || !strings.Contains(string(r.Body), "salve a alteração") {
				t.Fatalf("pedir o que já está aprovado: %d %s", r.Status, r.Body)
			}

			// a aprovação é daquela alteração: outra não passa; a mesma passa, uma vez
			diferente := k.al.compra(k.al.confirm, "20")
			diferente["fornecedor_id"] = outro["fornecedor_id"]
			diferente["itens"] = []map[string]any{{"item_id": k.al.prod, "quantidade": "1", "custo_unit": "200,00"}}
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, diferente), "outra alteração", "itens")
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, outro), 200)
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, k.al.compra(k.al.confirm, "20")), "voltar ao de antes", "fornecedor")

			// itens: o valor cai mas continua acima do limite
			menos := k.al.compra(k.al.confirm, "15")
			menos["fornecedor_id"] = outro["fornecedor_id"]
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, menos), "menos quantidade", "itens")
			ap = k.pedidoDaAlteracao(t, "compra", id, "itens")
			expect(t, k.decidir(ap), 200)
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, menos), 200)

			// abaixo do limite não pede
			pouco := k.al.compra(k.al.confirm, "5")
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, pouco), 200)
		})
	}
}

// Pedido de alteração cujo documento de base mudou por outra gravação não é mais decidido.
func TestEdicao58PedidoVelho(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Ed58 Velho "+nome, ativo)
			id := k.compraLancada(t)
			outro := k.al.compra(k.al.confirm, "20")
			outro["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, outro), "trocar", "fornecedor")
			ap := k.pedidoDaAlteracao(t, "compra", id, "fornecedor")
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, k.al.compra(k.al.confirm, "5")), 200)
			if r := k.decidir(ap); r.Status != 409 {
				t.Fatalf("decidir alteração de um documento que mudou: %d %s", r.Status, r.Body)
			}
			// sem alteração recusada em aberto, o pedido é o comum (e este documento, abaixo do limite, não precisa)
			if r := pedirAlteracao(k.c, "compra", id); r.Status != 409 {
				t.Fatalf("sem alteração pendente: %d %s", r.Status, r.Body)
			}
		})
	}
}

// Sem regra, ou abaixo dela, nada muda.
func TestEdicao58SemLimite(t *testing.T) {
	k := montar57L(t, "Ed58 Sem Limite", false)
	id := k.compra(t)
	expect(t, k.lancar(id), 200)
	expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, k.outroConteudo(t, k.al.confirm)), 200)
	definirAlcada(t, k.c, "compra", "1.000,00", true, nil)
	expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, k.al.compra(k.al.confirm, "20")), 200)
}

// Com limite só em pagamentos, a compra lançada e paga no ato tem como pedir a alteração sem desfazer o lançamento.
func TestEdicao58PagaNoAto(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Ed58 No Ato "+nome, ativo)
			pix := formasPorTipo(t, k.c)["pix"]
			expect(t, k.c.do("PUT", "/v1/financeiro/formas-pagamento/"+pix, map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
			definirAlcada(t, k.c, "pagamento", "500,00", true, nil)
			r := k.c.do("POST", "/v1/compras-produtos", k.al.compraAuto(k.al.emAberto, "100"))
			expect(t, r, 201)
			id := r.M()["id"].(string)
			k.aprovar(t, "pagamento", id)
			expect(t, k.lancar(id), 200)

			m := k.al.compraAuto(k.al.confirm, "100")
			m["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), "trocar o fornecedor da compra paga", "fornecedor")
			// a tela pede como compra; o servidor abre o pedido que a recusa precisa
			r = pedirAlteracao(k.c, "compra", id)
			expect(t, r, 201)
			if r.M()["tipo"] != "pagamento" {
				t.Fatalf("deveria ser o pedido de pagamento: %s", r.Body)
			}
			expect(t, k.decidir(r.M()["id"].(string)), 200)
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), 200)
		})
	}
}

func TestEdicao58Venda(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Ed58 Venda "+nome, ativo)
			x := montarVendas(t, k.c)
			expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
			r := k.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Padaria Vale", "razao_social": "Padaria Vale Ltda", "documento": "11444777000161", "email": "compras@vale.nitrous.test"})
			expect(t, r, 201)
			outroCliente := r.M()["id"].(string)
			venda := func(cliente, qtd, situacao string, obs string) map[string]any {
				return map[string]any{"cliente_id": cliente, "data": "2026-11-08", "situacao_id": x.sitVen[situacao], "observacoes": obs,
					"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": qtd, "valor_unit": "15,60"}},
					"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "78,00", "forma_id": x.formaDinheiro}}}
			}
			r = k.c.do("POST", "/v1/vendas", venda(x.cliente, "5", "Em aberto", ""))
			expect(t, r, 201)
			id := r.M()["id"].(string)
			k.aprovar(t, "venda", id)
			expect(t, k.c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)

			expect(t, k.c.do("PUT", "/v1/vendas/"+id, venda(x.cliente, "5", "Concretizada", "entregar cedo")), 200)
			trocada := venda(outroCliente, "5", "Concretizada", "")
			recusaAlteracao(t, k.c.do("PUT", "/v1/vendas/"+id, trocada), "trocar o cliente", "cliente")
			ap := k.pedidoDaAlteracao(t, "venda", id, "cliente")
			expect(t, k.decidir(ap), 200)
			expect(t, k.c.do("PUT", "/v1/vendas/"+id, trocada), 200)
			if got := k.c.do("GET", "/v1/vendas/"+id, nil).M()["cliente_id"]; got != outroCliente {
				t.Fatalf("cliente: %v", got)
			}
		})
	}
}

func TestEdicao58MCP(t *testing.T) {
	k := montar57L(t, "Ed58 MCP", false)
	id := k.compraLancada(t)
	compra := k.al.compra(k.al.confirm, "20")
	compra["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
	s := k.h.sessaoMCP(t, k.c, "mcp:read", "mcp:write")
	out, err := chamarMCP(s, "atualizar_compra", map[string]any{"id": id, "compra": compra})
	if err == nil || !strings.Contains(err.Error(), "aprovação desta alteração") {
		t.Fatalf("o agente deveria receber o caminho: %v %v", out, err)
	}
	if out, err = chamarMCP(s, "solicitar_aprovacao", map[string]any{"tipo": "compra", "alvo_id": id, "alteracao": true}); err != nil {
		t.Fatalf("pedir pelo agente: %v %v", out, err)
	}
	var pend struct{ Items []map[string]any }
	k.c.do("GET", "/v1/aprovacoes?estado=pendente", nil).JSON(&pend)
	if len(pend.Items) != 1 {
		t.Fatalf("pendentes: %v", pend.Items)
	}
	expect(t, k.decidir(pend.Items[0]["id"].(string)), 200)
	if out, err = chamarMCP(s, "atualizar_compra", map[string]any{"id": id, "compra": compra}); err != nil {
		t.Fatalf("salvar o que foi aprovado: %v %v", out, err)
	}
}

// A alteração guardada é da empresa: outra não a vê nem pede por ela.
func TestIsolamentoEdicao58(t *testing.T) {
	k := montar57L(t, "Ed58 Isolamento", false)
	id := k.compraLancada(t)
	outro := k.al.compra(k.al.confirm, "20")
	outro["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, outro), "trocar", "fornecedor")
	b, _ := k.h.empresa("Ed58 Outra Empresa")
	if r := pedirAlteracao(b, "compra", id); r.Status != 404 {
		t.Fatalf("outra empresa pediu pela compra alheia: %d %s", r.Status, r.Body)
	}
	var n int
	err := k.h.db.Tx(tenantCtx(t, k.h, "Ed58 Outra Empresa"), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM aprovacao_propostas`).Scan(&n)
	})
	if err != nil || n != 0 {
		t.Fatalf("outra empresa vê a alteração guardada: %d %v", n, err)
	}
}
