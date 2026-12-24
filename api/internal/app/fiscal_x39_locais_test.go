package app_test

import (
	"context"
	"maps"
	"strings"
	"testing"
)

// X-39 (NT 2026.007): locais de retirada e de entrega com CNPJ/CPF e IE próprios, do rascunho ao XML autorizado.

func localArmazem() map[string]any {
	return map[string]any{"documento": "11.444.777/0001-61", "nome": "Armazém Campinas", "ie": "111.222.333.444", "cep": "13010-000", "logradouro": "Avenida do Armazém",
		"numero": "500", "bairro": "Distrito", "cidade": "Campinas", "codigo_municipio": "3509502", "uf": "SP"}
}

func TestFiscalLocaisRetiradaEntregaDoRascunhoAoXML(t *testing.T) {
	f := &sefazFalsa{}
	_, c, x := cenarioEmissao(t, "Locais X39", comFalsa(f), false)
	corpo := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
	corpo["retirada"] = localArmazem()
	cpf := maps.Clone(localArmazem())
	cpf["documento"], cpf["ie"] = "529.982.247-25", ""
	corpo["entrega"] = cpf

	r := c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	n := r.M()
	id := n["id"].(string)
	ret, ent := n["retirada"].(map[string]any), n["entrega"].(map[string]any)
	if ret["documento"] != "11444777000161" || ret["ie"] != "111222333444" || ret["cep"] != "13010000" || ent["documento"] != "52998224725" || ent["ie"] != nil {
		t.Fatalf("locais normalizados: %s", r.Body)
	}
	// a leitura traz o mesmo
	var lido map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id, nil).JSON(&lido)
	if lido["retirada"].(map[string]any)["logradouro"] != "Avenida do Armazém" || lido["entrega"] == nil {
		t.Fatalf("leitura: %v", lido)
	}

	e := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, e, 200)
	xml := c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil)
	expect(t, xml, 200)
	s := string(xml.Body)
	i, j, k, d := strings.Index(s, "<dest>"), strings.Index(s, "<retirada>"), strings.Index(s, "<entrega>"), strings.Index(s, "<det ")
	if !(i > 0 && i < j && j < k && k < d) {
		t.Fatalf("ordem dest/retirada/entrega/det no XML: %d %d %d %d", i, j, k, d)
	}
	if !strings.Contains(s, "<retirada><CNPJ>11444777000161</CNPJ><xNome>Armazém Campinas</xNome>") || !strings.Contains(s, "<IE>111222333444</IE>") || !strings.Contains(s, "<entrega><CPF>52998224725</CPF>") {
		t.Fatalf("grupos no XML: %s", s)
	}
}

func TestFiscalLocaisValidacaoENotaSemLocal(t *testing.T) {
	f := &sefazFalsa{}
	_, c, x := cenarioEmissao(t, "Locais X39 validacao", comFalsa(f), false)
	corpo := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
	ruim := maps.Clone(localArmazem())
	ruim["documento"], ruim["ie"] = "11444777000160", "12AB"
	corpo["retirada"] = ruim
	r := c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "retirada.documento") || !strings.Contains(string(r.Body), "retirada.ie") {
		t.Fatalf("erros por campo: %s", r.Body)
	}

	// sem local: nota igual à de hoje, sem grupo no XML
	n := novaNFe(t, c, x, nil)
	if n["retirada"] != nil || n["entrega"] != nil {
		t.Fatalf("nota sem local trouxe grupo: %v", n)
	}
	id := n["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	if s := string(c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil).Body); strings.Contains(s, "<retirada") || strings.Contains(s, "<entrega") {
		t.Fatalf("XML sem local gerou grupo")
	}

	// editar o rascunho põe e tira o local
	rasc := novaNFe(t, c, x, nil)
	rid := rasc["id"].(string)
	com := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
	com["entrega"] = localArmazem()
	var ed map[string]any
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+rid, com), 200)
	c.do("GET", "/v1/fiscal/nfe/"+rid, nil).JSON(&ed)
	if ed["entrega"] == nil || ed["retirada"] != nil {
		t.Fatalf("edição com entrega: %v", ed)
	}
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+rid, notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")), 200)
	ed = nil // o JSON num mapa já preenchido só acrescenta chaves: a «entrega» da leitura anterior ficaria
	c.do("GET", "/v1/fiscal/nfe/"+rid, nil).JSON(&ed)
	if ed["entrega"] != nil {
		t.Fatalf("o local devia sair ao editar sem ele: %v", ed)
	}
}

// A SEFAZ rejeita pelo CCC: o motivo oficial fica e ganha a orientação em português (cStat da NT, a confirmar na homologação).
func TestFiscalLocaisRejeicaoCCCTraduzida(t *testing.T) {
	f := &sefazFalsa{}
	_, c, x := cenarioEmissao(t, "Locais X39 rejeicao", comFalsa(f), false)
	corpo := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
	corpo["retirada"] = localArmazem()
	r := c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	f.cstat.Store(167)
	e := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, e, 200)
	m := e.M()["motivo"].(string)
	if e.M()["status"] != "rejeitada" || !strings.Contains(m, "local de retirada") || !strings.Contains(m, "inativa") || !strings.Contains(m, "Resultado de teste") {
		t.Fatalf("rejeição 167: %s", e.Body)
	}
}

func TestIsolamentoNotaLocais(t *testing.T) {
	f := &sefazFalsa{}
	h, c, x := cenarioEmissao(t, "Locais isola A", comFalsa(f), false)
	corpo := notaBody(x, "Venda de mercadoria", destCompleto, "3", "20,00")
	corpo["retirada"] = localArmazem()
	r := c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	b, _ := h.empresa("Locais isola B")
	montarFiscal(t, b)
	ctx := context.Background()
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Locais isola B'`).Scan(&tenantB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO nota_locais (tenant_id, nota_id, tipo, documento) VALUES ($1, $2, 'entrega', '11444777000161')`, tenantB, id)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM nota_locais`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou em nota_locais: %d linhas sem tenant (%v)", n, err)
	}
	expect(t, b.do("GET", "/v1/fiscal/nfe/"+id, nil), 404)
}
