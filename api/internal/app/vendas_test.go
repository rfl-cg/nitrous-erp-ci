package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/mail"
)

type cenarioVenda struct {
	b                          base
	cliente                    string
	arroz, limao, coco, kit    string
	copo, servico              string
	sitOrc, sitVen             map[string]string
	canalPadrao, formaDinheiro string
}

func montarVendas(t *testing.T, c *client) cenarioVenda {
	t.Helper()
	var x cenarioVenda
	x.b = carregarBase(t, c)
	b := x.b
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Mercado Serra", "razao_social": "Comercial Serra Ltda", "documento": "11222333000181", "email": "compras@serra.nitrous.test"})
	expect(t, r, 201)
	x.cliente = r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Arroz 5 kg", nil)) // saldo 8, custo final 12, Varejo 15.60
	expect(t, r, 201)
	x.arroz = r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Sabonete", map[string]any{"possui_variacoes": true, "variacoes": []map[string]any{
		{"variacao": "Coco", "estoque": []map[string]any{{"loja_id": b.loja, "atual": "3"}}},
		{"variacao": "Limão", "valor": "20,00", "estoque": []map[string]any{{"loja_id": b.loja, "atual": "4"}}},
	}}))
	expect(t, r, 201)
	vs := r.M()["variacoes"].([]any)
	x.coco, x.limao = vs[0].(map[string]any)["id"].(string), vs[1].(map[string]any)["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Copo", nil))
	x.copo = r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Kit festa", map[string]any{"possui_composicao": true, "componentes": []map[string]any{{"item_id": x.copo, "quantidade": "12"}}}))
	expect(t, r, 201)
	x.kit = r.M()["id"].(string)
	r = c.do("POST", "/v1/servicos", map[string]any{"nome": "Instalação", "custo": "80", "valor_venda": "250,00", "lojas": []map[string]any{{"loja_id": b.loja}}})
	expect(t, r, 201)
	x.servico = r.M()["id"].(string)

	x.sitOrc, x.sitVen = map[string]string{}, map[string]string{}
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-pedido", nil).JSON(&sits)
	if len(sits) != 8 {
		t.Fatalf("situações iniciais: %d", len(sits))
	}
	for _, s := range sits {
		if s["etapa"] == "orcamento" {
			x.sitOrc[s["nome"].(string)] = s["id"].(string)
		} else {
			x.sitVen[s["nome"].(string)] = s["id"].(string)
		}
	}
	var canais, formas []map[string]any
	c.do("GET", "/v1/canais-venda", nil).JSON(&canais)
	c.do("GET", "/v1/formas-pagamento", nil).JSON(&formas)
	// os 3 canais iniciais (a empresa de testes de canais já traz um «Canal fake» a mais, por isso o piso e não o total)
	if len(canais) < 3 || canais[0]["nome"] != "Presencial" || canais[0]["padrao"] != true || len(formas) != 8 {
		t.Fatalf("canais/formas: %v %v", canais, formas)
	}
	x.canalPadrao, x.formaDinheiro = canais[0]["id"].(string), formas[0]["id"].(string)
	return x
}

