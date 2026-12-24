package app_test

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nitrous/api/internal/fiscal/notas"
)

// comRelogio fixa a data de emissão do servidor (relógio só de testes), mantendo a SEFAZ falsa do cenário.
func comRelogio(h *harness, f *sefazFalsa, agora time.Time) func(time.Time) {
	var relogio atomic.Value
	relogio.Store(agora)
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Fabrica: comFalsa(f), Mail: h.app.Mail, AppURL: "https://erp.nitrous.test",
		Agora: func() time.Time { return relogio.Load().(time.Time) }})
	return func(t time.Time) { relogio.Store(t) }
}

// emissaoEm2026 fixa a data de emissão do servidor em 28/12/2026, sem mexer no resto da configuração: o teste que afirma PIS, Cofins ou as
// alíquotas de 2026 continua valendo depois da virada.
func emissaoEm2026(h *harness) {
	c := h.app.Fiscal.ConfiguracaoEmissao()
	c.Agora = func() time.Time { return time.Date(2026, 12, 28, 10, 0, 0, 0, time.FixedZone("BRT", -3*3600)) }
	h.app.Fiscal.ConfigurarEmissao(c)
}

// V27-01 e V27-02 de ponta a ponta, com datas fixas: o rascunho salvo em 31/12/2026 e enviado em 01/01/2027 sai e fica gravado sem PIS e
// Cofins; a nota nova de 2027 em «emitir», com o grupo ainda nas alíquotas de teste de 2026, sai com as oficiais sem redigitar nada.
func TestVirada57EmissaoNaViradaDoAno(t *testing.T) {
	brt := time.FixedZone("BRT", -3*3600)
	for _, crt := range []int{1, 3} {
		t.Run(fmt.Sprintf("crt%d", crt), func(t *testing.T) {
			f := &sefazFalsa{}
			h, c, x := cenarioEmissao(t, fmt.Sprintf("Virada 57 CRT %d", crt), comFalsa(f), false)
			relogio := comRelogio(h, f, time.Date(2026, 12, 31, 23, 50, 0, 0, brt))
			expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": crt})), 200)

			regra := regraIBSCBS("000001")
			regra["pis"], regra["cofins"] = map[string]any{"situacao": "01", "aliquota": "1.65"}, map[string]any{"situacao": "01", "aliquota": "7.6"}
			if crt == 1 {
				regra["icms"] = map[string]any{"situacao": "102", "origem": 0}
			}
			regra["ibscbs"].(map[string]any)["cbs"] = map[string]any{"aliquota": "0.9"}
			regra["ibscbs"].(map[string]any)["ibs_estadual"] = map[string]any{"aliquota": "0.1"}
			r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Virada 57", "regras": []map[string]any{regra}})
			expect(t, r, 201)
			corpo := notaBody(x, "Venda de mercadoria", destCompleto, "5", "20.00")
			corpo["itens"].([]map[string]any)[0]["grupo_id"] = r.M()["id"]

			r = c.do("POST", "/v1/fiscal/nfe", corpo)
			expect(t, r, 201)
			id := r.M()["id"].(string)
			tot := r.M()["totais"].(map[string]any)
			if tot["pis"] == "0.00" || tot["cofins"] == "0.00" {
				t.Fatalf("o rascunho de 2026 devia ter PIS e Cofins: %v", tot)
			}

			relogio(time.Date(2027, 1, 1, 0, 10, 0, 0, brt))
			expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
			xml := string(c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil).Body)
			if !strings.Contains(xml, "<dhEmi>2027-01-01T00:10:00-03:00</dhEmi>") || strings.Contains(xml, "<PIS>") || strings.Contains(xml, "<COFINS>") ||
				!strings.Contains(xml, "<vPIS>0.00</vPIS><vCOFINS>0.00</vCOFINS>") || strings.Contains(xml, "IBSCBS") {
				t.Fatalf("XML enviado em 2027: %s", xml)
			}
			nota := c.do("GET", "/v1/fiscal/nfe/"+id, nil).M()
			tot = nota["totais"].(map[string]any)
			pis := nota["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)["pis"].(map[string]any)
			if nota["status"] != "autorizada" || tot["pis"] != "0.00" || tot["cofins"] != "0.00" || pis["valor"] != "0.00" || pis["situacao"] != "" {
				t.Fatalf("o gravado devia dizer o mesmo que o XML: %v %v %v", nota["status"], tot, pis)
			}

			if crt != 3 {
				return
			}
			relogio(time.Date(2027, 6, 15, 10, 0, 0, 0, brt))
			cfg := c.do("GET", "/v1/fiscal/config", nil)
			if !strings.Contains(string(cfg.Body), "Virada de 2027: esta loja é do regime normal") {
				t.Fatalf("aviso da loja fora de «emitir»: %s", cfg.Body)
			}
			r = c.do("POST", "/v1/fiscal/nfe", corpo)
			expect(t, r, 201)
			conf := c.do("GET", "/v1/fiscal/nfe/"+r.M()["id"].(string)+"/conferir", nil)
			if r.M()["emitivel"] != true || !strings.Contains(string(conf.Body), "virada_2027") {
				t.Fatalf("a conferência avisa sem bloquear: %s %s", r.Body, conf.Body)
			}
			expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "ibscbs_modo": "emitir"})), 200)
			r = c.do("POST", "/v1/fiscal/nfe", corpo)
			expect(t, r, 201)
			if tot, _ := r.M()["totais"].(map[string]any)["ibscbs"].(map[string]any); tot == nil || tot["base"] != "82.00" || tot["cbs"] != "8.53" || tot["ibs"] != "0.08" || r.M()["emitivel"] != true {
				t.Fatalf("IBS/CBS de 2027 sem redigitar: %s", r.Body)
			}
			id = r.M()["id"].(string)
			expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
			xml = string(c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil).Body)
			for _, quer := range []string{"<pIBSUF>0.05</pIBSUF>", "<pIBSMun>0.05</pIBSMun>", "<pCBS>10.40</pCBS>", "<vCBS>8.53</vCBS>"} {
				if !strings.Contains(xml, quer) {
					t.Fatalf("o XML devia conter %s: %s", quer, xml)
				}
			}

			// A alíquota que a loja informou de propósito vale: a nota avisa a diferença para a oficial e continua emitível.
			regra["ibscbs"].(map[string]any)["cbs"] = map[string]any{"aliquota": "8.8"}
			r = c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Virada 57 própria", "regras": []map[string]any{regra}})
			expect(t, r, 201)
			corpo["itens"].([]map[string]any)[0]["grupo_id"] = r.M()["id"]
			r = c.do("POST", "/v1/fiscal/nfe", corpo)
			expect(t, r, 201)
			info := strings.Join(anyStrings(r.M()["informativos"]), " ")
			if r.M()["emitivel"] != true || !strings.Contains(info, "diferente da oficial de 2027 (10,4%)") {
				t.Fatalf("alíquota própria não pode travar a nota: %s", r.Body)
			}
		})
	}
}

