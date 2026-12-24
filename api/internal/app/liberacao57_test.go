package app_test

// liberacao-57: a aprovação da alçada fica presa ao conteúdo do documento em todos os modos e é conferida contra o que vai ficar
// gravado. O que não muda para quem, o quê, quanto e como se paga (observações, número da nota, prazo de entrega, dados de contato)
// não derruba a aprovação.

import (
	"context"
	"strings"
	"testing"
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
		!strings.Contains(corpo, parte) || !strings.Contains(corpo, "de novo") {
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
	expect(t, k.lancar(id), 200)
}