func TestOrcamentoViraVenda(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Vendas")
	x := montarVendas(t, c)
	b := x.b

	// a linha da variação sabe as irmãs e os preços por tabela
	var info map[string]any
	c.do("GET", "/v1/vendas/item/"+x.limao, nil).JSON(&info)
	if len(info["variacoes"].([]any)) != 2 || info["estoque"] != "4.000" || info["precos"].([]any)[0].(map[string]any)["valor"] != "20.00" {
		t.Fatalf("item para venda: %v", info)
	}

	orc := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "validade": "10 dias", "introducao": "Segue a proposta.", "frete": "10,00", "desconto": "5,00",
		"itens": []map[string]any{
			{"item_id": x.arroz, "quantidade": "2"},
			{"item_id": x.limao, "quantidade": "1", "desconto": "10", "desconto_tipo": "percentual"},
			{"item_id": x.servico, "quantidade": "1"},
		}, "parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "304,20", "forma_id": x.formaDinheiro}}}
	// validações
	semCliente := map[string]any{"data": "2026-11-08", "itens": orc["itens"]}
	r := c.do("POST", "/v1/orcamentos", semCliente)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Escolha o cliente") {
		t.Fatalf("validação: %s", r.Body)
	}
	r = c.do("POST", "/v1/orcamentos", orc)
	expect(t, r, 201)
	p := r.M()
	id := p["id"].(string)
	if p["numero_orcamento"].(float64) != 1 || p["numero_venda"] != nil || p["etapa"] != "orcamento" || p["situacao"].(map[string]any)["nome"] != "Em aberto" {
		t.Fatalf("orçamento: %s", r.Body)
	}
	if p["total_produtos"] != "49.20" || p["total_servicos"] != "250.00" || p["total"] != "304.20" || p["canal_nome"] != "Presencial" || p["custo_total"] != "116.00" {
		t.Fatalf("totais: produtos %v serviços %v total %v canal %v custo %v", p["total_produtos"], p["total_servicos"], p["total"], p["canal_nome"], p["custo_total"])
	}
	it1 := p["itens"].([]any)[1].(map[string]any)
	if it1["variacao"] != "Limão" || it1["pai_id"] == nil || it1["subtotal"] != "18.00" || it1["tabela_nome"] != "Varejo" {
		t.Fatalf("linha da variação: %v", it1)
	}
	if saldo(t, c, b.loja, x.arroz) != "8" {
		t.Fatal("orçamento não mexe no estoque")
	}
	// soma das parcelas precisa bater
	orc["parcelas"] = []map[string]any{{"vencimento": "2026-11-08", "valor": "300"}}
	expect(t, c.do("POST", "/v1/orcamentos", orc), 422)

	// link público (sem login)
	tok := p["token"].(string)
	r = h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil)
	expect(t, r, 200)
	if pub := r.M(); pub["etapa"] != "orcamento" || pub["introducao"] != "Segue a proposta." || pub["total"] != "304.20" || len(pub["itens"].([]any)) != 3 {
		t.Fatalf("link público: %s", r.Body)
	}
	expect(t, h.anon().do("GET", "/v1/publico/pedidos/naoexiste123", nil), 404)

	// situação do orçamento que sugere gerar venda
	r = c.do("PUT", "/v1/orcamentos/"+id+"/situacao", map[string]any{"situacao_id": x.sitOrc["Concretizado"]})
	expect(t, r, 200)
	if r.M()["situacao"].(map[string]any)["sugere_venda_id"] != x.sitVen["Concretizada"] {
		t.Fatalf("Concretizado deveria sugerir a venda: %s", r.Body)
	}
	// gerar venda: o mesmo documento ganha o número de venda e baixa o estoque (variação inclusive)
	r = c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{})
	expect(t, r, 200)
	v := r.M()
	if v["id"] != id || v["etapa"] != "venda" || v["numero_venda"].(float64) != 1 || v["numero_orcamento"].(float64) != 1 || v["token"] != tok ||
		v["situacao"].(map[string]any)["nome"] != "Concretizada" || v["estoque_lancado"] != true || v["travado"] != true {
		t.Fatalf("gerar venda: %s", r.Body)
	}
	c.do("GET", "/v1/vendas/item/"+x.limao, nil).JSON(&info)
	if saldo(t, c, b.loja, x.arroz) != "6" || info["estoque"] != "3.000" {
		t.Fatalf("baixa: arroz %s, limão %v", saldo(t, c, b.loja, x.arroz), info["estoque"])
	}
	// gerar de novo só devolve a venda existente
	r = c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{})
	expect(t, r, 200)
	if r.M()["numero_venda"].(float64) != 1 {
		t.Fatalf("não pode duplicar: %s", r.Body)
	}
	// as duas listas mostram o documento
	var lo, lv struct {
		Total     int
		Items     []map[string]any
		Situacoes []map[string]any
	}
	c.do("GET", "/v1/orcamentos", nil).JSON(&lo)
	c.do("GET", "/v1/vendas", nil).JSON(&lv)
	if lo.Total != 1 || lo.Items[0]["situacao"].(map[string]any)["nome"] != "Concretizado" || lv.Total != 1 || lv.Items[0]["numero"].(float64) != 1 {
		t.Fatalf("listas: %+v %+v", lo, lv)
	}
	if len(lv.Situacoes) != 1 || lv.Situacoes[0]["total"] != "304.20" {
		t.Fatalf("resumo por situação: %+v", lv.Situacoes)
	}
	// o orçamento convertido não se edita mais como orçamento
	expect(t, c.do("PUT", "/v1/orcamentos/"+id, orc), 409)

	// venda travada: itens ficam, observações mudam
	edit := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "observacoes": "Entregar pela manhã",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "50"}}}
	r = c.do("PUT", "/v1/vendas/"+id, edit)
	expect(t, r, 200)
	if v = r.M(); v["observacoes"] != "Entregar pela manhã" || len(v["itens"].([]any)) != 3 || v["total"] != "304.20" {
		t.Fatalf("travas: %s", r.Body)
	}
	if saldo(t, c, b.loja, x.arroz) != "6" {
		t.Fatal("venda travada não pode mexer no estoque")
	}
	// cancelar estorna; concretizar de novo baixa
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	if saldo(t, c, b.loja, x.arroz) != "8" {
		t.Fatal("cancelar deveria estornar")
	}
	var lc struct{ Total int }
	c.do("GET", "/v1/vendas", nil).JSON(&lc)
	if lc.Total != 0 {
		t.Fatal("Cancelada não aparece na listagem")
	}
	c.do("GET", "/v1/vendas?situacao_id="+x.sitVen["Cancelada"], nil).JSON(&lc)
	if lc.Total != 1 {
		t.Fatal("filtrando pela situação oculta ela aparece")
	}
	// em "Em aberto" (não lança) dá para editar os itens
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Em aberto"]}), 200)
	edit["itens"] = []map[string]any{{"item_id": x.arroz, "quantidade": "3"}}
	edit["parcelas"] = nil
	r = c.do("PUT", "/v1/vendas/"+id, edit)
	expect(t, r, 200)
	if r.M()["total"] != "46.80" || r.M()["travado"] != false {
		t.Fatalf("edição em aberto: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	if saldo(t, c, b.loja, x.arroz) != "5" {
		t.Fatalf("concretizar: %s", saldo(t, c, b.loja, x.arroz))
	}
	var mov struct {
		Lojas []struct{ Itens []map[string]any }
	}
	c.do("GET", "/v1/produtos/"+x.arroz+"/movimentacoes", nil).JSON(&mov)
	origens := []string{}
	for _, m := range mov.Lojas[0].Itens {
		origens = append(origens, m["origem"].(string))
	}
	if strings.Join(origens, ",") != "saldo_inicial,venda,estorno_venda,venda" || mov.Lojas[0].Itens[1]["descricao"] != "Venda nº 1" {
		t.Fatalf("movimentações: %v", origens)
	}

	// excluir a venda: volta a ser o orçamento, e o estoque volta
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Em aberto"]}), 200)
	r = c.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{id}})
	expect(t, r, 200)
	if saldo(t, c, b.loja, x.arroz) != "8" {
		t.Fatal("excluir venda estorna")
	}
	r = c.do("GET", "/v1/orcamentos/"+id, nil)
	expect(t, r, 200)
	if r.M()["etapa"] != "orcamento" || r.M()["numero_venda"] != nil {
		t.Fatalf("voltou a orçamento: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/vendas/"+id, nil), 404)
	r = c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{"situacao_id": x.sitVen["Em andamento"]})
	expect(t, r, 200)
	if r.M()["numero_venda"].(float64) != 2 || r.M()["estoque_lancado"] != false {
		t.Fatalf("nova venda: %s", r.Body)
	}

	// histórico, anotações e envios
	var evs []map[string]any
	c.do("GET", "/v1/vendas/"+id+"/eventos", nil).JSON(&evs)
	acoes := []string{}
	for _, e := range evs {
		acoes = append(acoes, e["acao"].(string))
	}
	if !strings.Contains(strings.Join(acoes, ","), "venda_gerada") || !strings.Contains(strings.Join(acoes, ","), "venda_excluida") {
		t.Fatalf("eventos: %v", acoes)
	}
	expect(t, c.do("POST", "/v1/vendas/"+id+"/anotacoes", map[string]any{"texto": "Cliente pediu nota com CNPJ da filial"}), 201)
	var an []map[string]any
	c.do("GET", "/v1/vendas/"+id+"/anotacoes", nil).JSON(&an)
	if len(an) != 1 || an[0]["ator_nome"] != "Admin Loja Vendas" {
		t.Fatalf("anotações: %v", an)
	}
	r = c.do("POST", "/v1/vendas/enviar", map[string]any{"ids": []string{id}})
	expect(t, r, 200)
	if r.M()["enviados"].(float64) != 1 {
		t.Fatalf("envio: %s", r.Body)
	}
	msgs := h.app.Mail.(*mail.Memoria).Todas()
	ultimo := msgs[len(msgs)-1]
	if ultimo.Para != "compras@serra.nitrous.test" || !strings.Contains(ultimo.Assunto, "valor de R$ 46,80") || !strings.Contains(ultimo.Corpo, "/p/"+tok) {
		t.Fatalf("e-mail: %+v", ultimo)
	}
	r = c.do("POST", "/v1/vendas/enviar", map[string]any{"ids": []string{id}, "canal": "whatsapp"})
	expect(t, r, 200)
	if !strings.Contains(r.M()["texto"].(string), "Olá, Mercado Serra.") {
		t.Fatalf("texto do WhatsApp: %s", r.Body)
	}
	var envs []map[string]any
	c.do("GET", "/v1/vendas/"+id+"/envios", nil).JSON(&envs)
	if len(envs) != 2 || envs[0]["canal"] != "whatsapp" {
		t.Fatalf("envios: %v", envs)
	}

	// cópia
	r = c.do("POST", "/v1/orcamentos/"+id+"/copia", nil)
	expect(t, r, 201)
	if r.M()["numero_orcamento"].(float64) != 2 || r.M()["etapa"] != "orcamento" || r.M()["copia_de"] != id {
		t.Fatalf("cópia: %s", r.Body)
	}
}

