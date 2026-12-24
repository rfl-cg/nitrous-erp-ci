package app_test

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/rotas"
)

// TEST-31b (primeira metade): chamada, por uma chave de API de verdade, das ferramentas MCP de leitura que nenhum teste chamava.
// Cada uma é comparada com a rota HTTP do mesmo service (mesmos dados) e, com o id ou a lista de outra empresa, não pode mostrar
// o que é desta. Nada sai da máquina: bancos, canais e Mercado Pago são os falsos em memória.

// leituraMCP é o par de um cenário: a pessoa (HTTP), o agente dela e o agente de outra empresa.
type leituraMCP struct {
	c     *client
	ag    *agenteMCP
	outro *agenteMCP
	// vizinha é a pessoa da outra empresa (a dona do agente «outro»)
	vizinha *client
}

func parLeitura(t *testing.T, h *harness, c *client, nome string) leituraMCP {
	t.Helper()
	b, _ := h.empresa(nome + " Vizinha")
	ag, _ := novoAgente(t, h, c, "Agente "+nome)
	outro, _ := novoAgente(t, h, b, "Agente vizinho "+nome)
	return leituraMCP{c: c, ag: ag, outro: outro, vizinha: b}
}

// semVazios tira «$schema», nulos e listas vazias, para o MCP e o HTTP serem comparados pelo conteúdo.
func semVazios(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := map[string]any{}
		for k, val := range x {
			if k == "$schema" {
				continue
			}
			if n := semVazios(val); n != nil {
				m[k] = n
			}
		}
		if len(m) == 0 {
			return nil
		}
		return m
	case []any:
		if len(x) == 0 {
			return nil
		}
		l := make([]any, len(x))
		for i, val := range x {
			l[i] = semVazios(val)
		}
		return l
	}
	return v
}

// envelope desfaz o {itens|items|links: […]} com que o MCP (ou o HTTP) embrulha uma lista.
func envelope(v any) any {
	v = semVazios(v)
	if m, ok := v.(map[string]any); ok && len(m) == 1 {
		for _, k := range []string{"itens", "items", "links"} {
			if l, ok := m[k].([]any); ok {
				return l
			}
		}
	}
	return v
}

func comoJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// chamaLeitura chama a ferramenta, exige sucesso e que o resultado contenha `quer` (para a chamada não passar vazia).
func (p leituraMCP) chamaLeitura(t *testing.T, ferramenta string, args map[string]any, quer string) (any, bool) {
	t.Helper()
	res := p.ag.chama(ferramenta, args)
	if res.IsError {
		t.Errorf("%s: %s", ferramenta, textoMCP(res))
		return nil, false
	}
	if j := comoJSON(res.StructuredContent); !strings.Contains(j, quer) {
		t.Errorf("%s: o resultado deveria trazer %q: %s", ferramenta, quer, j)
	}
	return res.StructuredContent, true
}

// igual compara a ferramenta com a rota HTTP e confere que o agente de outra empresa não vê `quer`.
func (p leituraMCP) igual(t *testing.T, ferramenta string, args map[string]any, rota, quer string) {
	t.Helper()
	m, ok := p.chamaLeitura(t, ferramenta, args, quer)
	if ok {
		r := p.c.do("GET", rota, nil)
		var http any
		if r.Status != 200 {
			t.Errorf("%s: GET %s = %d %s", ferramenta, rota, r.Status, r.Body)
		} else if err := json.Unmarshal(r.Body, &http); err != nil {
			t.Errorf("%s: GET %s: %v", ferramenta, rota, err)
		} else if a, b := envelope(m), envelope(http); !reflect.DeepEqual(a, b) {
			t.Errorf("%s difere de GET %s:\nMCP  %s\nHTTP %s", ferramenta, rota, comoJSON(a), comoJSON(b))
		}
	}
	p.naoVaza(t, ferramenta, args, quer)
}

