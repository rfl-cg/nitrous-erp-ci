package app_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/itens"
)

// OE-10: embalagens, vários códigos de barras e unidades de compra e venda. O estoque fica sempre na unidade base; a embalagem converte
// a quantidade na compra, na venda, na leitura do código e na importação do XML; nenhum código se repete na empresa.

// ean monta um EAN-13 válido a partir de 12 dígitos.
func ean(base12 string) string { return itens.EAN13(base12) }

func emb(nome, sigla, fator, codigo string, extra map[string]any) map[string]any {
	m := map[string]any{"nome": nome, "sigla": sigla, "fator": fator}
	if codigo != "" {
		m["codigo_barras"] = codigo
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func embalagensDe(t *testing.T, c *client, item string) []map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/produtos/"+item+"/embalagens", nil)
	expect(t, r, 200)
	var out []map[string]any
	for _, e := range r.M()["embalagens"].([]any) {
		out = append(out, e.(map[string]any))
	}
	return out
}

func porCodigo(t *testing.T, c *client, codigo string) []map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/itens/por-codigo?codigo="+url.QueryEscape(codigo), nil)
	expect(t, r, 200)
	var out []map[string]any
	r.JSON(&out)
	return out
}

func TestEmbalagensCadastroECodigos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Embalagens")
	b := carregarBase(t, c)
	cola := ean("789100010010")
	r := c.do("POST", "/v1/produtos", produto(b, "Refrigerante Cola 2 L", map[string]any{"codigo_barras": cola}))
	expect(t, r, 201)
	p := r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Suco de Laranja 1 L", map[string]any{"codigo_barras": ean("789100020020")}))
	expect(t, r, 201)
	suco := r.M()["id"].(string)

	if len(embalagensDe(t, c, p)) != 0 {
		t.Fatal("produto novo não tem embalagem")
	}
	// caixa com 12, padrão de compra: o cadastro (OE-02) passa a ter o fator 12
	caixa := ean("178910001010")
	r = c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Caixa com 12", "cx12", "12", caixa, map[string]any{"preco_venda": "39,90", "uso": "ambos", "padrao_compra": true}))
	expect(t, r, 201)
	e := embalagensDe(t, c, p)
	if len(e) != 1 || e[0]["sigla"] != "CX12" || e[0]["fator"] != "12" || e[0]["preco_venda"] != "39.90" || e[0]["padrao_compra"] != true || e[0]["codigo_barras"] != caixa {
		t.Fatalf("embalagem: %v", e)
	}
	if r.M()["fator_compra"] != "12" {
		t.Fatalf("o cadastro leva o fator da embalagem padrão de compra: %v", r.M())
	}
	var prod map[string]any
	c.do("GET", "/v1/produtos/"+p, nil).JSON(&prod)
	if prod["fator_compra"] != "12" {
		t.Fatalf("fator_compra do cadastro: %v", prod["fator_compra"])
	}
	idCaixa := e[0]["id"].(string)

	// código repetido: o do próprio produto, o de outro produto, o de outra embalagem, e dígito verificador errado
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Pacote", "PC", "2", cola, nil)), 422)
	expect(t, c.do("POST", "/v1/produtos/"+suco+"/embalagens", emb("Pacote", "PC", "2", cola, nil)), 422)
	r = c.do("POST", "/v1/produtos/"+suco+"/embalagens", emb("Caixa suco", "CX", "12", caixa, nil))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Refrigerante Cola 2 L") {
		t.Fatalf("a mensagem diz de quem é o código: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/produtos/"+suco+"/embalagens", emb("Caixa suco", "CX", "12", "7891000100104", nil)), 422) // verificador errado
	// o código de uma embalagem também não pode virar o código de outro produto, nem novo produto
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Outro", map[string]any{"codigo_barras": caixa})), 422)
	expect(t, c.do("PUT", "/v1/produtos/"+suco, produto(b, "Suco de Laranja 1 L", map[string]any{"codigo_barras": caixa})), 422)
	// regras do cadastro da embalagem
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Zero", "ZZ", "0", "", nil)), 422)
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Repete sigla", "cx12", "6", "", nil)), 422)
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Só compra", "SC", "6", "", map[string]any{"uso": "compra", "padrao_venda": true})), 422)
	// sem código e fração (kg a granel com pacote de 0,5)
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Meio", "MEIO", "0,5", "", nil)), 201)
	// fardo de 6, de compra e venda, com código interno (não é GTIN)
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Fardo 6 × 2 L", "FD06", "6", "FARDO-06", map[string]any{"preco_venda": "20,50", "padrao_venda": true})), 201)
	// um só padrão de cada tipo: o fardo toma o padrão de compra da caixa
	expect(t, c.do("PUT", "/v1/produtos/"+p+"/embalagens/"+idCaixa, emb("Caixa com 12", "CX12", "12", caixa, map[string]any{"preco_venda": "39,90", "padrao_venda": true})), 200)
	for _, x := range embalagensDe(t, c, p) {
		if x["sigla"] == "FD06" && x["padrao_venda"] == true {
			t.Fatalf("o padrão de venda passou para a caixa: %v", x)
		}
		if x["sigla"] == "CX12" && (x["padrao_venda"] != true || x["padrao_compra"] == true) {
			t.Fatalf("caixa: %v", x)
		}
	}
	c.do("GET", "/v1/produtos/"+p, nil).JSON(&prod)
	if prod["fator_compra"] != "1" {
		t.Fatalf("sem padrão de compra o cadastro volta a 1: %v", prod["fator_compra"])
	}

	// leitura de código: a caixa traz o produto com fator 12; o código do produto, fator 1; o interno, via codigo_interno
	l := porCodigo(t, c, caixa)
	if len(l) != 1 || l[0]["item_id"] != p || l[0]["via"] != "embalagem" || l[0]["fator"] != "12" || l[0]["embalagem_sigla"] != "CX12" || l[0]["unidade_sigla"] != "UN" {
		t.Fatalf("ler a caixa: %v", l)
	}
	l = porCodigo(t, c, cola)
	if len(l) != 1 || l[0]["via"] != "produto" || l[0]["fator"] != "1" || l[0]["embalagem_id"] != nil {
		t.Fatalf("ler a unidade: %v", l)
	}
	if l = porCodigo(t, c, "FARDO-06"); len(l) != 1 || l[0]["fator"] != "6" {
		t.Fatalf("código interno da embalagem: %v", l)
	}
	if len(porCodigo(t, c, "000")) != 0 {
		t.Fatal("código desconhecido não acha nada")
	}
	// a busca dos seletores e da lista acha pelo código da caixa e diz qual embalagem
	r = c.do("GET", "/v1/itens/sugestoes?q="+caixa, nil)
	expect(t, r, 200)
	var sug []map[string]any
	r.JSON(&sug)
	if len(sug) != 1 || sug[0]["id"] != p || sug[0]["embalagem_fator"] != "12" || sug[0]["embalagem_sigla"] != "CX12" {
		t.Fatalf("sugestões pelo código da caixa: %v", sug)
	}
	if n := c.do("GET", "/v1/produtos?q="+caixa, nil).M()["total"].(float64); n != 1 {
		t.Fatalf("a lista acha pelo código da embalagem: %v", n)
	}
	// etiquetas: a embalagem com código vem na linha do produto, com o preço dela ou o da unidade × fator
	r = c.do("GET", "/v1/etiquetas/itens?q="+url.QueryEscape("refrigerante"), nil)
	expect(t, r, 200)
	var et struct {
		Items []map[string]any `json:"items"`
	}
	r.JSON(&et)
	if len(et.Items) != 1 || len(et.Items[0]["embalagens"].([]any)) != 2 {
		t.Fatalf("etiqueta com as embalagens: %s", r.Body)
	}

	// o cadastro antigo (unidade de compra + fator) vira embalagem de compra, e volta a sumir quando o fator volta a 1
	r = c.do("POST", "/v1/produtos", produto(b, "Água 500 ml", map[string]any{"unidade_compra_id": b.cx, "fator_compra": "24"}))
	expect(t, r, 201)
	agua := r.M()["id"].(string)
	e = embalagensDe(t, c, agua)
	if len(e) != 1 || e[0]["fator"] != "24" || e[0]["padrao_compra"] != true || e[0]["legado"] != true || e[0]["sigla"] != "CX" {
		t.Fatalf("embalagem do cadastro: %v", e)
	}
	expect(t, c.do("PUT", "/v1/produtos/"+agua, produto(b, "Água 500 ml", map[string]any{"unidade_compra_id": b.cx, "fator_compra": "30"})), 200)
	if e = embalagensDe(t, c, agua); len(e) != 1 || e[0]["fator"] != "30" {
		t.Fatalf("o fator do cadastro leva à embalagem: %v", e)
	}
	expect(t, c.do("PUT", "/v1/produtos/"+agua, produto(b, "Água 500 ml", nil)), 200)
	if len(embalagensDe(t, c, agua)) != 0 {
		t.Fatal("fator 1 tira a embalagem do cadastro")
	}

	// produto com variações: a embalagem vai na variação, não no pai
	r = c.do("POST", "/v1/produtos", produto(b, "Camiseta", map[string]any{"possui_variacoes": true, "variacoes": []map[string]any{{"variacao": "P"}}}))
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/produtos/"+r.M()["id"].(string)+"/embalagens", emb("Caixa", "CX", "6", "", nil)), 422)

	// excluir a embalagem devolve o código; excluir o produto também
	expect(t, c.do("DELETE", "/v1/produtos/"+p+"/embalagens/"+idCaixa, nil), 200)
	if len(porCodigo(t, c, caixa)) != 0 {
		t.Fatal("a caixa excluída não acha mais")
	}
	expect(t, c.do("POST", "/v1/produtos/"+suco+"/embalagens", emb("Caixa suco", "CX", "12", caixa, nil)), 201)
	expect(t, c.do("DELETE", "/v1/produtos/"+suco+"/embalagens/"+embalagensDe(t, c, suco)[0]["id"].(string), nil), 200)
	expect(t, c.do("DELETE", "/v1/produtos/"+suco+"/embalagens/"+idCaixa, nil), 404)
}

