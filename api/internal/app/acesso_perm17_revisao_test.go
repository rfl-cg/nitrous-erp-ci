package app_test

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/br"
)

// PERM-17, revisão independente: gravar sem ver (oculto) ou vendo a máscara não pode mudar o que está gravado, pela API e pelo agente (MCP),
// e nenhuma das saídas apontadas entrega o dado.

// grava17 chama a ferramenta como o agente da pessoa restrita; o que pede aprovação é aprovado pelo dono, que vê tudo (o caso em que a
// máscara seria gravada se a execução usasse só o acesso de quem aprova).
func grava17(t *testing.T, dono *client, ag *agenteMCP, nome string, args map[string]any) {
	t.Helper()
	res := ag.chama(nome, args)
	if res.IsError {
		t.Fatalf("%s: %s", nome, textoMCP(res))
	}
	if m, ok := res.StructuredContent.(map[string]any); ok && m["aguardando_aprovacao"] == true {
		aprovarPedidoMCP(t, dono, m["pedido_id"].(string))
	}
}

func gravado17(t *testing.T, h *harness, sql string, args ...any) string {
	t.Helper()
	var v string
	if err := h.db.Sys.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestAcessoPERM17RevisaoGravacao(t *testing.T) {
	s := montar17(t, "Perm17 Revisao Grava")
	x, h := s.x, s.x.h
	b := carregarBase(t, x.admin)
	forn := fornecedor(t, x.admin, "04221987000125", "Fornecedor Cotado")
	r := x.admin.do("POST", "/v1/produtos", produto(b, "Produto Comissionado", map[string]any{"comissao_pct": "7.5"}))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	conta := map[string]any{"nome": "Conta Protegida", "agencia": "4321", "conta": "998877-6", "pix_tipo": "email", "pix_chave": "zzpix@campos.nitrous.test"}
	r = x.admin.do("POST", "/v1/financeiro/contas-bancarias", conta)
	expect(t, r, 201)
	contaID := r.M()["id"].(string)
	cotacao := map[string]any{"data": "2026-11-08", "itens": []map[string]any{{"item_id": item, "quantidade": "1"}},
		"fornecedores": []map[string]any{{"fornecedor_id": forn, "email": email17, "celular": celular17}}}
	r = x.admin.do("POST", "/v1/cotacoes", cotacao)
	expect(t, r, 201)
	cotacaoID := r.M()["id"].(string)
	outro := x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Outro Destino", "razao_social": "Outro Destino LTDA",
		"enderecos": []map[string]any{{"cep": "44001-000", "logradouro": "Rua do Novo Cliente", "numero": "9", "cidade": "Salvador", "uf": "BA"}}})
	expect(t, outro, 201)
	outroID := outro.M()["id"].(string)
	entrega := map[string]any{"cep": "40000-000", "logradouro": rua17, "numero": "77", "cidade": "Salvador", "uf": "BA"}
	pedido := func(cliente string, endereco any) map[string]any {
		return map[string]any{"cliente_id": cliente, "data": "2026-11-08", "condicao": "avista", "endereco_entrega": endereco,
			"itens": []map[string]any{{"item_id": s.item, "quantidade": "1"}}}
	}
	novoPedido := func() string {
		r := x.admin.do("POST", "/v1/orcamentos", pedido(s.cliente, entrega))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	ped1, ped2 := novoPedido(), novoPedido()

	c, uid := x.pessoa(t, "Sem Ver", []string{"itens.produtos.ver", "itens.produtos.editar", "financeiro.auxiliares.ver", "financeiro.auxiliares.editar",
		"estoque.cotacoes.ver", "estoque.cotacoes.editar", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.orcamentos.editar", "cadastros.clientes.ver", "config.chaves_api"})
	expect(t, campos17(x.admin, "usuario", uid, map[string]string{"comissao": "ocultar", "bancario": "mascarar", "contato": "mascarar"}), 200)
	// a escrita do agente por MCP (atualizar_produto) só passa pelo perfil de IA como proposta (PERM-36, §23.9): este teste é dos campos, então a IA fica em compat
	x.modo(t, `{"*":"ativo","ia":"compat"}`)
	ag, _ := novoAgente(t, h, c, "Agente restrito")

	// 1. comissão do produto: oculta, vazia ou com marca de máscara
	comissao := func(quando string) {
		t.Helper()
		if v := gravado17(t, h, `SELECT comissao_pct::text FROM itens WHERE id = $1`, item); !strings.HasPrefix(v, "7.5") {
			t.Fatalf("%s: a comissão mudou para %q", quando, v)
		}
	}
	r = c.do("GET", "/v1/produtos/"+item, nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), `"comissao_pct":"7.5`) {
		t.Fatalf("a comissão vazou: %s", r.Body)
	}
	for _, v := range []string{"", "•••"} {
		p := produto(b, "Produto Comissionado", map[string]any{"comissao_pct": v})
		expect(t, c.do("PUT", "/v1/produtos/"+item, p), 200)
		comissao("HTTP " + v)
		grava17(t, x.admin, ag, "atualizar_produto", map[string]any{"id": item, "campos": p})
		comissao("MCP " + v)
	}
	r = c.do("GET", "/v1/produtos/"+item+"/eventos", nil)
	expect(t, r, 200)
	// o horário do evento («13:47.536») não é a comissão: fora ele, nada no histórico pode trazer o valor
	if strings.Contains(regexp.MustCompile(`"criado_em":"[^"]*"`).ReplaceAllString(string(r.Body), ""), "7.5") {
		t.Fatalf("o histórico do item mostra a comissão: %s", r.Body)
	}

	// 2. conta bancária: vazio e a máscara recebida mantêm agência, conta e chave Pix
	bancarios := func(quando string) {
		t.Helper()
		if v := gravado17(t, h, `SELECT agencia || '|' || conta || '|' || pix_chave FROM contas_bancarias WHERE id = $1`, contaID); v != "4321|998877-6|zzpix@campos.nitrous.test" {
			t.Fatalf("%s: a conta mudou para %q", quando, v)
		}
	}
	r = c.do("GET", "/v1/financeiro/contas-bancarias/"+contaID, nil)
	var visto map[string]any
	if r.Status != 200 {
		r = c.do("GET", "/v1/financeiro/contas-bancarias", nil)
		expect(t, r, 200)
		visto = r.M()["items"].([]any)[0].(map[string]any)
	} else {
		visto = r.M()
	}
	if strings.Contains(string(r.Body), "998877-6") || strings.Contains(string(r.Body), "zzpix@") {
		t.Fatalf("os dados bancários vazaram: %s", r.Body)
	}
	for _, mascarado := range []bool{true, false} {
		corpo := map[string]any{"nome": "Conta Renomeada"}
		if mascarado {
			for _, k := range []string{"agencia", "conta", "pix_tipo", "pix_chave"} {
				corpo[k] = visto[k]
			}
		} else {
			corpo["pix_tipo"], corpo["agencia"], corpo["conta"], corpo["pix_chave"] = "email", "", "", ""
		}
		expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+contaID, corpo), 200)
		bancarios("HTTP")
		grava17(t, x.admin, ag, "salvar_conta_bancaria", map[string]any{"id": contaID, "conta": corpo})
		bancarios("MCP")
	}

	// 3. cotação: o link continua indo para o e-mail e o celular gravados
	contatos := func(quando string) {
		t.Helper()
		if v := gravado17(t, h, `SELECT email || '|' || celular FROM cotacao_fornecedores WHERE cotacao_id = $1`, cotacaoID); v != email17+"|"+celular17 {
			t.Fatalf("%s: os contatos da cotação mudaram para %q", quando, v)
		}
	}
	for _, par := range [][2]string{{"z•••@campos.nitrous.test", "(71) •••••-1234"}, {"", ""}} {
		corpo := map[string]any{"data": "2026-11-08", "itens": cotacao["itens"],
			"fornecedores": []map[string]any{{"fornecedor_id": forn, "email": par[0], "celular": par[1]}}}
		expect(t, c.do("PUT", "/v1/cotacoes/"+cotacaoID, corpo), 200)
		contatos("HTTP " + par[0])
		grava17(t, x.admin, ag, "atualizar_cotacao", map[string]any{"id": cotacaoID, "cotacao": corpo})
		contatos("MCP " + par[0])
	}

	// 5. trocar o cliente com o contato oculto não leva o endereço do cliente anterior
	expect(t, campos17(x.admin, "usuario", uid, map[string]string{"contato": "ocultar"}), 200)
	entregaDe := func(id string) string {
		return gravado17(t, h, `SELECT coalesce(endereco_entrega->>'logradouro', '') FROM pedidos WHERE id = $1`, id)
	}
	recebido := c.do("GET", "/v1/orcamentos/"+ped1, nil)
	expect(t, recebido, 200)
	expect(t, c.do("PUT", "/v1/orcamentos/"+ped1, pedido(outroID, recebido.M()["endereco_entrega"])), 200)
	if v := entregaDe(ped1); v != "Rua do Novo Cliente" {
		t.Fatalf("HTTP: o endereço de entrega ficou %q", v)
	}
	grava17(t, x.admin, ag, "atualizar_orcamento", map[string]any{"id": ped2, "campos": pedido(outroID, recebido.M()["endereco_entrega"])})
	if v := entregaDe(ped2); v != "Rua do Novo Cliente" {
		t.Fatalf("MCP: o endereço de entrega ficou %q", v)
	}
	// as gravações do agente passaram mesmo pela aprovação (senão o teste não prova nada sobre a execução aprovada)
	if n := gravado17(t, h, `SELECT count(*)::text FROM mcp_aprovacoes WHERE estado = 'aprovada'`); n == "0" {
		t.Fatal("nenhum pedido do agente passou por aprovação")
	}
	// PERM-17: o pedido novo de quem vê o contato mascarado leva o endereço gravado no cadastro (a tela devolve a máscara)
	r = c.do("POST", "/v1/orcamentos", pedido(outroID, map[string]any{"cep": "44•••-•••", "logradouro": "••••", "numero": "••••"}))
	expect(t, r, 201)
	if v := entregaDe(r.M()["id"].(string)); v != "Rua do Novo Cliente" {
		t.Fatalf("pedido novo: o endereço de entrega ficou %q", v)
	}
	// sem trocar o cliente, o endereço gravado continua
	ped3 := novoPedido()
	expect(t, c.do("PUT", "/v1/orcamentos/"+ped3, pedido(s.cliente, recebido.M()["endereco_entrega"])), 200)
	if v := entregaDe(ped3); v != rua17 {
		t.Fatalf("o endereço do mesmo cliente mudou: %q", v)
	}
}

