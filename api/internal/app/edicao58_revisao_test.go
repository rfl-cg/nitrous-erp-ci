package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Achados da revisão independente da edicao-58: cada teste falhava na primeira versão do pacote.

type mudancaTeste struct {
	Tipo   string            `json:"tipo"`
	Item   string            `json:"item"`
	Mudou  []string          `json:"mudou"`
	Antes  map[string]string `json:"antes"`
	Depois map[string]string `json:"depois"`
}

type pedidoTeste struct {
	ID            string `json:"id"`
	AlvoDescricao string `json:"alvo_descricao"`
	Mudancas      struct {
		Pessoa      map[string]string `json:"pessoa"`
		Linhas      []mudancaTeste    `json:"linhas"`
		TotalDepois string            `json:"total_depois"`
		CustoAntes  string            `json:"custo_total_antes"`
		CustoDepois string            `json:"custo_total_depois"`
	} `json:"mudancas"`
}

func lerPedido(t *testing.T, r resp, status int) pedidoTeste {
	t.Helper()
	expect(t, r, status)
	var p pedidoTeste
	if err := json.Unmarshal(r.Body, &p); err != nil {
		t.Fatalf("pedido: %v: %s", err, r.Body)
	}
	return p
}

// 3: o botão «liberar o limite» do pedido do agente resolve a recusa da alteração, e ela é salva uma vez só.
func TestEdicao58AgenteLibera(t *testing.T) {
	k := montar57L(t, "Ed58 Agente", false)
	id := k.compraLancada(t)
	aprov, _ := usuarioNoGrupo(t, k.h, k.c, "Aprovador Compra", append(slices.Clone(perfilAprovador), "alcada.aprovar", "alcada.ver", "estoque.compras.ver", "estoque.compras.editar"))
	regrasMCP(t, k.c, true, map[string]string{"vendas_compras": "pedir"})
	ligarLiberacao(t, k.c, true)
	ag, _ := novoAgente(t, k.h, k.c, "Agente Compra")
	outroForn := fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
	compra := k.al.compra(k.al.confirm, "20")
	compra["fornecedor_id"] = outroForn
	pedido := pendenteDe(t, ag.chama("atualizar_compra", map[string]any{"id": id, "compra": compra}))
	expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{}), 200)
	if estado, _ := pedidoMCP56(t, aprov, pedido); estado != "falhou" {
		t.Fatalf("antes de liberar a alçada barra: %s", estado)
	}
	r := liberarMCP(aprov, pedido)
	if r.Status != 200 || r.M()["estado"] != "aprovada" {
		t.Fatalf("o clique de liberar não executa a alteração: %d %s", r.Status, r.Body)
	}
	if got := k.c.do("GET", "/v1/compras-produtos/"+id, nil).M()["fornecedor_id"]; got != outroForn {
		t.Fatalf("a alteração não foi gravada: %v", got)
	}
	var usadas int
	if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM aprovacoes WHERE alvo_id = $1 AND hash_base IS NOT NULL AND consumida_em IS NOT NULL`, id).Scan(&usadas); err != nil || usadas != 1 {
		t.Fatalf("a aprovação da alteração é usada uma vez: %d %v", usadas, err)
	}
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, k.al.compra(k.al.confirm, "20")), "voltar ao de antes", "fornecedor")
}

// 1: quem não vê custo não o lê no pedido (API, situação, MCP, descrição), e quem vê continua vendo.
func TestEdicao58CustoEscondido(t *testing.T) {
	k := montar57L(t, "Ed58 Custo", false)
	id := k.compraLancada(t)
	menos := k.al.compra(k.al.confirm, "15")
	menos["itens"].([]map[string]any)[0]["custo_unit"] = "9,37"
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, menos), "menos, mais barato", "itens")
	p := lerPedido(t, pedirAlteracao(k.c, "compra", id), 201)
	if strings.Contains(p.AlvoDescricao, "R$") {
		t.Fatalf("a descrição vai a canais abertos e não leva valores de compra: %s", p.AlvoDescricao)
	}
	if len(p.Mudancas.Linhas) != 1 || p.Mudancas.Linhas[0].Depois["custo_unit"] != "9.37" || p.Mudancas.Linhas[0].Antes["custo_unit"] != "10.00" || p.Mudancas.CustoDepois != "140.55" {
		t.Fatalf("quem vê custo lê o antes e o depois: %+v", p.Mudancas)
	}

	cego, _ := usuarioNoGrupo(t, k.h, k.c, "Sem Custo", []string{"alcada.ver", "estoque.compras.ver", "config.chaves_api"})
	expect(t, campos17(k.c, "empresa", "", map[string]string{"custo": "ocultar"}), 200)
	me := k.c.do("GET", "/v1/auth/me", nil).M()
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE acesso_config SET modo = '{"*":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE id = $1)`, me["user_id"]); err != nil {
		t.Fatal(err)
	}
	semCusto := func(onde, corpo string) {
		t.Helper()
		for _, v := range []string{"9.37", "9,37", "140,55 →", `"custo_unit":"1`, `"custo_total_antes":"2`, `"custo_total_depois":"1`} {
			if strings.Contains(corpo, v) {
				t.Errorf("%s: custo (%s) aparece para quem não vê custo: %s", onde, v, corpo)
			}
		}
		if !strings.Contains(corpo, "custo") || !strings.Contains(corpo, "quantidade") {
			t.Errorf("%s: deveria dizer que quantidade e custo mudaram: %s", onde, corpo)
		}
	}
	semCusto("lista", string(cego.do("GET", "/v1/aprovacoes?estado=pendente", nil).Body))
	semCusto("situação", string(cego.do("GET", "/v1/aprovacoes/situacao?tipo=compra&alvo_id="+id, nil).Body))
	out, err := chamarMCP(k.h.sessaoMCP(t, cego, "mcp:read"), "listar_aprovacoes", map[string]any{"estado": "pendente"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	semCusto("MCP", string(b))
	// quem pediu, sem ver custo, também não lê (a regra é da empresa toda)
	semCusto("quem pediu", string(k.c.do("GET", "/v1/aprovacoes?estado=pendente", nil).Body))
}

// 2: o pedido diz a diferença, linha a linha, sem esconder nenhuma atrás das que não mudaram.
func TestEdicao58Diferencas(t *testing.T) {
	k := montar57L(t, "Ed58 Diferencas", false)
	b := carregarBase(t, k.c)
	ids := []string{}
	for i := range 9 {
		r := k.c.do("POST", "/v1/produtos", produto(b, fmt.Sprintf("Item %d", i+1), nil))
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	linha := func(i int, qtd string) map[string]any {
		return map[string]any{"item_id": ids[i], "quantidade": qtd, "custo_unit": "10,00"}
	}
	compra := func(situacao string, itens []map[string]any) map[string]any {
		m := k.al.compra(situacao, "1")
		m["itens"] = itens
		return m
	}
	oito := []map[string]any{}
	for i := range 8 {
		oito = append(oito, linha(i, "10"))
	}
	definirAlcada(t, k.c, "compra", "100,00", true, nil)
	r := k.c.do("POST", "/v1/compras-produtos", compra(k.al.emAberto, oito))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	k.aprovar(t, "compra", id)
	expect(t, k.lancar(id), 200)

	// linha 6 com desconto, linha 7 com outra quantidade, linha 8 fora, item 9 novo
	mudada := slices.Clone(oito[:5])
	seis := linha(5, "10")
	seis["desconto"] = "5,00"
	mudada = append(mudada, seis, linha(6, "4"), linha(8, "2"))
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, compra(k.al.confirm, mudada)), "mudar linhas", "itens")
	p := lerPedido(t, pedirAlteracao(k.c, "compra", id), 201)
	quais := map[string]string{}
	for _, l := range p.Mudancas.Linhas {
		quais[l.Item] = l.Tipo
	}
	if len(p.Mudancas.Linhas) != 4 || quais["Item 6"] != "alterada" || quais["Item 7"] != "alterada" || quais["Item 8"] != "removida" || quais["Item 9"] != "incluida" {
		t.Fatalf("só as linhas que mudaram: %+v", p.Mudancas.Linhas)
	}
	for _, parte := range []string{"Item 6", "Item 7", "quantidade 10 → 4", "Item 8 removido", "Item 9 incluído"} {
		if !strings.Contains(p.AlvoDescricao, parte) {
			t.Errorf("a descrição deveria trazer «%s»: %s", parte, p.AlvoDescricao)
		}
	}
	if strings.Contains(p.AlvoDescricao, "Item 1") {
		t.Errorf("linha que não mudou na descrição: %s", p.AlvoDescricao)
	}

	// muitas mudanças: a descrição diz quantas faltam e todas continuam disponíveis
	tudo := []map[string]any{}
	for i := range 8 {
		tudo = append(tudo, linha(i, "5"))
	}
	m := compra(k.al.confirm, tudo)
	m["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), "mudar tudo", "fornecedor")
	p = lerPedido(t, pedirAlteracao(k.c, "compra", id), 201)
	if !strings.Contains(p.AlvoDescricao, "fornecedor Espumil → Outro Fornecedor") || !strings.Contains(p.AlvoDescricao, "e mais 3 mudanças") || len(p.Mudancas.Linhas) != 8 || p.Mudancas.Pessoa["para"] != "Outro Fornecedor" {
		t.Fatalf("%s %+v", p.AlvoDescricao, p.Mudancas)
	}
}

// 2, na venda: cliente antigo e novo, quantidade e preço antes e depois, com o total.
func TestEdicao58DiferencasVenda(t *testing.T) {
	k := montar57L(t, "Ed58 Dif Venda", false)
	x := montarVendas(t, k.c)
	expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
	r := k.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Padaria Vale", "razao_social": "Padaria Vale Ltda", "documento": "11444777000161", "email": "compras@vale.nitrous.test"})
	expect(t, r, 201)
	outroCliente := r.M()["id"].(string)
	venda := func(cliente, qtd, preco, parcela, situacao string) map[string]any {
		return map[string]any{"cliente_id": cliente, "data": "2026-11-08", "situacao_id": x.sitVen[situacao],
			"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": qtd, "valor_unit": preco}},
			"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": parcela, "forma_id": x.formaDinheiro}}}
	}
	r = k.c.do("POST", "/v1/vendas", venda(x.cliente, "5", "15,60", "78,00", "Em aberto"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	k.aprovar(t, "venda", id)
	expect(t, k.c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	// «Concretizada» trava os itens: a troca de itens se vê numa situação que lança e permite editar, se houver; o cliente sempre
	recusaAlteracao(t, k.c.do("PUT", "/v1/vendas/"+id, venda(outroCliente, "5", "15,60", "78,00", "Concretizada")), "trocar o cliente", "cliente")
	p := lerPedido(t, pedirAlteracao(k.c, "venda", id), 201)
	if !strings.Contains(p.AlvoDescricao, "cliente ") || !strings.Contains(p.AlvoDescricao, "→ Padaria Vale") || p.Mudancas.Pessoa["para"] != "Padaria Vale" || p.Mudancas.Pessoa["de"] == "" {
		t.Fatalf("cliente de e para: %s %+v", p.AlvoDescricao, p.Mudancas)
	}
}

// 4: nome ou unidade que mudou no cadastro não é mudança de quem edita.
func TestEdicao58RegistroRenomeado(t *testing.T) {
	renomear := func(t *testing.T, k cen57L, item string) {
		t.Helper()
		ctx := context.Background()
		me := k.c.do("GET", "/v1/auth/me", nil).M()
		for _, q := range []string{
			`UPDATE unidades SET sigla = 'UNID' WHERE tenant_id = (SELECT tenant_id FROM users WHERE id = $1) AND id = (SELECT unidade_id FROM itens WHERE id = $2)`,
			`UPDATE itens SET nome = nome || ' novo' WHERE tenant_id = (SELECT tenant_id FROM users WHERE id = $1) AND id = $2`,
			`UPDATE pessoas SET nome = nome || ' novo', razao_social = razao_social || ' novo' WHERE tenant_id = (SELECT tenant_id FROM users WHERE id = $1) AND $2::uuid IS NOT NULL`,
		} {
			if _, err := k.h.db.Sys.Exec(ctx, q, me["user_id"], item); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Run("Compra", func(t *testing.T) {
		k := montar57L(t, "Ed58 Renomeia Compra", false)
		id := k.compraLancada(t)
		renomear(t, k, k.al.prod)
		m := k.al.compra(k.al.confirm, "20")
		m["observacoes"] = "só uma observação"
		expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), 200)
	})
	t.Run("PagaNoAto", func(t *testing.T) {
		k := montar57L(t, "Ed58 Renomeia No Ato", false)
		pix := formasPorTipo(t, k.c)["pix"]
		expect(t, k.c.do("PUT", "/v1/financeiro/formas-pagamento/"+pix, map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
		definirAlcada(t, k.c, "pagamento", "500,00", true, nil)
		r := k.c.do("POST", "/v1/compras-produtos", k.al.compraAuto(k.al.emAberto, "100"))
		expect(t, r, 201)
		id := r.M()["id"].(string)
		k.aprovar(t, "pagamento", id)
		expect(t, k.lancar(id), 200)
		renomear(t, k, k.al.prod)
		m := k.al.compraAuto(k.al.confirm, "100")
		m["observacoes"] = "só uma observação"
		expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), 200)
	})
	t.Run("Venda", func(t *testing.T) {
		k := montar57L(t, "Ed58 Renomeia Venda", false)
		x := montarVendas(t, k.c)
		expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}), 200)
		venda := func(situacao, obs string) map[string]any {
			return map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen[situacao], "observacoes": obs,
				"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "5", "valor_unit": "15,60"}},
				"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "78,00", "forma_id": x.formaDinheiro}}}
		}
		r := k.c.do("POST", "/v1/vendas", venda("Em aberto", ""))
		expect(t, r, 201)
		id := r.M()["id"].(string)
		k.aprovar(t, "venda", id)
		expect(t, k.c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
		renomear(t, k, x.arroz)
		expect(t, k.c.do("PUT", "/v1/vendas/"+id, venda("Concretizada", "só uma observação")), 200)
	})
}

