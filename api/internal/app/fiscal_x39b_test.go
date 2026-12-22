package app_test

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/br"
)

// X-39b: o pedido de venda com endereço de entrega próprio leva o local de entrega (grupo entrega da NT 2026.007 v1.11) para a NF-e gerada,
// só com a opção «Informar o local de entrega na NF-e» ligada no pedido (padrão: desligada).

var enderecoArmazemX39b = map[string]any{"cep": "13010-000", "logradouro": "Avenida do Armazém", "numero": "500", "bairro": "Distrito", "cidade": "Campinas", "uf": "SP"}

// vendaX39b cria uma venda do cliente com o endereço de entrega e a opção da nota informados.
func vendaX39b(t *testing.T, c *client, x cenarioFiscal, cliente string, endereco map[string]any, naNFe bool) string {
	t.Helper()
	corpo := map[string]any{"cliente_id": cliente, "data": br.Hoje(), "condicao": "avista",
		"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20,00"}},
		"parcelas": []map[string]any{{"vencimento": br.Hoje(), "valor": "20", "forma_id": formasPorTipo(t, c)["dinheiro"]}}}
	if endereco != nil {
		corpo["endereco_entrega"] = endereco
	}
	if naNFe {
		corpo["entrega_na_nfe"] = true
	}
	r := c.do("POST", "/v1/vendas", corpo)
	expect(t, r, 201)
	if r.M()["entrega_na_nfe"] != naNFe {
		t.Fatalf("a venda deveria devolver entrega_na_nfe=%v: %s", naNFe, r.Body)
	}
	return r.M()["id"].(string)
}

func xmlDaNota(t *testing.T, c *client, id string) string {
	t.Helper()
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	xml := c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil)
	expect(t, xml, 200)
	return string(xml.Body)
}

func TestFiscalEntregaDoPedidoLigadaGeraOGrupo(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Entrega X39b ligada", comFalsa(&sefazFalsa{}), false)
	venda := vendaX39b(t, c, x, x.cliente, enderecoArmazemX39b, true)
	r := c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": venda})
	expect(t, r, 201)
	ent, _ := r.M()["entrega"].(map[string]any)
	if ent == nil || ent["documento"] != "11444777000161" || ent["ie"] != "111222333" || ent["logradouro"] != "Avenida do Armazém" || ent["cep"] != "13010000" || ent["codigo_municipio"] != "3509502" {
		t.Fatalf("local de entrega da nota: %s", r.Body)
	}
	if r.M()["retirada"] != nil {
		t.Fatalf("a retirada nunca vem do pedido: %s", r.Body)
	}
	s := xmlDaNota(t, c, r.M()["id"].(string))
	i, j, d := strings.Index(s, "<dest>"), strings.Index(s, "<entrega>"), strings.Index(s, "<det ")
	if !(i > 0 && i < j && j < d) || !strings.Contains(s, "<entrega><CNPJ>11444777000161</CNPJ><xNome>Comercial Serra Ltda</xNome>") || !strings.Contains(s, "<IE>111222333</IE>") ||
		strings.Contains(s, "<retirada>") {
		t.Fatalf("grupo entrega no XML (dest < entrega < det): %s", s)
	}
}

func TestFiscalEntregaDoPedidoCPFSemIE(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Entrega X39b CPF", comFalsa(&sefazFalsa{}), false)
	pf := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Maria Entrega", "documento": "52998224725", "tipo_contribuinte": 9,
		"enderecos": []map[string]any{{"principal": true, "cep": "01310100", "logradouro": "Avenida Paulista", "numero": "1000", "bairro": "Bela Vista", "cidade": "São Paulo", "uf": "SP"}}})
	expect(t, pf, 201)
	r := c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": vendaX39b(t, c, x, pf.M()["id"].(string), enderecoArmazemX39b, true)})
	expect(t, r, 201)
	s := xmlDaNota(t, c, r.M()["id"].(string))
	i := strings.Index(s, "<entrega>")
	if i < 0 {
		t.Fatalf("entrega de CPF ausente: %s", s)
	}
	grupo := s[i : i+strings.Index(s[i:], "</entrega>")]
	if !strings.HasPrefix(grupo, "<entrega><CPF>52998224725</CPF>") || strings.Contains(grupo, "<IE>") {
		t.Fatalf("entrega de CPF não leva IE: %s", grupo)
	}
}

// Regra 11: sem a opção, a nota da venda é idêntica à de sempre, tenha a venda endereço de entrega ou não.
func TestFiscalEntregaDoPedidoDesligadaNaoMudaANota(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Entrega X39b desligada", comFalsa(&sefazFalsa{}), false)
	com := c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": vendaX39b(t, c, x, x.cliente, enderecoArmazemX39b, false)})
	expect(t, com, 201)
	sem := c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": vendaX39b(t, c, x, x.cliente, nil, false)})
	expect(t, sem, 201)
	if com.M()["entrega"] != nil || sem.M()["entrega"] != nil {
		t.Fatalf("sem a opção a nota não leva local de entrega: %s | %s", com.Body, sem.Body)
	}
	a, b := xmlDaNota(t, c, com.M()["id"].(string)), xmlDaNota(t, c, sem.M()["id"].(string))
	if strings.Contains(a, "<entrega>") || strings.Contains(b, "<entrega>") {
		t.Fatalf("XML sem a opção não pode ter o grupo entrega: %s", a)
	}
	// o resto do XML é o mesmo (muda só o que é próprio de cada nota: número, chave, data, cNF, DV, id)
	corta := func(s string) string { return s[strings.Index(s, "<dest>"):strings.Index(s, "</infNFe>")] }
	if corta(a) != corta(b) {
		t.Fatalf("a nota com endereço de entrega mas sem a opção mudou:\n%s\n%s", corta(a), corta(b))
	}
}