func TestVendaKitEstoqueEDesconto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Kit")
	x := montarVendas(t, c)
	b := x.b

	// venda direta do kit baixa os componentes (12 copos)
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.kit, "quantidade": "1", "valor_unit": "99,90"}}})
	expect(t, r, 201)
	if r.M()["numero_venda"].(float64) != 1 || r.M()["numero_orcamento"] != nil || r.M()["situacao"].(map[string]any)["nome"] != "Concretizada" {
		t.Fatalf("venda direta: %s", r.Body)
	}
	if saldo(t, c, b.loja, x.copo) != "-4" {
		t.Fatalf("kit: copo %s", saldo(t, c, b.loja, x.copo))
	}
	// produto com grade: escolha a variação
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.limao, "quantidade": "1"}}})
	expect(t, r, 201)

	// bloquear venda sem estoque (mesma chave do Estoque)
	var cfg map[string]any
	c.do("GET", "/v1/vendas-config", nil).JSON(&cfg)
	if cfg["vender_sem_estoque"] != true || cfg["vender_sem_pagamento"] != true {
		t.Fatalf("config padrão: %v", cfg)
	}
	cfg["vender_sem_estoque"] = false
	cfg["vender_sem_pagamento"] = false
	expect(t, c.do("PUT", "/v1/vendas-config", cfg), 200)
	var ec map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&ec)
	if ec["estoque_negativo"] != false {
		t.Fatal("a chave deveria ser a mesma do Estoque")
	}
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.kit, "quantidade": "1"}}})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Estoque insuficiente de Copo") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "condicao": "sem", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 422)

	// desconto acima do limite do vendedor pede o código de gerente
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	vend := ""
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			vend = g["id"].(string)
		}
	}
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Paulo Vendedor", "email": "paulo@kit.nitrous.test", "lojas": []string{b.loja},
		"desconto_max_pct": "10", "codigo_gerente": "9090", "acesso": map[string]any{"permitir": true, "grupo_id": vend, "senha": "vendedor-123"}}), 201)
	r = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "paulo@kit.nitrous.test", "senha": "vendedor-123"})
	expect(t, r, 200)
	vc := &client{h: h, token: r.M()["access_token"].(string)}
	orc := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "desconto": "20", "desconto_tipo": "percentual"}}}
	r = vc.do("POST", "/v1/orcamentos", orc)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "código de gerente") {
		t.Fatalf("limite de desconto: %s", r.Body)
	}
	orc["codigo_gerente"] = "0000"
	expect(t, vc.do("POST", "/v1/orcamentos", orc), 422)
	// o código de gerente é de OUTRO funcionário: o vendedor não autoriza o próprio desconto (S-02)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Marta Gerente", "email": "marta@kit.nitrous.test", "lojas": []string{b.loja}, "codigo_gerente": "7070", "acesso": map[string]any{"permitir": false}}), 201)
	orc["codigo_gerente"] = "9090"
	expect(t, vc.do("POST", "/v1/orcamentos", orc), 422)
	orc["codigo_gerente"] = "7070"
	expect(t, vc.do("POST", "/v1/orcamentos", orc), 201)
	expect(t, vc.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{"00000000-0000-0000-0000-000000000000"}}), 403)

	// agrupar dois orçamentos do mesmo cliente
	r1 := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	r2 := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.coco, "quantidade": "2"}}})
	r = c.do("POST", "/v1/orcamentos/agrupar", map[string]any{"ids": []string{r1.M()["id"].(string), r2.M()["id"].(string)}})
	expect(t, r, 201)
	if len(r.M()["itens"].([]any)) != 2 || !strings.Contains(r.M()["observacoes_internas"].(string), "Agrupado de") {
		t.Fatalf("agrupar: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/orcamentos/"+r1.M()["id"].(string), nil), 404)

	// situações: criar, padrão única por etapa, não excluir a padrão
	r = c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Separando", "cor": "azul", "lanca_estoque": true, "permite_edicao": false})
	expect(t, r, 201)
	if r.M()["lanca_estoque"] != true || r.M()["permite_edicao"] != false {
		t.Fatalf("situação nova: %s", r.Body)
	}
	expect(t, c.do("DELETE", "/v1/situacoes-pedido/venda/"+x.sitVen["Concretizada"], nil), 409)
	r = c.do("POST", "/v1/situacoes-pedido/orcamento", map[string]any{"nome": "Aprovado", "cor": "verde", "lanca_estoque": true})
	expect(t, r, 201)
	if r.M()["lanca_estoque"] != false {
		t.Fatal("orçamento não lança estoque")
	}
	// numeração
	var num map[string]any
	c.do("GET", "/v1/vendas-numeracao", nil).JSON(&num)
	if num["vendas"].(float64) != 2 {
		t.Fatalf("numeração: %v", num)
	}
	num["vendas"] = 1
	expect(t, c.do("PUT", "/v1/vendas-numeracao", num), 422)
	num["vendas"] = 2146
	expect(t, c.do("PUT", "/v1/vendas-numeracao", num), 200)
	cfg["vender_sem_estoque"], cfg["vender_sem_pagamento"] = true, true
	expect(t, c.do("PUT", "/v1/vendas-config", cfg), 200)
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	if r.M()["numero_venda"].(float64) != 2147 {
		t.Fatalf("próximo número: %v", r.M()["numero_venda"])
	}
}

