package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// COM-03: conferência em três vias na entrada por XML (pedido × nota × recebimento). Só informa: a leitura nunca é barrada.

type linhaNota struct{ nome, qtd, valor, desc string }

// vDescDaLinha é o desconto do item na nota (vDesc vem logo depois de vProd); vazio = sem desconto.
func vDescDaLinha(d string) string {
	if d == "" {
		return ""
	}
	return "<vDesc>" + d + "</vDesc>"
}

func nfeConferencia(cnpj string, itens ...linhaNota) []byte {
	var det strings.Builder
	for i, it := range itens {
		fmt.Fprintf(&det, `<det nItem="%d"><prod><cProd>C%d</cProd><cEAN>SEM GTIN</cEAN><xProd>%s</xProd><NCM>39249000</NCM><uCom>UN</uCom><qCom>%s</qCom><vUnCom>1</vUnCom><vProd>%s</vProd>%s</prod><imposto></imposto></det>`, i+1, i+1, it.nome, it.qtd, it.valor, vDescDaLinha(it.desc))
	}
	return []byte(`<?xml version="1.0" encoding="UTF-8"?><nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe29261104221987000125550010000300011000300011" versao="4.00">
<ide><nNF>30001</nNF><dhEmi>2026-11-06T10:00:00-03:00</dhEmi></ide><emit><CNPJ>` + cnpj + `</CNPJ><xNome>JFM INDUSTRIA</xNome></emit>` + det.String() + `<total><ICMSTot><vNF>0</vNF></ICMSTot></total></infNFe></NFe></nfeProc>`)
}

// pedidoDuasLinhas: 10 Esponja a 5,00 e 4 Detergente a 3,00 (62,00), «Em aberto».
func pedidoDuasLinhas(t *testing.T, x cenarioDevCompra) (string, string) {
	t.Helper()
	r := x.c.do("POST", "/v1/produtos", produto(x.b, "Detergente", nil))
	expect(t, r, 201)
	deterg := r.M()["id"].(string)
	r = x.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05", "situacao_id": x.emAberto,
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "10", "custo_unit": "5,00"}, {"item_id": deterg, "quantidade": "4", "custo_unit": "3,00"}}})
	expect(t, r, 201)
	return r.M()["id"].(string), deterg
}

func lerNota(x cenarioDevCompra, query string, xml []byte) map[string]any {
	r := x.c.upload("/v1/compras/xml"+query, "nota.xml", xml)
	if r.Status != 200 {
		panic(fmt.Sprintf("a leitura nunca é barrada por divergência: %d %s", r.Status, r.Body))
	}
	conf, _ := r.M()["conferencia"].(map[string]any)
	return conf
}

func divergenciasDe(conf map[string]any) map[string][]any {
	out := map[string][]any{}
	for _, l := range conf["linhas"].([]any) {
		m := l.(map[string]any)
		out[m["nome"].(string)] = m["divergencias"].([]any)
	}
	return out
}

func TestConferenciaNotaBateComOPedido(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Conf Bate")
	id, _ := pedidoDuasLinhas(t, x)
	conf := lerNota(x, "", nfeConferencia("04221987000125", linhaNota{"ESPONJA", "10", "50.00", ""}, linhaNota{"DETERGENTE", "4", "12.00", ""}))
	if conf["pedido_id"] != id || conf["divergencias"].(float64) != 0 || conf["total_divergente"] != false || conf["politica"] != "pedida" {
		t.Fatalf("pedido que bate não mostra divergência: %v", conf)
	}
}

func TestConferenciaNotaDivergenciasNuncaBloqueiam(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Conf Diverge")
	id, _ := pedidoDuasLinhas(t, x)
	// Esponja: 8 (a menos) a 5,50; Detergente fica de fora; «SABAO NOVO» é item que o pedido não tem
	conf := lerNota(x, "", nfeConferencia("04221987000125", linhaNota{"ESPONJA", "8", "44.00", ""}, linhaNota{"SABAO NOVO", "2", "6.00", ""}))
	if conf["pedido_id"] != id || !strings.Contains(conf["mensagem"].(string), "A importação pode ser feita mesmo assim") {
		t.Fatalf("pedido achado: %v", conf)
	}
	d := divergenciasDe(conf)
	if fmt.Sprint(d["Esponja"]) != "[quantidade preco]" || fmt.Sprint(d["Detergente"]) != "[item_faltando]" || fmt.Sprint(d["SABAO NOVO"]) != "[item_a_mais]" {
		t.Fatalf("divergências por linha: %v", d)
	}
	if conf["total_divergente"] != true || conf["divergencias"].(float64) != 4 {
		t.Fatalf("total: %v", conf)
	}
}

