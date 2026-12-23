package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

// Data de saída informada pela API continua na nota depois de uma nova gravação (a tela reenvia o que leu).
func TestFiscalNotaDataDeSaida(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Data de Saida")
	x := montarFiscal(t, c)
	corpo := notaBody(x, "Venda de mercadoria", destCompleto, "1", "10,00")
	corpo["emissao"], corpo["data_saida"] = "2026-12-01T10:00", "2026-12-01T15:30"
	r := c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	saida := func(m map[string]any) {
		t.Helper()
		v, _ := m["data_saida"].(string)
		q, err := time.Parse(time.RFC3339, v)
		if err != nil || !q.Equal(time.Date(2026, 12, 1, 18, 30, 0, 0, time.UTC)) {
			t.Fatalf("data de saída: %q %v", v, err)
		}
	}
	saida(r.M())
	id := r.M()["id"].(string)
	r = c.do("PUT", "/v1/fiscal/nfe/"+id, corpo)
	expect(t, r, 200)
	saida(r.M())
}

// Saída anterior à hora do envio (rejeição 506): a emissão é recusada no campo, sem reservar nada e sem mexer na data.
func TestFiscalDataDeSaidaNaEmissao(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Mercado Saida na Emissao", comFalsa(&sefazFalsa{}), false)
	sp, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	cria := func(saida string, extra map[string]any) map[string]any {
		t.Helper()
		corpo := notaBody(x, "Venda de mercadoria", destCompleto, "1", "10,00")
		if saida != "" {
			corpo["data_saida"] = saida
		}
		for k, v := range extra {
			corpo[k] = v
		}
		r := c.do("POST", "/v1/fiscal/nfe", corpo)
		expect(t, r, 201)
		return r.M()
	}
	conferir := func(id string) string {
		t.Helper()
		r := c.do("GET", "/v1/fiscal/nfe/"+id+"/conferir", nil)
		expect(t, r, 200)
		return string(r.Body)
	}

	// rascunho antigo e saída «agora» digitada antes do envio
	for _, saida := range []string{"2026-01-10T10:00", time.Now().In(sp).Add(-time.Minute).Format("2006-01-02T15:04")} {
		n := cria(saida, nil)
		id := n["id"].(string)
		if !strings.Contains(conferir(id), `"campo":"data_saida"`) {
			t.Fatalf("a conferência deveria apontar a saída %s", saida)
		}
		r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), `"data_saida"`) || !strings.Contains(string(r.Body), "anterior à hora da emissão") {
			t.Fatalf("recusa: %s", r.Body)
		}
		r = c.do("GET", "/v1/fiscal/nfe/"+id, nil)
		if r.M()["status"] != "rascunho" || r.M()["emissao_incerta"] != false || r.M()["data_saida"] != n["data_saida"] {
			t.Fatalf("a nota não pode mudar: %s", r.Body)
		}
		r = c.do("POST", "/v1/fiscal/nfe/emitir-lote", map[string]any{"ids": []string{id}})
		expect(t, r, 200)
		if !strings.Contains(string(r.Body), "data_saida") {
			t.Fatalf("lote: %s", r.Body)
		}
	}
	// saída futura e sem saída emitem
	for _, saida := range []string{"2030-01-10T10:00", ""} {
		r := c.do("POST", "/v1/fiscal/nfe/"+cria(saida, nil)["id"].(string)+"/emitir", nil)
		expect(t, r, 200)
		if r.M()["status"] != "autorizada" {
			t.Fatalf("saída %q: %s", saida, r.Body)
		}
	}
	// nota de entrada não tem essa regra
	if id := cria("2026-01-10T10:00", map[string]any{"tipo_operacao": 0})["id"].(string); strings.Contains(conferir(id), `"campo":"data_saida"`) {
		t.Fatal("a entrada não compara a saída com a emissão")
	}
}

