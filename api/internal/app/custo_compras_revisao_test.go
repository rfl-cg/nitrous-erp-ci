package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// custo-58, achados da revisão: consumo do teto de compras, XML com outro fornecedor, troca da condição de pagamento e aprovação
// do pedido de um agente por quem não vê o custo.

var reQuantia58 = regexp.MustCompile(`R\$\s*-?\d`)

// F1: o quanto já foi usado do teto mensal de compras devolveria o total de cada compra pela diferença.
func TestCustoOcultoLimiteSemConsumo(t *testing.T) {
	s := montar58(t, "Custo Oculto Teto")
	x, h := s.x, s.x.h
	comprador, compradorID := x.pessoa(t, "Comprador do teto", []string{"*"}) // o próprio limite ninguém altera
	var sits []map[string]any
	x.admin.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	confirmada := sits[2]["id"].(string)
	teto := func(livre string) {
		t.Helper()
		expect(t, limites8(x.admin, "usuario", compradorID, linha8("compras.mensal_valor", "valor", livre, "5000")), 200)
	}
	s.x.modo(t, iaCompat58)
	teto("1000")
	compra := s.compra58()
	compra["frete"], compra["situacao_id"] = "", confirmada
	expect(t, comprador.do("POST", "/v1/compras-produtos", compra), 201) // 586,39

	linha := func(corpo []byte) map[string]any {
		t.Helper()
		var r struct{ Linhas []map[string]any }
		if err := json.Unmarshal(corpo, &r); err != nil {
			t.Fatalf("limites: %v: %s", err, corpo)
		}
		for _, l := range r.Linhas {
			if l["chave"] == "compras.mensal_valor" {
				return l
			}
		}
		t.Fatalf("sem a linha do teto de compras: %s", corpo)
		return nil
	}
	ver := func() map[string]any {
		t.Helper()
		r := comprador.do("GET", "/v1/eu/limites", nil)
		expect(t, r, 200)
		return linha(r.Body)
	}
	if l := ver(); l["usado"] != "586.39" {
		t.Fatalf("quem vê o custo sabe quanto usou: %v", l)
	} else if _, tem := l["tem_saldo"]; tem {
		t.Fatalf("quem vê o custo não muda: %v", l)
	}

	expect(t, campos17(x.admin, "empresa", "", map[string]string{"custo": "ocultar"}), 200)
	if l := ver(); l["usado"] != nil || l["tem_saldo"] != true || l["livre"] != "1000" {
		t.Fatalf("com o custo oculto só se sabe se há saldo: %v", l)
	}
	r := comprador.do("GET", "/v1/eu/limites", nil)
	semValores58(t, "meus limites", r.Body)

	chave, _ := h.chaveMCP(t, comprador, "Limites do custo")
	sessao, err := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1"}, nil).Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: h.srv.URL + "/mcp", HTTPClient: &http.Client{Transport: &ipRodando{token: chave}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sessao.Close() })
	res, err := sessao.CallTool(context.Background(), &mcp.CallToolParams{Name: "meus_limites", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("meus_limites: %v %s", err, textoMCP(res))
	}
	corpo, _ := json.Marshal(res)
	semValores58(t, "mcp meus_limites", corpo)

	// acabou o saldo livre: a pessoa fica sabendo disso, e a recusa não traz quantia
	teto("500")
	if l := ver(); l["usado"] != nil || l["tem_saldo"] != false {
		t.Fatalf("sem saldo livre: %v", l)
	}
	r = comprador.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": s.forn, "data_emissao": hoje58(), "situacao_id": confirmada,
		"itens": []map[string]any{linhaSemCusto(s.item, "7")}})
	if r.Status < 400 {
		t.Fatalf("o teto deveria barrar: %d %s", r.Status, r.Body)
	}
	semValores58(t, "recusa do teto", r.Body)
	if reQuantia58.Match(r.Body) || strings.Contains(string(r.Body), "1.172") || strings.Contains(string(r.Body), "1172") {
		t.Fatalf("a recusa traz quantia: %s", r.Body)
	}
}

