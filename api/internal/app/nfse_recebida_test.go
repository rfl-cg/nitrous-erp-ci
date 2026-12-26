package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"nitrous/api/internal/platform/br"
)

// xmlNFSeRecebidaRetencoes: serviço de 1000,00 com ISS retido pelo tomador (20), IRRF 15, CSLL 10, INSS 110, PIS 6,50 e COFINS 30 retidos.
// vTotalRet = 20+15+10+110 = 155 e vLiq = 845 (PIS e COFINS não entram no vLiq do leiaute); a conta a pagar é 845 - 36,50 = 808,50.
func xmlNFSeRecebidaRetencoes(prestDoc string, nNFSe int) []byte {
	x := string(xmlNFSeTeste(prestDoc, "Beta Consultoria Ltda", cnpjLoja, "Mercado Fiscal Ltda", nNFSe, nNFSe, 1, "1000.00"))
	x = strings.Replace(x, "<vTotalRet>0.00</vTotalRet><vLiq>1000.00</vLiq>", "<vTotalRet>155.00</vTotalRet><vLiq>845.00</vLiq>", 1)
	x = strings.Replace(x, "<tpRetISSQN>1</tpRetISSQN></tribMun></trib>",
		"<tpRetISSQN>2</tpRetISSQN></tribMun><tribFed><piscofins><vPis>6.50</vPis><vCofins>30.00</vCofins><tpRetPisCofins>1</tpRetPisCofins></piscofins><vRetCP>110.00</vRetCP><vRetIRRF>15.00</vRetIRRF><vRetCSLL>10.00</vRetCSLL></tribFed></trib>", 1)
	return []byte(x)
}

// vencFuturoNFSe: 30 dias à frente do dia de São Paulo, para o lançamento nascer "em_aberto" em qualquer data de execução
// (a data fixa 2026-12-20 passou a ser "atrasado" e quebrava o teste).
var vencFuturoNFSe = br.HojeData().AddDate(0, 0, 30).Format("2006-01-02")

// antesDaViradaNFSe fixa o relógio da emissão em 2026: de 2027 em diante a nota recebida destes testes (competência 2026, PIS e Cofins
// retidos) pede a confirmação da virada, que tem teste próprio (TestVirada57NFSeRecebidaPagaDepois).
var antesDaViradaNFSe = time.Date(2026, 12, 10, 12, 0, 0, 0, br.Fuso)