// naoVaza: a outra empresa recebe erro ou um resultado sem `quer`.
func (p leituraMCP) naoVaza(t *testing.T, ferramenta string, args map[string]any, quer string) {
	t.Helper()
	if quer == "" {
		return
	}
	if r := p.outro.chama(ferramenta, args); !r.IsError && strings.Contains(comoJSON(r.StructuredContent), quer) {
		t.Errorf("%s: a outra empresa viu %q: %s", ferramenta, quer, comoJSON(r.StructuredContent))
	}
}

func idCriado(t *testing.T, r resp, status int) string {
	t.Helper()
	expect(t, r, status)
	return r.M()["id"].(string)
}

func TestMCPLeituraDebitoFinanceiro(t *testing.T) {
	h := setup(t)
	x := novoChequeCen(t, h, "Leitura Cheques")
	p := parLeitura(t, h, x.c, "Leitura Cheques")

	lanc := x.parcela(t, "400,00")
	cheque := x.criar(t, lanc, nil)
	p.igual(t, "ver_cheque", map[string]any{"id": cheque}, "/v1/financeiro/cheques/"+cheque, "Mercado Silva")
	p.igual(t, "carteira_cheques", map[string]any{}, "/v1/financeiro/cheques/carteira", "400.00")

	forn := fornecedor(t, x.c, "04221987000125", "Fornecedor Adiantado")
	ad := adiantar(t, x.c, x.fin, forn, "150,00")["id"].(string)
	p.igual(t, "ver_adiantamento_fornecedor", map[string]any{"id": ad}, "/v1/financeiro/adiantamentos/"+ad, ad)
	p.igual(t, "saldo_adiantamentos_fornecedor", map[string]any{"fornecedor_id": forn}, "/v1/financeiro/adiantamentos/saldo?fornecedor_id="+forn, "150.00")
	cli := idCriado(t, x.c.do("POST", "/v1/clientes", clientePJ("42407426000104", "Cliente Com Credito")), 201)
	idCriado(t, x.c.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": cli, "valor": "75.00", "data": "2020-05-01", "conta_bancaria_id": x.fin.conta, "forma_pagamento_id": x.fin.din}), 201)
	p.igual(t, "saldo_credito_cliente", map[string]any{"cliente_id": cli}, "/v1/financeiro/clientes/"+cli+"/credito/saldo", "75.00")
	// verificar_orcamento_despesas: com o orçamento de novembro estourado há um aviso; a chave nunca pode abrir exceção
	// (pode_excecao é de quem pergunta: a pessoa dona pode, a chave não)
	salvarOrcamento(t, x.c, map[string]any{"ano": 2026, "categoria_id": x.fin.despesa, "acao": "avisar", "meses_centavos": meses12(500)}, 200)
	args := map[string]any{"categoria_id": x.fin.despesa, "competencia": "2026-11", "valor": "10.00"}
	if m, ok := p.chamaLeitura(t, "verificar_orcamento_despesas", args, x.fin.despesa); ok {
		r := x.c.do("GET", "/v1/financeiro/orcamento-despesas/verificar?categoria_id="+x.fin.despesa+"&competencia=2026-11&valor=10.00", nil)
		expect(t, r, 200)
		mcpOut, http := m.(map[string]any), r.M()
		if mcpOut["pode_excecao"] != false || http["pode_excecao"] != true {
			t.Errorf("pode_excecao: a chave não pode, a dona pode: %v / %v", mcpOut["pode_excecao"], http["pode_excecao"])
		}
		delete(mcpOut, "pode_excecao")
		delete(http, "pode_excecao")
		if a, b := semVazios(mcpOut), semVazios(any(http)); !reflect.DeepEqual(a, b) {
			t.Errorf("verificar_orcamento_despesas difere: %s / %s", comoJSON(a), comoJSON(b))
		}
	}
	p.naoVaza(t, "verificar_orcamento_despesas", args, "Aluguel")
}

func TestMCPLeituraDebitoBoletos(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Leitura Boletos")
	p := parLeitura(t, h, e.c, "Leitura Boletos")
	p.igual(t, "ver_config_boleto", map[string]any{"forma_pagamento_id": e.forma}, "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", "1234567")

	ids := e.receber(t, nil)
	e.gerar(t, ids...)
	bol := e.boletos(t, "")[0]
	rem := e.remessa(t, bol["id"].(string))["id"].(string)
	p.igual(t, "ver_remessa_boleto", map[string]any{"id": rem}, "/v1/financeiro/boletos/remessas/"+rem, rem)

	ret := idCriado(t, e.importar(t, "retorno.ret", retornoBB(1, []map[string]any{{"nosso": bol["nosso_numero"], "venc": "10122026", "valor": "500.00", "pago": "500.00"}})), 201)
	p.igual(t, "ver_retorno_boleto", map[string]any{"id": ret}, "/v1/financeiro/boletos/retornos/"+ret, ret)
}

func TestMCPLeituraDebitoPixEMercadoPago(t *testing.T) {
	t.Run("pix", func(t *testing.T) {
		h := setupInter(t)
		e := montarInter(t, h, "Leitura Pix")
		p := parLeitura(t, h, e.c, "Leitura Pix")
		lanc := e.receber(t, nil)[0]
		pix := idCriado(t, e.c.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": lanc}), 201)
		p.igual(t, "listar_pix_banco_api", map[string]any{"id": lanc}, "/v1/financeiro/lancamentos/"+lanc+"/pix-api", pix)
		tr := idCriado(t, e.c.do("POST", "/v1/fiscal/transacoes-pagamento", map[string]any{"banco_api_pix_id": pix, "cnpj_receb": cnpjRecebedorVinculo}), 201)
		p.igual(t, "listar_transacoes_pagamento", map[string]any{}, "/v1/fiscal/transacoes-pagamento", tr)
	})
	t.Run("mercado pago", func(t *testing.T) {
		e := montarMP(t, "Leitura Mercado Pago")
		p := parLeitura(t, e.h, e.c, "Leitura Mercado Pago")
		lanc := e.receber(t, nil)[0]
		link := e.criarLink(t, lanc)["id"].(string)
		p.igual(t, "listar_links_pagamento", map[string]any{"lancamento_id": lanc}, "/v1/financeiro/lancamentos/"+lanc+"/mercado-pago", link)
		p.igual(t, "estado_mercado_pago", map[string]any{}, "/v1/financeiro/mercado-pago", e.b.conta)
	})
}

func TestMCPLeituraDebitoMarketing(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Leitura Marketing")
	p := parLeitura(t, h, c, "Leitura Marketing")
	cli := clienteMarketing(t, c, "leitura.mcp@nitrous.test")
	expect(t, c.do("PUT", "/v1/clientes/"+cli+"/consentimento-email", map[string]any{"ativo": true, "origem": "balcao"}), 200)
	etiqueta := idCriado(t, c.do("POST", "/v1/clientes/etiquetas", map[string]any{"nome": "Etiqueta Leitura"}), 200)
	expect(t, c.do("PUT", "/v1/clientes/"+cli+"/etiquetas", map[string]any{"etiquetas": []string{etiqueta}}), 200)
	expect(t, c.do("POST", "/v1/marketing/bloqueios", map[string]any{"emails": []string{"bloqueio.mcp@nitrous.test"}}), 204)
	expect(t, c.do("POST", "/v1/marketing/publicos", map[string]any{"nome": "Público Leitura", "combinar": "e", "condicoes": []any{}}), 200)
	promo := idCriado(t, c.do("POST", "/v1/marketing/campanhas", map[string]any{"nome": "Promoção Leitura", "combinar": "e", "condicoes": []any{}, "blocos": []any{}}), 200)
	roi := campanhaROI(t, c, "Campanha Leitura", "2026-11-29", promo)

	p.igual(t, "listar_etiquetas_clientes", map[string]any{}, "/v1/clientes/etiquetas", "Etiqueta Leitura")
	p.igual(t, "ver_etiquetas_cliente", map[string]any{"id": cli}, "/v1/clientes/"+cli+"/etiquetas", "Etiqueta Leitura")
	p.igual(t, "ver_consentimento_email", map[string]any{"id": cli}, "/v1/clientes/"+cli+"/consentimento-email", "balcao")
	p.igual(t, "listar_bloqueios_promocoes", map[string]any{}, "/v1/marketing/bloqueios", "bloqueio.mcp@nitrous.test")
	p.naoVaza(t, "listar_bloqueios_promocoes", map[string]any{}, "bloqueio.mcp@nitrous.test")
	p.igual(t, "listar_publicos_promocao", map[string]any{}, "/v1/marketing/publicos", "Público Leitura")
	p.igual(t, "listar_campanhas_marketing", map[string]any{}, "/v1/marketing/campanhas-roi", "Campanha Leitura")
	p.igual(t, "selecionar_campanha_marketing", map[string]any{}, "/v1/marketing/campanhas-roi/opcoes", "Campanha Leitura")
	p.igual(t, "ver_campanha_marketing", map[string]any{"id": roi}, "/v1/marketing/campanhas-roi/"+roi, "Campanha Leitura")
	p.igual(t, "relatorio_promocao", map[string]any{"id": promo}, "/v1/marketing/campanhas/"+promo+"/relatorio", "funil")
	p.igual(t, "previsao_promocao_email", map[string]any{"id": promo}, "/v1/marketing/campanhas/"+promo+"/previsao", "")

	// contar_publico_da_promocao: a rota é POST; o cliente com consentimento entra na conta
	if m, ok := p.chamaLeitura(t, "contar_publico_da_promocao", map[string]any{"id": promo}, "leitura.mcp@nitrous.test"); ok {
		r := c.do("POST", "/v1/marketing/campanhas/"+promo+"/publico/contar", nil)
		expect(t, r, 200)
		if a, b := semVazios(m), semVazios(any(r.M())); !reflect.DeepEqual(a, b) {
			t.Errorf("contar_publico_da_promocao difere: %s / %s", comoJSON(a), comoJSON(b))
		}
	}
	p.naoVaza(t, "contar_publico_da_promocao", map[string]any{"id": promo}, "leitura.mcp@nitrous.test")
}

func TestMCPLeituraDebitoCompras(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Leitura Compras")
	p := parLeitura(t, h, x.c, "Leitura Compras")
	compra := x.comprar(t, x.confirm)
	expect(t, x.devolver(compra, "2"), 201)
	p.igual(t, "listar_devolucoes_compra", map[string]any{"id": compra}, "/v1/compras-produtos/"+compra+"/devolucoes", `"id"`)
	p.igual(t, "ver_previsao_compra", map[string]any{"id": compra}, "/v1/compras-produtos/"+compra+"/previsao", compra)
	cot := novaCotacao(t, x.c, x.b, "cotacao.mcp@nitrous.test")
	p.igual(t, "ver_cotacao", map[string]any{"id": cot}, "/v1/cotacoes/"+cot, "cotacao.mcp@nitrous.test")
	p.igual(t, "listar_cotacoes", map[string]any{}, "/v1/cotacoes", cot)
}

func TestMCPLeituraDebitoVendas(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Leitura Vendas")
	p := parLeitura(t, h, k.c, "Leitura Vendas")
	venda := k.venda(t)
	carga, _ := k.saiComVenda(t, venda)
	p.igual(t, "obter_entrega", map[string]any{"id": carga}, "/v1/entregas/"+carga, venda)
	p.igual(t, "visto_venda", map[string]any{"id": venda}, "/v1/vendas/"+venda+"/visto", "")

	vendaDev := k.venda(t)
	dev := idCriado(t, k.c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": vendaDev, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	p.igual(t, "ver_devolucao", map[string]any{"id": dev}, "/v1/devolucoes/"+dev, vendaDev)
	p.igual(t, "devolucoes_da_venda", map[string]any{"id": vendaDev}, "/v1/vendas/"+vendaDev+"/devolucoes", dev)

	p.igual(t, "listar_formas_pagamento", map[string]any{}, "/v1/formas-pagamento", k.x.formaDinheiro)
	// historico_valores_servico: a chave não vê custos (relatorios.custos.ver fica fora do mcp:read); os preços são os mesmos
	hist := map[string]any{"id": k.x.servico}
	if m, ok := p.chamaLeitura(t, "historico_valores_servico", hist, k.x.servico); ok {
		r := k.c.do("GET", "/v1/servicos/"+k.x.servico+"/historico-valores", nil)
		expect(t, r, 200)
		out := m.(map[string]any)
		if out["pode_ver_custo"] != false || len(mapasDe(out, "custos")) != 0 {
			t.Errorf("historico_valores_servico não devia mostrar custo à chave: %s", comoJSON(out))
		}
		if a, b := semVazios(out["precos"]), semVazios(r.M()["precos"]); !reflect.DeepEqual(a, b) {
			t.Errorf("historico_valores_servico difere nos preços: %s / %s", comoJSON(a), comoJSON(b))
		}
	}
	p.naoVaza(t, "historico_valores_servico", hist, k.x.servico)

	// obter_regras_venda_funcionario: cadastros.funcionarios.ver fica fora dos escopos da chave, que é sempre recusada
	// (a pessoa dona lê a mesma coisa pela rota)
	expect(t, k.c.do("GET", "/v1/funcionarios/"+k.diegoFunc+"/regras-venda", nil), 200)
	if r := p.ag.chama("obter_regras_venda_funcionario", map[string]any{"id": k.diegoFunc}); !r.IsError || !strings.Contains(textoMCP(r), "permissão") {
		t.Errorf("obter_regras_venda_funcionario por chave devia recusar por permissão: %s", textoMCP(r))
	}
}

func TestMCPLeituraDebitoCanais(t *testing.T) {
	h := setup(t)
	x := novoCenarioML(t, h, "Leitura Canais")
	p := parLeitura(t, h, x.c, "Leitura Canais")
	contaID := x.conectar(t, "1001")
	conta := contaID.String()
	limparJobs(t, h)
	x.semearAnuncioML("MLB1", "Camiseta leitura")
	q := x.mundo.AdicionarPergunta(conector.Pergunta{AnuncioExtID: "MLB1", Texto: "Tem no tamanho G leitura?", CompradorExtID: "5550001"})
	aviso, _ := x.mundo.Aviso("1001", "questions", q.ExtID, "q-1")
	x.aviso(t, aviso)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO mkt_pedidos (tenant_id, conta_id, ext_pedido_id, ext_pack_id, comprador_apelido, status_canal, criado_canal_em) VALUES ($1, $2, '2000001', '2000009', 'COMPRADOR.TESTE', 'pago', now())`, x.tenant, contaID); err != nil {
		t.Fatal(err)
	}
	msg := x.mundo.AdicionarMensagem("2000009", "m1", "5550001", "1001", "Quando chega a leitura?")
	aviso, _ = x.mundo.Aviso("1001", "messages", msg, "msg-1")
	x.aviso(t, aviso)
	rodadasCanais(t, h, 4)
	expect(t, x.c.do("POST", "/v1/canais/respostas-rapidas", map[string]any{"titulo": "Pronta leitura", "texto": "Temos pronta entrega."}), 201)

	p.igual(t, "listar_perguntas_canais", map[string]any{}, "/v1/canais/perguntas", "tamanho G leitura")
	p.igual(t, "listar_conversas_canais", map[string]any{}, "/v1/canais/mensagens", "COMPRADOR.TESTE")
	p.igual(t, "ver_conversa_canal", map[string]any{"conta_id": conta, "pacote": "2000009"}, "/v1/canais/mensagens/"+conta+"/2000009", "Quando chega a leitura?")
	p.igual(t, "listar_respostas_rapidas_canais", map[string]any{}, "/v1/canais/respostas-rapidas", "Pronta leitura")
}

func TestMCPLeituraDebitoDiversos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Leitura Diversos")
	p := parLeitura(t, h, c, "Leitura Diversos")
	x := montarMsg(t, h, "Leitura Conversa", 100)
	px := parLeitura(t, h, x.c, "Leitura Conversa")

	// ver_conversa (WhatsApp): conversa preparada direto no banco, no canal da própria empresa
	conversa := uuid.New()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO msg_conversas (id, tenant_id, canal_id, contato) SELECT $1, tenant_id, id, '5575999990077' FROM msg_canais WHERE tenant_id = $2 LIMIT 1`, conversa, x.tenant); err != nil {
		t.Fatal(err)
	}
	px.igual(t, "ver_conversa", map[string]any{"id": conversa.String()}, "/v1/conversas/"+conversa.String(), "5575999990077")

	emp := idCriado(t, c.do("POST", "/v1/precos-concorrentes/empresas", map[string]any{"nome": "Concorrente Leitura"}), 201)
	p.igual(t, "listar_concorrentes", map[string]any{}, "/v1/precos-concorrentes/empresas", emp)
	expect(t, c.do("POST", "/v1/catalogos", map[string]any{"nome": "Catálogo Leitura", "filtros": map[string]any{}}), 201)
	p.igual(t, "listar_catalogos", map[string]any{}, "/v1/catalogos", "Catálogo Leitura")
	inter := novoIntermediador(t, c, "Intermediador Leitura", cnpjIntermediador, "VEND-1")["id"].(string)
	p.igual(t, "listar_intermediadores", map[string]any{}, "/v1/fiscal/intermediadores", inter)
	p.igual(t, "listar_gatilhos_automacao", map[string]any{}, "/v1/automacao/gatilhos", "")
	p.igual(t, "estado_telegram", map[string]any{}, "/v1/telegram/empresa", "")
	p.igual(t, "status_integracao_google", map[string]any{}, "/v1/google", "")
}

// igualPOST compara a ferramenta de leitura com a rota que o HTTP publica como POST (consulta sem gravação).
func (p leituraMCP) igualPOST(t *testing.T, ferramenta string, args map[string]any, rota string, corpo any, quer string) {
	t.Helper()
	if m, ok := p.chamaLeitura(t, ferramenta, args, quer); ok {
		r := p.c.do("POST", rota, corpo)
		var http any
		if r.Status != 200 {
			t.Errorf("%s: POST %s = %d %s", ferramenta, rota, r.Status, r.Body)
		} else if err := json.Unmarshal(r.Body, &http); err != nil {
			t.Errorf("%s: POST %s: %v", ferramenta, rota, err)
		} else if a, b := envelope(m), envelope(http); !reflect.DeepEqual(a, b) {
			t.Errorf("%s difere de POST %s:\nMCP  %s\nHTTP %s", ferramenta, rota, comoJSON(a), comoJSON(b))
		}
	}
	p.naoVaza(t, ferramenta, args, quer)
}

func TestMCPLeituraDebitoNotas(t *testing.T) {
	t.Run("diagnóstico dos locais", func(t *testing.T) {
		h, c, x := cenarioEmissao(t, "Leitura Locais", nil, true)
		p := parLeitura(t, h, c, "Leitura Locais")
		corpo := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
		l := maps.Clone(localArmazem())
		l["uf"], l["cidade"], l["codigo_municipio"], l["ie"] = "BA", "Salvador", "2927408", "555"
		corpo["retirada"] = l
		id := idCriado(t, c.do("POST", "/v1/fiscal/nfe", corpo), 201)
		p.igualPOST(t, "diagnosticar_locais_nfe", map[string]any{"id": id}, "/v1/fiscal/nfe/"+id+"/diagnostico-locais", nil, "retirada")
	})
	t.Run("contingências", func(t *testing.T) {
		h, c, x := cenarioEmissao(t, "Leitura Contingencia", nil, true)
		p := parLeitura(t, h, c, "Leitura Contingencia")
		_, in := preparaNFCeBahia(t, c, x, "SIMULAR INDISPONIBILIDADE")
		expect(t, vendaNFCe(t, h, c, x, in), 201)
		p.igual(t, "listar_contingencias_nfce", map[string]any{}, "/v1/fiscal/nfce/contingencias", `"total":1`)
	})
	t.Run("homologação", func(t *testing.T) {
		h, c, _ := prepararHomologacao(t, "Leitura Homologacao", 1)
		p := parLeitura(t, h, c, "Leitura Homologacao")
		expect(t, c.do("POST", "/v1/fiscal/homologacao", nil), 200)
		p.igual(t, "ver_homologacao", map[string]any{}, "/v1/fiscal/homologacao", "concluido")
	})
}

func TestMCPLeituraDebitoRotas(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Leitura Rotas")
	p := parLeitura(t, h, c.x.admin, "Leitura Rotas")
	for i, cli := range c.clientes {
		c.ancora(t, cli, rotas.Ponto{Lat: -12.97 - float64(i)*0.01, Lng: -38.50})
	}
	p.igualPOST(t, "sugerir_ordem_rota_visita", map[string]any{"cliente_ids": c.clientes}, "/v1/rotas-visita/sugerir-ordem",
		map[string]any{"cliente_ids": c.clientes}, c.clientes[0])

	// ver_minha_rota é do dono da chave: o vendedor cria a própria; o retorno sai sem telefone, endereço e coordenadas
	c.montar(t, diaRelogio(0), c.clientes...)
	vend, vendID := funcionarioComAcesso(t, h, c.x.admin, "Vendedor Chave", []string{"rotas.visitar", "cadastros.clientes.ver", "config.chaves_api"}, []string{c.x.lojaA})
	cliente := idCriado(t, c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da Chave", "vendedor_id": vendID,
		"enderecos": []map[string]any{{"principal": true, "logradouro": "Rua Sigilosa", "numero": "7", "bairro": "Centro", "cidade": "Salvador", "uf": "BA"}}}), 201)
	expect(t, c.ger.do("POST", "/v1/rotas-visita", map[string]any{"vendedor_id": vendID, "data": diaRelogio(0), "paradas": []map[string]any{{"cliente_id": cliente}}}), 201)
	ag, _ := novoAgente(t, h, vend, "Agente do vendedor")
	pv := leituraMCP{c: vend, ag: ag, outro: p.outro}
	if m, ok := pv.chamaLeitura(t, "ver_minha_rota", map[string]any{}, cliente); ok && strings.Contains(comoJSON(m), "Rua Sigilosa") {
		t.Errorf("ver_minha_rota não devia trazer o endereço: %s", comoJSON(m))
	}
	pv.naoVaza(t, "ver_minha_rota", map[string]any{}, cliente)
}