// A compra e a venda convertem pela embalagem; o estoque, o custo e o total seguem na unidade base.
func TestEmbalagensCompraEVenda(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Embalagens Venda")
	x := montarVendas(t, c)
	b := x.b
	forn := fornecedor(t, c, "04221987000125", "Atacado Brasil")
	r := c.do("POST", "/v1/produtos", produto(b, "Refrigerante", map[string]any{"valor_venda": "3,49", "lojas": []map[string]any{{"loja_id": b.loja, "atual": "0"}}}))
	expect(t, r, 201)
	p := r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Caixa com 12", "CX12", "12", ean("178910001010"), map[string]any{"uso": "compra"}))
	expect(t, r, 201)
	cx := embalagensDe(t, c, p)[0]["id"].(string)
	r = c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Fardo 6", "FD06", "6", "", map[string]any{"preco_venda": "20,50", "uso": "venda"}))
	expect(t, r, 201)
	var fd, outra string
	for _, e := range embalagensDe(t, c, p) {
		if e["sigla"] == "FD06" {
			fd = e["id"].(string)
		}
	}
	r = c.do("POST", "/v1/produtos", produto(b, "Outro", nil))
	expect(t, r, 201)
	outro := r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos/"+outro+"/embalagens", emb("Caixa outro", "CX", "4", "", nil))
	expect(t, r, 201)
	outra = embalagensDe(t, c, outro)[0]["id"].(string)

	// COMPRA: 5 caixas de 12 a R$ 39,90 = 60 un. a R$ 3,325 cada
	compra := func(emb any, qtd, custo string) resp {
		linha := map[string]any{"item_id": p, "quantidade": qtd, "custo_unit": custo}
		if emb != nil {
			linha["embalagem_id"] = emb
		}
		return c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05", "itens": []map[string]any{linha}})
	}
	r = compra(cx, "5", "39,90")
	expect(t, r, 201)
	if s := saldo(t, c, b.loja, p); s != "60" {
		t.Fatalf("5 caixas de 12 = 60 un. no estoque: %s", s)
	}
	cs := custosDaCompra(t, h, r.M()["id"].(string))
	if len(cs) != 1 || cs[0][0] != "60" || cs[0][1] != "3.325" {
		t.Fatalf("entrada em unidades ao custo unitário: %v", cs)
	}
	it := r.M()["itens"].([]any)[0].(map[string]any)
	if it["embalagem_id"] != cx || it["embalagem_sigla"] != "CX12" || it["fator"] != "12" || it["quantidade"] != "5" || it["unidade"] != "CX12" || it["subtotal"] != "199.50" {
		t.Fatalf("linha da compra: %v", it)
	}
	// embalagem de outro produto e embalagem só de venda numa compra são recusadas
	expect(t, compra(outra, "1", "1"), 422)
	expect(t, compra(fd, "1", "1"), 422)
	// excluir a compra estorna as 60 unidades, e não as 5 caixas
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{r.M()["id"].(string)}}), 200)
	if s := saldo(t, c, b.loja, p); s != "0" {
		t.Fatalf("estorno em unidades: %s", s)
	}
	expect(t, compra(cx, "5", "39,90"), 201) // saldo 60 de novo

	// VENDA: 2 fardos a R$ 20,50 (preço da embalagem) = 12 un.; o total é o da embalagem, sem o arredondamento da unidade
	venda := func(linha map[string]any) resp {
		linha["item_id"] = p
		return c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{linha}})
	}
	r = venda(map[string]any{"quantidade": "2", "embalagem_id": fd})
	expect(t, r, 201)
	if r.M()["total"] != "41.00" || saldo(t, c, b.loja, p) != "48" {
		t.Fatalf("venda de 2 fardos: total %v saldo %s", r.M()["total"], saldo(t, c, b.loja, p))
	}
	v := r.M()["itens"].([]any)[0].(map[string]any)
	if v["quantidade"] != "12" || v["embalagem_id"] != fd || v["embalagem_sigla"] != "FD06" || v["embalagem_fator"] != "6" || v["embalagem_quantidade"] != "2" || v["embalagem_valor"] != "20.50" || v["subtotal"] != "41.00" {
		t.Fatalf("linha da venda: %v", v)
	}
	// com preço digitado, vale o da embalagem digitado; com desconto percentual, sobre o total da embalagem
	r = venda(map[string]any{"quantidade": "1", "embalagem_id": fd, "valor_unit": "18,00", "desconto": "10", "desconto_tipo": "percentual"})
	expect(t, r, 201)
	if r.M()["total"] != "16.20" || saldo(t, c, b.loja, p) != "42" {
		t.Fatalf("preço digitado da embalagem: total %v saldo %s", r.M()["total"], saldo(t, c, b.loja, p))
	}
	// a caixa só de compra não vende; sem preço próprio, vale o preço da unidade × fator (a caixa é de compra: troca para ambos)
	expect(t, venda(map[string]any{"quantidade": "1", "embalagem_id": cx}), 422)
	expect(t, c.do("PUT", "/v1/produtos/"+p+"/embalagens/"+cx, emb("Caixa com 12", "CX12", "12", ean("178910001010"), map[string]any{"uso": "ambos"})), 200)
	r = venda(map[string]any{"quantidade": "1", "embalagem_id": cx})
	expect(t, r, 201)
	preco := c.do("GET", "/v1/vendas/"+r.M()["id"].(string), nil).M()["itens"].([]any)[0].(map[string]any)["embalagem_valor"].(string)
	if preco != "187.20" && preco != "41.88" { // 15,60 × 12 (tabela Varejo, custo 12 + 30 %) ou o valor_venda 3,49 × 12 = 41,88
		t.Fatalf("preço da caixa sem preço próprio = unidade × fator: %s", preco)
	}
	if saldo(t, c, b.loja, p) != "30" {
		t.Fatalf("a caixa baixa 12: %s", saldo(t, c, b.loja, p))
	}
	// quantidade fracionada pela embalagem de 0,5: 3 pacotes = 1,5
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Meio", "MEIO", "0,5", "", nil)), 201)
	var meio string
	for _, e := range embalagensDe(t, c, p) {
		if e["sigla"] == "MEIO" {
			meio = e["id"].(string)
		}
	}
	r = venda(map[string]any{"quantidade": "3", "embalagem_id": meio, "valor_unit": "1,00"})
	expect(t, r, 201)
	if q := r.M()["itens"].([]any)[0].(map[string]any)["quantidade"]; q != "1.5" || r.M()["total"] != "3.00" {
		t.Fatalf("fração: %v %v", q, r.M()["total"])
	}
	// editar a venda mantém a embalagem
	id := r.M()["id"].(string)
	var pv map[string]any
	c.do("GET", "/v1/vendas/"+id, nil).JSON(&pv)
	if pv["itens"].([]any)[0].(map[string]any)["embalagem_sigla"] != "MEIO" {
		t.Fatalf("leitura da venda: %v", pv["itens"])
	}
	// sem embalagem nada muda: preço e quantidade da unidade
	r = venda(map[string]any{"quantidade": "2"})
	expect(t, r, 201)
	if l := r.M()["itens"].([]any)[0].(map[string]any); l["embalagem_id"] != nil || l["quantidade"] != "2" || l["embalagem_fator"] != "" {
		t.Fatalf("linha sem embalagem: %v", l)
	}
}