// 5 e 6: com limite só em pagamentos, voltar ao fornecedor de antes pede de novo, e o pedido aparece na compra.
func TestEdicao58ReusoPagaNoAto(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Ed58 Reuso "+nome, ativo)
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
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), "trocar", "fornecedor")
			r = pedirAlteracao(k.c, "compra", id)
			expect(t, r, 201)
			sit := k.ap.do("GET", "/v1/aprovacoes/situacao?tipo=pagamento&alvo_id="+id, nil)
			expect(t, sit, 200)
			if s, _ := sit.M()["alteracao"].(string); !strings.Contains(s, "fornecedor") {
				t.Fatalf("a compra enxerga o pedido de pagamento da alteração: %s", sit.Body)
			}
			expect(t, k.decidir(r.M()["id"].(string)), 200)
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), 200)

			volta := k.al.compraAuto(k.al.confirm, "100")
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, volta), "voltar ao de antes", "fornecedor")
			r = pedirAlteracao(k.c, "compra", id)
			expect(t, r, 201)
			expect(t, k.decidir(r.M()["id"].(string)), 200)
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, volta), 200)
		})
	}
}

// 7: sem alteração que ainda valha, pedir a alteração diz para abrir a edição de novo, e o pedido comum não devolve o da alteração.
func TestEdicao58PedirSemAlteracao(t *testing.T) {
	k := montar57L(t, "Ed58 Vencida", false)
	id := k.compraLancada(t)
	outro := k.al.compra(k.al.confirm, "20")
	outro["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
	sem := func(passo string) {
		t.Helper()
		if r := pedirAlteracao(k.c, "compra", id); r.Status != 409 || !strings.Contains(string(r.Body), "abra a edição") {
			t.Fatalf("%s: %d %s", passo, r.Status, r.Body)
		}
	}
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, outro), "trocar", "fornecedor")
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE aprovacao_propostas SET criada_em = now() - interval '73 hours' WHERE alvo_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	sem("vencida")

	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, outro), "trocar de novo", "fornecedor")
	ap := k.pedidoDaAlteracao(t, "compra", id, "fornecedor")
	comum := k.c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "compra", "alvo_id": id})
	expect(t, comum, 201)
	if comum.M()["id"] == ap || strings.Contains(comum.M()["alvo_descricao"].(string), "Alteração") {
		t.Fatalf("o pedido comum não é o da alteração: %s", comum.Body)
	}

	expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, k.al.compra(k.al.confirm, "5")), 200)
	sem("documento mudou")
}

