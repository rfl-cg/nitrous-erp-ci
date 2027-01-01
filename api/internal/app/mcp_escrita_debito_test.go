package app_test

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/db/dbtest"
)

// TEST-31b (segunda metade): as 22 ferramentas MCP de escrita que nenhum teste chamava. Cada uma é recusada sem o escopo de
// escrita e sem a permissão, espera a aprovação de uma pessoa (nada muda antes), faz o efeito uma única vez depois dela, deixa a
// auditoria que a rota HTTP deixa e não alcança o que é de outra empresa. O efeito é lido pela rota HTTP. Só há falsos em memória.

// TEST-31c: cada caso roda com a classe em «pedir» (espera uma pessoa) e em «liberar» (executa na hora), cada modo numa empresa
// nova, e as ferramentas com campos opcionais recebem os campos preenchidos, inclusive a versão vencida (que é recusada).

// nosDoisModos roda o caso nos dois modos das regras de agente.
func nosDoisModos(t *testing.T, caso func(*testing.T, string)) {
	t.Helper()
	for _, modo := range []string{"pedir", "liberar"} {
		t.Run(modo, func(t *testing.T) { caso(t, modo) })
	}
}

// escritaMCPPar é o par de leitura mais os dois acessos que não podem escrever.
type escritaMCPPar struct {
	leituraMCP
	h         *harness
	soLeitura *agenteMCP // chave só com mcp:read
	semAcesso *agenteMCP // chave de escrita de uma pessoa sem permissão nenhuma além de criar chaves
	empresa   uuid.UUID
	modo      string
}

func parEscrita(t *testing.T, h *harness, c *client, nome, modo string) escritaMCPPar {
	t.Helper()
	p := escritaMCPPar{leituraMCP: parLeitura(t, h, c, nome), h: h, modo: modo}
	for _, cl := range []*client{c, p.vizinha} {
		regrasMCP(t, cl, true, map[string]string{"estoque": modo, "sistema": modo, "fiscal": modo, "fiscal_consulta": modo, "cadastros": modo, "financeiro": modo})
	}
	p.soLeitura, _ = novoAgente(t, h, c, "Agente só leitura "+nome, "mcp:read")
	sem, _ := usuarioNoGrupo(t, h, c, "Sem permissão "+nome, []string{"config.chaves_api"})
	p.semAcesso, _ = novoAgente(t, h, sem, "Agente sem permissão "+nome)
	eu := c.do("GET", "/v1/auth/me", nil)
	expect(t, eu, 200)
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT tenant_id FROM lojas WHERE id = $1`, eu.M()["loja_atual"].(map[string]any)["id"]).Scan(&p.empresa); err != nil {
		t.Fatal(err)
	}
	return p
}

// casoEscrita é uma ferramenta de escrita: os argumentos, a leitura do estado e o que tem de mudar.
type casoEscrita struct {
	ferramenta string
	args       map[string]any
	estado     func() string
	confere    func(antes, depois string) bool
	doOutro    bool      // os argumentos levam id desta empresa: a outra tem de ser recusada
	auditoria  [2]string // entidade e ação que a rota HTTP grava; vazio = a rota não audita
}

// horaDaLeitura são os campos que mudam a cada leitura, sem nada ter sido gravado.
var horaDaLeitura = regexp.MustCompile(`"(calculado_em|hora)":"[^"]*",?`)

func semHoraDaLeitura(s string) string { return horaDaLeitura.ReplaceAllString(s, "") }

// lerDe devolve o corpo da rota: é o estado que o caso compara.
func lerDe(t *testing.T, c *client, rota string) func() string {
	return func() string {
		t.Helper()
		r := c.do("GET", rota, nil)
		expect(t, r, 200)
		return semHoraDaLeitura(string(r.Body))
	}
}

func apareceu(s string) func(string, string) bool {
	return func(antes, depois string) bool { return !strings.Contains(antes, s) && strings.Contains(depois, s) }
}

func sumiu(s string) func(string, string) bool {
	return func(antes, depois string) bool { return strings.Contains(antes, s) && !strings.Contains(depois, s) }
}

