package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const nfeYT01 = `<?xml version="1.0" encoding="UTF-8"?>
<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe29261104221987000125550010000311011000311016" versao="4.00">
<ide><nNF>31101</nNF><dhEmi>2026-11-05T10:00:00-03:00</dhEmi></ide>
<emit><CNPJ>04221987000125</CNPJ><xNome>DISTRIBUIDORA SUL LTDA</xNome><xFant>SUL</xFant><IE>203887769</IE></emit>
<det nItem="1"><prod><cProd>CAN-77</cProd><cEAN>7896000000026</cEAN><xProd>CANETA AZUL CX C/50</xProd><NCM>96081000</NCM><CEST>2800100</CEST><uCom>CX</uCom><qCom>4.0000</qCom><vUnCom>20.0000</vUnCom><vProd>80.00</vProd></prod><imposto></imposto></det>
<det nItem="2"><prod><cProd>LIMP-1</cProd><cEAN>SEM GTIN</cEAN><xProd>DETERGENTE 500ML</xProd><NCM>34022000</NCM><uCom>UN</uCom><qCom>10</qCom><vUnCom>3.00</vUnCom><vProd>30.00</vProd></prod><imposto></imposto></det>
<total><ICMSTot><vFrete>0.00</vFrete><vDesc>0.00</vDesc><vNF>110.00</vNF></ICMSTot></total>
<cobr><dup><nDup>001</nDup><dVenc>2026-12-05</dVenc><vDup>110.00</vDup></dup></cobr>
</infNFe></NFe></nfeProc>`