func TestFiscalEntregaDoPedidoIncompletaRecusa(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Entrega X39b incompleta", comFalsa(&sefazFalsa{}), false)
	sem := vendaX39b(t, c, x, x.cliente, nil, true) // opção ligada sem endereço de entrega
	r := c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": sem})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Informar o local de entrega na NF-e") {
		t.Fatalf("a mensagem deve dizer o que fazer: %s", r.Body)
	}
	parcial := map[string]any{"cep": "13010-000", "logradouro": "Avenida do Armazém", "cidade": "Campinas", "uf": "SP"}
	r = c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": vendaX39b(t, c, x, x.cliente, parcial, true)})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "número") || !strings.Contains(string(r.Body), "bairro") {
		t.Fatalf("deveria dizer o que falta: %s", r.Body)
	}
}

func TestFiscalEntregaDoPedidoIgualAoDestinatarioNaoGeraEAvisa(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Entrega X39b igual", comFalsa(&sefazFalsa{}), false)
	igual := map[string]any{"cep": "01310100", "logradouro": "Avenida Paulista", "numero": "1000", "bairro": "Bela Vista", "cidade": "São Paulo", "uf": "SP"}
	r := c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": vendaX39b(t, c, x, x.cliente, igual, true)})
	expect(t, r, 201)
	if info, _ := r.M()["informativos"].([]any); len(info) != 1 || !strings.Contains(info[0].(string), "igual ao endereço do destinatário") || r.M()["emitivel"] != true {
		t.Fatalf("deveria avisar, sem impedir a emissão, que o grupo não será gerado: %s", r.Body)
	}
	if s := xmlDaNota(t, c, r.M()["id"].(string)); strings.Contains(s, "<entrega>") {
		t.Fatalf("local igual ao do destinatário não gera o grupo: %s", s)
	}
}

func TestFiscalEntregaDoPedidoNFCeIgnora(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Entrega X39b NFC-e", comFalsa(&sefazFalsa{}), false)
	venda := vendaX39b(t, c, x, x.cliente, enderecoArmazemX39b, true)
	r := c.do("POST", "/v1/fiscal/nfce/de-venda", map[string]any{"pedido_id": venda})
	expect(t, r, 201)
	if r.M()["entrega"] != nil {
		t.Fatalf("a NFC-e não tem o grupo entrega: %s", r.Body)
	}
}

// A opção gravada volta na leitura da venda.
func TestVendaEntregaNaNFeGravaELe(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Entrega X39b grava")
	x := montarFiscal(t, c)
	id := vendaX39b(t, c, x, x.cliente, enderecoArmazemX39b, true)
	var lida map[string]any
	c.do("GET", "/v1/vendas/"+id, nil).JSON(&lida)
	if lida["entrega_na_nfe"] != true {
		t.Fatalf("leitura: %v", lida)
	}
}

// A IE do cliente só vai no grupo entrega quando ele é contribuinte e o local é na UF dele (opcional no TLocal).
func TestFiscalEntregaDoPedidoIEsoNaMesmaUFDeContribuinte(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Entrega X39b IE", comFalsa(&sefazFalsa{}), false)
	outraUF := map[string]any{"cep": "40020-000", "logradouro": "Rua do Porto", "numero": "10", "bairro": "Comércio", "cidade": "Salvador", "uf": "BA"}
	r := c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": vendaX39b(t, c, x, x.cliente, outraUF, true)})
	expect(t, r, 201)
	if ent, _ := r.M()["entrega"].(map[string]any); ent == nil || ent["ie"] != nil || ent["uf"] != "BA" {
		t.Fatalf("entrega em outra UF não leva a IE do cliente: %s", r.Body)
	}
	nc := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Isenta Entrega", "razao_social": "Isenta Entrega Ltda", "documento": "11222333000181", "ie": "123456789", "tipo_contribuinte": 2,
		"enderecos": []map[string]any{{"principal": true, "cep": "01310100", "logradouro": "Avenida Paulista", "numero": "1000", "bairro": "Bela Vista", "cidade": "São Paulo", "uf": "SP"}}})
	expect(t, nc, 201)
	r = c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": vendaX39b(t, c, x, nc.M()["id"].(string), enderecoArmazemX39b, true)})
	expect(t, r, 201)
	if ent, _ := r.M()["entrega"].(map[string]any); ent == nil || ent["ie"] != nil || ent["documento"] != "11222333000181" {
		t.Fatalf("cliente não contribuinte não leva IE no grupo: %s", r.Body)
	}
}