func TestNFSeRecebidaContaPagar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Recebida")
	montarNFSe(t, c)
	fin := montarFin(t, c)
	emissaoEm(h, antesDaViradaNFSe)

	xml := xmlNFSeRecebidaRetencoes("22333444000181", 901)
	expect(t, c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"r.xml", xml}}), 200)
	var l struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/notas-compras?tipo=nfse", nil).JSON(&l)
	if len(l.Items) != 1 || l.Items[0]["conta_pagar_id"] != nil {
		t.Fatalf("lista: %+v", l)
	}
	id := l.Items[0]["id"].(string)

	// Quadro de retenções: o prestador ainda não é fornecedor; o líquido tira as retenções, PIS e COFINS à parte
	r := c.do("GET", "/v1/fiscal/notas-compras/"+id+"/nfse", nil)
	expect(t, r, 200)
	m := r.M()
	if m["valor_servico"] != "1000.00" || m["total_retido"] != "191.50" || m["valor_pagar"] != "808.50" || m["pode_lancar"] != true || m["fornecedor_cadastrado"] != false || len(m["retencoes"].([]any)) != 6 {
		t.Fatalf("nfse recebida: %s", r.Body)
	}
	corpo := map[string]any{"vencimento": vencFuturoNFSe, "forma_pagamento_id": fin.boleto, "conta_bancaria_id": fin.conta, "plano_conta_id": fin.despesa}
	// vencimento ausente é recusado pelo Financeiro (mesma validação)
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/"+id+"/nfse/conta-a-pagar", map[string]any{"vencimento": "", "forma_pagamento_id": fin.boleto, "conta_bancaria_id": fin.conta, "plano_conta_id": fin.despesa}), 422)

	r = c.do("POST", "/v1/fiscal/notas-compras/"+id+"/nfse/conta-a-pagar", corpo)
	expect(t, r, 200)
	m = r.M()
	cp, _ := m["conta_pagar"].(map[string]any)
	if cp == nil || cp["valor"] != "808.50" || cp["vencimento"] != vencFuturoNFSe || cp["status"] != "em_aberto" || m["fornecedor_cadastrado"] != true || m["pode_lancar"] != false {
		t.Fatalf("lançada: %s", r.Body)
	}
	// O lançamento é comum: fornecedor do prestador, valor líquido, número da NFS-e e retenções na observação
	var lc map[string]any
	c.do("GET", "/v1/financeiro/contas-a-pagar/"+cp["id"].(string), nil).JSON(&lc)
	if lc["valor"] != "808.50" || lc["nfse"] != "901" || lc["entidade_nome"] == "" || lc["entidade_tipo"] != "fornecedor" || !strings.Contains(lc["observacao"].(string), "INSS R$ 110,00") {
		t.Fatalf("lançamento: %v", lc)
	}
	if lc["origem"] != "nfse_recebida" || lc["loja_id"] == "" {
		t.Fatalf("origem: %v", lc)
	}
	// Uma só vez, e o lançamento só muda pela nota (como a nota fiscal avulsa)
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/"+id+"/nfse/conta-a-pagar", corpo), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/excluir", map[string]any{"ids": []string{cp["id"].(string)}}), 409)
	c.do("GET", "/v1/fiscal/notas-compras?tipo=nfse", nil).JSON(&l)
	if l.Items[0]["conta_pagar_id"] != cp["id"] {
		t.Fatalf("a lista não mostra a conta: %+v", l.Items[0])
	}
	var ver struct{ Items []map[string]any }
	c.do("GET", "/v1/financeiro/contas-a-pagar?origem=nfse_recebida&origem_id="+id, nil).JSON(&ver)
	if len(ver.Items) != 1 {
		t.Fatalf("Ver no financeiro: %+v", ver)
	}

	// Descartar a nota leva a conta junto
	expect(t, c.do("DELETE", "/v1/fiscal/notas-compras/"+id, nil), 204)
	expect(t, c.do("GET", "/v1/financeiro/contas-a-pagar/"+cp["id"].(string), nil), 404)

	// vLiq do XML diferente do cálculo: pede confirmação explícita (M2) e vale o do XML
	div := strings.Replace(string(xmlNFSeRecebidaRetencoes("22333444000181", 903)), "<vLiq>845.00</vLiq>", "<vLiq>870.00</vLiq>", 1)
	expect(t, c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"d.xml", []byte(div)}}), 200)
	c.do("GET", "/v1/fiscal/notas-compras?tipo=nfse", nil).JSON(&l)
	id2 := l.Items[0]["id"].(string)
	r = c.do("GET", "/v1/fiscal/notas-compras/"+id2+"/nfse", nil)
	if cf, _ := r.M()["confirmacoes"].([]any); len(cf) != 1 || r.M()["valor_pagar"] != "833.50" {
		t.Fatalf("divergência: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/"+id2+"/nfse/conta-a-pagar", corpo), 422)
	corpo["confirmar"] = true
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/"+id2+"/nfse/conta-a-pagar", corpo), 200)
	delete(corpo, "confirmar")

	// NF-e não passa por aqui; outra empresa não enxerga a nota
	d, _ := h.empresa("Mercado NFSe Recebida Outra")
	expect(t, d.do("GET", "/v1/fiscal/notas-compras/"+id2+"/nfse", nil), 404)
	expect(t, d.do("POST", "/v1/fiscal/notas-compras/"+id2+"/nfse/conta-a-pagar", corpo), 404)
}

