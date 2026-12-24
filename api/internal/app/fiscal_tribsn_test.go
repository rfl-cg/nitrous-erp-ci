package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// X-30b (NT 2026.005): gTribSN e atividade do Simples (cAtivSN) por item na loja CRT 1, a partir de 01/01/2027.

func grupoSimplesIBSCBS(t *testing.T, c *client) string {
	t.Helper()
	regra := map[string]any{"ufs": []string{}, "icms": map[string]any{"situacao": "102", "origem": 0}, "ipi": map[string]any{"situacao": ""},
		"pis": map[string]any{"situacao": "49"}, "cofins": map[string]any{"situacao": "49"},
		"ibscbs": map[string]any{"situacao": "000", "classificacao": "000001", "cbs": map[string]any{}, "ibs_estadual": map[string]any{}, "ibs_municipal": map[string]any{}}}
	r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Simples IBS CBS", "regras": []map[string]any{regra}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// Três itens: venda (atividade da loja), transferência (90 sugerido a partir de 2027) e venda com a atividade trocada no item (02).
func notaSimplesTribSN(x cenarioFiscal, grupo, emissao string) map[string]any {
	b := notaBody(x, "Venda de mercadoria", destCompleto, "5", "20.00")
	b["emissao"] = emissao
	b["itens"] = []map[string]any{
		{"item_id": x.arroz, "quantidade": "5", "valor_unit": "20.00", "grupo_id": grupo},
		{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20.00", "grupo_id": grupo, "cfop": "5152"},
		{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20.00", "grupo_id": grupo, "atividade_sn": "02"},
	}
	return b
}

func itensDe(r resp) []map[string]any {
	var out []map[string]any
	for _, i := range r.M()["itens"].([]any) {
		out = append(out, i.(map[string]any))
	}
	return out
}

func ibscbsDe(it map[string]any) map[string]any {
	return it["impostos"].(map[string]any)["ibscbs"].(map[string]any)
}

func TestFiscalTribSNConfig(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Simples gTribSN Config")
	montarFiscal(t, c)
	for nome, corpo := range map[string]map[string]any{
		"CRT 1 sem as alíquotas do PGDAS": {"crt": 1, "ibscbs_modo": "emitir"},
		"CRT 2 (sublimite)":               {"crt": 2, "ibscbs_modo": "emitir", "ibscbs_sn_p_ibs": "0.5", "ibscbs_sn_p_cbs": "1.2"},
	} {
		r := c.do("PUT", "/v1/fiscal/config", configBody(corpo))
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "ibscbs_modo") {
			t.Fatalf("%s: o erro devia apontar ibscbs_modo: %s", nome, r.Body)
		}
	}
	r := c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "ibscbs_regime": 1, "ibscbs_modo": "emitir", "ibscbs_sn_p_ibs": "0.5", "ibscbs_sn_p_cbs": "1.2"}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "ibscbs_regime") {
		t.Fatalf("regime regular com emitir devia apontar o regime: %s", r.Body)
	}
	// A chave fica desligada por padrão (informativo) e liga com as alíquotas do PGDAS.
	var cfg map[string]any
	c.do("GET", "/v1/fiscal/config", nil).JSON(&cfg)
	if cfg["ibscbs_modo"] != "informativo" {
		t.Fatalf("padrão: %v", cfg["ibscbs_modo"])
	}
	// Sem a atividade do Simples gravada, «emitir» é recusado: o cAtivSN define o cálculo do gTribSN.
	r = c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "ibscbs_modo": "emitir", "ibscbs_sn_p_ibs": "0.5", "ibscbs_sn_p_cbs": "1.2"}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "atividade_sn") || !strings.Contains(string(r.Body), "grave a atividade do Simples") {
		t.Fatalf("emitir sem atividade: %s", r.Body)
	}
	// As alíquotas do PGDAS vão ao gTribSN com até 4 casas (TDec_0302_04RTC).
	r = c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "atividade_sn": "01", "ibscbs_modo": "emitir", "ibscbs_sn_p_ibs": "1.23456", "ibscbs_sn_p_cbs": "1.2"}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "ibscbs_sn_p_ibs") || !strings.Contains(string(r.Body), "4 casas decimais") {
		t.Fatalf("5 casas: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "atividade_sn": "01", "ibscbs_modo": "emitir", "ibscbs_sn_p_ibs": "0.5", "ibscbs_sn_p_cbs": "1.2345"})), 200)
	// Apagar a atividade com a chave ligada também é barrado.
	r = c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "limpar_atividade_sn": true, "ibscbs_sn_p_ibs": "0.5", "ibscbs_sn_p_cbs": "1.2345"}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "atividade_sn") {
		t.Fatalf("apagar a atividade com emitir: %s", r.Body)
	}
	// Limpar as alíquotas com a chave ligada é barrado.
	r = c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "PGDAS") {
		t.Fatalf("sem alíquotas com emitir ligado: %s", r.Body)
	}
}

