package app_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"nitrous/api/migrations"
)

func (k cen57L) conta58(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := k.h.db.Sys.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Pedidos abertos antes do deploy (sem hash_base/mudancas), com a tabela povoada: a 2190 aplica e eles abrem e se decidem.
func TestRevisao58bMigracaoPovoada(t *testing.T) {
	k := montar57L(t, "Rev58b Migra", false)
	definirAlcada(t, k.c, "compra", "100,00", true, nil)
	pend := k.compra(t)
	apPend := solicitar(t, k.c, "compra", pend)
	aprov := k.compra(t)
	k.aprovar(t, "compra", aprov)
	arq, err := migrations.FS.ReadFile("2190_aprovacao_alteracao.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, down, ok := strings.Cut(string(arq), "-- +goose Down")
	if !ok {
		t.Fatal("sem Down")
	}
	ctx := context.Background()
	for _, q := range []string{down, up} {
		tx, err := k.h.db.Sys.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	l := k.ap.do("GET", "/v1/aprovacoes?estado=pendente", nil)
	expect(t, l, 200)
	if !strings.Contains(string(l.Body), apPend) {
		t.Fatalf("pedido antigo sumiu: %s", l.Body)
	}
	s := k.ap.do("GET", "/v1/aprovacoes/situacao?tipo=compra&alvo_id="+pend, nil)
	expect(t, s, 200)
	expect(t, k.decidir(apPend), 200)
	expect(t, k.lancar(pend), 200)
	expect(t, k.lancar(aprov), 200)
}

// Dois pedidos, duas decisões e duas gravações ao mesmo tempo.
func TestRevisao58bAoMesmoTempo(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Rev58b Junto "+nome, ativo)
			id := k.compraLancada(t)
			m := k.al.compra(k.al.confirm, "20")
			m["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
			par := func(f func() resp) []resp {
				out := make([]resp, 4)
				var wg sync.WaitGroup
				for i := range out {
					wg.Add(1)
					go func() { defer wg.Done(); out[i] = f() }()
				}
				wg.Wait()
				return out
			}
			log := func(passo string, rs []resp) {
				for _, r := range rs {
					t.Logf("%s: %d %.200s", passo, r.Status, r.Body)
					if r.Status >= 500 {
						t.Errorf("%s: erro interno: %d %s", passo, r.Status, r.Body)
					}
				}
			}
			log("recusa", par(func() resp { return k.c.do("PUT", "/v1/compras-produtos/"+id, m) }))
			log("pedir", par(func() resp { return pedirAlteracao(k.c, "compra", id) }))
			if n := k.conta58(t, `SELECT count(*) FROM aprovacoes WHERE alvo_id = $1 AND estado = 'pendente'`, id); n != 1 {
				t.Fatalf("pendentes: %d", n)
			}
			var ap string
			if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM aprovacoes WHERE alvo_id = $1 AND estado = 'pendente'`, id).Scan(&ap); err != nil {
				t.Fatal(err)
			}
			log("decidir", par(func() resp { return k.decidir(ap) }))
			outra := k.al.compra(k.al.confirm, "15")
			var wg sync.WaitGroup
			var rb, rc resp
			wg.Add(2)
			go func() { defer wg.Done(); rb = k.c.do("PUT", "/v1/compras-produtos/"+id, m) }()
			go func() { defer wg.Done(); rc = k.c.do("PUT", "/v1/compras-produtos/"+id, outra) }()
			wg.Wait()
			log("gravar", []resp{rb, rc})
			if rc.Status == 200 {
				t.Errorf("a alteração não aprovada gravou: %s", rc.Body)
			}
			expect(t, rb, 200)
			log("de novo", par(func() resp { return k.c.do("PUT", "/v1/compras-produtos/"+id, m) }))
			if n := k.conta58(t, `SELECT count(*) FROM aprovacoes WHERE alvo_id = $1 AND hash_base IS NOT NULL AND consumida_em IS NOT NULL`, id); n != 1 {
				t.Fatalf("usadas: %d", n)
			}
		})
	}
}

// Venda: A → B → A, cada volta pede aprovação nova.
func TestRevisao58bVendaAVolta(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Rev58b Venda "+nome, ativo)
			x := montarVendas(t, k.c)
			r := k.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Padaria Vale", "razao_social": "Padaria Vale Ltda", "documento": "11444777000161", "email": "compras@vale.nitrous.test"})
			expect(t, r, 201)
			outro := r.M()["id"].(string)
			venda := func(cliente, qtd, sit string) map[string]any {
				parcela := map[string]string{"5": "78,00", "4": "78,00"}[qtd]
				preco := map[string]string{"5": "15,60", "4": "19,50"}[qtd]
				return map[string]any{"cliente_id": cliente, "data": "2026-11-08", "situacao_id": x.sitVen[sit],
					"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": qtd, "valor_unit": preco}},
					"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": parcela, "forma_id": x.formaDinheiro}}}
			}
			// abaixo do limite: trocar o cliente grava como hoje, sem pedido nem proposta
			expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "500,00", "ativo": true}), 200)
			r = k.c.do("POST", "/v1/vendas", venda(x.cliente, "5", "Concretizada"))
			expect(t, r, 201)
			baixa := r.M()["id"].(string)
			expect(t, k.c.do("PUT", "/v1/vendas/"+baixa, venda(outro, "5", "Concretizada")), 200)
			if n := k.conta58(t, `SELECT (SELECT count(*) FROM aprovacoes WHERE alvo_id = $1) + (SELECT count(*) FROM aprovacao_propostas WHERE alvo_id = $1)`, baixa); n != 0 {
				t.Fatalf("abaixo do limite gerou pedido ou proposta: %d", n)
			}

			expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
			r = k.c.do("POST", "/v1/vendas", venda(x.cliente, "5", "Em aberto"))
			expect(t, r, 201)
			id := r.M()["id"].(string)
			k.aprovar(t, "venda", id)
			expect(t, k.c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
			troca := func(passo, cliente string) {
				t.Helper()
				recusaAlteracao(t, k.c.do("PUT", "/v1/vendas/"+id, venda(cliente, "5", "Concretizada")), passo, "cliente")
				p := pedirAlteracao(k.c, "venda", id)
				expect(t, p, 201)
				expect(t, k.decidir(p.M()["id"].(string)), 200)
				expect(t, k.c.do("PUT", "/v1/vendas/"+id, venda(cliente, "5", "Concretizada")), 200)
			}
			troca("ida", outro)
			troca("volta", x.cliente)
			troca("ida de novo", outro)
			// os itens de venda concretizada são travados: mandar outros não muda nada
			r = k.c.do("PUT", "/v1/vendas/"+id, venda(outro, "4", "Concretizada"))
			expect(t, r, 200)
			g := k.c.do("GET", "/v1/vendas/"+id, nil)
			if !strings.Contains(string(g.Body), `"quantidade":"5`) {
				t.Errorf("os itens mudaram numa venda concretizada: %s", g.Body)
			}
			// sai da situação que lança, troca itens com o mesmo total e volta: pede aprovação
			expect(t, k.c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Em aberto"]}), 200)
			expect(t, k.c.do("PUT", "/v1/vendas/"+id, venda(outro, "4", "Em aberto")), 200)
			r = k.c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]})
			if r.Status != 409 {
				t.Errorf("relançar com outros itens sem aprovação: %d %s", r.Status, r.Body)
			}
		})
	}
}

