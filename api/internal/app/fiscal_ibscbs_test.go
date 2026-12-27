package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// IBS e CBS (X-12): o cálculo vem do motor da Receita (fiscal/ibscbs) e só vai ao XML quando a loja (regime normal) liga «emitir».

func regraIBSCBS(classificacao string) map[string]any {
	return map[string]any{"ufs": []string{}, "icms": map[string]any{"situacao": "00", "origem": 0, "aliquota": "18"}, "ipi": map[string]any{"situacao": ""},
		"pis": map[string]any{"situacao": "49"}, "cofins": map[string]any{"situacao": "49"},
		"ibscbs": map[string]any{"situacao": "000", "classificacao": classificacao, "cbs": map[string]any{}, "ibs_estadual": map[string]any{}, "ibs_municipal": map[string]any{}}}
}

func notaIBSCBS(t *testing.T, c *client, x cenarioFiscal, classificacao string) (map[string]any, string) {
	t.Helper()
	r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Normal IBS " + classificacao, "regras": []map[string]any{regraIBSCBS(classificacao)}})
	expect(t, r, 201)
	g := r.M()["id"].(string)
	b := notaBody(x, "Venda de mercadoria", destCompleto, "5", "20.00")
	b["itens"].([]map[string]any)[0]["grupo_id"] = g
	return b, g
}

func TestFiscalIBSCBSRegimeNormalCalculaEEmite(t *testing.T) {
	f := &sefazFalsa{}
	h, c, x := cenarioEmissao(t, "IBS CBS Normal", comFalsa(f), false)
	// As alíquotas conferidas aqui são as de teste de 2026: a data de emissão fica fixa.
	comRelogio(h, f, time.Date(2026, 12, 20, 10, 0, 0, 0, time.FixedZone("BRT", -3*3600)))
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	var cfg map[string]any
	c.do("GET", "/v1/fiscal/config", nil).JSON(&cfg)
	if cfg["ibscbs_modo"] != "informativo" {
		t.Fatalf("o padrão das lojas é informativo (sem ir ao XML): %v", cfg["ibscbs_modo"])
	}
	corpo, _ := notaIBSCBS(t, c, x, "000001")

	// Cálculo: base unificada = 100 − ICMS 18 = 82; CBS 0,9% = 0,738 → 0,74; IBS da UF 0,1% = 0,082 → 0,08 (HALF_EVEN, 2 casas).
	r := c.do("POST", "/v1/fiscal/nfe/calcular", corpo)
	expect(t, r, 200)
	ib := r.M()["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)["ibscbs"].(map[string]any)
	if ib["estado"] != "CALCULADO" || ib["base"] != "82.00" || ib["valor_cbs"] != "0.74" || ib["valor_ibs_uf"] != "0.08" || ib["valor_ibs_mun"] != "0.00" || ib["valor_ibs"] != "0.08" || ib["informativo"] != false {
		t.Fatalf("ibscbs do item: %v", ib)
	}
	if m := ib["cbs"].(map[string]any)["memoria"].(string); !strings.Contains(m, "Tributação integral") || !strings.Contains(m, "0,90%") {
		t.Fatalf("memória de cálculo: %q", m)
	}
	if _, tem := r.M()["totais"].(map[string]any)["ibscbs"]; tem {
		t.Fatalf("em informativo os totais da nota não mudam (IBSCBSTot só existe em «emitir»): %v", r.M()["totais"])
	}

	// Informativo: emite e o XML NÃO leva o grupo.
	r = c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	if xml := string(c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil).Body); strings.Contains(xml, "IBSCBS") {
		t.Fatalf("modo informativo não pode ir ao XML: %s", xml)
	}

	if d := c.do("GET", "/v1/fiscal/nfe/"+id+"/danfe", nil).M(); d["rtc"] != nil {
		t.Fatalf("DANFE informativo trouxe dados RTC: %v", d["rtc"])
	}

	// Emitir: o XML leva IBSCBS no item e IBSCBSTot no total; o DANFE mostra os totais.
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "ibscbs_modo": "emitir"})), 200)
	r = c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	if tot, _ := r.M()["totais"].(map[string]any)["ibscbs"].(map[string]any); tot == nil || tot["base"] != "82.00" || tot["cbs"] != "0.74" || tot["ibs"] != "0.08" {
		t.Fatalf("totais IBS/CBS em emitir: %v", r.M()["totais"])
	}
	id = r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	xml := string(c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil).Body)
	for _, quer := range []string{"<IBSCBS><CST>000</CST><cClassTrib>000001</cClassTrib><gIBSCBS><vBC>82.00</vBC>", "<pIBSUF>0.10</pIBSUF>", "<vIBSUF>0.08</vIBSUF>", "<vIBS>0.08</vIBS>", "<pCBS>0.90</pCBS>", "<vCBS>0.74</vCBS>", "<IBSCBSTot><vBCIBSCBS>82.00</vBCIBSCBS>"} {
		if !strings.Contains(xml, quer) {
			t.Fatalf("o XML devia conter %s: %s", quer, xml)
		}
	}
	var d map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id+"/danfe", nil).JSON(&d)
	if t2, ok := d["totais"].(map[string]any)["ibscbs"].(map[string]any); !ok || t2["cbs"] != "0.74" {
		t.Fatalf("o DANFE devia trazer os totais de IBS/CBS: %v", d["totais"])
	}
	rtc, _ := d["rtc"].(map[string]any)
	item, _ := d["itens"].([]any)[0].(map[string]any)["rtc"].(map[string]any)
	if rtc["crt"] != "3" || rtc["cbs"] != "0.74" || rtc["ibs_uf"] != "0.08" || item["classificacao"] != "000001" || item["aliq_cbs"] != "0.90" {
		t.Fatalf("DANFE deve ler totais e item do XML: %v, %v", rtc, item)
	}

}

