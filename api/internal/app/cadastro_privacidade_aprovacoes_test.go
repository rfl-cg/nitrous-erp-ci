package app_test

import (
	"context"
	"strings"
	"testing"
)

// lgpd-59: a anonimização alcança o módulo de aprovações. O pedido, a alteração guardada e a trilha guardavam o nome do cliente e do
// fornecedor; o que já estava aprovado continua valendo.

// copiasDoNome diz onde o nome ainda aparece no módulo de aprovações desta empresa.
func (h *harness) copiasDoNome(t *testing.T, empresa, nome string) []string {
	t.Helper()
	tenant := h.tenantDe(t, empresa)
	var out []string
	for onde, q := range map[string]string{
		"aprovacoes":          `SELECT count(*) FROM aprovacoes WHERE tenant_id = $1 AND concat_ws(' ', alvo_descricao, mudancas::text, motivo_pedido, decisao_motivo) ILIKE '%' || $2 || '%'`,
		"aprovacao_propostas": `SELECT count(*) FROM aprovacao_propostas WHERE tenant_id = $1 AND concat_ws(' ', descricao, mudancas::text) ILIKE '%' || $2 || '%'`,
		"audit_log":           `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'aprovacao' AND dados::text ILIKE '%' || $2 || '%'`,
	} {
		if h.sysInt(t, q, tenant, nome) > 0 {
			out = append(out, onde)
		}
	}
	return out
}