// 4. A linha que falta no sujeito vale o que vier de outra camada: quem está fechado pelo padrão da empresa não abre para ninguém.
func TestAcessoPERM17RevisaoPoderPadraoDaEmpresa(t *testing.T) {
	x := novoP22(t, "Perm17 Padrao")
	gestor, _ := x.pessoa(t, "Gestor", []string{"config.grupos", "config.usuarios", "cadastros.clientes.ver", "vendas.vendas.ver"})
	_, outro := x.pessoa(t, "Outro", []string{"cadastros.clientes.ver"})
	grupo := x.grupo(t, "Vendedores", "papel", []string{"vendas.vendas.ver"}, nil)
	expect(t, campos17(x.admin, "empresa", "", map[string]string{"pessoal": "ocultar", "contato": "mascarar"}), 200)
	for _, alvo := range [][2]string{{"usuario", outro}, {"grupo", grupo}} {
		for _, modos := range []map[string]string{{"pessoal": "ver"}, {"pessoal": "mascarar"}, {"contato": "ver"}, {"contato": "revelar"}} {
			r := campos17(gestor, alvo[0], alvo[1], modos)
			expect(t, r, 403)
			if !strings.Contains(string(r.Body), "campo_acima_do_seu") {
				t.Fatalf("%v %v: %s", alvo, modos, r.Body)
			}
		}
		expect(t, campos17(gestor, alvo[0], alvo[1], map[string]string{"pessoal": "ocultar", "contato": "ocultar"}), 200)
	}
}