// Sem regra, regra desligada e abaixo do limite: trocar fornecedor e itens grava como hoje, sem nada gravado a mais.
func TestRevisao58bSemRegra(t *testing.T) {
	for _, caso := range []string{"sem", "desligada", "abaixo"} {
		t.Run(caso, func(t *testing.T) {
			k := montar57L(t, "Rev58b Regra "+caso, false)
			switch caso {
			case "desligada":
				definirAlcada(t, k.c, "compra", "1,00", false, nil)
				definirAlcada(t, k.c, "pagamento", "1,00", false, nil)
			case "abaixo":
				definirAlcada(t, k.c, "compra", "100000,00", true, nil)
				definirAlcada(t, k.c, "pagamento", "100000,00", true, nil)
			}
			id := k.compra(t)
			expect(t, k.lancar(id), 200)
			m := k.al.compra(k.al.confirm, "5")
			m["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), 200)
			if n := k.conta58(t, `SELECT (SELECT count(*) FROM aprovacoes WHERE alvo_id = $1) + (SELECT count(*) FROM aprovacao_propostas WHERE alvo_id = $1)`, id); n != 0 {
				t.Fatalf("gerou pedido ou proposta: %d", n)
			}
		})
	}
}

// Paga no ato em 2 parcelas, com as duas réguas (compra e pagamento) e com o limite de compra acima do valor.
func TestRevisao58bDuasReguas(t *testing.T) {
	for nome, limiteCompra := range map[string]string{"AsDuas": "500,00", "SoPagamentoAlcanca": "5000,00"} {
		for modo, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
			t.Run(nome+modo, func(t *testing.T) {
				k := montar57L(t, "Rev58b Reguas "+nome+modo, ativo)
				pix := formasPorTipo(t, k.c)["pix"]
				expect(t, k.c.do("PUT", "/v1/financeiro/formas-pagamento/"+pix, map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
				definirAlcada(t, k.c, "compra", limiteCompra, true, nil)
				definirAlcada(t, k.c, "pagamento", "500,00", true, nil)
				r := k.c.do("POST", "/v1/compras-produtos", k.al.compraAuto(k.al.emAberto, "100"))
				expect(t, r, 201)
				id := r.M()["id"].(string)
				if limiteCompra == "500,00" {
					k.aprovar(t, "compra", id)
				} else {
					k.aprovar(t, "pagamento", id)
				}
				expect(t, k.lancar(id), 200)
				outro := fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
				troca := func(passo string, m map[string]any) {
					t.Helper()
					recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), passo, "fornecedor")
					p := pedirAlteracao(k.c, "compra", id)
					expect(t, p, 201)
					expect(t, k.decidir(p.M()["id"].(string)), 200)
					expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), 200)
				}
				ida := k.al.compraAuto(k.al.confirm, "100")
				ida["fornecedor_id"] = outro
				troca("ida", ida)
				// depois da alteração, mudar só um vencimento segue como hoje
				so := k.al.compraAuto(k.al.confirm, "100")
				so["fornecedor_id"] = outro
				so["parcelas"].([]map[string]any)[1]["vencimento"] = "2026-11-03"
				v := k.c.do("PUT", "/v1/compras-produtos/"+id, so)
				t.Logf("só vencimento: %d %s", v.Status, v.Body)
				troca("volta", k.al.compraAuto(k.al.confirm, "100"))
				// informativo: o caminho em dois passos (sair de «lança», trocar para o fornecedor já aprovado antes e relançar)
				sits := k.c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": k.al.emAberto})
				t.Logf("dois passos, desfazer: %d", sits.Status)
				if sits.Status == 200 {
					m := k.al.compraAuto(k.al.emAberto, "100")
					m["fornecedor_id"] = outro
					t.Logf("dois passos, gravar B: %d", k.c.do("PUT", "/v1/compras-produtos/"+id, m).Status)
					rl := k.lancar(id)
					t.Logf("dois passos, relançar B: %d %.160s", rl.Status, rl.Body)
				}
			})
		}
	}
}