// YT-01: item da NF-e sem cadastro vira produto novo (com os dados do XML e o código do fornecedor) ou é ignorado
// (uso e consumo: só o financeiro). Confere custo, estoque e contas a pagar de cada caminho.
func TestItemNFeSemCadastro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Papelaria YT01")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Distribuidora Sul")

	r := c.upload("/v1/compras/xml", "nota.xml", []byte(nfeYT01))
	expect(t, r, 200)
	x := r.M()
	xi := x["itens"].([]any)
	i1, i2 := xi[0].(map[string]any), xi[1].(map[string]any)
	if i1["item_id"] != nil || i2["item_id"] != nil || i1["cest"] != "2800100" || i1["ean"] != "7896000000026" || i1["custo_unit"] != "20" {
		t.Fatalf("leitura: %s", r.Body)
	}

	// cadastrar como produto novo
	r = c.do("POST", "/v1/produtos/da-nfe", map[string]any{"nome": i1["nome"], "ncm": i1["ncm"], "cest": i1["cest"], "unidade": i1["unidade"],
		"ean": i1["ean"], "custo": i1["custo_unit"], "fornecedor_id": forn, "codigo_no_fornecedor": i1["codigo"]})
	expect(t, r, 201)
	novo := r.M()
	nid := novo["id"].(string)
	if novo["nome"] != "CANETA AZUL CX C/50" || novo["ncm"] != "96081000" || novo["cest"] != "2800100" || novo["codigo_barras"] != "7896000000026" ||
		novo["unidade_sigla"] != "CX" || novo["custo"] != "20.00" {
		t.Fatalf("produto novo: %s", r.Body)
	}
	fs := novo["fornecedores"].([]any)
	if len(fs) != 1 || fs[0].(map[string]any)["fornecedor_id"] != forn || fs[0].(map[string]any)["codigo_no_fornecedor"] != "CAN-77" {
		t.Fatalf("código do fornecedor: %v", fs)
	}
	// outro produto não pode repetir o EAN: o segundo cadastro segue sem o código de barras, em vez de falhar
	r = c.do("POST", "/v1/produtos/da-nfe", map[string]any{"nome": "Caneta azul (outra)", "ean": i1["ean"], "unidade": "UN"})
	expect(t, r, 201)
	if r.M()["codigo_barras"] != "" {
		t.Fatalf("EAN repetido: %s", r.Body)
	}
	// unidade que não existe no cadastro é criada; EAN inválido é descartado
	r = c.do("POST", "/v1/produtos/da-nfe", map[string]any{"nome": "Peça rara", "unidade": "JG", "ean": "7896000000010"})
	expect(t, r, 201)
	if r.M()["unidade_sigla"] != "JG" || r.M()["codigo_barras"] != "" {
		t.Fatalf("unidade nova / EAN inválido: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/produtos/da-nfe", map[string]any{"nome": " "}), 422)

	// ignorar (uso e consumo): serviço genérico, o mesmo nas duas vezes
	r = c.do("POST", "/v1/servicos/uso-consumo", nil)
	expect(t, r, 200)
	uc := r.M()["id"].(string)
	r = c.do("POST", "/v1/servicos/uso-consumo", nil)
	expect(t, r, 200)
	if r.M()["id"] != uc || r.M()["tipo"] != "servico" {
		t.Fatalf("serviço de uso e consumo: %s", r.Body)
	}

	// a compra: produto novo (4 × 20 = 80, entra no estoque) + detergente ignorado (30, só financeiro)
	compra := map[string]any{"fornecedor_id": forn, "data_emissao": x["data_emissao"], "nfe_numero": x["nfe_numero"], "nfe_chave": x["nfe_chave"],
		"comprovante_xml": x["comprovante_xml"],
		"itens": []map[string]any{
			{"item_id": nid, "quantidade": "4", "custo_unit": "20", "n_item_xml": 1},
			{"item_id": uc, "quantidade": "10", "custo_unit": "3", "n_item_xml": 2, "uso_consumo": true, "detalhes": "DETERGENTE 500ML"},
		}}
	r = c.do("POST", "/v1/compras-produtos", compra)
	expect(t, r, 201)
	cp := r.M()
	id := cp["id"].(string)
	if cp["total"] != "110.00" || cp["estoque_lancado"] != true {
		t.Fatalf("compra: %s", r.Body)
	}
	itens := cp["itens"].([]any)
	l2 := itens[1].(map[string]any)
	if itens[0].(map[string]any)["uso_consumo"] != false || l2["uso_consumo"] != true || l2["tipo"] != "servico" || l2["detalhes"] != "DETERGENTE 500ML" {
		t.Fatalf("a escolha por item não ficou gravada: %v", itens)
	}
	// estoque: só o produto novo entra (4), ao custo da nota; o serviço não gera movimento nem produto
	if s := saldo(t, c, b.loja, nid); s != "4" {
		t.Fatalf("estoque do produto novo: %s", s)
	}
	if cs := custosDaCompra(t, h, id); len(cs) != 1 || cs[0] != [2]string{"4", "20"} {
		t.Fatalf("movimentos de estoque: %v", cs)
	}
	var p map[string]any
	c.do("GET", "/v1/produtos/"+nid, nil).JSON(&p)
	if p["custo"] != "20.00" {
		t.Fatalf("custo do produto novo: %v", p["custo"])
	}
	// financeiro: a conta a pagar inclui o item ignorado (80 + 30)
	cs := contasDaOrigem(t, c, "pagar", "compra", id)
	if len(cs) != 1 || cs[0]["valor"] != "110.00" || cs[0]["entidade_id"] != forn {
		t.Fatalf("contas a pagar: %v", cs)
	}
	// a escolha vem de volta ao reabrir a compra
	r = c.do("GET", "/v1/compras-produtos/"+id, nil)
	expect(t, r, 200)
	if r.M()["itens"].([]any)[1].(map[string]any)["uso_consumo"] != true {
		t.Fatalf("reabrir: %s", r.Body)
	}
	// «uso e consumo» só vale para serviço: um produto não pode ser marcado
	compra["nfe_chave"] = strings.Repeat("8", 44)
	compra["itens"] = []map[string]any{{"item_id": nid, "quantidade": "1", "custo_unit": "20", "uso_consumo": true}}
	expect(t, c.do("POST", "/v1/compras-produtos", compra), 422)

	// permissões: sem criar produto não cadastra; sem importar compras não pede o serviço genérico
	sem, _ := usuarioNoGrupo(t, h, c, "Comprador", []string{"estoque.compras.ver", "estoque.compras.criar", "itens.produtos.ver"})
	expect(t, sem.do("POST", "/v1/produtos/da-nfe", map[string]any{"nome": "Nada"}), 403)
	pode, _ := usuarioNoGrupo(t, h, c, "Importador", []string{"estoque.compras.importar", "estoque.compras.criar", "itens.produtos.ver", "itens.produtos.criar"})
	expect(t, pode.do("POST", "/v1/produtos/da-nfe", map[string]any{"nome": "Grampeador", "unidade": "UN"}), 201)
	expect(t, pode.do("POST", "/v1/servicos/uso-consumo", nil), 200)
	semImp, _ := usuarioNoGrupo(t, h, c, "Leitor", []string{"estoque.compras.ver", "itens.produtos.ver"})
	expect(t, semImp.do("POST", "/v1/servicos/uso-consumo", nil), 403)

	// MCP: as mesmas ações, com o escopo de escrita
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "cadastrar_produto_da_nfe", Arguments: map[string]any{"nome": "DETERGENTE 500ML", "unidade": "UN", "custo": "3"}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"nome":"DETERGENTE 500ML"`) {
		t.Fatalf("cadastrar_produto_da_nfe: %v %+v", err, res)
	}
	res, err = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "servico_uso_consumo", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), uc) {
		t.Fatalf("servico_uso_consumo: %v %+v", err, res)
	}
}
