package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// custo-58, achados da revisão: consumo do teto de compras, XML com outro fornecedor, troca da condição de pagamento e aprovação
// do pedido de um agente por quem não vê o custo.

var reQuantia58 = regexp.MustCompile(`R\$\s*-?\d`)

// F1: o quanto já foi usado do teto mensal de compras devolveria o total de cada compra pela diferença.
func TestCustoOcultoLimiteSemConsumo(t *testing.T) {
	s := montar58(t, "Custo Oculto Teto")
	x, h := s.x, s.x.h
	me := x.admin.do("GET", "/v1/auth/me", nil).M()["user_id"].(string)
	var sits []map[string]any
	x.admin.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	confirmada := sits[2]["id"].(string)
	teto := func(livre string) {
		t.Helper()
		expect(t, limites8(x.admin, "usuario", me, linha8("compras.mensal_valor", "valor", livre, "5000")), 200)
	}
	s.x.modo(t, iaCompat58)
	teto("1000")
	compra := s.compra58()
	compra["frete"], compra["situacao_id"] = "", confirmada
	s.criar(t, compra) // 586,39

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
		r := x.admin.do("GET", "/v1/eu/limites", nil)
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
	r := x.admin.do("GET", "/v1/eu/limites", nil)
	semValores58(t, "meus limites", r.Body)

	chave, _ := h.chaveMCP(t, x.admin, "Limites do custo")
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
	r = x.admin.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": s.forn, "data_emissao": hoje58(), "situacao_id": confirmada,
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