// Agente barrado (fornecedor B); antes do clique de liberar, a mesma pessoa tenta outra alteração (fornecedor C) na tela.
func TestRevisao58bAgenteSobrescrito(t *testing.T) {
	k := montar57L(t, "Rev58b Sobrescrito", false)
	id := k.compraLancada(t)
	aprov, _ := usuarioNoGrupo(t, k.h, k.c, "Aprovador Compra", append(slices.Clone(perfilAprovador), "alcada.aprovar", "alcada.ver", "estoque.compras.ver", "estoque.compras.editar"))
	regrasMCP(t, k.c, true, map[string]string{"vendas_compras": "pedir"})
	ligarLiberacao(t, k.c, true)
	ag, _ := novoAgente(t, k.h, k.c, "Agente Compra")
	b := k.al.compra(k.al.confirm, "20")
	b["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Fornecedor B")
	pedido := pendenteDe(t, ag.chama("atualizar_compra", map[string]any{"id": id, "compra": b}))
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{}), 200)
	c := k.al.compra(k.al.confirm, "20")
	c["fornecedor_id"] = fornecedor(t, k.c, "11222333000181", "Fornecedor C")
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, c), "tela C", "fornecedor")
	r := liberarMCP(aprov, pedido)
	t.Logf("liberar: %d %s", r.Status, r.Body)
	rows, err := k.h.db.Sys.Query(context.Background(), `SELECT estado, consumida_em IS NOT NULL, alvo_descricao FROM aprovacoes WHERE alvo_id = $1 ORDER BY solicitada_em`, id)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var e, d string
		var u bool
		if err := rows.Scan(&e, &u, &d); err != nil {
			t.Fatal(err)
		}
		t.Logf("aprovacao: %s usada=%v %s", e, u, d)
		if e == "aprovada" && !u && strings.Contains(d, "Fornecedor C") {
			t.Errorf("o clique do pedido B deixou aprovada a alteração C, que não foi mostrada")
		}
	}
	got := k.c.do("GET", "/v1/compras-produtos/"+id, nil).M()["fornecedor_nome"]
	t.Logf("fornecedor final: %v", got)
}