func (p escritaMCPPar) auditados(t *testing.T, a [2]string) int {
	t.Helper()
	return contaSQL(t, p.h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = $2 AND acao = $3`, p.empresa, a[0], a[1])
}

// executa chama a ferramenta até o fim: em «pedir», `quem` aprova o pedido; em «liberar», ela roda na hora, sem pedido.
func (p escritaMCPPar) executa(t *testing.T, quem *client, ag *agenteMCP, ferramenta string, args map[string]any) (map[string]any, string) {
	t.Helper()
	if p.modo == "pedir" {
		return aprovada(t, quem, ag, ferramenta, args)
	}
	res := ag.chama(ferramenta, args)
	if res.IsError {
		return nil, textoMCP(res)
	}
	m, _ := res.StructuredContent.(map[string]any)
	if m["aguardando_aprovacao"] == true {
		t.Fatalf("%s: com a classe em «liberar» não deveria abrir pedido: %v", ferramenta, m)
	}
	return m, ""
}

// recusa confere que a chamada falha pelo motivo dito e não muda nada.
func (p escritaMCPPar) recusa(t *testing.T, ferramenta string, args map[string]any, estado func() string, motivo string) {
	t.Helper()
	antes := estado()
	if _, e := p.executa(t, p.c, p.ag, ferramenta, args); !strings.Contains(e, motivo) {
		t.Errorf("%s: esperava recusa com %q, veio %q", ferramenta, motivo, e)
	}
	if agora := estado(); agora != antes {
		t.Errorf("%s: a chamada recusada mudou o estado:\n%s\n%s", ferramenta, antes, agora)
	}
}

// escreve roda o caso inteiro e devolve o resultado da escrita.
func (p escritaMCPPar) escreve(t *testing.T, k casoEscrita) map[string]any {
	t.Helper()
	antes := k.estado()
	inalterado := func(quando string) {
		t.Helper()
		if agora := k.estado(); agora != antes {
			t.Fatalf("%s: %s mudou o estado:\n%s\n%s", k.ferramenta, quando, antes, agora)
		}
	}
	for quem, ag := range map[string]*agenteMCP{"a chave só de leitura": p.soLeitura, "a pessoa sem permissão": p.semAcesso} {
		if _, e := p.executa(t, p.c, ag, k.ferramenta, k.args); e == "" {
			t.Errorf("%s: %s devia ser recusada", k.ferramenta, quem)
		}
		inalterado(quem)
	}

	n := 0
	if k.auditoria[0] != "" {
		n = p.auditados(t, k.auditoria)
	}
	var res map[string]any
	var rota string
	if p.modo == "pedir" {
		pedido := pendenteDe(t, p.ag.chama(k.ferramenta, k.args))
		if de := pendenteDe(t, p.ag.chama(k.ferramenta, k.args)); de != pedido {
			t.Errorf("%s: o pedido repetido devia devolver o pendente: %s %s", k.ferramenta, pedido, de)
		}
		inalterado("o pedido sem aprovação")

		rota = "/v1/aprovacoes-mcp/" + pedido + "/aprovar"
		r := p.c.do("POST", rota, map[string]any{})
		if r.Status != 200 || r.M()["estado"] != "aprovada" {
			t.Fatalf("%s: aprovação: %d %s", k.ferramenta, r.Status, r.Body)
		}
		res, _ = r.M()["resultado"].(map[string]any)
	} else {
		var e string
		if res, e = p.executa(t, p.c, p.ag, k.ferramenta, k.args); e != "" {
			t.Fatalf("%s: %s", k.ferramenta, e)
		}
	}
	depois := k.estado()
	if !k.confere(antes, depois) {
		t.Errorf("%s: o efeito não apareceu:\nantes  %s\ndepois %s", k.ferramenta, antes, depois)
	}
	antes = depois
	if rota != "" {
		if de := p.c.do("POST", rota, map[string]any{}); de.Status == 200 {
			t.Errorf("%s: o pedido aprovado não pode rodar de novo: %s", k.ferramenta, de.Body)
		}
		inalterado("aprovar outra vez")
	}
	if k.auditoria[0] != "" {
		if d := p.auditados(t, k.auditoria) - n; d != 1 {
			t.Errorf("%s: esperava 1 registro %v na auditoria, vieram %d", k.ferramenta, k.auditoria, d)
		}
	}

	if _, e := p.executa(t, p.vizinha, p.outro, k.ferramenta, k.args); k.doOutro && e == "" {
		t.Errorf("%s: a outra empresa devia ser recusada", k.ferramenta)
	}
	inalterado("a outra empresa")
	return res
}

func TestMCPEscritaDebitoEstoque(t *testing.T) {
	nosDoisModos(t, func(t *testing.T, modo string) {
		h := setup(t)
		x := montarCiclica(t, h, "Escrita Estoque")
		p := parEscrita(t, h, x.c, "Escrita Estoque", modo)

		expect(t, x.c.do("PUT", "/v1/contagens/ciclica/config", map[string]any{"ligado": true, "freq_a_dias": 30, "freq_b_dias": 90, "freq_c_dias": 180, "divergencia_dias": 14, "tamanho_rodada": 30}), 200)
		sug := x.sugestao(t)["itens"].([]any)
		if len(sug) == 0 {
			t.Fatal("a rodada devia sugerir o produto nunca contado")
		}
		res := p.escreve(t, casoEscrita{ferramenta: "aceitar_contagem_ciclica", args: map[string]any{"item_ids": []string{x.arroz}},
			estado: lerDe(t, x.c, "/v1/contagens"), confere: func(a, d string) bool { return a != d && strings.Contains(d, `"aberta"`) },
			doOutro: true, auditoria: [2]string{"contagem_estoque", "ciclica_aceita"}})
		contagemID, _ := res["id"].(string)
		if contagemID == "" {
			t.Fatalf("aceitar_contagem_ciclica: sem id no resultado: %v", res)
		}
		expect(t, x.ler(t, x.contador, contagemID, x.arroz, "3", nil), 201)
		detalhe := lerDe(t, x.c, "/v1/contagens/"+contagemID)
		p.escreve(t, casoEscrita{ferramenta: "pedir_recontagem", args: map[string]any{"contagem_id": contagemID, "item_ids": []string{x.arroz}},
			estado: detalhe, confere: apareceu(`"recontagem":true`), doOutro: true, auditoria: [2]string{"contagem_estoque", "recontagem"}})
		p.escreve(t, casoEscrita{ferramenta: "cancelar_contagem", args: map[string]any{"contagem_id": contagemID},
			estado: detalhe, confere: apareceu(`"cancelada"`), doOutro: true, auditoria: [2]string{"contagem_estoque", "cancelada"}})

		iogurte := produtoLote(t, x.c, x.b, "Iogurte escrita", "0", nil)
		expect(t, entradaLote(x.c, iogurte, "1", "Q1", diaEm(30)), 201)
		lote := lotesDe(t, x.c, x.b.loja, iogurte)["Q1"]["id"].(string)
		datas := map[string]any{"id": lote, "fabricacao": diaEm(-10), "validade": diaEm(70), "versao": lotesDe(t, x.c, x.b.loja, iogurte)["Q1"]["atualizado_em"]}
		estadoLote := lerDe(t, x.c, "/v1/lotes-estoque?loja_id="+x.b.loja+"&item_id="+iogurte)
		p.escreve(t, casoEscrita{ferramenta: "atualizar_lote", args: datas, estado: estadoLote,
			confere: func(a, d string) bool { return apareceu(diaEm(70))(a, d) && apareceu(diaEm(-10))(a, d) },
			doOutro: true, auditoria: [2]string{"lote", "editado"}})
		p.recusa(t, "atualizar_lote", map[string]any{"id": lote, "validade": diaEm(80), "versao": datas["versao"]}, estadoLote, "mudou")

		expect(t, x.c.do("POST", "/v1/produtos/"+x.arroz+"/embalagens", emb("Fardo escrita", "FD", "12", "", nil)), 201)
		embalagens := lerDe(t, x.c, "/v1/produtos/"+x.arroz+"/embalagens")
		var lista struct {
			Itens []struct {
				ID, Nome string
			} `json:"embalagens"`
		}
		if err := json.Unmarshal([]byte(embalagens()), &lista); err != nil || len(lista.Itens) != 1 {
			t.Fatalf("embalagens: %v %s", err, embalagens())
		}
		p.escreve(t, casoEscrita{ferramenta: "excluir_embalagem_produto", args: map[string]any{"produto_id": x.arroz, "embalagem_id": lista.Itens[0].ID},
			estado: embalagens, confere: sumiu("Fardo escrita"), doOutro: true, auditoria: [2]string{"produto", "embalagem_removida"}})

		tag := idCriado(t, x.c.do("POST", "/v1/produtos/tags", map[string]any{"nome": "Tag escrita"}), 201)
		p.escreve(t, casoEscrita{ferramenta: "marcar_tags_item", args: map[string]any{"produto_id": x.arroz, "tags": []string{tag}},
			estado: lerDe(t, x.c, "/v1/produtos/"+x.arroz+"/tags"), confere: apareceu("Tag escrita"), doOutro: true})
	})
}

func TestMCPEscritaDebitoMarketing(t *testing.T) {
	nosDoisModos(t, func(t *testing.T, modo string) {
		h := setup(t)
		c, _ := h.empresa("Escrita Marketing")
		p := parEscrita(t, h, c, "Escrita Marketing", modo)
		promocoes := lerDe(t, c, "/v1/marketing/campanhas")
		rascunho := func(nome string) map[string]any {
			return map[string]any{"nome": nome, "combinar": "e", "condicoes": []any{}, "blocos": []any{}}
		}

		res := p.escreve(t, casoEscrita{ferramenta: "criar_rascunho_promocao", args: rascunho("Rascunho MCP"), estado: promocoes, confere: apareceu("Rascunho MCP")})
		promo, _ := res["id"].(string)
		lida := c.do("GET", "/v1/marketing/campanhas/"+promo, nil)
		expect(t, lida, 200)
		edicao := rascunho("Rascunho MCP editado")
		edicao["id"], edicao["versao"], edicao["assunto"] = promo, lida.M()["versao"], "Assunto opcional MCP"
		p.escreve(t, casoEscrita{ferramenta: "atualizar_promocao_email", args: edicao, estado: promocoes, confere: apareceu("Rascunho MCP editado"), doOutro: true})
		velha := rascunho("Versão vencida MCP")
		velha["id"], velha["versao"] = promo, edicao["versao"]
		p.recusa(t, "atualizar_promocao_email", velha, promocoes, "foi alterada")
		p.escreve(t, casoEscrita{ferramenta: "excluir_promocao_email", args: map[string]any{"id": promo}, estado: promocoes, confere: sumiu("Rascunho MCP editado"), doOutro: true})

		p.escreve(t, casoEscrita{ferramenta: "salvar_publico_promocao", args: map[string]any{"nome": "Público MCP", "combinar": "e", "condicoes": []any{}},
			estado: lerDe(t, c, "/v1/marketing/publicos"), confere: apareceu("Público MCP")})
		roi := func(nome string) map[string]any {
			return map[string]any{"nome": nome, "canal": "Instagram", "inicio": "2026-11-29", "fim": "2026-11-30", "ativo": true,
				"observacoes": "Observação de " + nome, "custos": []map[string]any{{"data": "2026-11-29", "descricao": "Anúncio", "valor": "4.00"}}}
		}
		rois := lerDe(t, c, "/v1/marketing/campanhas-roi")
		res = p.escreve(t, casoEscrita{ferramenta: "salvar_campanha_marketing", args: roi("ROI MCP"), estado: rois, confere: apareceu("ROI MCP")})
		roiID, _ := res["id"].(string)
		lida = c.do("GET", "/v1/marketing/campanhas-roi/"+roiID, nil)
		expect(t, lida, 200)
		roiEdicao := roi("ROI MCP editado")
		roiEdicao["id"], roiEdicao["versao"] = roiID, lida.M()["versao"]
		p.escreve(t, casoEscrita{ferramenta: "salvar_campanha_marketing", args: roiEdicao, estado: rois, confere: apareceu("ROI MCP editado"), doOutro: true})
		roiVelha := roi("ROI versão vencida")
		roiVelha["id"], roiVelha["versao"] = roiID, roiEdicao["versao"]
		p.recusa(t, "salvar_campanha_marketing", roiVelha, rois, "foi alterada")

		etiquetas := lerDe(t, c, "/v1/clientes/etiquetas")
		res = p.escreve(t, casoEscrita{ferramenta: "salvar_etiqueta_cliente", args: map[string]any{"nome": "Etiqueta MCP"}, estado: etiquetas, confere: apareceu("Etiqueta MCP")})
		etiqueta, _ := res["id"].(string)
		p.escreve(t, casoEscrita{ferramenta: "salvar_etiqueta_cliente", args: map[string]any{"id": etiqueta, "nome": "Etiqueta MCP renomeada"},
			estado: etiquetas, confere: apareceu("Etiqueta MCP renomeada"), doOutro: true})
		cli := clienteMarketing(t, c, "escrita.mcp@nitrous.test")
		p.escreve(t, casoEscrita{ferramenta: "vincular_etiquetas_cliente", args: map[string]any{"id": cli, "etiquetas": []string{etiqueta}},
			estado: lerDe(t, c, "/v1/clientes/"+cli+"/etiquetas"), confere: apareceu("Etiqueta MCP"), doOutro: true})
		p.escreve(t, casoEscrita{ferramenta: "excluir_etiqueta_cliente", args: map[string]any{"id": etiqueta}, estado: etiquetas, confere: sumiu("Etiqueta MCP"), doOutro: true})

		bloqueios := lerDe(t, c, "/v1/marketing/bloqueios")
		p.escreve(t, casoEscrita{ferramenta: "bloquear_emails_promocoes", args: map[string]any{"emails": []string{"bloquear.mcp@nitrous.test"}},
			estado: bloqueios, confere: apareceu("bloquear.mcp@nitrous.test")})
		var bl struct {
			Items []struct{ ID string } `json:"items"`
		}
		if err := json.Unmarshal([]byte(bloqueios()), &bl); err != nil || len(bl.Items) != 1 {
			t.Fatalf("bloqueios: %v %s", err, bloqueios())
		}
		p.escreve(t, casoEscrita{ferramenta: "liberar_bloqueio_promocoes", args: map[string]any{"id": bl.Items[0].ID},
			estado: bloqueios, confere: sumiu("bloquear.mcp@nitrous.test"), doOutro: true})
	})
}

func TestMCPEscritaDebitoFinanceiroEFiscal(t *testing.T) {
	nosDoisModos(t, func(t *testing.T, modo string) {
		h := setup(t)
		c, _ := h.empresa("Escrita Cadastro Fiscal")
		b := montarFin(t, c)
		p := parEscrita(t, h, c, "Escrita Cadastro Fiscal", modo)

		orcamentos := lerDe(t, c, "/v1/financeiro/orcamento-despesas?ano=2026")
		orcamento := func(valor int64, obs string) map[string]any {
			return map[string]any{"ano": 2026, "categoria_id": b.despesa, "acao": "avisar", "observacao": obs, "meses_centavos": meses12(valor)}
		}
		p.escreve(t, casoEscrita{ferramenta: "definir_orcamento_despesas", args: map[string]any{"campos": orcamento(500, "Orçamento MCP")},
			estado: orcamentos, confere: apareceu("Orçamento MCP"), doOutro: true, auditoria: [2]string{"orcamento_despesa", "criado"}})
		var lidos struct {
			Itens []struct {
				AtualizadoEm string `json:"atualizado_em"`
			} `json:"itens"`
		}
		if err := json.Unmarshal([]byte(orcamentos()), &lidos); err != nil || len(lidos.Itens) != 1 {
			t.Fatalf("orçamentos: %v %s", err, orcamentos())
		}
		revisto := orcamento(700, "Orçamento revisto")
		revisto["versao"] = lidos.Itens[0].AtualizadoEm
		p.escreve(t, casoEscrita{ferramenta: "definir_orcamento_despesas", args: map[string]any{"campos": revisto},
			estado: orcamentos, confere: apareceu("Orçamento revisto"), doOutro: true, auditoria: [2]string{"orcamento_despesa", "atualizado"}})
		vencido := orcamento(900, "Orçamento vencido")
		vencido["versao"] = lidos.Itens[0].AtualizadoEm
		p.recusa(t, "definir_orcamento_despesas", map[string]any{"campos": vencido}, orcamentos, "mudou")
		p.escreve(t, casoEscrita{ferramenta: "criar_intermediador",
			args:   map[string]any{"nome": "Intermediador MCP", "cnpj": cnpjIntermediador, "id_cad_int_tran": "VEND-9", "canal": "mercado_livre"},
			estado: lerDe(t, c, "/v1/fiscal/intermediadores"), confere: func(a, d string) bool { return apareceu("Intermediador MCP")(a, d) && apareceu("mercado_livre")(a, d) }, auditoria: [2]string{"fiscal_intermediador", "criado"}})
		p.escreve(t, casoEscrita{ferramenta: "criar_transacao_pagamento",
			args:   map[string]any{"id_transacao": "E1234567820261201abcdef99", "meio": "17", "cnpj_receb": cnpjRecebedorVinculo, "cnpj_base_psp": basePSPVinculo, "valor": "10,50", "origem": "manual", "observacao": "Observação MCP"},
			estado: lerDe(t, c, "/v1/fiscal/transacoes-pagamento"), confere: func(a, d string) bool {
				return apareceu("E1234567820261201abcdef99")(a, d) && apareceu("Observação MCP")(a, d)
			}, auditoria: [2]string{"fiscal_transacao_pagamento", "criada"}})
	})
}

func TestMCPEscritaDebitoManifestacao(t *testing.T) {
	nosDoisModos(t, func(t *testing.T, modo string) {
		f := &destinatarioFalso{xml: xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 7001, true)}
		h, c, _ := cenarioEmissao(t, "Escrita Manifesta", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
		p := parEscrita(t, h, c, "Escrita Manifesta", modo)
		expect(t, c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 200)
		var l struct {
			Items []struct{ ID string } `json:"items"`
		}
		notas := lerDe(t, c, "/v1/fiscal/notas-compras")
		if err := json.Unmarshal([]byte(notas()), &l); err != nil || len(l.Items) != 1 {
			t.Fatalf("notas de compra: %v %s", err, notas())
		}
		p.escreve(t, casoEscrita{ferramenta: "manifestar_nota_compra", args: map[string]any{"id": l.Items[0].ID, "tipo": "ciencia"},
			estado: notas, confere: func(a, d string) bool { return a != d && strings.Contains(d, "ciencia") },
			doOutro: true, auditoria: [2]string{"nota_compra", "manifestada"}})
		p.escreve(t, casoEscrita{ferramenta: "manifestar_nota_compra",
			args:   map[string]any{"id": l.Items[0].ID, "tipo": "nao_realizada", "justificativa": "Mercadoria não chegou à loja"},
			estado: notas, confere: func(a, d string) bool { return a != d && strings.Contains(d, "nao_realizada") },
			doOutro: true, auditoria: [2]string{"nota_compra", "manifestada"}})
	})
}

func TestMCPEscritaDebitoLoteDeNotas(t *testing.T) {
	nosDoisModos(t, func(t *testing.T, modo string) {
		s := novoCenarioLote(t, "Escrita Lote")
		p := parEscrita(t, s.h, s.c, "Escrita Lote", modo)
		v := []string{s.venda(t, nil), s.venda(t, nil), s.venda(t, nil)}
		s.e.segura = make(chan struct{})
		solto := false
		soltar := func() {
			if !solto {
				solto = true
				close(s.e.segura)
			}
		}
		defer soltar()
		r := s.criar(t, s.c, 65, nil, v...)
		expect(t, r, 202)
		id := r.M()["id"].(string)
		dbtest.Esperar(t, func() bool { return s.e.autorizar.Load() == 1 }, 40*time.Second, func() string { return "o lote não começou" })
		p.escreve(t, casoEscrita{ferramenta: "cancelar_lote_notas", args: map[string]any{"id": id},
			estado: func() string {
				r := s.c.do("GET", "/v1/fiscal/notas-lote/"+id, nil)
				expect(t, r, 200)
				return comoJSON(r.M()["cancelando"])
			},
			confere: func(a, d string) bool { return a != "true" && d == "true" }, doOutro: true, auditoria: [2]string{"nota_lote", "cancelado"}})
		soltar()
		s.esperar(t, s.c, id)
	})
}

// checar_homologacao não grava: o que a aprovação entrega é o mesmo que a rota de pré-checagem devolve.
func TestMCPEscritaDebitoChecagemHomologacao(t *testing.T) {
	nosDoisModos(t, func(t *testing.T, modo string) {
		h, c, _ := prepararHomologacao(t, "Escrita Checagem", 1)
		p := parEscrita(t, h, c, "Escrita Checagem", modo)
		pre := c.do("POST", "/v1/fiscal/homologacao/pre-checagem", nil)
		expect(t, pre, 200)
		estado := lerDe(t, c, "/v1/fiscal/homologacao")
		res := p.escreve(t, casoEscrita{ferramenta: "checar_homologacao", args: map[string]any{}, estado: estado,
			confere: func(a, d string) bool { return a == d }})
		a, b := semHoraDaLeitura(comoJSON(semVazios(res))), semHoraDaLeitura(comoJSON(semVazios(any(pre.M()))))
		if a != b || res["pronto"] != true {
			t.Errorf("checar_homologacao difere da rota: %s / %s", a, b)
		}
	})
}