// Rascunho salvo em 31/12/2026 em «emitir» e aberto em 2027: a conferência diz o mesmo que o «Emitir»; salvar (a tela devolve a data
// gravada) passa a data para a de agora, recalcula pelas regras de 2027 e a nota sai.
func TestVirada57RascunhoDe2026AbertoEm2027(t *testing.T) {
	brt := time.FixedZone("BRT", -3*3600)
	f := &sefazFalsa{}
	h, c, x := cenarioEmissao(t, "Virada 57 rascunho parado", comFalsa(f), false)
	relogio := comRelogio(h, f, time.Date(2026, 12, 31, 23, 50, 0, 0, brt))
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "ibscbs_modo": "emitir"})), 200)
	regra := regraIBSCBS("000001")
	regra["pis"], regra["cofins"] = map[string]any{"situacao": "01", "aliquota": "1.65"}, map[string]any{"situacao": "01", "aliquota": "7.6"}
	regra["ibscbs"].(map[string]any)["cbs"] = map[string]any{"aliquota": "0.9"}
	regra["ibscbs"].(map[string]any)["ibs_estadual"] = map[string]any{"aliquota": "0.1"}
	r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Virada 57 parado", "regras": []map[string]any{regra}})
	expect(t, r, 201)
	corpo := notaBody(x, "Venda de mercadoria", destCompleto, "5", "20.00")
	corpo["itens"].([]map[string]any)[0]["grupo_id"] = r.M()["id"]
	r = c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)

	relogio(time.Date(2027, 1, 1, 9, 0, 0, 0, brt))
	conf := c.do("GET", "/v1/fiscal/nfe/"+id+"/conferir", nil)
	expect(t, conf, 200)
	if !strings.Contains(string(conf.Body), "recalcule o rascunho") {
		t.Fatalf("a conferência devia dizer o mesmo que o «Emitir»: %s", conf.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "recalcule o rascunho") {
		t.Fatalf("recusa do rascunho calculado em 2026: %s", r.Body)
	}

	corpo["emissao"] = "2026-12-31T23:50" // a tela devolve a data gravada
	r = c.do("PUT", "/v1/fiscal/nfe/"+id, corpo)
	expect(t, r, 200)
	if emissao, _ := r.M()["emissao"].(string); !strings.HasPrefix(emissao, "2027-01-01") || r.M()["totais"].(map[string]any)["pis"] != "0.00" || r.M()["emitivel"] != true {
		t.Fatalf("salvar devia passar a data para a de agora e recalcular: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	xml := string(c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil).Body)
	if !strings.Contains(xml, "<dhEmi>2027-01-01T09:00:00-03:00</dhEmi>") || !strings.Contains(xml, "<pCBS>10.40</pCBS>") || strings.Contains(xml, "<PIS>") {
		t.Fatalf("XML enviado em 2027: %s", xml)
	}
}