// anonimizar quita as contas e anonimiza o cadastro («clientes» ou «fornecedores»).
func (k cen57L) anonimizar(t *testing.T, empresa, rota, pessoa string) {
	t.Helper()
	cenMescla{tenant: k.h.tenantDe(t, empresa)}.quitaContas(t, k.h, pessoa)
	var cod int
	if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT codigo FROM pessoas WHERE id = $1`, pessoa).Scan(&cod); err != nil {
		t.Fatal(err)
	}
	r := k.c.do("POST", "/v1/"+rota+"/"+pessoa+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR " + itoa(cod)})
	expect(t, r, 200)
	if r.M()["resultado"] != "anonimizado" {
		t.Fatalf("deveria anonimizar: %s", r.Body)
	}
}

func TestPrivacidadeAprovacoesFornecedor(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			empresa := "Priv Aprov Forn " + nome
			k := montar57L(t, empresa, ativo)
			definirAlcada(t, k.c, "compra", "100,00", true, nil)
			outroForn := fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")

			// aprovada e ainda não lançada
			aprovada := k.compra(t)
			k.aprovar(t, "compra", aprovada)
			// rejeitada com o nome no motivo de quem pediu e de quem decidiu
			rejeitada := k.compra(t)
			r := k.c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "compra", "alvo_id": rejeitada, "motivo": "A Espumil entrega amanhã"})
			expect(t, r, 201)
			expect(t, k.ap.do("POST", "/v1/aprovacoes/"+r.M()["id"].(string)+"/rejeitar", map[string]any{"motivo": "Espumil está cara"}), 200)
			// troca de fornecedor esperando decisão
			trocada := k.compraLancada(t)
			troca := k.al.compra(k.al.confirm, "20")
			troca["fornecedor_id"] = outroForn
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+trocada, troca), "trocar", "fornecedor")
			pedidoTroca := k.pedidoDaAlteracao(t, "compra", trocada, "fornecedor")
			// mudança de itens já aprovada e ainda não salva
			itens := k.compraLancada(t)
			menos := k.al.compra(k.al.confirm, "15")
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+itens, menos), "menos", "itens")
			expect(t, k.decidir(k.pedidoDaAlteracao(t, "compra", itens, "itens")), 200)
			// alteração recusada, sem pedido
			guardada := k.compraLancada(t)
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+guardada, troca), "guardar", "fornecedor")

			if onde := k.h.copiasDoNome(t, empresa, "Espumil"); len(onde) != 3 {
				t.Fatalf("o cenário deveria ter o nome nas três tabelas: %v", onde)
			}
			k.anonimizar(t, empresa, "fornecedores", k.al.forn)
			if onde := k.h.copiasDoNome(t, empresa, "Espumil"); len(onde) != 0 {
				t.Fatalf("o nome do fornecedor continua em: %v", onde)
			}
			// a tela e a API mostram o texto neutro; o outro fornecedor, o valor e quem decidiu ficam
			corpo := string(k.c.do("GET", "/v1/aprovacoes?per_page=100", nil).Body)
			if strings.Contains(corpo, "Espumil") || !strings.Contains(corpo, "fornecedor [anonimizado] → Outro Fornecedor") || !strings.Contains(corpo, `"alvo_descricao":"[anonimizado]"`) {
				t.Fatalf("lista de aprovações: %s", corpo)
			}
			tenant := k.h.tenantDe(t, empresa)
			if k.h.sysInt(t, `SELECT count(*) FROM aprovacoes WHERE tenant_id = $1 AND estado = 'rejeitada' AND decisao_motivo = '[anonimizado]' AND motivo_pedido IS NULL AND decisor_nome <> '' AND valor = 200`, tenant) != 1 {
				t.Fatal("o rejeitado mantém quem decidiu e o valor, sem o texto livre")
			}

			// o que já estava aprovado continua valendo
			expect(t, k.lancar(aprovada), 200)
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+itens, menos), 200)
			expect(t, k.decidir(pedidoTroca), 200)
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+trocada, troca), 200)

			// o outro lado da troca: quem entrou também sai do pedido e da alteração guardada
			if onde := k.h.copiasDoNome(t, empresa, "Outro Fornecedor"); len(onde) < 2 {
				t.Fatalf("o cenário deveria ter o segundo fornecedor: %v", onde)
			}
			k.anonimizar(t, empresa, "fornecedores", outroForn)
			if onde := k.h.copiasDoNome(t, empresa, "Outro Fornecedor"); len(onde) != 0 {
				t.Fatalf("o nome do segundo fornecedor continua em: %v", onde)
			}
		})
	}
}

func TestPrivacidadeAprovacoesCliente(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			empresa := "Priv Aprov Cli " + nome
			k := montar57L(t, empresa, ativo)
			x := montarVendas(t, k.c)
			expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
			r := k.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Padaria Vale", "razao_social": "Padaria Vale Ltda", "documento": "11444777000161", "email": "compras@vale.nitrous.test"})
			expect(t, r, 201)
			outro := r.M()["id"].(string)
			venda := func(cliente, situacao string) map[string]any {
				return map[string]any{"cliente_id": cliente, "data": "2026-11-08", "situacao_id": x.sitVen[situacao],
					"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "39,00"}},
					"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "78,00", "forma_id": x.formaDinheiro}}}
			}
			nova := func() string {
				r := k.c.do("POST", "/v1/vendas", venda(x.cliente, "Em aberto"))
				expect(t, r, 201)
				return r.M()["id"].(string)
			}
			concretizar := func(id string) resp {
				return k.c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]})
			}
			aprovada := nova()
			k.aprovar(t, "venda", aprovada)
			trocada := nova()
			k.aprovar(t, "venda", trocada)
			expect(t, concretizar(trocada), 200)
			recusaAlteracao(t, k.c.do("PUT", "/v1/vendas/"+trocada, venda(outro, "Concretizada")), "trocar o cliente", "cliente")
			k.pedidoDaAlteracao(t, "venda", trocada, "cliente")

			if onde := k.h.copiasDoNome(t, empresa, "Mercado Serra"); len(onde) != 2 {
				t.Fatalf("o cenário deveria ter o nome no pedido e na alteração: %v", onde)
			}
			k.anonimizar(t, empresa, "clientes", x.cliente)
			if onde := k.h.copiasDoNome(t, empresa, "Mercado Serra"); len(onde) != 0 {
				t.Fatalf("o nome do cliente continua em: %v", onde)
			}
			corpo := string(k.c.do("GET", "/v1/aprovacoes?per_page=100", nil).Body)
			if !strings.Contains(corpo, "cliente [anonimizado] → Padaria Vale") {
				t.Fatalf("lista de aprovações: %s", corpo)
			}
			expect(t, concretizar(aprovada), 200)

			// a cópia do titular traz os pedidos dele, sem o nome de terceiro
			rel := k.c.do("POST", "/v1/clientes/"+outro+"/privacidade/relatorio", map[string]any{"formato": "json"})
			expect(t, rel, 200)
			var rl struct {
				Secoes []struct {
					Chave     string
					Registros []map[string]any
				}
			}
			rel.JSON(&rl)
			achou := 0
			for _, s := range rl.Secoes {
				if !strings.HasPrefix(s.Chave, "aprovac") {
					continue
				}
				for _, reg := range s.Registros {
					achou++
					for _, v := range reg {
						if texto, ok := v.(string); ok && strings.Contains(texto, "→") {
							t.Fatalf("a cópia do titular não leva o nome da outra ponta da troca: %v", reg)
						}
					}
				}
			}
			if achou == 0 {
				t.Fatalf("a cópia do titular deveria trazer as aprovações: %s", rel.Body)
			}
		})
	}
}