func TestConferenciaNotaToleranciaDeRecebimento(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Conf Tol")
	pedidoDuasLinhas(t, x)
	expect(t, definirTolerancia(t, x.c, "5"), 200)
	conf := lerNota(x, "", nfeConferencia("04221987000125", linhaNota{"ESPONJA", "10.5", "52.50", ""}, linhaNota{"DETERGENTE", "4", "12.00", ""}))
	l := conf["linhas"].([]any)[0].(map[string]any)
	if l["dentro_tolerancia"] != true || len(l["divergencias"].([]any)) != 0 || conf["divergencias"].(float64) != 1 { // só o total (52,50 ≠ 50,00)
		t.Fatalf("dentro da tolerância não é divergência de quantidade: %v", conf)
	}
	conf = lerNota(x, "", nfeConferencia("04221987000125", linhaNota{"ESPONJA", "11", "55.00", ""}, linhaNota{"DETERGENTE", "4", "12.00", ""}))
	if fmt.Sprint(divergenciasDe(conf)["Esponja"]) != "[quantidade]" {
		t.Fatalf("acima da tolerância diverge: %v", conf)
	}
}

func TestConferenciaNotaPoliticaPelaRecebida(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Conf Recebida")
	id, _ := pedidoDuasLinhas(t, x)
	expect(t, receber(x, id, qtdRec(1, "6")), 201)
	nota := nfeConferencia("04221987000125", linhaNota{"ESPONJA", "6", "30.00", ""}, linhaNota{"DETERGENTE", "4", "12.00", ""})
	conf := lerNota(x, "", nota)
	if fmt.Sprint(divergenciasDe(conf)["Esponja"]) != "[quantidade]" || conf["linhas"].([]any)[0].(map[string]any)["recebido"] != "6" {
		t.Fatalf("pela pedida, 6 de 10 diverge e mostra o recebido: %v", conf)
	}
	var cfg map[string]any
	x.c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["conferencia_nota_por"] = "recebida"
	expect(t, x.c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	conf = lerNota(x, "", nota)
	if conf["politica"] != "recebida" || len(divergenciasDe(conf)["Esponja"]) != 0 {
		t.Fatalf("pela recebida, 6 bate com o recebido: %v", conf)
	}
}

func TestConferenciaNotaSemPedidoEPedidoDeOutraEmpresa(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Conf Sem Pedido")
	conf := lerNota(x, "", nfeConferencia("04221987000125", linhaNota{"ESPONJA", "10", "50.00", ""}))
	if conf["pedido_id"] != nil || !strings.Contains(conf["mensagem"].(string), "Nenhum pedido") {
		t.Fatalf("fornecedor sem pedido aberto não quebra: %v", conf)
	}
	// fornecedor da nota que não é cadastrado: também só informa
	conf = lerNota(x, "", nfeConferencia("11222333000181", linhaNota{"ESPONJA", "10", "50.00", ""}))
	if conf["pedido_id"] != nil {
		t.Fatalf("fornecedor não cadastrado: %v", conf)
	}
	id, _ := pedidoDuasLinhas(t, x)
	outra := montarDevCompra(t, h, "Conf Outra")
	r := outra.c.upload("/v1/compras/xml?pedido_id="+id, "nota.xml", nfeConferencia("04221987000125", linhaNota{"ESPONJA", "10", "50.00", ""}))
	expect(t, r, 404)
	// o próprio pedido, escolhido à mão, confere
	conf = lerNota(x, "?pedido_id="+id, nfeConferencia("04221987000125", linhaNota{"ESPONJA", "10", "50.00", ""}))
	if conf["pedido_id"] != id {
		t.Fatalf("pedido escolhido: %v", conf)
	}
}

func TestConferenciaNotaMCP(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Conf MCP")
	id, _ := pedidoDuasLinhas(t, x)
	s := h.sessaoMCP(t, x.c, "mcp:read")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "conferir_xml_com_pedido", Arguments: map[string]any{
		"xml": string(nfeConferencia("04221987000125", linhaNota{"ESPONJA", "8", "40.00", ""}, linhaNota{"DETERGENTE", "4", "12.00", ""}))}})
	txt := ""
	if err == nil && len(res.Content) > 0 {
		txt = res.Content[0].(*mcp.TextContent).Text
	}
	if err != nil || res.IsError || !strings.Contains(txt, id) || !strings.Contains(txt, `"quantidade"`) {
		t.Fatalf("conferir_xml_com_pedido: %v %s", err, txt)
	}
}

