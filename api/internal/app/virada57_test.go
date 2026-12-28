package app_test

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/br"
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
	emissaoEm(h, time.Date(2026, 12, 28, 10, 0, 0, 0, time.FixedZone("BRT", -3*3600)))
}

// emissaoEm troca só o relógio da emissão: o emissor do cenário (falso, da UF ou reserva) continua o mesmo.
func emissaoEm(h *harness, agora time.Time) {
	c := h.app.Fiscal.ConfiguracaoEmissao()
	c.Agora = func() time.Time { return agora }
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

// virada-57b: loja no excesso de sublimite (CRT 2) em «emitir», de ponta a ponta em 05/01/2027. O XML leva o gIBSCBS do regime regular
// com a CBS zerada, o gTribSN só com a CBS do PGDAS e nenhum PIS/Cofins.
func TestVirada57SublimiteEmissao(t *testing.T) {
	f := &sefazFalsa{}
	h, c, x := cenarioEmissao(t, "Virada 57 sublimite", comFalsa(f), false)
	comRelogio(h, f, time.Date(2027, 1, 5, 10, 0, 0, 0, time.FixedZone("BRT", -3*3600)))
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 2, "atividade_sn": "01", "ibscbs_modo": "emitir", "ibscbs_sn_p_cbs": "1.2345"})), 200)
	r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Sublimite", "regras": []map[string]any{regraIBSCBS("000001")}})
	expect(t, r, 201)
	corpo := notaBody(x, "Venda de mercadoria", destCompleto, "5", "20.00")
	corpo["itens"].([]map[string]any)[0]["grupo_id"] = r.M()["id"]

	r = c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	g := ibscbsDe(itensDe(r)[0])
	sn, _ := g["simples"].(map[string]any)
	if r.M()["emitivel"] != true || g["emite"] != true || sn == nil || sn["aliquota_cbs"] != "1.2345" || (sn["aliquota_ibs"] != nil && sn["aliquota_ibs"] != "") {
		t.Fatalf("rascunho do sublimite: %s", r.Body)
	}
	tot, _ := r.M()["totais"].(map[string]any)["ibscbs"].(map[string]any)
	if tot == nil || tot["base"] != "82.00" || tot["ibs"] != "0.08" || tot["cbs"] != "0.00" || tot["ibs_sn"] != "0.00" || tot["cbs_sn"] == "0.00" {
		t.Fatalf("totais: %v", tot)
	}
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	xml := string(c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil).Body)
	for _, quer := range []string{"<CRT>2</CRT>", "<pIBSUF>0.05</pIBSUF>", "<pIBSMun>0.05</pIBSMun>", "<pCBS>0.00</pCBS>", "<pCBSSN>1.2345</pCBSSN>", "<vIBSSN>0.00</vIBSSN>", "<cAtivSN>01</cAtivSN>"} {
		if !strings.Contains(xml, quer) {
			t.Fatalf("o XML devia conter %s: %s", quer, xml)
		}
	}
	if strings.Contains(xml, "<gIBSSN>") || strings.Contains(xml, "<PIS>") || strings.Contains(xml, "<COFINS>") {
		t.Fatalf("XML do sublimite: %s", xml)
	}
}

// V27-04: a NFS-e de competência 2027 em diante não calcula nem desconta PIS e Cofins (digitados ou do cadastro do serviço); a CSLL, o IR
// e o INSS continuam. Vale a competência, não a emissão: a nota emitida em 2027 sobre serviço de 2026 fica como antes.
func TestVirada57NFSeSemPISCOFINSNaAPI(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Virada 57 NFSe")
	x := montarNFSe(t, c)
	impostos := map[string]any{"ir": map[string]any{"aliquota": "1.5"}, "csll": map[string]any{"aliquota": "1"},
		"pis": map[string]any{"aliquota": "0.65"}, "cofins": map[string]any{"aliquota": "3"}}
	for _, caso := range []struct {
		nome, emissao, competencia, pis, cofins, liquido string
		avisa                                            bool
	}{
		{"2026", "2026-12-31T10:00", "2026-12-31", "6.50", "30.00", "938.50", false},
		{"competência de 2026 emitida em 2027", "2027-01-04T10:00", "2026-12-31", "6.50", "30.00", "938.50", false},
		{"2027", "2027-01-04T10:00", "2027-01-01", "0.00", "0.00", "975.00", true},
	} {
		corpo := notaServicoBody(x, map[string]any{"emissao": caso.emissao, "competencia": caso.competencia, "impostos": impostos})
		for _, rota := range []string{"/v1/fiscal/nfse/calcular", "/v1/fiscal/nfse"} {
			r := c.do("POST", rota, corpo)
			if r.Status != 200 && r.Status != 201 {
				t.Fatalf("%s %s: %d %s", caso.nome, rota, r.Status, r.Body)
			}
			tot := r.M()["totais"].(map[string]any)
			info := ""
			if v, tem := r.M()["informativos"]; tem { // omitido quando não há o que avisar
				info = strings.Join(anyStrings(v), " ")
			}
			if tot["pis"] != caso.pis || tot["cofins"] != caso.cofins || tot["csll"] != "10.00" || tot["ir"] != "15.00" || tot["liquido"] != caso.liquido ||
				strings.Contains(info, "deixaram de existir") != caso.avisa ||
				// a nota de 2026 com as duas retidas avisa, de 2027 em diante, que a retenção segue o pagamento
				strings.Contains(info, "data do pagamento") != (!caso.avisa && time.Now().In(br.Fuso).Year() >= 2027) {
				t.Fatalf("%s %s: %s", caso.nome, rota, r.Body)
			}
		}
	}
}