// «Ajustar total»: os valores da nota inteira rateados pelos itens, centavo a centavo, com os impostos do cálculo de sempre.
func TestFiscalNotaAjustarTotal(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Ajuste Total")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	sem := map[string]any{"aliquota": "0"}
	r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "ICMS 18 do ajuste", "regras": []map[string]any{{"ufs": []string{},
		"icms": map[string]any{"situacao": "00", "origem": 0, "aliquota": "18"}, "ipi": map[string]any{"situacao": ""},
		"pis": map[string]any{"situacao": "01", "aliquota": "0.65"}, "cofins": map[string]any{"situacao": "01", "aliquota": "3"},
		"ibscbs": map[string]any{"situacao": "000", "classificacao": "000001", "cbs": sem, "ibs_estadual": sem, "ibs_municipal": map[string]any{}}}}})
	expect(t, r, 201)
	grupo := r.M()["id"].(string)
	item := func(valor string, extra map[string]any) map[string]any {
		m := map[string]any{"item_id": x.arroz, "grupo_id": grupo, "quantidade": "1", "valor_unit": valor}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	corpo := func(itens []map[string]any, ajuste map[string]any) map[string]any {
		m := map[string]any{"natureza_id": x.natureza["Venda de mercadoria"], "destinatario": destCompleto, "emissao": "2026-12-01T10:00", "itens": itens}
		if ajuste != nil {
			m["ajuste_total"] = ajuste
		}
		return m
	}
	tres := []map[string]any{item("10,00", nil), item("10,00", nil), item("10,00", map[string]any{"outras": "2,00"})}
	campo := func(n map[string]any, k string) []string {
		var out []string
		for _, i := range n["itens"].([]any) {
			out = append(out, i.(map[string]any)[k].(string))
		}
		return out
	}

	r = c.do("POST", "/v1/fiscal/nfe", corpo(tres, map[string]any{"frete": "0,10", "seguro": "1.00", "desconto": "3,00"}))
	expect(t, r, 201)
	n := r.M()
	tot := n["totais"].(map[string]any)
	if tot["frete"] != "0.10" || tot["seguro"] != "1.00" || tot["desconto"] != "3.00" || tot["outras"] != "2.00" {
		t.Fatalf("totais: %v", tot)
	}
	for k, quer := range map[string]string{"frete": "0.04 0.03 0.03", "seguro": "0.34 0.33 0.33", "desconto": "1.00 1.00 1.00", "outras": "0.00 0.00 2.00"} {
		if got := strings.Join(campo(n, k), " "); got != quer {
			t.Errorf("rateio de %s: %s, esperado %s", k, got, quer)
		}
	}
	// base = produtos + frete + seguro + outras - desconto
	if tot["base_icms"] != "30.10" || tot["icms"] != "5.41" || tot["total"] != "30.10" {
		t.Fatalf("base recalculada: %v", tot)
	}
	// o mesmo que digitar os valores item a item
	um := []map[string]any{item("10,00", map[string]any{"frete": "0.04", "seguro": "0.34", "desconto": "1.00"}), item("10,00", map[string]any{"frete": "0.03", "seguro": "0.33", "desconto": "1.00"}),
		item("10,00", map[string]any{"frete": "0.03", "seguro": "0.33", "desconto": "1.00", "outras": "2,00"})}
	calc := c.do("POST", "/v1/fiscal/nfe/calcular", corpo(um, nil))
	expect(t, calc, 200)
	a, _ := json.Marshal(n["itens"])
	b, _ := json.Marshal(calc.M()["itens"])
	if !bytes.Equal(a, b) {
		t.Fatalf("itens diferentes do cálculo item a item:\n%s\n%s", a, b)
	}

	// "0" zera; ausente mantém o que cada item trazia
	id := n["id"].(string)
	r = c.do("PUT", "/v1/fiscal/nfe/"+id, corpo(um, map[string]any{"desconto": "0"}))
	expect(t, r, 200)
	if tot := r.M()["totais"].(map[string]any); tot["desconto"] != "0.00" || tot["frete"] != "0.10" || tot["outras"] != "2.00" {
		t.Fatalf("zerar só o desconto: %v", tot)
	}

	for nome, ajuste := range map[string]map[string]any{"3 casas": {"frete": "0.105"}, "negativo": {"frete": "-1"}, "texto": {"frete": "abc"}} {
		r = c.do("POST", "/v1/fiscal/nfe", corpo(tres, ajuste))
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "ajuste_total.frete") {
			t.Fatalf("%s: %s", nome, r.Body)
		}
	}
	r = c.do("POST", "/v1/fiscal/nfe", corpo([]map[string]any{item("0", nil)}, map[string]any{"frete": "5"}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "ajuste_total.frete") {
		t.Fatalf("sem valor para ratear: %s", r.Body)
	}

	// MCP: o mesmo campo no cálculo
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "calcular_nota_fiscal", Arguments: map[string]any{"modelo": 55, "nota": corpo(tres, map[string]any{"frete": "0.10"})}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"frete":"0.04"`) {
		t.Fatalf("MCP: %v %+v", err, res)
	}
}

// DANFE do fornecedor montado do XML, com a permissão de ver notas de compra e a de imprimir nota fiscal.
func TestFiscalDanfeNotaDeCompra(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado DANFE Compra")
	montarFiscal(t, c)
	imp := c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{
		{"com.xml", xmlNFeTeste("04221987000125", "ATACADO BRASIL", cnpjLoja, "Mercado Fiscal Ltda", 71, true)},
		{"sem.xml", xmlNFeTeste("04221987000125", "ATACADO BRASIL", cnpjLoja, "Mercado Fiscal Ltda", 72, false)},
	})
	expect(t, imp, 200)
	det := imp.M()["detalhes"].([]any)
	id := det[0].(map[string]any)["nota_id"].(string)
	semProt := det[1].(map[string]any)["nota_id"].(string)
	rota := func(id string) string { return "/v1/fiscal/notas-compras/" + id + "/danfe/pdf" }

	texto := func(r resp) string {
		t.Helper()
		expect(t, r, 200)
		if !bytes.HasPrefix(r.Body, []byte("%PDF-")) || r.Header.Get("Content-Type") != "application/pdf" || !strings.Contains(r.Header.Get("Content-Disposition"), "-danfe.pdf") {
			t.Fatalf("resposta PDF inválida: %v", r.Header)
		}
		p, err := pdfkittest.Paginas(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(p, "\n")
	}
	pdf := texto(c.do("GET", rota(id), nil))
	for _, quer := range []string{"ATACADO BRASIL", "Produto do XML", "135000000000001", "Nota de teste", "HOMOLOGA"} {
		if !strings.Contains(pdf, quer) {
			t.Errorf("o DANFE deveria trazer %q", quer)
		}
	}
	if !strings.Contains(texto(c.do("GET", rota(semProt), nil)), "XML SEM PROTOCOLO") {
		t.Error("o XML sem protocolo sai com o aviso")
	}

	// protocolo de outra nota e assinatura que não confere nunca saem como DANFE limpo
	ruins := c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{
		{"outra.xml", bytes.Replace(xmlNFeTeste("04221987000125", "ATACADO BRASIL", cnpjLoja, "Mercado Fiscal Ltda", 73, true), []byte("<chNFe>"+chaveTeste("04221987000125", 55, 1, 73)), []byte("<chNFe>"+chaveTeste("04221987000125", 55, 1, 99)), 1)},
		{"assinada.xml", bytes.Replace(xmlNFeTeste("04221987000125", "ATACADO BRASIL", cnpjLoja, "Mercado Fiscal Ltda", 74, true), []byte("</infNFe>"), []byte(`</infNFe><Signature xmlns="http://www.w3.org/2000/09/xmldsig#"><SignedInfo/><SignatureValue>AAAA</SignatureValue></Signature>`), 1)},
	})
	expect(t, ruins, 200)
	det = ruins.M()["detalhes"].([]any)
	outraNota := texto(c.do("GET", rota(det[0].(map[string]any)["nota_id"].(string)), nil))
	if !strings.Contains(outraNota, "PROTOCOLO DE OUTRA NOTA") || strings.Contains(outraNota, "135000000000001") {
		t.Error("o protocolo de outra nota não pode sair como autorização desta")
	}
	if !strings.Contains(texto(c.do("GET", rota(det[1].(map[string]any)["nota_id"].(string)), nil)), "ASSINATURA DO XML") {
		t.Error("a assinatura inválida sai com o aviso")
	}

	// outra loja da mesma empresa
	rl := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial DANFE"})
	expect(t, rl, 201)
	rg := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "DANFE da filial", "permissoes": []string{"fiscal.compras.ver", "fiscal.notas.ver"}})
	expect(t, rg, 201)
	email := fmt.Sprintf("danfefilial%d@nitrous.test", seq.Add(1))
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Usuário da filial", "email": email, "lojas": []string{rl.M()["id"].(string)},
		"horario": map[string]any{"entrada": "00:00", "inicio_almoco": "12:00", "fim_almoco": "12:00", "saida": "23:59", "dias": []int{0, 1, 2, 3, 4, 5, 6}},
		"acesso":  map[string]any{"permitir": true, "grupo_id": rg.M()["id"].(string), "senha": "senha-do-grupo-123"}}), 201)
	expect(t, login(t, h, email, "senha-do-grupo-123").do("GET", rota(id), nil), 403)

	expect(t, h.anon().do("GET", rota(id), nil), 401)
	outra, _ := h.empresa("Outra empresa DANFE compra")
	expect(t, outra.do("GET", rota(id), nil), 404)
	soCompras, _ := usuarioNoGrupo(t, h, c, "So compras", []string{"fiscal.compras.ver"})
	expect(t, soCompras.do("GET", rota(id), nil), 403)
	soNotas, _ := usuarioNoGrupo(t, h, c, "So notas", []string{"fiscal.notas.ver"})
	expect(t, soNotas.do("GET", rota(id), nil), 403)
	ambos, _ := usuarioNoGrupo(t, h, c, "Compras e notas", []string{"fiscal.compras.ver", "fiscal.notas.ver"})
	expect(t, ambos.do("GET", rota(id), nil), 200)

	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "baixar_danfe_pdf", Arguments: map[string]any{"id": id, "compra": true}})
	if err != nil || res.IsError {
		t.Fatalf("MCP: %+v %v", res, err)
	}
	var saida struct {
		PDF string `json:"pdf_base64"`
	}
	if err := json.Unmarshal([]byte(textoMCP(res)), &saida); err != nil {
		t.Fatal(err)
	}
	if dados, err := base64.StdEncoding.DecodeString(saida.PDF); err != nil || !bytes.HasPrefix(dados, []byte("%PDF-")) {
		t.Fatal("MCP deveria devolver o PDF")
	}
}

// «Ver cadastro» na nota: a leitura diz em qual lista está o destinatário cadastrado.
func TestFiscalNotaDestinatarioPapel(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Papel do Destinatario")
	x := montarFiscal(t, c)
	r := c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "1", "10,00"))
	expect(t, r, 201)
	if r.M()["destinatario_papel"] != "cliente" {
		t.Fatalf("papel: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", destCompleto, "1", "10,00"))
	expect(t, r, 201)
	if r.M()["destinatario_papel"] != nil {
		t.Fatalf("destinatário digitado não tem cadastro: %s", r.Body)
	}
}

// «Vincular produtos por» código do produto e por código e nome: o código do fornecedor primeiro e, na dúvida, sem vínculo.
func TestEstoqueXMLVinculaPorCodigo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado XML por codigo")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Atacado")
	outroForn := fornecedor(t, c, "11444777000161", "Outro atacado")
	cria := func(nome string, extra map[string]any) string {
		t.Helper()
		r := c.do("POST", "/v1/produtos", produto(b, nome, extra))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	configura := func(vincular, porCodigo string) map[string]any {
		t.Helper()
		cfg["xml_vincular"], cfg["xml_vincular_codigo"] = vincular, porCodigo
		delete(cfg, "atualizado_em")
		r := c.do("PUT", "/v1/estoque/configuracoes", cfg)
		expect(t, r, 200)
		return r.M()
	}
	// o segundo item troca de código conforme o caso; ean é o código de barras da primeira linha
	linhas := func(codigo2, ean string) []any {
		t.Helper()
		x := strings.Replace(fmt.Sprintf(nfeEmbalagem, ean, "SEM GTIN", "SEM GTIN"), "<cProd>REF2</cProd>", "<cProd>"+codigo2+"</cProd>", 1)
		r := c.upload("/v1/compras/xml", "nota.xml", []byte(x))
		expect(t, r, 200)
		var out []any
		for _, l := range r.M()["itens"].([]any) {
			out = append(out, l.(map[string]any)["item_id"])
		}
		return out
	}

	// o campo novo só vale junto de «código no fornecedor», que é o que a versão anterior continua lendo
	if r := configura("codigo_fornecedor", "codigo"); r["xml_vincular"] != "codigo_fornecedor" || r["xml_vincular_codigo"] != "codigo" {
		t.Fatalf("configuração: %v", r)
	}
	if r := configura("nome", "codigo"); r["xml_vincular_codigo"] != nil {
		t.Fatalf("o refinamento sai com outro modo: %v", r)
	}

	p := cria("Refri Cola Cx", map[string]any{"codigo": "REF1"})
	curto := cria("Nome bem diferente", map[string]any{"codigo": "REF2"})
	longo := cria("Outro nome ainda", map[string]any{"codigo": "REFRI-000200"})
	cria("OUTRA COISA sem codigo", nil) // o nome da nota está contido neste: os modos por código nunca caem no nome

	configura("codigo_fornecedor", "codigo")
	// código curto: com o nome igual vincula; sozinho, não
	if got := linhas("REF2", "SEM GTIN"); got[0] != p || got[1] != nil {
		t.Fatalf("código curto: %v", got)
	}
	if got := linhas("REFRI-000200", "SEM GTIN"); got[1] != longo {
		t.Fatalf("código longo sozinho: %v", got)
	}
	configura("codigo_fornecedor", "codigo_nome")
	if got := linhas("REFRI-000200", "SEM GTIN"); got[0] != p || got[1] != nil {
		t.Fatalf("código e nome: %v", got)
	}

	// EAN que contradiz o do produto: sem vínculo pelo código sozinho
	configura("codigo_fornecedor", "codigo")
	barras := cria("Produto com barras", map[string]any{"codigo": "REFRI-000300", "codigo_barras": ean("789100010010")})
	outroEAN := strings.Replace(fmt.Sprintf(nfeEmbalagem, "SEM GTIN", "SEM GTIN", ean("555555555555")), "<cProd>REF2</cProd><cEAN>SEM GTIN</cEAN>", "<cProd>REFRI-000300</cProd><cEAN>"+ean("444444444444")+"</cEAN>", 1)
	r := c.upload("/v1/compras/xml", "nota.xml", []byte(outroEAN))
	expect(t, r, 200)
	if id := r.M()["itens"].([]any)[1].(map[string]any)["item_id"]; id != nil || barras == "" {
		t.Fatalf("EAN diferente: %v", id)
	}

	// o mesmo código registrado para outro fornecedor em outro produto: ambíguo
	amb := cria("Do outro fornecedor", map[string]any{"fornecedores": []map[string]any{{"fornecedor_id": outroForn, "codigo_no_fornecedor": "REFRI-000200"}}})
	if got := linhas("REFRI-000200", "SEM GTIN"); got[1] != nil {
		t.Fatalf("código ambíguo (%s): %v", amb, got)
	}

	// o código registrado para este fornecedor vale antes do código do produto, nos dois modos
	hist := cria("Produto do fornecedor", map[string]any{"fornecedores": []map[string]any{{"fornecedor_id": forn, "codigo_no_fornecedor": "REF2"}}})
	for _, modo := range []string{"codigo", "codigo_nome"} {
		configura("codigo_fornecedor", modo)
		if got := linhas("REF2", "SEM GTIN"); got[1] != hist || got[1] == curto {
			t.Fatalf("%s com histórico: %v", modo, got)
		}
	}
}

// Fontes de impressão: 6 a 15 px (o 16 do A4 já gravado segue aceito).
func TestVendasFontesDeImpressao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Fontes")
	var cfg map[string]any
	c.do("GET", "/v1/vendas-config", nil).JSON(&cfg)
	salva := func(a4, cupom, status int) {
		t.Helper()
		cfg["fonte_a4"], cfg["fonte_cupom"] = a4, cupom
		delete(cfg, "atualizado_em")
		expect(t, c.do("PUT", "/v1/vendas-config", cfg), status)
	}
	salva(6, 6, 200)
	salva(16, 15, 200)
	salva(5, 10, 422)
	salva(17, 10, 422)
	salva(12, 5, 422)
	salva(12, 16, 422)
}