func TestConferenciaNotaDescontoDoItemDeAmbosOsLados(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Conf Desconto")
	r := x.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05", "situacao_id": x.emAberto,
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "10", "custo_unit": "5,50", "desconto": "5,00"}}}) // 55,00 − 5,00 = 50,00
	expect(t, r, 201)
	conf := lerNota(x, "", nfeConferencia("04221987000125", linhaNota{"ESPONJA", "10", "55.00", "5.00"}))
	if conf["divergencias"].(float64) != 0 || conf["linhas"].([]any)[0].(map[string]any)["preco_nota"] != "5" {
		t.Fatalf("desconto de item dos dois lados não diverge: %v", conf)
	}
}

func TestConferenciaNotaPrecoDeItemBarato(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Conf Barato")
	r := x.c.do("POST", "/v1/produtos", produto(x.b, "Clipe", nil))
	expect(t, r, 201)
	r = x.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05", "situacao_id": x.emAberto,
		"itens": []map[string]any{{"item_id": r.M()["id"], "quantidade": "100", "custo_unit": "0,05"}}})
	expect(t, r, 201)
	conf := lerNota(x, "", nfeConferencia("04221987000125", linhaNota{"CLIPE", "100", "6.00", ""})) // 0,06 contra 0,05
	if fmt.Sprint(divergenciasDe(conf)["Clipe"]) != "[preco]" {
		t.Fatalf("20%% em item barato diverge pelo total da linha: %v", conf)
	}
}

func TestConferenciaNotaFicaRegistradaNaCompra(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Conf Registra")
	id, _ := pedidoDuasLinhas(t, x)
	xml := nfeConferencia("04221987000125", linhaNota{"ESPONJA", "8", "40.00", ""})
	lida := x.c.upload("/v1/compras/xml", "nota.xml", xml)
	expect(t, lida, 200)
	corpo := func(pedido any) map[string]any {
		return map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-06", "situacao_id": x.emAberto, "nfe_numero": "30001",
			"nfe_chave": lida.M()["nfe_chave"], "comprovante_xml": lida.M()["comprovante_xml"], "pedido_origem_id": pedido,
			"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "8", "custo_unit": "5,00"}}}
	}
	r := x.c.do("POST", "/v1/compras-produtos", corpo(id))
	expect(t, r, 201)
	ver := verCompra(t, x.c, r.M()["id"].(string))
	cf, _ := ver["conferencia"].(map[string]any)
	if ver["pedido_origem_id"] != id || cf == nil || cf["pedido_id"] != id || fmt.Sprint(divergenciasDe(cf)["Esponja"]) != "[quantidade]" {
		t.Fatalf("divergência registrada na compra: %v", ver)
	}
	// sem o vínculo (a tela o tira ao trocar o fornecedor), a mesma compra grava normalmente
	lida2 := x.c.upload("/v1/compras/xml", "nota.xml", xml)
	semVinculo := corpo(nil)
	delete(semVinculo, "pedido_origem_id")
	semVinculo["nfe_chave"], semVinculo["comprovante_xml"], semVinculo["nfe_numero"] = "", lida2.M()["comprovante_xml"], ""
	expect(t, x.c.do("POST", "/v1/compras-produtos", semVinculo), 201)
	// compra manual (sem comprovante do XML) com pedido informado: o vínculo é ignorado
	outroForn := fornecedor(t, x.c, "11222333000181", "Outro Fornecedor")
	trocado := corpo(id)
	trocado["fornecedor_id"], trocado["nfe_chave"], trocado["comprovante_xml"], trocado["nfe_numero"] = outroForn, "", "", ""
	r = x.c.do("POST", "/v1/compras-produtos", trocado)
	expect(t, r, 201) // compra manual: o vínculo é ignorado, nunca trava
	if verCompra(t, x.c, r.M()["id"].(string))["pedido_origem_id"] != nil {
		t.Fatal("compra sem XML autenticado não guarda vínculo")
	}
}

func TestConferenciaNotaPedidoComLinhaDeQuantidadeZero(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Conf Zero")
	id, _ := pedidoDuasLinhas(t, x)
	// linha com quantidade 0 não existe: o banco recusa (CHECK desde a 0007), e a conferência segue com o pedido intacto
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE compra_itens SET quantidade = 0, subtotal = 0 WHERE compra_id = $1 AND ordem = 2`, id); err == nil || !strings.Contains(err.Error(), "compra_itens_quantidade_check") {
		t.Fatalf("o banco devia recusar linha com quantidade zero: %v", err)
	}
	conf := lerNota(x, "", nfeConferencia("04221987000125", linhaNota{"ESPONJA", "10", "50.00", ""}, linhaNota{"DETERGENTE", "4", "12.00", ""}))
	if conf == nil || conf["pedido_id"] != id {
		t.Fatalf("pedido com linha zerada: %v", conf)
	}
}