// Primeiro envio já pelo servidor reserva (SVC) depois da virada: o rascunho calculado em 2026 sai e fica gravado sem PIS e Cofins.
func TestVirada57PrimeiroEnvioPeloSVC(t *testing.T) {
	brt := time.FixedZone("BRT", -3*3600)
	h, c, x, uf, svc := cenarioSVC(t, "Virada 57 SVC", true)
	emissaoEm(h, time.Date(2026, 12, 31, 23, 50, 0, 0, brt))
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	regra := regraIBSCBS("000001")
	regra["pis"], regra["cofins"] = map[string]any{"situacao": "01", "aliquota": "1.65"}, map[string]any{"situacao": "01", "aliquota": "7.6"}
	r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Virada 57 SVC", "regras": []map[string]any{regra}})
	expect(t, r, 201)
	corpo := notaBody(x, "Venda de mercadoria", destCompleto, "5", "20.00")
	corpo["itens"].([]map[string]any)[0]["grupo_id"] = r.M()["id"]
	r = c.do("POST", "/v1/fiscal/nfe", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if tot := r.M()["totais"].(map[string]any); tot["pis"] == "0.00" || tot["cofins"] == "0.00" {
		t.Fatalf("o rascunho de 2026 devia ter PIS e Cofins: %v", tot)
	}

	emissaoEm(h, time.Date(2027, 1, 1, 0, 10, 0, 0, brt))
	uf.fora.Store(true) // a SEFAZ da UF caiu antes do primeiro envio
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC())
	expect(t, r, 200)
	if r.M()["id"] != id || r.M()["status"] != "autorizada" || r.M()["forma_emissao"].(float64) != 6 {
		t.Fatalf("primeiro envio pela SVC: %s", r.Body)
	}
	if svc.enviada().Emissao.Year() != 2027 {
		t.Fatalf("dhEmi: %s", svc.enviada().Emissao)
	}
	xml := string(c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil).Body)
	if strings.Contains(xml, "<PIS>") || strings.Contains(xml, "<COFINS>") || !strings.Contains(xml, "<vPIS>0.00</vPIS><vCOFINS>0.00</vCOFINS>") {
		t.Fatalf("XML do servidor reserva: %s", xml)
	}
	nota := lerNFe(t, c, id)
	tot := nota["totais"].(map[string]any)
	pis := nota["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)["pis"].(map[string]any)
	if tot["pis"] != "0.00" || tot["cofins"] != "0.00" || pis["valor"] != "0.00" || pis["situacao"] != "" {
		t.Fatalf("o gravado devia dizer o mesmo que o XML: %v %v", tot, pis)
	}
}

// A substituta de uma nota de 2026, refeita em 2027, mantém a competência e as duas contribuições: o corte é a competência (V27-04).
func TestVirada57NFSeSubstituidaEm2027(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Virada 57 Substituta")
	x := montarNFSe(t, c)
	ligarSubstituicao(t, c, true)
	de2026 := map[string]any{"competencia": "2026-11-30", "impostos": map[string]any{"pis": map[string]any{"aliquota": "0.65"}, "cofins": map[string]any{"aliquota": "3"}}}
	original := novaNota(t, c, x, de2026)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+original+"/emitir", nil), 200)
	nova := substituirNota(t, c, original)
	conferir := func(n map[string]any) {
		t.Helper()
		tot := n["totais"].(map[string]any)
		if n["competencia"] != "2026-11-30" || tot["pis"] != "6.50" || tot["cofins"] != "30.00" {
			t.Fatalf("substituta: %v", n)
		}
	}
	conferir(lerNotaNFSe(t, c, nova))
	de2026["emissao"] = "2027-01-04T10:00"
	r := c.do("PUT", "/v1/fiscal/nfse/"+nova, notaServicoBody(x, de2026))
	expect(t, r, 200)
	conferir(r.M())
	r = c.do("POST", "/v1/fiscal/nfse/"+nova+"/emitir", nil)
	expect(t, r, 200)
	conferir(r.M())
}