// Venda: o agente troca o cliente, a alçada barra, o clique de liberar pede, decide e grava uma vez.
func TestRevisao58bAgenteVenda(t *testing.T) {
	k := montar57L(t, "Rev58b Agente Venda", false)
	x := montarVendas(t, k.c)
	r := k.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Padaria Vale", "razao_social": "Padaria Vale Ltda", "documento": "11444777000161", "email": "compras@vale.nitrous.test"})
	expect(t, r, 201)
	outro := r.M()["id"].(string)
	expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
	venda := func(cliente, sit string) map[string]any {
		return map[string]any{"cliente_id": cliente, "data": "2026-11-08", "situacao_id": x.sitVen[sit],
			"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "5", "valor_unit": "15,60"}},
			"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "78,00", "forma_id": x.formaDinheiro}}}
	}
	r = k.c.do("POST", "/v1/vendas", venda(x.cliente, "Em aberto"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	k.aprovar(t, "venda", id)
	expect(t, k.c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	aprov, _ := usuarioNoGrupo(t, k.h, k.c, "Aprovador Venda", append(slices.Clone(perfilAprovador), "alcada.aprovar", "alcada.ver", "vendas.vendas.ver", "vendas.vendas.editar"))
	regrasMCP(t, k.c, true, map[string]string{"vendas_compras": "pedir"})
	ligarLiberacao(t, k.c, true)
	ag, _ := novoAgente(t, k.h, k.c, "Agente Venda")
	res := ag.chama("atualizar_venda", map[string]any{"id": id, "campos": venda(outro, "Concretizada")})
	pedido := pendenteDe(t, res)
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{}), 200)
	d := aprov.do("GET", "/v1/aprovacoes-mcp/"+pedido, nil)
	t.Logf("detalhe: %.900s", d.Body)
	r = liberarMCP(aprov, pedido)
	if r.Status != 200 || r.M()["estado"] != "aprovada" {
		t.Errorf("o clique de liberar não grava a venda: %d %s", r.Status, r.Body)
	}
	if got := k.c.do("GET", "/v1/vendas/"+id, nil).M()["cliente_id"]; got != outro {
		t.Errorf("cliente: %v", got)
	}
	recusaAlteracao(t, k.c.do("PUT", "/v1/vendas/"+id, venda(x.cliente, "Concretizada")), "voltar", "cliente")
}

// Fluxo de 2 aprovações: o clique no pedido B do agente registra o voto em qual alteração, se a pessoa tentou outra (C) na tela?
func TestRevisao58bAgenteDoisVotos(t *testing.T) {
	k := montar57L(t, "Rev58b Dois Votos", true)
	id := k.compraLancada(t)
	expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "compra", "limite": "100,00", "ativo": true,
		"fluxo": map[string]any{"niveis": []map[string]any{{"quem": "permissao", "necessarios": 2}}}}), 200)
	aprov, _ := usuarioNoGrupo(t, k.h, k.c, "Aprovador Compra", append(slices.Clone(perfilAprovador), "alcada.aprovar", "alcada.ver", "estoque.compras.ver", "estoque.compras.editar"))
	regrasMCP(t, k.c, true, map[string]string{"vendas_compras": "pedir"})
	ligarLiberacao(t, k.c, true)
	ag, _ := novoAgente(t, k.h, k.c, "Agente Compra")
	b := k.al.compra(k.al.confirm, "20")
	b["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Fornecedor B")
	pedido := pendenteDe(t, ag.chama("atualizar_compra", map[string]any{"id": id, "compra": b}))
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{}), 200)
	c := k.al.compra(k.al.confirm, "20")
	c["fornecedor_id"] = fornecedor(t, k.c, "11222333000181", "Fornecedor C")
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, c), "tela C", "fornecedor")
	d := aprov.do("GET", "/v1/aprovacoes-mcp/"+pedido, nil)
	t.Logf("detalhe antes: pode_liberar e erro: %v | %v", d.M()["liberacao"], d.M()["erro_execucao"])
	r := liberarMCP(aprov, pedido)
	t.Logf("liberar: %d %.300s", r.Status, r.Body)
	var estado, desc string
	var votos int
	if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT a.estado, a.alvo_descricao, (SELECT count(*) FROM aprovacao_votos v WHERE v.aprovacao_id = a.id)
		FROM aprovacoes a WHERE a.alvo_id = $1 AND a.hash_base IS NOT NULL ORDER BY a.solicitada_em DESC LIMIT 1`, id).Scan(&estado, &desc, &votos); err != nil {
		t.Fatal(err)
	}
	t.Logf("pedido aberto pelo clique: %s votos=%d %s", estado, votos, desc)
	if votos > 0 && strings.Contains(desc, "Fornecedor C") {
		t.Errorf("SONDA6: o voto do clique no pedido B foi para a alteração C, que quem aprovou não viu")
	}
}