// 6 a 14: cada saída apontada pela revisão, com todas as classes ocultas.
func TestAcessoPERM17RevisaoVazamentos(t *testing.T) {
	s := montar17(t, "Perm17 Revisao Vaza")
	x, h := s.x, s.x.h
	v := montarVendas(t, x.admin)
	forma := formasPorTipo(t, x.admin)
	loteItem := produtoLote(t, x.admin, v.b, "Lote do protegido", "0", nil)
	expect(t, entradaLote(x.admin, loteItem, "5", "L17", diaEm(90)), 201)
	venda := func(cl *client, valor string) resp {
		return cl.do("POST", "/v1/vendas", map[string]any{"cliente_id": s.cliente, "data": br.Hoje(),
			"itens":    []map[string]any{{"item_id": loteItem, "quantidade": "1", "valor_unit": valor}},
			"parcelas": []map[string]any{{"vencimento": "2099-01-10", "valor": valor, "forma_id": forma["boleto"]}}})
	}
	r := venda(x.admin, "10.00")
	expect(t, r, 201)
	contas := contasDaOrigem(t, x.admin, "receber", "venda", r.M()["id"].(string))
	lote := lotesDe(t, x.admin, v.b.loja, loteItem)["L17"]["id"].(string)
	semEstoque := produtoLote(t, x.admin, v.b, "Em falta", "0", nil)
	expect(t, x.admin.do("POST", "/v1/lista-espera", map[string]any{"cliente_id": s.cliente, "item_id": semEstoque, "quantidade": "1"}), 201)
	// parecido (mesmo celular) e rede com limite compartilhado
	r = x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Protegido Dois", "celular": celular17})
	expect(t, r, 201)
	parecido := r.M()["id"].(string)
	filial := novoCliente(t, x.admin, "Filial da Rede", map[string]any{"matriz_id": s.cliente})

	todas := map[string]string{"custo": "ocultar", "comissao": "ocultar", "pessoal": "ocultar", "contato": "ocultar", "credito": "ocultar", "bancario": "ocultar", "funcionario": "ocultar"}
	expect(t, campos17(x.admin, "empresa", "", todas), 200)
	x.modo(t, tudoAtivo17)

	pega := func(caminho string) {
		t.Helper()
		r := x.admin.do("GET", caminho, nil)
		expect(t, r, 200)
		semMarcas17(t, caminho, r.Body)
	}
	for _, f := range []string{"csv", "xlsx"} { // 6
		pega("/v1/lotes-estoque/" + lote + "/rastreio/clientes?formato=" + f)
	}
	pega("/v1/pessoas/" + s.cliente + "/extrato/arquivo?formato=csv") // 7
	r = x.admin.do("POST", "/v1/pessoas/"+s.cliente+"/extrato/email", map[string]any{})
	expect(t, r, 200)
	semMarcas17(t, "envio do extrato", r.Body)
	pega("/v1/clientes/mesclar/comparar?destino_id=" + s.cliente + "&origem_id=" + parecido) // 8
	pega("/v1/clientes/duplicados")
	pega("/v1/clientes/" + filial) // 9
	ag, _ := novoAgente(t, h, x.admin, "Agente leitor")
	for nome, id := range map[string]string{"filial": filial, "matriz": s.cliente} {
		res := ag.chama("ver_cliente", map[string]any{"id": id})
		bs, _ := json.Marshal(res)
		if res.IsError {
			t.Fatalf("ver_cliente %s: %s", nome, textoMCP(res))
		}
		semMarcas17(t, "mcp ver_cliente "+nome, bs)
	}
	for _, texto := range []string{"cliente protegido", "o cliente protegido está devendo?"} { // 10
		r = x.admin.do("POST", "/v1/ia/pedido-vivo/comando", map[string]any{"texto": texto})
		expect(t, r, 200)
		semMarcas17(t, "comando "+texto, r.Body)
	}
	var catalogo []map[string]any // 11
	x.admin.do("GET", "/v1/relatorios", nil).JSON(&catalogo)
	comissoes := 0
	for _, rel := range catalogo {
		if id := rel["id"].(string); strings.Contains(id, "comiss") {
			comissoes++
			expect(t, x.admin.do("GET", "/v1/relatorios/"+id, nil), 403)
			expect(t, x.admin.do("GET", "/v1/relatorios/"+id+"/exportar?formato=csv", nil), 403)
		}
	}
	if comissoes == 0 {
		t.Fatal("nenhum relatório de comissões no catálogo")
	}
	pega("/v1/lista-espera") // 12
	for _, ct := range contas {
		pega("/v1/financeiro/cobranca/contas/" + ct["id"].(string))
	}
	pega("/v1/funcionarios/" + s.funcionario)

	// 13. parte do documento não acha a venda; ordenar por documento é recusado
	for _, q := range []string{"529982", "52998224725"} {
		r = x.admin.do("GET", "/v1/vendas?q="+q, nil)
		expect(t, r, 200)
		if n := r.M()["total"].(float64); n != 0 {
			t.Fatalf("a busca por %q achou %v venda(s) pelo documento", q, n)
		}
	}
	r = x.admin.do("GET", "/v1/vendas?q=Protegido", nil)
	if expect(t, r, 200); r.M()["total"].(float64) != 1 {
		t.Fatalf("a busca pelo nome continua: %s", r.Body)
	}
	expect(t, x.admin.do("GET", "/v1/clientes?sort=documento", nil), 422)

	// 14. a recusa por limite não conta os valores
	r = venda(x.admin, "99999.00")
	expect(t, r, 409)
	if strings.Contains(string(r.Body), "R$") {
		t.Fatalf("a mensagem de limite mostra valores: %s", r.Body)
	}
}

// O «Mostrar» tem teto por pessoa: depois dele, 429 sem o valor.
func TestAcessoPERM17RevisaoTetoDoMostrar(t *testing.T) {
	s := montar17(t, "Perm17 Teto")
	x := s.x
	c, uid := x.pessoa(t, "Curioso", []string{"cadastros.clientes.ver"})
	expect(t, campos17(x.admin, "usuario", uid, map[string]string{"contato": "revelar"}), 200)
	x.modo(t, tudoAtivo17)
	pede := func() resp {
		return c.do("POST", "/v1/acesso/revelar", map[string]any{"recurso": "cliente", "id": s.cliente, "campo": "celular"})
	}
	for i := range cadastros.RevelacoesPorMinuto {
		if r := pede(); r.Status != 200 {
			t.Fatalf("revelação %d: %d %s", i+1, r.Status, r.Body)
		}
	}
	r := pede()
	expect(t, r, 429)
	if strings.Contains(string(r.Body), celular17) {
		t.Fatalf("a recusa mostra o valor: %s", r.Body)
	}
}