const nfeEmbalagem = `<?xml version="1.0" encoding="UTF-8"?>
<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe29261104221987000125550010000211021000211021" versao="4.00">
<ide><nNF>21102</nNF><dhEmi>2026-11-05T10:00:00-03:00</dhEmi></ide>
<emit><CNPJ>04221987000125</CNPJ><xNome>ATACADO BRASIL</xNome><xFant>ATACADO</xFant><IE>203887769</IE></emit>
<det nItem="1"><prod><cProd>REF1</cProd><cEAN>%s</cEAN><xProd>REFRI COLA CX</xProd><NCM>22021000</NCM><uCom>CX</uCom><qCom>5.0000</qCom><vUnCom>39.9000</vUnCom><vProd>199.50</vProd><cEANTrib>%s</cEANTrib><uTrib>UN</uTrib><qTrib>60.0000</qTrib><vUnTrib>3.3250</vUnTrib></prod><imposto></imposto></det>
<det nItem="2"><prod><cProd>REF2</cProd><cEAN>SEM GTIN</cEAN><xProd>OUTRA COISA</xProd><NCM>22021000</NCM><uCom>CX12</uCom><qCom>2.0000</qCom><vUnCom>40.0000</vUnCom><vProd>80.00</vProd><cEANTrib>%s</cEANTrib><uTrib>UN</uTrib><qTrib>24.0000</qTrib><vUnTrib>3.3333</vUnTrib></prod><imposto></imposto></det>
<total><ICMSTot><vFrete>0.00</vFrete><vDesc>0.00</vDesc><vNF>279.50</vNF></ICMSTot></total>
<cobr><dup><nDup>001</nDup><dVenc>2026-12-05</dVenc><vDup>279.50</vDup></dup></cobr>
</infNFe></NFe></nfeProc>`

