package app_test

import (
	"context"
	"strings"
	"testing"
)

// CAD-04: cliente em espera avisa; bloqueado impede gerar venda (o orçamento segue livre) e só o código de gerente libera, com registro.
func TestClienteBloqueadoParaVender(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Cliente Bloqueado CAD04")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gerente Bloqueio", "email": "cad04.gerente@nitrous.test", "lojas": []string{x.b.loja}, "codigo_gerente": "5678", "acesso": map[string]any{"permitir": false}}), 201)

	corpo := func(extra map[string]any) map[string]any {
		b := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08",
			"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "10"}},
			"parcelas": []map[string]any{{"vencimento": "2099-01-01", "valor": "10", "forma_id": x.formaDinheiro}}}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	situacao := func(corpo map[string]any) resp {
		return c.do("PUT", "/v1/clientes/"+x.cliente+"/situacao-venda", corpo)
	}

	// todo cliente existente nasce liberado
	if f := c.do("GET", "/v1/clientes/"+x.cliente, nil).M(); f["venda_situacao"] != "liberado" {
		t.Fatalf("cliente novo deve estar liberado: %v", f["venda_situacao"])
	}
	// o motivo é obrigatório e a data tem de ser futura
	expect(t, situacao(map[string]any{"situacao": "bloqueado"}), 422)
	expect(t, situacao(map[string]any{"situacao": "bloqueado", "motivo": "Cheque devolvido", "libera_em": "2020-01-01"}), 422)
	expect(t, situacao(map[string]any{"situacao": "talvez", "motivo": "x"}), 422)

	// em espera: avisa no documento e segue
	expect(t, situacao(map[string]any{"situacao": "em_espera", "motivo": "Conferir pagamento"}), 200)
	r := c.do("POST", "/v1/vendas", corpo(nil))
	expect(t, r, 201)
	if !strings.Contains(string(r.Body), "em espera para vender: Conferir pagamento") {
		t.Fatalf("aviso de cliente em espera ausente: %s", r.Body)
	}
	if lista := string(c.do("GET", "/v1/clientes?venda_situacao=em_espera", nil).Body); !strings.Contains(lista, x.cliente) {
		t.Fatalf("filtro por situação de venda não achou o cliente em espera: %s", lista)
	}

	// bloqueado: orçamento passa, venda direta e gerar venda não
	expect(t, situacao(map[string]any{"situacao": "bloqueado", "motivo": "Cheque devolvido", "libera_em": "2099-12-31"}), 200)
	r = c.do("POST", "/v1/orcamentos", corpo(nil))
	expect(t, r, 201)
	orc := r.M()["id"].(string)
	r = c.do("POST", "/v1/vendas", corpo(nil))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "cliente_bloqueado") || !strings.Contains(string(r.Body), "bloqueado para vender: Cheque devolvido") || !strings.Contains(string(r.Body), "31/12/2099") {
		t.Fatalf("mensagem do bloqueio: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/orcamentos/"+orc+"/gerar-venda", map[string]any{}), 422)
	// código errado não libera (e volta em outro campo, para a tela distinguir)
	if r := c.do("POST", "/v1/orcamentos/"+orc+"/gerar-venda", map[string]any{"codigo_gerente": "0000"}); r.Status != 422 || strings.Contains(string(r.Body), "cliente_bloqueado") {
		t.Fatalf("código errado: %d %s", r.Status, r.Body)
	}
	expect(t, c.do("POST", "/v1/orcamentos/"+orc+"/gerar-venda", map[string]any{"codigo_gerente": "0000"}), 422)
	expect(t, c.do("POST", "/v1/vendas", corpo(map[string]any{"codigo_gerente": "0000"})), 422)

	// o código certo libera só esta venda e fica no histórico do cliente
	r = c.do("POST", "/v1/orcamentos/"+orc+"/gerar-venda", map[string]any{"codigo_gerente": "5678"})
	expect(t, r, 200)
	var ev []map[string]any
	c.do("GET", "/v1/clientes/"+x.cliente+"/eventos", nil).JSON(&ev)
	achou := false
	for _, e := range ev {
		if e["acao"] == "venda_liberada_gerente" && e["dados"].(map[string]any)["liberado_por"] == "Gerente Bloqueio" {
			achou = true
		}
	}
	if !achou {
		t.Fatalf("liberação pelo gerente sem registro no histórico do cliente: %v", ev)
	}
	// a liberação não fica no cadastro: a venda seguinte volta a ser barrada
	expect(t, c.do("POST", "/v1/vendas", corpo(nil)), 422)

	// passada a data de liberação, volta a liberado na leitura (sem job)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET venda_libera_em = '2020-01-01' WHERE id = $1`, x.cliente); err != nil {
		t.Fatal(err)
	}
	if f := c.do("GET", "/v1/clientes/"+x.cliente, nil).M(); f["venda_situacao"] != "liberado" {
		t.Fatalf("data vencida deve liberar na leitura: %v", f["venda_situacao"])
	}
	expect(t, c.do("POST", "/v1/vendas", corpo(nil)), 201)
	if lista := string(c.do("GET", "/v1/clientes?venda_situacao=bloqueado", nil).Body); strings.Contains(lista, x.cliente) {
		t.Fatalf("filtro bloqueado não pode achar quem já venceu a data: %s", lista)
	}

	// a ficha reenviada inteira (como o MCP atualizar_cliente) mantém e muda a situação
	ficha := c.do("GET", "/v1/clientes/"+x.cliente, nil).M()
	for _, k := range []string{"id", "codigo", "papel", "criado_em", "criado_por", "atualizado_em", "documento_formatado", "situacao", "limite_em_uso", "em_aberto", "comprado_12_meses", "limite_comprometido"} {
		delete(ficha, k)
	}
	ficha["venda_situacao"], ficha["venda_motivo"] = "bloqueado", "Inadimplente"
	expect(t, c.do("PUT", "/v1/clientes/"+x.cliente, ficha), 200)
	expect(t, c.do("POST", "/v1/vendas", corpo(nil)), 422)
	// tirar do bloqueio exige o código de gerente (na rota própria e na ficha inteira); pôr em espera ou bloquear, não
	expect(t, situacao(map[string]any{"situacao": "liberado"}), 422)
	expect(t, situacao(map[string]any{"situacao": "liberado", "codigo_gerente": "0000"}), 422)
	ficha["venda_situacao"] = "liberado"
	expect(t, c.do("PUT", "/v1/clientes/"+x.cliente, ficha), 422)
	ficha["venda_codigo_gerente"] = "5678"
	expect(t, c.do("PUT", "/v1/clientes/"+x.cliente, ficha), 200)
	expect(t, situacao(map[string]any{"situacao": "em_espera", "motivo": "De novo"}), 200)
	expect(t, situacao(map[string]any{"situacao": "bloqueado", "motivo": "De novo"}), 200)
	// liberar de novo limpa motivo e data
	expect(t, situacao(map[string]any{"situacao": "liberado", "codigo_gerente": "5678"}), 200)
	ev = nil
	c.do("GET", "/v1/clientes/"+x.cliente+"/eventos", nil).JSON(&ev)
	liberou := false
	for _, e := range ev {
		if e["acao"] == "situacao_venda_alterada" {
			if d, ok := e["dados"].(map[string]any); ok && d["liberado_por"] == "Gerente Bloqueio" {
				liberou = true
			}
		}
	}
	if !liberou {
		t.Fatalf("liberação sem o nome do gerente no histórico: %v", ev)
	}
	f := c.do("GET", "/v1/clientes/"+x.cliente, nil).M()
	if f["venda_situacao"] != "liberado" || f["venda_motivo"] != "" || f["venda_libera_em"] != "" {
		t.Fatalf("liberar deve limpar motivo e data: %v", f)
	}

	// L1: trocar o cliente de uma venda existente para um bloqueado também pede o código
	expect(t, situacao(map[string]any{"situacao": "bloqueado", "motivo": "Fraude"}), 200)
	r = c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Outro Cliente", "email": "cad04.outro@nitrous.test"})
	expect(t, r, 201)
	outro := r.M()["id"].(string)
	venda := func(cliente string, versao any) map[string]any {
		b := map[string]any{"cliente_id": cliente, "data": "2026-11-08",
			"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "10"}},
			"parcelas": []map[string]any{{"vencimento": "2099-01-01", "valor": "10", "forma_id": x.formaDinheiro}}}
		if versao != nil {
			b["versao"] = versao
		}
		return b
	}
	r = c.do("POST", "/v1/vendas", venda(outro, nil))
	expect(t, r, 201)
	vOutro := r.M()
	expect(t, c.do("PUT", "/v1/vendas/"+vOutro["id"].(string), venda(x.cliente, vOutro["atualizado_em"])), 422)
	// editar a venda sem trocar de cliente segue livre
	expect(t, c.do("PUT", "/v1/vendas/"+vOutro["id"].(string), venda(outro, vOutro["atualizado_em"])), 200)
	// M2: copiar a venda de um cliente bloqueado é recusado; liberado, copia
	expect(t, c.do("POST", "/v1/vendas/"+vOutro["id"].(string)+"/copia", nil), 201)
	expect(t, c.do("PUT", "/v1/clientes/"+outro+"/situacao-venda", map[string]any{"situacao": "bloqueado", "motivo": "Fraude"}), 200)
	expect(t, c.do("POST", "/v1/vendas/"+vOutro["id"].(string)+"/copia", nil), 409)

	// outra empresa não enxerga nem muda o cliente
	c2, _ := h.empresa("Outra Empresa CAD04")
	expect(t, c2.do("PUT", "/v1/clientes/"+x.cliente+"/situacao-venda", map[string]any{"situacao": "bloqueado", "motivo": "x"}), 404)
}