// Emitir IBS/CBS só existe no regime normal; e cClassTrib errado nunca vira grupo silenciosamente omitido: a emissão para.
func TestFiscalIBSCBSBloqueios(t *testing.T) {
	f := &sefazFalsa{}
	_, c, x := cenarioEmissao(t, "IBS CBS Bloqueios", comFalsa(f), false)
	r := c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "ibscbs_modo": "emitir"}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "ibscbs_modo") {
		t.Fatalf("o erro devia apontar ibscbs_modo: %s", r.Body)
	}
	// Informativo nunca impede emitir: o erro fica no item (ibscbs.erros) e a nota sai como sempre, sem IBS/CBS no XML.
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	corpo, _ := notaIBSCBS(t, c, x, "999999") // cClassTrib que não existe
	r = c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	if r.M()["emitivel"] != true || len(r.M()["avisos"].([]any)) != 0 {
		t.Fatalf("em informativo o erro de IBS/CBS não pode bloquear a nota: %s", r.Body)
	}
	if ib := r.M()["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)["ibscbs"].(map[string]any); ib["estado"] != "INCONSISTENCIA_ENTRADA" {
		t.Fatalf("o erro devia aparecer no item: %v", ib)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+r.M()["id"].(string)+"/emitir", nil), 200)
	if f.autorizar.Load() != 1 {
		t.Fatalf("a nota informativa devia ter ido à SEFAZ: %d", f.autorizar.Load())
	}
	f.autorizar.Store(0)

	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "ibscbs_modo": "emitir"})), 200)
	r = c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	ib := r.M()["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)["ibscbs"].(map[string]any)
	if ib["estado"] != "INCONSISTENCIA_ENTRADA" || !strings.Contains(ib["erros"].([]any)[0].(string), "REG-005") {
		t.Fatalf("ibscbs com erro: %v", ib)
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	if r.Status != 422 && r.Status != 409 {
		t.Fatalf("a emissão devia parar: %d %s", r.Status, r.Body)
	}
	if !strings.Contains(string(r.Body), "IBS/CBS") || f.autorizar.Load() != 0 {
		t.Fatalf("a mensagem devia citar IBS/CBS e nada vai à SEFAZ: %s (envios %d)", r.Body, f.autorizar.Load())
	}
}

// O cálculo informativo da loja do Simples Nacional não muda: sem IBS/CBS na nota e sem valores em 2026.
func TestFiscalIBSCBSSimplesContinuaInformativo(t *testing.T) {
	f := &sefazFalsa{}
	_, c, x := cenarioEmissao(t, "IBS CBS Simples", comFalsa(f), false)
	r := c.do("POST", "/v1/fiscal/nfe/calcular", notaBody(x, "Venda de mercadoria", destCompleto, "5", "20.00"))
	expect(t, r, 200)
	ib := r.M()["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)["ibscbs"].(map[string]any)
	if ib["informativo"] != true || ib["valor_cbs"] != "0.00" || ib["valor_ibs_uf"] != "0.00" {
		t.Fatalf("Simples: %v", ib)
	}
}

// O MCP e a API explicam o cálculo pelo mesmo service.
func TestFiscalIBSCBSExplicar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("IBS CBS Explicar")
	r := c.do("POST", "/v1/fiscal/ibscbs/explicar", map[string]any{"uf": "BA", "cst": "200", "classificacao": "200032", "ncm": "24021000", "base": "200", "data": "2026-11-23"})
	expect(t, r, 200)
	m := r.M()
	cbs := m["cbs"].(map[string]any)
	if m["estado"] != "CALCULADO" || cbs["valor"] != "0.72" || cbs["reducao"] != "60" || cbs["aliquota_efetiva"] != "0.36" || m["valor_ibs"] != "0.08" || !strings.Contains(m["versao_base"].(string), "1.7.2") {
		t.Fatalf("explicação: %v", m)
	}
	r = c.do("POST", "/v1/fiscal/ibscbs/explicar", map[string]any{"uf": "BA", "cst": "200", "classificacao": "999999", "base": "200", "data": "2026-11-23"})
	expect(t, r, 200)
	if r.M()["estado"] != "INCONSISTENCIA_ENTRADA" || !strings.Contains(r.M()["erros"].([]any)[0].(string), "REG-005") {
		t.Fatalf("erro esperado: %v", r.M())
	}
	expect(t, c.do("POST", "/v1/fiscal/ibscbs/explicar", map[string]any{"uf": "BA", "cst": "000", "classificacao": "000001", "base": "abc"}), 422)
}

func TestFiscalIBSCBSMCPExplicar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("IBS CBS MCP")
	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente IBS", "escopos": []string{"mcp:read"}})
	expect(t, r, 201)
	s, err := mcpSession(t, h, r.M()["chave"].(string))
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "explicar_ibscbs", Arguments: map[string]any{"uf": "BA", "cst": "000", "classificacao": "000001", "ncm": "22021000", "base": "100", "data": "2026-11-23"}})
	if err != nil || res.IsError {
		t.Fatalf("explicar_ibscbs: %v %s", err, textoMCP(res))
	}
	if txt := textoMCP(res); !strings.Contains(txt, `"estado":"CALCULADO"`) || !strings.Contains(txt, "Tributação integral") {
		t.Fatalf("explicação pelo MCP: %s", txt)
	}
}