func TestFiscalTribSNCalculoEAtividadePorItem(t *testing.T) {
	f := &sefazFalsa{}
	h, c, x := cenarioEmissao(t, "Simples gTribSN", comFalsa(f), false)
	emissaoEm2026(h) // os cálculos de 2027 informam a data; o envio «de hoje» abaixo é de 2026
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "atividade_sn": "01", "ibscbs_modo": "emitir", "ibscbs_sn_p_ibs": "0.5", "ibscbs_sn_p_cbs": "1.2"})), 200)
	grupo := grupoSimplesIBSCBS(t, c)

	// 01/01/2027: cada item leva o grupo do Simples; a transferência leva 90 (fora da receita bruta, valores zero).
	r := c.do("POST", "/v1/fiscal/nfe/calcular", notaSimplesTribSN(x, grupo, "2027-01-01T00:00"))
	expect(t, r, 200)
	if r.M()["exige_atividade_sn"] != true {
		t.Fatalf("a nota devia pedir a atividade por item: %s", r.Body)
	}
	itens := itensDe(r)
	esperado := []struct {
		atividade, valorIBS, valorCBS string
		sugerida                      bool
	}{{"01", "0.50", "1.20", false}, {"90", "0.00", "0.00", true}, {"02", "0.10", "0.24", false}}
	for i, e := range esperado {
		g := ibscbsDe(itens[i])
		sn, _ := g["simples"].(map[string]any)
		if itens[i]["atividade_sn_nota"] != e.atividade || (itens[i]["atividade_sn_sugerida"] == true) != e.sugerida || g["emite"] != true || sn == nil ||
			sn["valor_ibs"] != e.valorIBS || sn["valor_cbs"] != e.valorCBS || sn["aliquota_ibs"] != "0.5" || sn["aliquota_cbs"] != "1.2" || g["situacao"] != "000" || g["classificacao"] != "000001" {
			t.Fatalf("item %d: atividade %v (sugerida %v), ibscbs %v", i+1, itens[i]["atividade_sn_nota"], itens[i]["atividade_sn_sugerida"], g)
		}
	}
	if len(itens[0]["impostos"].(map[string]any)["bloqueios_emissao"].([]any)) > 0 {
		t.Fatalf("item sem bloqueio: %v", itens[0]["impostos"])
	}
	tot := r.M()["totais"].(map[string]any)["ibscbs"].(map[string]any)
	if tot["ibs_sn"] != "0.60" || tot["cbs_sn"] != "1.44" {
		t.Fatalf("totais do gTribSN: %v", tot)
	}

	// 31/12/2026, 23h59: nada do Simples na nota e nada de 90 sugerido (rule 11: o XML de 2026 não muda).
	r = c.do("POST", "/v1/fiscal/nfe/calcular", notaSimplesTribSN(x, grupo, "2026-12-31T23:59"))
	expect(t, r, 200)
	itens = itensDe(r)
	for i, quer := range []string{"01", "01", "02"} {
		if g := ibscbsDe(itens[i]); g["emite"] == true || g["simples"] != nil || itens[i]["atividade_sn_nota"] != quer || itens[i]["atividade_sn_sugerida"] == true {
			t.Fatalf("31/12/2026, item %d: atividade %v, ibscbs %v", i+1, itens[i]["atividade_sn_nota"], g)
		}
	}
	if _, tem := r.M()["totais"].(map[string]any)["ibscbs"]; tem {
		t.Fatalf("31/12/2026 não tem IBSCBSTot: %v", r.M()["totais"])
	}

	// A escolha do item é gravada e volta na leitura; vazio = automática.
	r = c.do("POST", "/v1/fiscal/nfe", notaSimplesTribSN(x, grupo, "2027-01-01T00:00"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	lida := c.do("GET", "/v1/fiscal/nfe/"+id, nil)
	expect(t, lida, 200)
	for i, quer := range []any{nil, nil, "02"} {
		if itensDe(lida)[i]["atividade_sn"] != quer {
			t.Fatalf("item %d gravado com atividade %v", i+1, itensDe(lida)[i]["atividade_sn"])
		}
	}
	var gravada string
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT coalesce(string_agg(coalesce(atividade_sn, '-'), ',' ORDER BY ordem), '') FROM nota_itens WHERE nota_id = $1`, id).Scan(&gravada); err != nil || gravada != "-,-,02" {
		t.Fatalf("nota_itens.atividade_sn: %q, %v", gravada, err)
	}
	// Valor fora da lista é recusado com o campo do item.
	ruim := notaSimplesTribSN(x, grupo, "2027-01-01T00:00")
	ruim["itens"].([]map[string]any)[0]["atividade_sn"] = "05"
	expect(t, c.do("POST", "/v1/fiscal/nfe/calcular", ruim), 422)

	// Informativo em 2027: o cálculo do Simples aparece, mas não vai à nota (Emite falso, sem IBSCBSTot).
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "atividade_sn": "01", "ibscbs_modo": "informativo", "ibscbs_sn_p_ibs": "0.5", "ibscbs_sn_p_cbs": "1.2"})), 200)
	r = c.do("POST", "/v1/fiscal/nfe/calcular", notaSimplesTribSN(x, grupo, "2027-01-01T00:00"))
	expect(t, r, 200)
	if g := ibscbsDe(itensDe(r)[0]); g["emite"] == true || g["simples"] == nil {
		t.Fatalf("informativo: %v", g)
	}
	if _, tem := r.M()["totais"].(map[string]any)["ibscbs"]; tem {
		t.Fatalf("informativo não tem IBSCBSTot: %v", r.M()["totais"])
	}

	// Emissão hoje (antes de 2027) com a chave ligada: o XML sai como sempre, sem IBSCBS nem gTribSN.
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "atividade_sn": "01", "ibscbs_modo": "emitir", "ibscbs_sn_p_ibs": "0.5", "ibscbs_sn_p_cbs": "1.2"})), 200)
	hoje := notaBody(x, "Venda de mercadoria", destCompleto, "5", "20.00")
	hoje["itens"].([]map[string]any)[0]["grupo_id"] = grupo
	r = c.do("POST", "/v1/fiscal/nfe", hoje)
	expect(t, r, 201)
	id = r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	if xml := string(c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil).Body); strings.Contains(xml, "IBSCBS") || strings.Contains(xml, "gTribSN") {
		t.Fatalf("antes de 2027 o XML não muda: %s", xml)
	}

	// MCP: calcular_nota_fiscal recebe a atividade por item e devolve o cAtivSN de cada item.
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "calcular_nota_fiscal", Arguments: map[string]any{"nota": notaSimplesTribSN(x, grupo, "2027-01-01T00:00")}})
	if err != nil || res.IsError {
		t.Fatalf("calcular_nota_fiscal: %v %v", err, res)
	}
	var calc struct {
		Itens []struct {
			AtividadeSN     string `json:"atividade_sn"`
			AtividadeSNNota string `json:"atividade_sn_nota"`
		} `json:"itens"`
	}
	if err := json.Unmarshal([]byte(textoMCP(res)), &calc); err != nil {
		t.Fatalf("%v: %s", err, textoMCP(res))
	}
	if len(calc.Itens) != 3 || calc.Itens[1].AtividadeSNNota != "90" || calc.Itens[2].AtividadeSN != "02" || calc.Itens[2].AtividadeSNNota != "02" {
		t.Fatalf("MCP: %s", textoMCP(res))
	}
}

// Revisão da X-30b: loja CRT 1 em «emitir» devolve, em 2027, um item cuja nota de origem foi emitida no regime normal (IBSCBS sem gTribSN).
// A devolução sai sem o grupo IBSCBS, com aviso e sem bloqueio (NT 2026.005 §2.4), em vez de pedir para recalcular para sempre.
func TestFiscalTribSNDevolucaoDeOrigemDoRegimeNormal(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Simples devolução regime normal")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "ibscbs_modo": "emitir"})), 200)
	corpo, _ := notaIBSCBS(t, c, x, "000001")
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "5", "valor_unit": "20"}}})
	expect(t, r, 201)
	pedido := r.M()["id"].(string)
	origemAutorizada(t, h, c, pedido, corpo)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "atividade_sn": "01", "ibscbs_modo": "emitir", "ibscbs_sn_p_ibs": "0.5", "ibscbs_sn_p_cbs": "1.2"})), 200)
	r = c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": pedido, "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "2"}}})
	expect(t, r, 201)
	r = c.do("POST", rotaNFeDevolucao, map[string]any{"id": r.M()["id"], "tipo": "venda"})
	expect(t, r, 200)
	n := r.M()
	edicao := map[string]any{"natureza_id": n["natureza_id"], "destinatario": n["destinatario"], "emissao": "2027-01-05T10:00",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "20"}}}
	r = c.do("PUT", "/v1/fiscal/nfe/"+n["id"].(string), edicao)
	expect(t, r, 200)
	for range 2 { // a segunda gravação não repete o aviso
		item := itensDe(r)[0]
		g := ibscbsDe(item)
		avisos := item["impostos"].(map[string]any)["avisos"].([]any)
		if g["emite"] == true || (g["estado"] != nil && g["estado"] != "") || g["simples"] != nil || len(avisos) != 1 || !strings.Contains(avisos[0].(string), "sem o grupo IBSCBS") {
			t.Fatalf("a devolução devia sair sem o grupo IBSCBS, com um aviso: %v %v", g, avisos)
		}
		if item["atividade_sn"] != nil {
			t.Fatalf("sem gTribSN na origem a atividade fica automática (o 90 da devolução sai no XML): %v", item["atividade_sn"])
		}
		for _, b := range r.M()["bloqueios_emissao"].([]any) {
			if strings.Contains(b.(string), "IBS/CBS") {
				t.Fatalf("bloqueio de IBS/CBS na devolução sem gTribSN na origem: %s", r.Body)
			}
		}
		r = c.do("PUT", "/v1/fiscal/nfe/"+n["id"].(string), edicao)
		expect(t, r, 200)
	}
}