// F2: a nota importada nunca é gravada, em silêncio, com o custo do cadastro e frete zero.
func TestCustoOcultoXMLSemOsValoresDaNota(t *testing.T) {
	s := montar58(t, "Custo Oculto XML Recusa")
	x := s.x
	expect(t, x.admin.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	xml := []byte(strings.NewReplacer("10.0000000000", "90.5000000000", "<qCom>2.0000</qCom>", "<qCom>7.0000</qCom>", "20.00", "633.50").
		Replace(string(xmlNFeTeste("04221987000125", "Torrefação Serra", cnpjLoja, "Mercado", 5859, true))))
	filial := fornecedor(t, x.admin, "11444777000161", "Torrefação Serra Filial")
	s.ocultarCusto(t)
	r := x.admin.upload("/v1/compras/xml", "compra.xml", xml)
	expect(t, r, 200)
	lido := r.M()
	corpo := func(forn string, comprovante any) map[string]any {
		return map[string]any{"fornecedor_id": forn, "data_emissao": hoje58(), "nfe_numero": lido["nfe_numero"], "nfe_chave": lido["nfe_chave"],
			"comprovante_xml": comprovante, "itens": []map[string]any{{"item_id": s.item, "quantidade": "7", "custo_unit": "", "n_item_xml": 1}}}
	}
	for nome, c := range map[string]map[string]any{
		"outro fornecedor": corpo(filial, lido["comprovante_xml"]),
		"sem comprovante":  corpo(s.forn, ""),
		"item que a nota não tem": {"fornecedor_id": s.forn, "data_emissao": hoje58(), "nfe_chave": lido["nfe_chave"], "comprovante_xml": lido["comprovante_xml"],
			"itens": []map[string]any{{"item_id": s.item, "quantidade": "7", "custo_unit": "", "n_item_xml": 9}}},
	} {
		r = x.admin.do("POST", "/v1/compras-produtos", c)
		if r.Status != 422 || !strings.Contains(string(r.Body), "XML") {
			t.Errorf("%s: esperava a recusa que fala do XML, veio %d %s", nome, r.Status, r.Body)
		}
		semValores58(t, nome, r.Body)
	}
	if n := contar8(t, x.h, `SELECT count(*)::int FROM compras WHERE tenant_id = $1`, x.tenant); n != 0 {
		t.Fatalf("nenhuma compra pode ficar gravada: %d", n)
	}
	// com o emitente certo entra o que está na nota
	r = x.admin.do("POST", "/v1/compras-produtos", corpo(s.forn, lido["comprovante_xml"]))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	s.verCusto(t)
	mesmoNumero(t, "custo vindo da nota", s.ficha(t, id).Itens[0].CustoUnit, "90.50")
}

// F3: trocar a condição de pagamento refaz as parcelas no servidor, do total gravado.
func TestCustoOcultoTrocaDeCondicao(t *testing.T) {
	s := montar58(t, "Custo Oculto Condicao")
	x := s.x
	r := x.admin.do("POST", "/v1/financeiro/condicoes-pagamento", map[string]any{"nome": "30/60/90", "parcelas": []map[string]any{
		{"dias": 30, "percentual": "33,33"}, {"dias": 60, "percentual": "33,33"}, {"dias": 90, "percentual": "33,34"}}})
	expect(t, r, 200)
	condicao := r.M()["id"].(string)
	aberta := s.compra58()
	aberta["situacao_id"] = s.emAberto
	id := s.criar(t, aberta)
	if n := len(s.ficha(t, id).Parcelas); n != 1 {
		t.Fatalf("o cenário começa com uma parcela: %d", n)
	}
	s.ocultarCusto(t)
	// a tela manda as parcelas que tinha, sem valor, e a condição nova
	c := s.telaSemCusto([]string{hoje58()}, linhaSemCusto(s.item, "7"))
	c["condicao_pagamento_id"] = condicao
	r = x.admin.do("PUT", "/v1/compras-produtos/"+id, c)
	expect(t, r, 200)
	semValores58(t, "resposta de gravar", r.Body)
	s.verCusto(t)
	f := s.ficha(t, id)
	if len(f.Parcelas) != 3 {
		t.Fatalf("a condição nova não refez as parcelas: %+v", f.Parcelas)
	}
	mesmoNumero(t, "total", f.Total, "677.62")
	somaParcelas58(t, f)
	venc := []string{f.Parcelas[0].Vencimento, f.Parcelas[1].Vencimento, f.Parcelas[2].Vencimento}

	// salvar de novo com a mesma condição mantém as parcelas como estão
	s.ocultarCusto(t)
	c = s.telaSemCusto(venc, linhaSemCusto(s.item, "7"))
	c["condicao_pagamento_id"] = condicao
	expect(t, x.admin.do("PUT", "/v1/compras-produtos/"+id, c), 200)
	s.verCusto(t)
	for i, p := range s.ficha(t, id).Parcelas {
		if p != f.Parcelas[i] {
			t.Fatalf("salvar sem trocar a condição mudou a parcela %d: %+v × %+v", i, p, f.Parcelas[i])
		}
	}
}

// F4: o que o aprovador não vê continua sendo o que o agente pediu; «aprovada» não pode significar metade.
func TestCustoOcultoAprovaPedidoDoAgente(t *testing.T) {
	s := montar58(t, "Custo Oculto Agente")
	x, h := s.x, s.x.h
	aberta := s.compra58()
	aberta["situacao_id"] = s.emAberto
	id := s.criar(t, aberta)
	regrasMCP(t, x.admin, true, map[string]string{"vendas_compras": "pedir"})
	aprov, aprovID := x.pessoa(t, "Aprovador sem custo", []string{"mcp.aprovar", "mcp.aprovacoes.ver", "estoque.compras.ver", "estoque.compras.editar", "estoque.compras.criar"})
	expect(t, campos17(x.admin, "usuario", aprovID, map[string]string{"custo": "ocultar"}), 200)
	s.x.modo(t, iaCompat58)
	ag, _ := novoAgente(t, h, x.admin, "Agente Compra")
	nova := s.compra58()
	nova["situacao_id"], nova["frete"] = s.emAberto, "55,19"
	nova["itens"] = []map[string]any{{"item_id": s.item, "quantidade": "10", "custo_unit": "99,37", "desconto": "1,13"}}
	pedido := pendenteDe(t, ag.chama("atualizar_compra", map[string]any{"id": id, "compra": nova}))

	r := aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "aprovada" {
		t.Fatalf("o pedido não foi executado: %s", r.Body)
	}
	for _, marca := range []string{"99.37", "99,37", "55.19", "55,19", "1047.76", "1.047,76"} {
		if strings.Contains(textoResposta(r.Body), marca) {
			t.Errorf("a resposta da aprovação entrega %q a quem não vê o custo: %s", marca, r.Body)
		}
	}
	f := s.ficha(t, id)
	mesmoNumero(t, "custo aprovado", f.Itens[0].CustoUnit, "99.37")
	mesmoNumero(t, "desconto aprovado", f.Itens[0].Desconto, "1.13")
	mesmoNumero(t, "frete aprovado", f.Frete, "55.19")
	mesmoNumero(t, "total aprovado", f.Total, "1047.76") // 10 × 99,37 − 1,13 + 55,19
	somaParcelas58(t, f)
}

// Sondagens pedidas na revisão: caminhos que criam compra ou a levam para fora, com o custo oculto.
func TestCustoOcultoSondagens(t *testing.T) {
	s := montar58(t, "Custo Oculto Sondagens")
	x, h := s.x, s.x.h
	novoAppResumo(t, h, nil)
	agora := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)
	h.app.RelAgendados.UsarRelogio(func() time.Time { return agora })
	preparaWebhooks(t, h, 3)
	rec := novoReceptor(t)
	expect(t, x.admin.do("POST", "/v1/webhooks", map[string]any{"nome": "Compras", "url": rec.URL, "eventos": []string{"compra.*"}}), 201)
	dono := pessoaAgend(t, x.admin, emailDe(t, h, x.admin))
	ctx := tenantCtx(t, h, "Custo Oculto Sondagens")

	// o relatório agendado de compras, com a compra dentro do período
	compra := s.compra58()
	compra["data_emissao"], compra["situacao_id"] = "2026-12-01", s.emAberto
	agendar := func(nome string, quando time.Time) string {
		t.Helper()
		r := x.admin.do("POST", "/v1/relatorios-agendados", entradaAgend(nome, map[string]any{"relatorio_id": "compras", "formato": "csv", "destinatarios": []string{dono}, "filtros": map[string]string{"loja_id": "todas"}}))
		expect(t, r, 201)
		if err := h.app.RelAgendados.Rodar(ctx, quando); err != nil {
			t.Fatal(err)
		}
		ms := emailsAgendados(h, nome)
		if len(ms) != 1 || len(ms[0].Anexos) != 1 {
			t.Fatalf("%s: esperava o e-mail com o anexo: %+v; execuções: %+v", nome, ms, execucoesAgend(t, x.admin, r.M()["id"].(string)))
		}
		expect(t, x.admin.do("DELETE", "/v1/relatorios-agendados/"+r.M()["id"].(string), nil), 204)
		return ms[0].Corpo + string(ms[0].Anexos[0].Dados)
	}

	id := s.criar(t, compra)
	rodadas(t, h, 1)
	comValores := func() string {
		var b strings.Builder
		for _, p := range rec.pedidos() {
			b.Write(p.Corpo)
		}
		return b.String()
	}
	if corpo := comValores(); !strings.Contains(corpo, "677.62") {
		t.Fatalf("o cenário não leva o total no webhook: %s", corpo)
	}
	if rel := agendar("Compras visíveis", time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)); !strings.Contains(rel, "677,62") && !strings.Contains(rel, "677.62") {
		t.Fatalf("o cenário não leva o total no relatório agendado: %s", rel)
	}

	s.ocultarCusto(t)
	antes := len(rec.pedidos())
	nova := s.compra58()
	nova["data_emissao"], nova["situacao_id"] = "2026-12-01", s.emAberto
	nova["frete"] = ""
	nova["itens"] = []map[string]any{linhaSemCusto(s.item, "7")}
	expect(t, x.admin.do("POST", "/v1/compras-produtos", nova), 201)
	rodadas(t, h, 1)
	depois := rec.pedidos()[antes:]
	if len(depois) == 0 {
		t.Fatal("o webhook deveria continuar recebendo o fato")
	}
	for _, p := range depois {
		semValores58(t, "webhook", p.Corpo)
	}
	semValores58(t, "relatório agendado", []byte(agendar("Compras ocultas", time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC))))

	// versão desatualizada: a recusa não traz valor
	var lida struct {
		AtualizadoEm string `json:"atualizado_em"`
	}
	x.admin.do("GET", "/v1/compras-produtos/"+id, nil).JSON(&lida)
	edicao := s.telaSemCusto([]string{"2026-12-01"}, linhaSemCusto(s.item, "7"))
	edicao["data_emissao"], edicao["versao"] = "2026-12-01", lida.AtualizadoEm
	expect(t, x.admin.do("PUT", "/v1/compras-produtos/"+id, edicao), 200)
	r := x.admin.do("PUT", "/v1/compras-produtos/"+id, edicao)
	expect(t, r, 409)
	semValores58(t, "conflito de versão", r.Body)

	// cotação respondida vira compra com os preços do fornecedor, sem mostrá-los
	r = x.admin.do("POST", "/v1/cotacoes", map[string]any{"data": hoje58(), "itens": []map[string]any{{"item_id": s.item, "quantidade": "7"}},
		"fornecedores": []map[string]any{{"fornecedor_id": s.forn, "email": "vendas@fornecedor.nitrous.test"}}})
	expect(t, r, 201)
	cotID := r.M()["id"].(string)
	s.verCusto(t)
	var cot struct {
		Itens        []struct{ ID string }
		Fornecedores []struct{ Link string }
	}
	x.admin.do("GET", "/v1/cotacoes/"+cotID, nil).JSON(&cot)
	anonimo := &client{h: h}
	expect(t, anonimo.do("PUT", "/v1/publico/cotacoes/"+tokenDoLink(cot.Fornecedores[0].Link), map[string]any{"frete": "91,23",
		"itens": []map[string]any{{"id": cot.Itens[0].ID, "valor_unit": "83,77"}}}), 200)
	s.ocultarCusto(t)
	r = x.admin.do("POST", "/v1/cotacoes/"+cotID+"/gerar-compras", map[string]any{"modo": "fornecedor", "fornecedor_id": s.forn})
	expect(t, r, 201)
	semValores58(t, "gerar compra da cotação", r.Body)
	daCotacao := r.M()["compras"].([]any)[0].(map[string]any)["id"].(string)

	// reposição: o produto abaixo do mínimo vira rascunho com o custo da sugestão
	r = x.admin.do("POST", "/v1/produtos", produto(s.b, "Filtro de café", map[string]any{"custo": "83,77",
		"lojas": []map[string]any{{"loja_id": s.b.loja, "minimo": "7", "maximo": "7", "atual": "0"}}}))
	expect(t, r, 201)
	filtro := r.M()["id"].(string)
	r = x.admin.do("POST", "/v1/estoque/reposicao/compras", map[string]any{"itens": []map[string]any{{"item_id": filtro, "fornecedor_id": s.forn}}})
	expect(t, r, 201)
	semValores58(t, "gerar compra da reposição", r.Body)
	daReposicao := r.M()["compras"].([]any)[0].(map[string]any)["id"].(string)

	s.verCusto(t)
	f := s.ficha(t, daCotacao)
	mesmoNumero(t, "custo vindo da cotação", f.Itens[0].CustoUnit, "83.77")
	mesmoNumero(t, "frete vindo da cotação", f.Frete, "91.23")
	mesmoNumero(t, "total vindo da cotação", f.Total, "677.62")
	mesmoNumero(t, "custo vindo da reposição", s.ficha(t, daReposicao).Itens[0].CustoUnit, "83.77")
}