func TestMCPLeituraDebitoConsentimentoWhatsApp(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.JWTSecret, c.AppURL = segredoMarketingTeste, "https://erp.nitrous.test" })
	c, _ := h.empresa("Leitura WhatsApp")
	p := parLeitura(t, h, c, "Leitura WhatsApp")
	cli := idCriado(t, c.do("POST", "/v1/clientes", map[string]any{"nome": "Cliente Consentimento", "tipo_pessoa": "PF", "email": "consentimento.mcp@nitrous.test", "celular": "75999990088"}), 201)
	p.chamaLeitura(t, "preparar_pedido_consentimento_whatsapp", map[string]any{"id": cli}, "wa.me/5575999990088")
	p.naoVaza(t, "preparar_pedido_consentimento_whatsapp", map[string]any{"id": cli}, "5575999990088")
}

func TestMCPLeituraDebitoContador(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Leitura Contador")
	x := montarFiscal(t, c)
	tenant := ctTenant(t, h, "Leitura Contador")
	ym := mesContribCT
	semearSPED(t, h, tenant, x.b.loja, ym, "10063021")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador Leitura", emailContador("mcpleitura"), todosEscopos), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)
	b, _ := h.empresa("Leitura Contador B")
	ctB, _, _ := aceitarConvite(t, h, ctConvite(t, h, b, "Contador Leitura B", emailContador("mcpleiturab"), todosEscopos), senhaContador, true)
	p := leituraMCP{c: ce, ag: sessaoContador(t, h, ce), outro: sessaoContador(t, h, abrirEmpresa(t, ctB, ctTenant(t, h, "Leitura Contador B")))}

	p.igual(t, "contador_conferencia_pis_cofins", map[string]any{"competencia": ym}, "/v1/contador/conferencia/contrib?competencia="+ym, "")
	p.igual(t, "contador_conferencia_cfop", map[string]any{"competencia": ym, "loja_id": x.b.loja},
		"/v1/contador/conferencia/cfop?competencia="+ym+"&loja_id="+x.b.loja, "5102")
}