// CAD-04: o cadastro público e a criação sem os campos não mexem na situação de venda.
func TestClienteCriadoFicaLiberado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Cliente Liberado CAD04")
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Comum", "email": "cad04.comum@nitrous.test"})
	expect(t, r, 201)
	if f := r.M(); f["venda_situacao"] != "liberado" {
		t.Fatalf("situação de venda inicial: %v", f["venda_situacao"])
	}
	// bloqueado já na criação exige o motivo
	expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Sem motivo", "venda_situacao": "bloqueado"}), 422)
	expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Com motivo", "venda_situacao": "bloqueado", "venda_motivo": "Histórico ruim"}), 201)
}

// CAD-04 (M1): o pedido importado de um canal já aconteceu fora: a importação não é barrada pelo bloqueio do cliente, que só
// registra o fato no histórico dele.
func TestImportacaoDeCanalNaoBarraClienteBloqueado(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Cliente Bloqueado", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "10", "60", "MLB1")
	x.mundo.AdicionarPedido(pedidoML("3000001", "pago", "MLB1", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE canal_origem = 'canal'`) != 1 {
		t.Fatal("o primeiro pedido deveria virar venda")
	}
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET venda_situacao = 'bloqueado', venda_motivo = 'Fraude' WHERE tenant_id = $1 AND documento = $2`, x.tenant, cpfComprador); err != nil {
		t.Fatal(err)
	}
	x.mundo.AdicionarPedido(pedidoML("3000002", "pago", "MLB1", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE canal_origem = 'canal'`) != 2 {
		t.Fatal("o pedido do canal deveria entrar mesmo com o cliente bloqueado")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM audit_log a JOIN pessoas p ON p.id = a.entidade_id WHERE p.documento = $1 AND a.acao = 'venda_importada_cliente_bloqueado'`, cpfComprador) != 1 {
		t.Fatal("a importação deveria ficar no histórico do cliente")
	}
}