// Imposto Seletivo (a partir de 2027): o motor ainda não o calcula. Em «emitir» o item com NCM sujeito ao IS bloqueia a emissão
// se o emitente for contribuinte; em «informativo» só aparece o aviso no item.
func TestFiscalIBSCBSImpostoSeletivoBloqueiaEmissao2027(t *testing.T) {
	f := &sefazFalsa{}
	_, c, x := cenarioEmissao(t, "IBS CBS IS 2027", comFalsa(f), false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	regra := regraIBSCBS("000001")
	regra["ibscbs"].(map[string]any)["cbs"] = map[string]any{"aliquota": "8.8"}
	regra["ibscbs"].(map[string]any)["ibs_estadual"] = map[string]any{"aliquota": "0.05"}
	regra["ibscbs"].(map[string]any)["ibs_municipal"] = map[string]any{"aliquota": "0.05"}
	r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Normal IBS 2027", "regras": []map[string]any{regra}})
	expect(t, r, 201)
	grupo := r.M()["id"].(string)
	corpo := func(ncm string) map[string]any {
		b := notaBody(x, "Venda de mercadoria", destCompleto, "5", "20.00")
		it := b["itens"].([]map[string]any)[0]
		it["grupo_id"], it["ncm"] = grupo, ncm
		b["emissao"] = "2027-03-10T10:00"
		return b
	}
	item := func(r resp) map[string]any {
		return r.M()["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)["ibscbs"].(map[string]any)
	}

	// A revenda (CFOP 5102) calcula normalmente no modo emitir, com o padrão da loja (não contribuinte).
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "ibscbs_modo": "emitir"})), 200)
	for _, ncm := range []string{"24021000", "24022000"} {
		b := corpo(ncm)
		b["itens"].([]map[string]any)[0]["cfop"] = "5102"
		r = c.do("POST", "/v1/fiscal/nfe/calcular", b)
		expect(t, r, 200)
		if ib := item(r); ib["estado"] != "CALCULADO" || r.M()["emitivel"] != true || strings.Contains(string(r.Body), "REG-NI-006") {
			t.Fatalf("o NCM %s em revenda não deve travar IBS/CBS: %s", ncm, r.Body)
		}
	}
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "contribuinte_is": true, "ibscbs_modo": "informativo"})), 200)

	// Informativo: o aviso fica em ibscbs.erros, a nota continua emitível e o XML não leva IBS/CBS.
	r = c.do("POST", "/v1/fiscal/nfe/calcular", corpo("24021000"))
	expect(t, r, 200)
	if r.M()["emitivel"] != true || len(r.M()["avisos"].([]any)) != 0 {
		t.Fatalf("em informativo o IS não pode bloquear a nota: %s", r.Body)
	}
	if ib := item(r); ib["estado"] != "CALCULADO" || !strings.Contains(strings.Join(anyStrings(ib["erros"]), " "), "REG-NI-006") {
		t.Fatalf("o aviso do IS devia estar no item: %v", ib)
	}

	// Emitir: o item com NCM do IS fica NAO_IMPLEMENTADO e a emissão para; um NCM sem IS passa (REG-NI-006 só onde há IS).
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "ibscbs_modo": "emitir"})), 200)
	r = c.do("POST", "/v1/fiscal/nfe", corpo("24021000"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if ib := item(r); ib["estado"] != "NAO_IMPLEMENTADO" || r.M()["emitivel"] != false || !strings.Contains(string(r.Body), "REG-NI-006") {
		t.Fatalf("emitir com IS devia bloquear: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	if (r.Status != 422 && r.Status != 409) || !strings.Contains(string(r.Body), "Imposto Seletivo") || f.autorizar.Load() != 0 {
		t.Fatalf("a emissão devia parar citando o Imposto Seletivo: %d %s (envios %d)", r.Status, r.Body, f.autorizar.Load())
	}
	// NCM só com IS ad rem (cigarros 24022000, sem linha ad valorem) também bloqueia, e com a nota em 2026 nenhum dos dois bloqueia.
	r = c.do("POST", "/v1/fiscal/nfe", corpo("24022000"))
	expect(t, r, 201)
	if ib := item(r); ib["estado"] != "NAO_IMPLEMENTADO" || r.M()["emitivel"] != false || !strings.Contains(string(r.Body), "REG-NI-006") {
		t.Fatalf("NCM com IS ad rem devia bloquear a emissão: %s", r.Body)
	}
	for _, ncm := range []string{"24021000", "24022000"} {
		b := corpo(ncm)
		b["emissao"] = "2026-12-20T10:00"
		r = c.do("POST", "/v1/fiscal/nfe/calcular", b)
		expect(t, r, 200)
		if strings.Contains(string(r.Body), "REG-NI-006") {
			t.Fatalf("em 2026 o NCM %s não tem Imposto Seletivo: %s", ncm, r.Body)
		}
	}
	r = c.do("POST", "/v1/fiscal/nfe/calcular", corpo("10063021"))
	expect(t, r, 200)
	if ib := item(r); ib["estado"] != "CALCULADO" || strings.Contains(string(r.Body), "REG-NI-006") {
		t.Fatalf("NCM sem IS devia calcular normalmente: %v", ib)
	}
	// O PUT sem o campo preserva a opção; falso explícito desliga.
	r = c.do("GET", "/v1/fiscal/config", nil)
	expect(t, r, 200)
	if r.M()["contribuinte_is"] != true {
		t.Fatalf("a configuração de contribuinte foi perdida: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "contribuinte_is": false})), 200)
	r = c.do("POST", "/v1/fiscal/nfe/calcular", corpo("24021000"))
	expect(t, r, 200)
	if ib := item(r); ib["estado"] != "CALCULADO" || r.M()["emitivel"] != true || strings.Contains(string(r.Body), "REG-NI-006") {
		t.Fatalf("a configuração desligada devia liberar o item: %s", r.Body)
	}

}

// indPres 5 (presencial fora do estabelecimento) só exige o cMunFGIBS (que ainda não é gerado) quando a nota não leva o endereço do destinatário (E05)
// nem o local de entrega (G01), como no leiauteNFe_v4.00.xsd: com endereço a nota passa; sem endereço (NFC-e sem destinatário) bloqueia em «emitir».
func TestFiscalIBSCBSIndPres5SoBloqueiaSemEndereco(t *testing.T) {
	f := &sefazFalsa{}
	_, c, x := cenarioEmissao(t, "IBS CBS IndPres 5", comFalsa(f), false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "csc": "CSC-DE-TESTE-0123456789"})), 200)
	corpo, grupo := notaIBSCBS(t, c, x, "000001") // NF-e com destCompleto (tem endereço)
	corpo["presenca"] = 5
	// NFC-e sem destinatário: sem endereço, sem entrega.
	nfce := func(dest map[string]any) map[string]any {
		b := notaBody(x, "Venda balcão", dest, "1", "100")
		b["itens"].([]map[string]any)[0]["grupo_id"] = grupo
		b["pagamentos"] = []map[string]any{{"meio": "01", "valor": "100.00"}}
		b["presenca"] = 5
		return b
	}

	// Informativo nunca bloqueia, com ou sem endereço.
	r := c.do("POST", "/v1/fiscal/nfe/calcular", corpo)
	expect(t, r, 200)
	if r.M()["emitivel"] != true {
		t.Fatalf("em informativo a presença 5 não bloqueia: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfce", nfce(nil))
	expect(t, r, 201)
	if r.M()["emitivel"] != true || strings.Contains(string(r.Body), "cMunFGIBS") {
		t.Fatalf("em informativo a presença 5 sem endereço não bloqueia: %s", r.Body)
	}

	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "csc": "CSC-DE-TESTE-0123456789", "ibscbs_modo": "emitir"})), 200)
	// Com endereço do destinatário (NF-e): passa, o XML levaria o enderDest e a SEFAZ não pede o cMunFGIBS.
	r = c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	if r.M()["emitivel"] != true || strings.Contains(string(r.Body), "cMunFGIBS") {
		t.Fatalf("indPres 5 com endereço do destinatário devia passar: %s", r.Body)
	}
	id := r.M()["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	// NFC-e com destinatário que tem logradouro: passa também.
	r = c.do("POST", "/v1/fiscal/nfce", nfce(destCompleto))
	expect(t, r, 201)
	if r.M()["emitivel"] != true || strings.Contains(string(r.Body), "cMunFGIBS") {
		t.Fatalf("NFC-e com endereço do destinatário devia passar: %s", r.Body)
	}
	// Sem endereço nem entrega: bloqueia explicando o cMunFGIBS, e a emissão para antes de qualquer envio.
	antes := f.autorizar.Load()
	r = c.do("POST", "/v1/fiscal/nfce", nfce(nil))
	expect(t, r, 201)
	id = r.M()["id"].(string)
	if r.M()["emitivel"] != false || !strings.Contains(string(r.Body), "cMunFGIBS") {
		t.Fatalf("indPres 5 sem endereço em emitir devia bloquear explicando cMunFGIBS: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
	if (r.Status != 422 && r.Status != 409) || !strings.Contains(string(r.Body), "cMunFGIBS") || f.autorizar.Load() != antes {
		t.Fatalf("a emissão devia parar: %d %s (envios %d)", r.Status, r.Body, f.autorizar.Load()-antes)
	}
	// Com a presença comum a mesma nota (sem endereço) emite normalmente.
	b := nfce(nil)
	b["presenca"] = 1
	r = c.do("POST", "/v1/fiscal/nfce", b)
	expect(t, r, 201)
	if r.M()["emitivel"] != true {
		t.Fatalf("presença 1 devia ser emitível: %s", r.Body)
	}
}

// Item sem grupo de tributação (o grupo da natureza só vale em homologação, por exemplo): a nota avisa e não emite, em qualquer modo.
func TestFiscalIBSCBSItemSemGrupoBloqueiaEmissao(t *testing.T) {
	f := &sefazFalsa{}
	h, c, x := cenarioEmissao(t, "IBS CBS Sem Grupo", comFalsa(f), false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "ibscbs_modo": "emitir"})), 200)
	corpo, grupo := notaIBSCBS(t, c, x, "000001")
	delete(corpo["itens"].([]map[string]any)[0], "grupo_id") // vale o grupo da natureza
	var nat map[string]any
	c.do("GET", "/v1/fiscal/naturezas/"+x.natureza["Venda de mercadoria"], nil).JSON(&nat)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE fiscal_grupos SET somente_homologacao = true WHERE id = $1`, nat["grupo_id"]); err != nil {
		t.Fatal(err)
	}
	_ = grupo
	r := c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if r.M()["emitivel"] != false || !strings.Contains(string(r.Body), "Sem grupo de tributação") {
		t.Fatalf("item sem grupo devia bloquear a nota: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	if (r.Status != 422 && r.Status != 409) || f.autorizar.Load() != 0 {
		t.Fatalf("a emissão devia parar: %d %s (envios %d)", r.Status, r.Body, f.autorizar.Load())
	}
}