// A importação do XML casa o EAN da caixa (cEAN) com a embalagem, e o EAN tributável (cEANTrib) com a unidade.
func TestEmbalagensXMLCasaPeloEAN(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Embalagens XML")
	b := carregarBase(t, c)
	fornecedor(t, c, "04221987000125", "Atacado")
	un := ean("789100010010")
	cx := ean("178910001010")
	r := c.do("POST", "/v1/produtos", produto(b, "Refrigerante Cola", map[string]any{"codigo_barras": un}))
	expect(t, r, 201)
	p := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Caixa com 12", "CX12", "12", cx, map[string]any{"uso": "compra"})), 201)
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["xml_vincular"] = "ean"
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)

	// 1) cEAN é o da caixa: vincula à embalagem, quantidade e custo na unidade da nota (a caixa)
	r = c.upload("/v1/compras/xml", "nota.xml", []byte(fmt.Sprintf(nfeEmbalagem, cx, un, "SEM GTIN")))
	expect(t, r, 200)
	l := r.M()["itens"].([]any)[0].(map[string]any)
	if l["item_id"] != p || l["embalagem_sigla"] != "CX12" || l["embalagem_fator"] != "12" || l["embalagem_id"] == nil || l["quantidade"] != "5" || l["custo_unit"] != "39.9" {
		t.Fatalf("casou pela caixa: %v", l)
	}
	// o segundo item, sem EAN, vincula só pelo nome: sem produto, sem embalagem
	if l2 := r.M()["itens"].([]any)[1].(map[string]any); l2["item_id"] != nil {
		t.Fatalf("segunda linha: %v", l2)
	}
	// 2) cEAN é de outro produto desconhecido, mas o cEANTrib é o da unidade: vincula ao produto na unidade tributável (60 un. a 3,325)
	r = c.upload("/v1/compras/xml", "nota.xml", []byte(fmt.Sprintf(nfeEmbalagem, ean("555555555555"), un, "SEM GTIN")))
	expect(t, r, 200)
	l = r.M()["itens"].([]any)[0].(map[string]any)
	if l["item_id"] != p || l["embalagem_id"] != nil || l["quantidade"] != "60" || l["custo_unit"] != "3.325" || l["unidade"] != "UN" {
		t.Fatalf("casou pelo EAN tributável: %v", l)
	}
	// 3) vinculado por outro meio, a unidade da nota (CX12) é a sigla da embalagem de compra
	cfg["xml_vincular"] = "nome"
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	r = c.upload("/v1/compras/xml", "nota.xml", []byte(strings.ReplaceAll(fmt.Sprintf(nfeEmbalagem, "SEM GTIN", "SEM GTIN", "SEM GTIN"), "REFRI COLA CX", "REFRIGERANTE COLA")))
	expect(t, r, 200)
	l = r.M()["itens"].([]any)[0].(map[string]any)
	if l["item_id"] != p || l["embalagem_id"] != nil {
		t.Fatalf("a unidade CX não é a sigla da embalagem CX12: %v", l)
	}
	l = r.M()["itens"].([]any)[1].(map[string]any)
	if l["item_id"] != nil {
		t.Fatalf("OUTRA COISA não existe: %v", l)
	}
}