// Duas chamadas ao mesmo tempo para a mesma nota: uma lança e a outra recebe conflito; sobra uma só conta (L1).
func TestNFSeRecebidaConcorrencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Recebida Concorrencia")
	montarNFSe(t, c)
	fin := montarFin(t, c)
	emissaoEm(h, antesDaViradaNFSe)
	expect(t, c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"c.xml", xmlNFSeRecebidaRetencoes("22333444000181", 904)}}), 200)
	var l struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/notas-compras?tipo=nfse", nil).JSON(&l)
	id := l.Items[0]["id"].(string)
	corpo := map[string]any{"vencimento": vencFuturoNFSe, "forma_pagamento_id": fin.boleto, "conta_bancaria_id": fin.conta, "plano_conta_id": fin.despesa}
	status := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { status <- c.do("POST", "/v1/fiscal/notas-compras/"+id+"/nfse/conta-a-pagar", corpo).Status }()
	}
	a, b := <-status, <-status
	if !(a == 200 && b == 409) && !(a == 409 && b == 200) {
		t.Fatalf("esperava um 200 e um 409, vieram %d e %d", a, b)
	}
	var ver struct{ Items []map[string]any }
	c.do("GET", "/v1/financeiro/contas-a-pagar?origem=nfse_recebida&origem_id="+id, nil).JSON(&ver)
	if len(ver.Items) != 1 {
		t.Fatalf("contas lançadas: %d", len(ver.Items))
	}
}

func TestNFSeRecebidaMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado MCP NFSe Recebida")
	montarNFSe(t, c)
	fin := montarFin(t, c)
	emissaoEm(h, antesDaViradaNFSe)
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar", "financeiro": "liberar"})
	expect(t, c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"r.xml", xmlNFSeRecebidaRetencoes("22333444000181", 902)}}), 200)
	var l struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/notas-compras?tipo=nfse", nil).JSON(&l)
	id := l.Items[0]["id"].(string)
	leitura := h.sessaoMCPNome(t, c, "Leitor", "mcp:read")
	escrita := h.sessaoMCPNome(t, c, "Escritor", "mcp:read", "mcp:write")
	ctx := context.Background()
	texto := func(res *mcp.CallToolResult) string { return res.Content[0].(*mcp.TextContent).Text }
	res, _ := leitura.CallTool(ctx, &mcp.CallToolParams{Name: "listar_notas_compras", Arguments: map[string]any{"tipo": "nfse"}})
	if res.IsError || !strings.Contains(texto(res), id) {
		t.Fatalf("listar_notas_compras tipo nfse: %s", texto(res))
	}
	res, _ = leitura.CallTool(ctx, &mcp.CallToolParams{Name: "ver_nfse_recebida", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(texto(res), `"valor_pagar":"808.50"`) {
		t.Fatalf("ver_nfse_recebida: %s", texto(res))
	}
	args := map[string]any{"id": id, "vencimento": vencFuturoNFSe, "forma_pagamento_id": fin.boleto, "conta_bancaria_id": fin.conta, "plano_conta_id": fin.despesa}
	res, _ = leitura.CallTool(ctx, &mcp.CallToolParams{Name: "lancar_conta_pagar_nfse_recebida", Arguments: args})
	if !res.IsError {
		t.Fatalf("sem mcp:write deveria falhar: %s", texto(res))
	}
	res, _ = escrita.CallTool(ctx, &mcp.CallToolParams{Name: "lancar_conta_pagar_nfse_recebida", Arguments: args})
	if res.IsError || !strings.Contains(texto(res), `"conta_pagar":{`) {
		t.Fatalf("lancar_conta_pagar_nfse_recebida: %s", texto(res))
	}
	res, _ = escrita.CallTool(ctx, &mcp.CallToolParams{Name: "lancar_conta_pagar_nfse_recebida", Arguments: args})
	if !res.IsError {
		t.Fatal("segundo lançamento deveria falhar")
	}
}