// A nota de uma venda de 2026 refeita com competência de 2027 avisa que sai sem PIS e Cofins; com a competência de 2026, não.
func TestVirada57NFSeDeVendaDe2026(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Virada 57 Venda NFSe")
	x := montarVendas(t, c)
	montarFin(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(nil)), 200)
	r := c.do("POST", "/v1/servicos", map[string]any{"nome": "Manutenção", "custo": "50", "valor_venda": "300,00", "lojas": []map[string]any{{"loja_id": x.b.loja}},
		"fiscal_servico": map[string]any{"codigo_tributacao": "010101", "iss": "5"}})
	expect(t, r, 201)
	forma := formasPorTipo(t, c)
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Concretizada"],
		"itens": []map[string]any{{"item_id": r.M()["id"], "quantidade": "1"}}, "parcelas": []map[string]any{{"vencimento": "2027-01-10", "valor": "300,00", "forma_id": forma["boleto"]}}})
	expect(t, r, 201)
	r = c.do("POST", "/v1/fiscal/nfse/de-venda", map[string]any{"pedido_id": r.M()["id"]})
	expect(t, r, 201)
	id, tomador := r.M()["id"].(string), r.M()["tomador"]
	refazer := func(competencia string) bool {
		t.Helper()
		r := c.do("PUT", "/v1/fiscal/nfse/"+id, map[string]any{"descricao": "Manutenção", "codigo_tributacao": "010101", "valor_servicos": "300.00", "aliquota_iss": "5.00",
			"tomador": tomador, "emissao": "2027-01-04T10:00", "competencia": competencia})
		expect(t, r, 200)
		avisa := func(v any) bool { // omitido quando não há o que avisar
			return v != nil && strings.Contains(strings.Join(anyStrings(v), " "), "A venda desta nota é de 2026")
		}
		salvo := avisa(r.M()["informativos"])
		if avisa(lerNotaNFSe(t, c, id)["informativos"]) != salvo {
			t.Fatalf("leitura e gravação divergem: %s", r.Body)
		}
		return salvo
	}
	if !refazer("2027-01-04") {
		t.Fatal("competência de 2027 numa venda de 2026 devia avisar")
	}
	if refazer("2026-11-08") {
		t.Fatal("com a competência de 2026 não há o que avisar")
	}
}

// A nota recebida de 2026 com PIS e Cofins retidos: até 31/12/2026 nada muda; de 2027 em diante avisa e, antes de criar a conta pelo
// líquido, pede confirmação. O valor não muda.
func TestVirada57NFSeRecebidaPagaDepois(t *testing.T) {
	brt := time.FixedZone("BRT", -3*3600)
	h := setup(t)
	c, _ := h.empresa("Virada 57 Recebida")
	montarNFSe(t, c)
	fin := montarFin(t, c)
	expect(t, c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"r.xml", xmlNFSeRecebidaRetencoes("22333444000181", 905)}}), 200)
	var l struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/notas-compras?tipo=nfse", nil).JSON(&l)
	rota := "/v1/fiscal/notas-compras/" + l.Items[0]["id"].(string) + "/nfse"
	onde := func(m map[string]any) (avisos, confirmacoes bool) {
		tem := func(v any) bool {
			return strings.Contains(strings.Join(anyStrings(v), " "), "das contribuições, apenas a CSLL permanece")
		}
		return tem(m["avisos"]), tem(m["confirmacoes"])
	}
	ver := func() (bool, bool) {
		t.Helper()
		r := c.do("GET", rota, nil)
		expect(t, r, 200)
		if r.M()["valor_pagar"] != "808.50" {
			t.Fatalf("o valor não muda: %s", r.Body)
		}
		return onde(r.M())
	}
	emissaoEm(h, time.Date(2026, 12, 31, 23, 0, 0, 0, brt))
	if a, cf := ver(); a || cf {
		t.Fatalf("antes da virada não há o que confirmar: %v %v", a, cf)
	}
	emissaoEm(h, time.Date(2027, 1, 4, 9, 0, 0, 0, brt))
	if a, cf := ver(); a || !cf {
		t.Fatalf("de 2027 em diante a nota por lançar pede confirmação: %v %v", a, cf)
	}
	corpo := map[string]any{"vencimento": "2027-02-03", "forma_pagamento_id": fin.boleto, "conta_bancaria_id": fin.conta, "plano_conta_id": fin.despesa}
	r := c.do("POST", rota+"/conta-a-pagar", corpo)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "a retenção vale pela data do pagamento") {
		t.Fatalf("a recusa diz por quê: %s", r.Body)
	}
	corpo["confirmar"] = true
	r = c.do("POST", rota+"/conta-a-pagar", corpo)
	expect(t, r, 200)
	if cp, _ := r.M()["conta_pagar"].(map[string]any); cp == nil || cp["valor"] != "808.50" {
		t.Fatalf("lançada pelo mesmo líquido: %s", r.Body)
	}
	if a, cf := ver(); !a || cf { // já lançada: fica só o aviso
		t.Fatalf("depois de lançada: %v %v", a, cf)
	}
}