// O catálogo de campo traz as embalagens e o delta sobe o item quando uma embalagem muda; a busca acha pelo código da caixa.
func TestEmbalagensCatalogoCampoEMCP(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Embalagens")
	c := k.dono
	cx := ean("178910001010")
	expect(t, c.do("POST", "/v1/produtos/"+k.zerado+"/embalagens", emb("Caixa com 6", "CX6", "6", cx, map[string]any{"preco_venda": "30,00", "uso": "venda"})), 201)
	expect(t, c.do("POST", "/v1/produtos/"+k.zerado+"/embalagens", emb("Só compra", "SC", "10", "", map[string]any{"uso": "compra"})), 201)
	r := c.do("GET", "/v1/campo/catalogo?q="+url.QueryEscape(cx), nil)
	expect(t, r, 200)
	items := r.M()["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("a busca do campo acha pelo código da caixa: %s", r.Body)
	}
	es := items[0].(map[string]any)["embalagens"].([]any)
	if len(es) != 1 || es[0].(map[string]any)["codigo_barras"] != cx || es[0].(map[string]any)["fator"] != "6" || es[0].(map[string]any)["preco"] != "30.00" {
		t.Fatalf("embalagens no catálogo (só as de venda): %v", es)
	}
	// delta: mudar a embalagem de um produto faz ele voltar na sincronização
	time.Sleep(30 * time.Millisecond)
	marca := time.Now().UTC().Format(time.RFC3339Nano)
	time.Sleep(30 * time.Millisecond)
	if n := len(nomesCampo(c.do("GET", "/v1/campo/catalogo?desde="+url.QueryEscape(marca), nil))); n != 0 {
		t.Fatalf("nada mudou: %d", n)
	}
	idEmb := embalagensDe(t, c, k.zerado)
	var id string
	for _, e := range idEmb {
		if e["sigla"] == "CX6" {
			id = e["id"].(string)
		}
	}
	expect(t, c.do("PUT", "/v1/produtos/"+k.zerado+"/embalagens/"+id, emb("Caixa com 6", "CX6", "8", cx, map[string]any{"uso": "venda"})), 200)
	d := c.do("GET", "/v1/campo/catalogo?desde="+url.QueryEscape(marca), nil)
	expect(t, d, 200)
	if nomes := nomesCampo(d); len(nomes) != 1 || nomes[0] != "Cabo com saldo" || d.M()["items"].([]any)[0].(map[string]any)["embalagens"].([]any)[0].(map[string]any)["fator"] != "8" {
		t.Fatalf("o delta traz o item com a embalagem nova: %s", d.Body)
	}

	// MCP: leitura por qualquer código e cadastro de embalagem
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "buscar_item_por_codigo", Arguments: map[string]any{"codigo": cx}})
	if err != nil || res.IsError {
		t.Fatalf("buscar_item_por_codigo: %v %v", err, res)
	}
	if txt := textoMCP(res); !strings.Contains(txt, `"via":"embalagem"`) || !strings.Contains(txt, `"fator":"8"`) {
		t.Fatalf("buscar_item_por_codigo: %s", txt)
	}
	res, _ = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "salvar_embalagem_produto", Arguments: map[string]any{"produto_id": k.zerado, "nome": "Fardo", "sigla": "FD", "fator": "4", "codigo_barras": cx}})
	if !res.IsError { // o código já é da caixa
		t.Fatalf("o MCP respeita a unicidade do código: %v", res)
	}
	res, _ = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "salvar_embalagem_produto", Arguments: map[string]any{"produto_id": k.zerado, "nome": "Fardo", "sigla": "FD", "fator": "4"}})
	if res.IsError {
		t.Fatalf("salvar_embalagem_produto: %v", res)
	}
	res, _ = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_embalagens_produto", Arguments: map[string]any{"produto_id": k.zerado}})
	if res.IsError || !strings.Contains(textoMCP(res), `"sigla":"FD"`) {
		t.Fatalf("listar_embalagens_produto: %v", res)
	}
	// o vendedor só com ver itens lê, mas não grava
	expect(t, k.vendedor.do("GET", "/v1/produtos/"+k.zerado+"/embalagens", nil), 200)
	expect(t, k.vendedor.do("POST", "/v1/produtos/"+k.zerado+"/embalagens", emb("X", "X", "2", "", nil)), 403)
}