func TestIsolamentoVendas(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Vendas A")
	bc, _ := h.empresa("Vendas B")
	xa := montarVendas(t, a)
	r := a.do("POST", "/v1/vendas", map[string]any{"cliente_id": xa.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": xa.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	va := r.M()["id"].(string)
	var l struct{ Total int }
	bc.do("GET", "/v1/vendas", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("B viu vendas da A")
	}
	expect(t, bc.do("GET", "/v1/vendas/"+va, nil), 404)
	expect(t, bc.do("POST", "/v1/vendas", map[string]any{"cliente_id": xa.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": xa.arroz, "quantidade": "1"}}}), 422)
	expect(t, bc.do("PUT", "/v1/vendas/"+va+"/situacao", map[string]any{"situacao_id": xa.sitVen["Cancelada"]}), 404)

	ctx := context.Background()
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Vendas B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos (id, tenant_id, loja_id, etapa, numero_venda, cliente_id, token) VALUES (gen_random_uuid(), $1, $2, 'venda', 99, $3, 'tok-isolamento')`, tenantB, lojaB, xa.cliente)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO assinaturas (id, tenant_id, pedido_id, etapa, nome, hash) VALUES (gen_random_uuid(), $1, $2, 'venda', 'Fulano de Tal', 'h')`, tenantB, va)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta da assinatura deveria barrar: %v", err)
	}
	// com uma assinatura da A gravada, sem empresa na sessão nenhuma linha aparece
	if _, err = h.db.Sys.Exec(ctx, `INSERT INTO assinaturas (id, tenant_id, pedido_id, etapa, nome, hash) SELECT gen_random_uuid(), tenant_id, id, 'venda', 'Fulano de Tal', 'h' FROM pedidos WHERE id = $1`, va); err != nil {
		t.Fatal(err)
	}
	for _, tabela := range []string{"canais_venda", "formas_pagamento", "modelos_mensagem", "situacoes_pedido", "pedidos", "pedido_itens", "pedido_parcelas", "pedido_envios", "anotacoes", "vendas_config", "assinaturas", "pedido_revisoes", "frete_regras", "modelos_pedido", "modelo_pedido_itens", "pedido_liberacoes"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestMCPVendas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja MCP Vendas")
	x := montarVendas(t, c)
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_orcamento", Arguments: map[string]any{"cliente_id": x.cliente, "data": "2026-11-08",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}}})
	if res.IsError || !strings.Contains(textoMCP(res), `"numero_orcamento":1`) {
		t.Fatalf("criar_orcamento: %s", textoMCP(res))
	}
	id := strings.Split(strings.Split(textoMCP(res), `"id":"`)[1], `"`)[0]
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_venda", Arguments: map[string]any{"orcamento_id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"numero_venda":1`) {
		t.Fatalf("gerar_venda: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_vendas", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":1`) {
		t.Fatalf("listar_vendas: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "opcoes_de_vendas", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), "Concretizada") || !strings.Contains(textoMCP(res), "Presencial") {
		t.Fatalf("opcoes_de_vendas: %s", textoMCP(res))
	}
	if saldo(t, c, x.b.loja, x.arroz) != "6" {
		t.Fatal("venda pelo agente não baixou o estoque")
	}
}