// Re-revisão, 1: o clique de liberar vale só para a alteração que a execução barrou. Outra tentada depois não recebe aprovação nem voto.
func TestEdicao58LiberaSoOQueViu(t *testing.T) {
	for nome, caso := range map[string]struct {
		votos int
		outra bool // a tela tentou um fornecedor diferente do que o agente tentou
	}{"UmaAprovacao": {1, true}, "DoisVotos": {2, true}, "MesmaTentativa": {1, false}} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Ed58 Viu "+nome, caso.votos > 1)
			id := k.compraLancada(t)
			if caso.votos > 1 {
				expect(t, k.c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "compra", "limite": "100,00", "ativo": true,
					"fluxo": map[string]any{"niveis": []map[string]any{{"quem": "permissao", "necessarios": caso.votos}}}}), 200)
			}
			aprov, _ := usuarioNoGrupo(t, k.h, k.c, "Aprovador Compra", append(slices.Clone(perfilAprovador), "alcada.aprovar", "alcada.ver", "estoque.compras.ver", "estoque.compras.editar"))
			regrasMCP(t, k.c, true, map[string]string{"vendas_compras": "pedir"})
			ligarLiberacao(t, k.c, true)
			ag, _ := novoAgente(t, k.h, k.c, "Agente Compra")
			b := k.al.compra(k.al.confirm, "20")
			b["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Fornecedor B")
			pedido := pendenteDe(t, ag.chama("atualizar_compra", map[string]any{"id": id, "compra": b}))
			expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{}), 200)
			tela := b
			if caso.outra {
				tela = k.al.compra(k.al.confirm, "20")
				tela["fornecedor_id"] = fornecedor(t, k.c, "11222333000181", "Fornecedor C")
			}
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, tela), "na tela", "fornecedor")

			r := liberarMCP(aprov, pedido)
			var pedidos, votos int
			if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT count(*), coalesce(sum((SELECT count(*) FROM aprovacao_votos v WHERE v.aprovacao_id = a.id)), 0)
				FROM aprovacoes a WHERE a.alvo_id = $1 AND a.hash_base IS NOT NULL`, id).Scan(&pedidos, &votos); err != nil {
				t.Fatal(err)
			}
			if !caso.outra {
				if r.Status != 200 || r.M()["estado"] != "aprovada" {
					t.Fatalf("a mesma alteração tentada na tela não pode barrar o clique: %d %s", r.Status, r.Body)
				}
				return
			}
			if r.Status != 409 || !strings.Contains(string(r.Body), "outra foi tentada") {
				t.Errorf("o clique devia recusar a alteração trocada: %d %s", r.Status, r.Body)
			}
			if pedidos != 0 || votos != 0 {
				t.Errorf("o clique abriu pedido ou voto numa alteração não mostrada: %d pedidos, %d votos", pedidos, votos)
			}
			if got := k.c.do("GET", "/v1/compras-produtos/"+id, nil).M()["fornecedor_id"]; got == tela["fornecedor_id"] || got == b["fornecedor_id"] {
				t.Errorf("o fornecedor mudou sem aprovação: %v", got)
			}
		})
	}
}

// Re-revisão, 1: o «Aprovar» comum vale para o pedido que estava na tela: trocada a alteração, o identificador antigo já não decide.
func TestEdicao58AprovarSoOQueViu(t *testing.T) {
	k := montar57L(t, "Ed58 Botao", false)
	id := k.compraLancada(t)
	pede := func(cnpj, nome string) string {
		m := k.al.compra(k.al.confirm, "20")
		m["fornecedor_id"] = fornecedor(t, k.c, cnpj, nome)
		recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), nome, "fornecedor")
		return lerPedido(t, pedirAlteracao(k.c, "compra", id), 201).ID
	}
	naTela := pede("11444777000161", "Fornecedor B")
	novo := pede("11222333000181", "Fornecedor C")
	if r := k.decidir(naTela); r.Status != 409 {
		t.Fatalf("o pedido trocado foi decidido: %d %s", r.Status, r.Body)
	}
	var estado string
	if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT estado FROM aprovacoes WHERE id = $1`, novo).Scan(&estado); err != nil || estado != "pendente" {
		t.Fatalf("a alteração nova não fica esperando a própria decisão: %s %v", estado, err)
	}
}