// Dois pedidos ao mesmo tempo para o mesmo código (embalagem × embalagem e embalagem × produto): só um entra.
func TestEmbalagensCodigoConcorrente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Embalagens Concorrencia")
	b := carregarBase(t, c)
	var ids []string
	for i := 0; i < 4; i++ {
		r := c.do("POST", "/v1/produtos", produto(b, fmt.Sprintf("Produto %d", i), nil))
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	codigo := ean("178910009990")
	var mu sync.Mutex
	var wg sync.WaitGroup
	ok := 0
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			if c.do("POST", "/v1/produtos/"+ids[i]+"/embalagens", emb("Caixa", "CX", "6", codigo, nil)).Status == 201 {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
		go func(i int) {
			defer wg.Done()
			// o mesmo código como código de barras de produto novo (a validação do service e o gatilho do banco)
			if c.do("POST", "/v1/produtos", produto(b, fmt.Sprintf("Novo %d", i), map[string]any{"codigo_barras": codigo})).Status == 201 {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM item_embalagens WHERE codigo_barras = $1) + (SELECT count(*) FROM itens WHERE codigo_barras = $1)`, codigo).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 || ok != 1 {
		t.Fatalf("o código tem um dono só: %d no banco, %d gravações aceitas", n, ok)
	}
}

// Tabela nova: uma empresa não vê, nem mexe, nas embalagens da outra, e o mesmo código vale em empresas diferentes.
func TestIsolamentoEmbalagens(t *testing.T) {
	h := setup(t)
	ca, _ := h.empresa("Mercado Embalagens A")
	ba := carregarBase(t, ca)
	cb, _ := h.empresa("Mercado Embalagens B")
	bb := carregarBase(t, cb)
	pa := func() string {
		r := ca.do("POST", "/v1/produtos", produto(ba, "Cola A", nil))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}()
	pb := func() string {
		r := cb.do("POST", "/v1/produtos", produto(bb, "Cola B", nil))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}()
	cod := ean("178910001010")
	expect(t, ca.do("POST", "/v1/produtos/"+pa+"/embalagens", emb("Caixa A", "CX", "12", cod, nil)), 201)
	// o código de A não impede o mesmo código em B
	expect(t, cb.do("POST", "/v1/produtos/"+pb+"/embalagens", emb("Caixa B", "CX", "6", cod, nil)), 201)
	if l := porCodigo(t, ca, cod); len(l) != 1 || l[0]["item_id"] != pa || l[0]["fator"] != "12" {
		t.Fatalf("A lê o seu: %v", l)
	}
	if l := porCodigo(t, cb, cod); len(l) != 1 || l[0]["item_id"] != pb || l[0]["fator"] != "6" {
		t.Fatalf("B lê o seu: %v", l)
	}
	// B não enxerga, nem altera, o produto e a embalagem de A
	expect(t, cb.do("GET", "/v1/produtos/"+pa+"/embalagens", nil), 404)
	idA := embalagensDe(t, ca, pa)[0]["id"].(string)
	expect(t, cb.do("PUT", "/v1/produtos/"+pa+"/embalagens/"+idA, emb("X", "X", "2", "", nil)), 404)
	expect(t, cb.do("PUT", "/v1/produtos/"+pb+"/embalagens/"+idA, emb("X", "X", "2", "", nil)), 404)
	expect(t, cb.do("DELETE", "/v1/produtos/"+pb+"/embalagens/"+idA, nil), 404)
	// a embalagem de A numa venda ou compra de B é recusada
	var linha = map[string]any{"item_id": pb, "quantidade": "1", "embalagem_id": idA}
	cli := cb.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Cliente B", "razao_social": "B Ltda", "documento": "11222333000181", "email": "b@nitrous.test"})
	expect(t, cli, 201)
	expect(t, cb.do("POST", "/v1/vendas", map[string]any{"cliente_id": cli.M()["id"], "data": "2026-11-08", "itens": []map[string]any{linha}}), 422)
	// no banco, o papel da aplicação sem empresa não enxerga nenhuma linha
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM item_embalagens`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("item_embalagens sem empresa: %d %v", n, err)
	}
	// e o banco recusa uma embalagem com o tenant de outra empresa e item da primeira (FK composta)
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO item_embalagens (id, tenant_id, item_id, nome, sigla, fator)
		SELECT gen_random_uuid(), (SELECT id FROM tenants WHERE nome = 'Mercado Embalagens B'), $1, 'X', 'X', 2`, pa)
	if err == nil {
		t.Fatal("a FK composta (tenant_id, item_id) tem de recusar item de outra empresa")
	}
}

// Editar outro campo de uma venda travada, ou agrupar orçamentos, não pode refazer a linha em embalagem a partir da quantidade
// base e do valor unitário arredondado: 100 cx × 12 a R$ 20,50 fecha em R$ 2.050,00 (e não R$ 2.049,96), com as colunas da embalagem.
func TestEmbalagensLinhaSobreviveAEdicaoEAgrupar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Embalagens Travada")
	x := montarVendas(t, c)
	b := x.b
	r := c.do("POST", "/v1/produtos", produto(b, "Biscoito", map[string]any{"valor_venda": "1,70", "lojas": []map[string]any{{"loja_id": b.loja, "atual": "5000"}}}))
	expect(t, r, 201)
	p := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Caixa com 12", "CX12", "12", "", map[string]any{"preco_venda": "20,50", "uso": "venda"})), 201)
	cx := embalagensDe(t, c, p)[0]["id"].(string)
	linha := map[string]any{"item_id": p, "quantidade": "100", "embalagem_id": cx}
	confere := func(quando string, m map[string]any, total string, linhas int) {
		t.Helper()
		its := m["itens"].([]any)
		if m["total"] != total || len(its) != linhas {
			t.Fatalf("%s: total %v (esperado %s), %d linhas", quando, m["total"], total, len(its))
		}
		for _, l := range its {
			l := l.(map[string]any)
			if l["embalagem_id"] != cx || l["embalagem_quantidade"] != "100" || l["embalagem_valor"] != "20.50" || l["quantidade"] != "1200" || l["subtotal"] != "2050.00" {
				t.Fatalf("%s: linha %v", quando, l)
			}
		}
	}

	// venda travada (a situação padrão lança o estoque): outro campo muda, a linha fica como foi digitada
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{linha}})
	expect(t, r, 201)
	confere("venda criada", r.M(), "2050.00", 1)
	id := r.M()["id"].(string)
	r = c.do("PUT", "/v1/vendas/"+id, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "observacoes": "Entregar de manhã", "itens": []map[string]any{linha}})
	expect(t, r, 200)
	if r.M()["observacoes"] != "Entregar de manhã" {
		t.Fatalf("o campo editado não gravou: %v", r.M()["observacoes"])
	}
	confere("venda travada editada", r.M(), "2050.00", 1)
	confere("venda travada relida", c.do("GET", "/v1/vendas/"+id, nil).M(), "2050.00", 1)
	if s := saldo(t, c, b.loja, p); s != "3800" {
		t.Fatalf("o estoque baixou 1.200 uma vez só: %s", s)
	}

	// orçamentos agrupados em um: as duas linhas seguem na embalagem
	var ids []string
	for i := 0; i < 2; i++ {
		r = c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{linha}})
		expect(t, r, 201)
		confere("orçamento", r.M(), "2050.00", 1)
		ids = append(ids, r.M()["id"].(string))
	}
	r = c.do("POST", "/v1/orcamentos/agrupar", map[string]any{"ids": ids})
	expect(t, r, 201)
	confere("orçamento agrupado", r.M(), "4100.00", 2)
}

// O código de uma embalagem só de compra não vira embalagem numa venda (e a de venda não vira numa compra): a busca e a leitura
// achem o produto, sem a embalagem. E o código de uma embalagem da variação acha o produto pai na lista.
func TestEmbalagensUsoNaBuscaECodigo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Embalagens Uso")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Detergente", nil))
	expect(t, r, 201)
	p := r.M()["id"].(string)
	cxCompra, fdVenda, cxAmbos := ean("178910002010"), ean("178910002027"), ean("178910002034")
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Caixa de compra", "CXC", "24", cxCompra, map[string]any{"uso": "compra"})), 201)
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Fardo de venda", "FDV", "6", fdVenda, map[string]any{"uso": "venda"})), 201)
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Caixa dos dois", "CXA", "12", cxAmbos, map[string]any{"uso": "ambos"})), 201)

	sug := func(codigo, uso string) []map[string]any {
		t.Helper()
		r := c.do("GET", "/v1/itens/sugestoes?q="+url.QueryEscape(codigo)+"&uso="+uso, nil)
		expect(t, r, 200)
		var l []map[string]any
		r.JSON(&l)
		return l
	}
	cod := func(codigo, uso string) []map[string]any {
		t.Helper()
		r := c.do("GET", "/v1/itens/por-codigo?codigo="+url.QueryEscape(codigo)+"&uso="+uso, nil)
		expect(t, r, 200)
		var l []map[string]any
		r.JSON(&l)
		return l
	}
	casos := []struct{ codigo, uso, sigla string }{
		{cxCompra, "compra", "CXC"}, {cxCompra, "venda", ""}, {cxCompra, "", "CXC"},
		{fdVenda, "venda", "FDV"}, {fdVenda, "compra", ""}, {fdVenda, "", "FDV"},
		{cxAmbos, "compra", "CXA"}, {cxAmbos, "venda", "CXA"},
	}
	for _, k := range casos {
		l := sug(k.codigo, k.uso)
		if len(l) != 1 || l[0]["id"] != p || l[0]["embalagem_sigla"] != k.sigla || (k.sigla == "" && (l[0]["embalagem_id"] != nil || l[0]["embalagem_fator"] != "1")) {
			t.Fatalf("sugestão do código %s para %q: %v", k.codigo, k.uso, l)
		}
		l = cod(k.codigo, k.uso)
		if len(l) != 1 || l[0]["item_id"] != p || l[0]["embalagem_sigla"] != k.sigla {
			t.Fatalf("leitura do código %s para %q: %v", k.codigo, k.uso, l)
		}
		if k.sigla == "" && (l[0]["embalagem_id"] != nil || l[0]["fator"] != "1" || l[0]["via"] != "embalagem_outro_uso") {
			t.Fatalf("código de outro uso volta como o produto, sem embalagem: %v", l)
		}
	}
	expect(t, c.do("GET", "/v1/itens/por-codigo?codigo="+cxAmbos+"&uso=troca", nil), 422)

	// a embalagem da variação: a lista de produtos acha o pai pelo código dela
	r = c.do("POST", "/v1/produtos", produto(b, "Camiseta Polo", map[string]any{"possui_variacoes": true, "variacoes": []map[string]any{{"variacao": "M"}}}))
	expect(t, r, 201)
	pai := r.M()["id"].(string)
	var pr struct {
		Variacoes []map[string]any `json:"variacoes"`
	}
	c.do("GET", "/v1/produtos/"+pai, nil).JSON(&pr)
	if len(pr.Variacoes) != 1 {
		t.Fatalf("variações: %v", pr.Variacoes)
	}
	codVar := ean("178910002041")
	expect(t, c.do("POST", "/v1/produtos/"+pr.Variacoes[0]["id"].(string)+"/embalagens", emb("Caixa M", "CXM", "6", codVar, nil)), 201)
	r = c.do("GET", "/v1/produtos?q="+codVar, nil)
	expect(t, r, 200)
	var pg struct {
		Items []map[string]any `json:"items"`
	}
	r.JSON(&pg)
	if len(pg.Items) != 1 || pg.Items[0]["id"] != pai {
		t.Fatalf("o código da embalagem da variação acha o produto pai: %s", r.Body)
	}
}
