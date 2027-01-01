package app_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// OE-14: regras salvas e conciliação em lote.

type propostaAPI struct {
	Origem     string `json:"origem"`
	Acao       string `json:"acao"`
	Pontos     int    `json:"pontos"`
	RegraNome  string `json:"regra_nome"`
	Diferenca  string `json:"diferenca"`
	Automatica bool   `json:"automatica"`
	Candidato  *struct {
		LancamentoID string `json:"lancamento_id"`
		Numero       int64  `json:"numero"`
	} `json:"candidato"`
}

type linhaLoteAPI struct {
	linhaAPI
	Proposta  *propostaAPI `json:"proposta"`
	LoteID    *string      `json:"lote_id"`
	RegraID   *string      `json:"regra_id"`
	RegraNome string       `json:"regra_nome"`
	Agrupada  bool         `json:"agrupada"`
	Itens     []struct {
		LancamentoID string `json:"lancamento_id"`
		Valor        string `json:"valor"`
	} `json:"itens"`
}

type paginaLoteAPI struct {
	Items       []linhaLoteAPI `json:"items"`
	ComProposta int            `json:"com_proposta"`
	SemProposta int            `json:"sem_proposta"`
}

func linhasLote(t *testing.T, c *client, extrato string) (map[string]linhaLoteAPI, paginaLoteAPI) {
	t.Helper()
	r := c.do("GET", "/v1/financeiro/extratos/"+extrato+"/linhas?per_page=200", nil)
	expect(t, r, 200)
	var pg paginaLoteAPI
	r.JSON(&pg)
	out := map[string]linhaLoteAPI{}
	for _, l := range pg.Items {
		out[l.FITID] = l
	}
	return out, pg
}

type itemLoteAPI struct {
	LinhaID  string `json:"linha_id"`
	Situacao string `json:"situacao"`
	Motivo   string `json:"motivo"`
	Acao     string `json:"acao"`
	Origem   string `json:"origem"`
}

type resultadoLoteAPI struct {
	LoteID      *string       `json:"lote_id"`
	Modo        string        `json:"modo"`
	Solicitadas int           `json:"solicitadas"`
	Conciliadas int           `json:"conciliadas"`
	Falhas      int           `json:"falhas"`
	Criados     int           `json:"criados"`
	Baixados    int           `json:"baixados"`
	Total       string        `json:"total"`
	Itens       []itemLoteAPI `json:"itens"`
}

func loteDe(t *testing.T, r resp, status int) resultadoLoteAPI {
	t.Helper()
	expect(t, r, status)
	var res resultadoLoteAPI
	r.JSON(&res)
	return res
}

func novaRegra(t *testing.T, c *client, body map[string]any) string {
	t.Helper()
	r := c.do("POST", "/v1/financeiro/conciliacao/regras", body)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func novoLanc(t *testing.T, c *client, tipo string, body map[string]any) string {
	t.Helper()
	r := c.do("POST", "/v1/financeiro/contas-a-"+tipo, body)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func importarOFX(t *testing.T, c *client, conta string, linhas ...lancOFX) (string, resp) {
	t.Helper()
	r := c.enviarOFX("/v1/financeiro/extratos", conta, "lote.ofx", sgmlOFX("1", linhas...))
	expect(t, r, 201)
	if r.M()["extrato_id"] == nil {
		return "", r
	}
	return r.M()["extrato_id"].(string), r
}

// Cadastro, prioridade, propostas (regra, tolerância, regras da conta), lote, dupla conciliação e desfazer o lote.
func TestConciliacaoRegrasSalvasELote(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Lote")
	b := montarFin(t, c)

	// ---- validações do cadastro
	for nome, body := range map[string]map[string]any{
		"sem condição":                  {"nome": "X", "acao": "baixar"},
		"criar sem categoria":           {"nome": "X", "acao": "criar", "texto": "a", "sentido": "saida", "forma_pagamento_id": b.din},
		"criar com sentido ambos":       {"nome": "X", "acao": "criar", "texto": "a", "plano_conta_id": b.despesa, "forma_pagamento_id": b.din},
		"mínimo maior que o máximo":     {"nome": "X", "acao": "baixar", "valor_min": "10,00", "valor_max": "5,00"},
		"tolerância negativa":           {"nome": "X", "acao": "baixar", "texto": "a", "tolerancia": "-1,00"},
		"ação inválida":                 {"nome": "X", "acao": "dividir", "texto": "a"},
		"sem nome":                      {"nome": " ", "acao": "baixar", "texto": "a"},
		"plano que não existe":          {"nome": "X", "acao": "criar", "texto": "a", "sentido": "saida", "plano_conta_id": "00000000-0000-0000-0000-000000000001", "forma_pagamento_id": b.din},
		"conta bancária que não existe": {"nome": "X", "acao": "baixar", "texto": "a", "conta_id": "00000000-0000-0000-0000-000000000001"},
	} {
		r := c.do("POST", "/v1/financeiro/conciliacao/regras", body)
		if r.Status != 422 {
			t.Fatalf("%s: esperava 422, veio %d %s", nome, r.Status, r.Body)
		}
	}

	// ---- lançamentos e extrato
	receber5121 := novoLanc(t, c, "receber", b.receber(map[string]any{"descricao": "Venda 5121", "valor": "2.500,00", "vencimento": "2026-11-06"}))
	receber4088 := novoLanc(t, c, "receber", b.receber(map[string]any{"descricao": "Venda 4088", "valor": "1.150,00", "vencimento": "2026-11-17"}))
	pagarAurora := novoLanc(t, c, "pagar", b.pagar(map[string]any{"descricao": "Distribuidora Aurora 612", "valor": "4.320,00", "vencimento": "2026-11-16"}))
	extrato, _ := importarOFX(t, c, b.conta,
		lancOFX{"20261117", "-49.90", "T1", "TARIFA PACOTE SERV"},
		lancOFX{"20261117", "1150.00", "P1", "PIX RECEBIDO MERCADO BOA VISTA"},
		lancOFX{"20261110", "2499.96", "P2", "PIX RECEBIDO CLIENTE EXEMPLO"},
		lancOFX{"20261116", "-4319.95", "B1", "BOLETO DISTRIBUIDORA AURORA"},
		lancOFX{"20261116", "600.00", "S1", "TED 00187 JOSE A"},
	)

	// sem regra salva: nada muda (as quatro regras da conta continuam sendo as únicas)
	ls, pg := linhasLote(t, c, extrato)
	if pg.ComProposta != 1 || ls["P1"].Proposta == nil || ls["P1"].Proposta.Origem != "sugestao" || ls["P1"].Sugestao == nil || ls["T1"].Proposta != nil {
		t.Fatalf("sem regras salvas só a regra exata da conta sugere (P1): %+v", pg)
	}
	// linha que não foi dividida traz `itens: []`: o contrato não admite null
	for fitid, l := range ls {
		if l.Itens == nil {
			t.Fatalf("linha %s com itens null", fitid)
		}
	}

	// ---- regras salvas
	tarifas := novaRegra(t, c, map[string]any{"nome": "Tarifas do banco", "texto": "tarifa", "sentido": "saida", "valor_max": "100,00", "acao": "criar",
		"plano_conta_id": b.despesa, "forma_pagamento_id": b.din, "centro_custo_id": b.centro, "descricao_lancamento": "Tarifa bancária"})
	pix := novaRegra(t, c, map[string]any{"nome": "Pix de cliente", "texto": "pix recebido", "sentido": "entrada", "tolerancia": "0,05", "acao": "baixar"})
	boleto := novaRegra(t, c, map[string]any{"nome": "Boleto de fornecedor", "texto": "boleto", "sentido": "saida", "tolerancia": "0,05", "acao": "baixar"})
	ls, pg = linhasLote(t, c, extrato)
	if pg.ComProposta != 4 || pg.SemProposta != 1 {
		t.Fatalf("4 linhas com proposta e 1 sem: %+v", pg)
	}
	if p := ls["T1"].Proposta; p == nil || p.Origem != "regra" || p.Acao != "criar" || p.Pontos != 98 || p.RegraNome != "Tarifas do banco" {
		t.Fatalf("T1: %+v", p)
	}
	if p := ls["P1"].Proposta; p == nil || p.Origem != "regra" || p.Acao != "baixar" || p.Pontos != 96 || p.Candidato == nil || p.Candidato.LancamentoID != receber4088 {
		t.Fatalf("P1 (a regra salva vale antes da regra exata da conta): %+v", p)
	}
	if p := ls["P2"].Proposta; p == nil || p.Origem != "tolerancia" || p.Pontos != 82 || p.Diferenca != "0.04" || p.Candidato == nil || p.Candidato.LancamentoID != receber5121 {
		t.Fatalf("P2: %+v", p)
	}
	if p := ls["B1"].Proposta; p == nil || p.Origem != "tolerancia" || p.Diferenca != "0.05" || p.Candidato == nil || p.Candidato.LancamentoID != pagarAurora {
		t.Fatalf("B1: %+v", p)
	}
	if ls["S1"].Proposta != nil {
		t.Fatalf("S1 não tem regra nem lançamento: %+v", ls["S1"].Proposta)
	}

	// ---- prioridade: a primeira regra ativa que casa vale; pausar e reordenar muda quem vence
	ampla := novaRegra(t, c, map[string]any{"nome": "Saída pequena", "valor_max": "100,00", "sentido": "saida", "acao": "criar", "plano_conta_id": b.despesa2, "forma_pagamento_id": b.din})
	ls, _ = linhasLote(t, c, extrato)
	if ls["T1"].Proposta.RegraNome != "Tarifas do banco" {
		t.Fatalf("a regra mais antiga vale primeiro: %+v", ls["T1"].Proposta)
	}
	var regras []struct {
		ID    string `json:"id"`
		Ordem int    `json:"ordem"`
		Ativa bool   `json:"ativa"`
		Usos  int    `json:"usos"`
	}
	expect(t, c.do("POST", "/v1/financeiro/conciliacao/regras/ordem", map[string]any{"ids": []string{ampla, tarifas, pix, boleto}}), 200)
	ls, _ = linhasLote(t, c, extrato)
	if ls["T1"].Proposta.RegraNome != "Saída pequena" {
		t.Fatalf("depois de reordenar, a ampla vence: %+v", ls["T1"].Proposta)
	}
	expect(t, c.do("POST", "/v1/financeiro/conciliacao/regras/ordem", map[string]any{"ids": []string{ampla, tarifas, ampla}}), 422)
	rr := c.do("GET", "/v1/financeiro/conciliacao/regras", nil)
	expect(t, rr, 200)
	rr.JSON(&regras)
	if len(regras) != 4 || regras[0].ID != ampla || regras[1].ID != tarifas {
		t.Fatalf("lista na ordem de prioridade: %+v", regras)
	}
	// pausar a ampla devolve a vez à de tarifas (PUT com o cadastro completo e ativa=false)
	expect(t, c.do("PUT", "/v1/financeiro/conciliacao/regras/"+ampla, map[string]any{"nome": "Saída pequena", "valor_max": "100,00", "sentido": "saida", "acao": "criar",
		"plano_conta_id": b.despesa2, "forma_pagamento_id": b.din, "ativa": false}), 200)
	ls, _ = linhasLote(t, c, extrato)
	if ls["T1"].Proposta.RegraNome != "Tarifas do banco" {
		t.Fatalf("regra pausada não vale: %+v", ls["T1"].Proposta)
	}
	expect(t, c.do("DELETE", "/v1/financeiro/conciliacao/regras/"+ampla, nil), 204)
	expect(t, c.do("DELETE", "/v1/financeiro/conciliacao/regras/"+ampla, nil), 404)

	// ---- lote: simular não grava nada
	todas := func(l map[string]linhaLoteAPI, fitids ...string) []string {
		var ids []string
		for _, f := range fitids {
			ids = append(ids, l[f].ID)
		}
		return ids
	}
	base := "/v1/financeiro/extratos/" + extrato
	sim := loteDe(t, c.do("POST", base+"/lote", map[string]any{"limite": 90, "simular": true}), 200)
	if sim.Modo != "simulado" || sim.Conciliadas != 2 || sim.Criados != 1 || sim.Baixados != 2 || sim.Total != "1199.90" || sim.LoteID != nil {
		t.Fatalf("simulação do limite 90: %+v", sim)
	}
	ls, _ = linhasLote(t, c, extrato)
	if ls["T1"].Situacao != "pendente" || statusLanc(t, c, "receber", receber4088) == "confirmado" {
		t.Fatal("a simulação não pode gravar")
	}
	expect(t, c.do("POST", base+"/lote", map[string]any{}), 422) // sem linhas e sem limite

	// ---- lote das 4 linhas escolhidas (regra, tolerância e criar lançamento), numa transação só
	res := loteDe(t, c.do("POST", base+"/lote", map[string]any{"linha_ids": todas(ls, "T1", "P1", "P2", "B1")}), 200)
	if res.Modo != "aplicado" || res.Conciliadas != 4 || res.Falhas != 0 || res.Criados != 1 || res.Baixados != 4 || res.Total != "8019.81" || res.LoteID == nil {
		t.Fatalf("lote: %+v", res)
	}
	lote := *res.LoteID
	ls, _ = linhasLote(t, c, extrato)
	for f, esperado := range map[string]string{"T1": "salva", "P1": "salva", "P2": "tolerancia", "B1": "tolerancia"} {
		l := ls[f]
		if l.Situacao != "conciliada" || l.Regra != esperado || l.LoteID == nil || *l.LoteID != lote || l.RegraID == nil {
			t.Fatalf("%s: %+v", f, l)
		}
	}
	if ls["T1"].RegraNome != "Tarifas do banco" || !ls["T1"].LancamentoCriado || ls["S1"].Situacao != "pendente" {
		t.Fatalf("T1 / S1: %+v %+v", ls["T1"], ls["S1"])
	}
	for _, x := range []struct{ tipo, id string }{{"receber", receber4088}, {"receber", receber5121}, {"pagar", pagarAurora}} {
		if statusLanc(t, c, x.tipo, x.id) != "confirmado" {
			t.Fatalf("lançamento %s deveria estar quitado", x.id)
		}
	}
	// o lançamento criado pela regra leva a categoria, o centro de custo e a descrição da regra
	var criado map[string]any
	c.do("GET", "/v1/financeiro/contas-a-pagar/"+*ls["T1"].LancamentoID, nil).JSON(&criado)
	if criado["descricao"] != "Tarifa bancária" || criado["plano_conta_id"] != b.despesa || criado["centro_custo_id"] != b.centro || criado["valor"] != "49.90" {
		t.Fatalf("lançamento criado pela regra: %v", criado)
	}
	// a tolerância virou desconto (o banco levou 0,04 a menos), e o saldo da conta bate com o extrato
	var lr map[string]any
	c.do("GET", "/v1/financeiro/contas-a-receber/"+receber5121, nil).JSON(&lr)
	if bx, _ := lr["baixas"].([]any); len(bx) != 1 || bx[0].(map[string]any)["desconto"] != "0.04" {
		t.Fatalf("a diferença dentro da tolerância entra como desconto: %v", lr)
	}
	// saldo inicial 0: +1150 +2499,96 −49,90 −4319,95
	if saldo := contaSaldo(t, c, b.conta); saldo != "-719.89" {
		t.Fatalf("saldo da conta depois do lote: %s", saldo)
	}
	regras = nil
	c.do("GET", "/v1/financeiro/conciliacao/regras", nil).JSON(&regras)
	usos := map[string]int{}
	for _, r := range regras {
		usos[r.ID] = r.Usos
	}
	if usos[tarifas] != 1 || usos[pix] != 2 || usos[boleto] != 1 {
		t.Fatalf("usos das regras: %v", usos)
	}

	// sem nada a conciliar a resposta traz `itens: []`: o contrato não admite null e a tela percorre a lista
	vazio := c.do("POST", base+"/lote", map[string]any{"limite": 90, "simular": true})
	expect(t, vazio, 200)
	if m := vazio.M(); m["itens"] == nil || len(m["itens"].([]any)) != 0 {
		t.Fatalf("lote sem linhas: %v", m)
	}

	// ---- dupla conciliação: as mesmas linhas de novo não passam, e o lote todo é recusado
	dup := loteDe(t, c.do("POST", base+"/lote", map[string]any{"linha_ids": todas(ls, "T1", "S1")}), 200)
	if dup.Modo != "revertido" || dup.Conciliadas != 0 || dup.Falhas != 2 {
		t.Fatalf("linha já conciliada: %+v", dup)
	}
	if baixasAtivas(t, c, "receber", receber4088) != 1 {
		t.Fatal("o lote recusado não pode dar outra baixa")
	}
	expect(t, c.do("POST", base+"/linhas/"+ls["P1"].ID+"/conciliar", map[string]any{"lancamento_id": receber4088}), 409)
	otherExt, _ := importarOFX(t, c, b.conta, lancOFX{"20261118", "1150.00", "Q1", "PIX RECEBIDO OUTRO"})
	outra, _ := linhasLote(t, c, otherExt)
	if outra["Q1"].Proposta != nil {
		t.Fatalf("o lançamento já quitado não é proposto de novo: %+v", outra["Q1"].Proposta)
	}
	// linha de outro extrato no lote deste: falha clara
	cruz := loteDe(t, c.do("POST", base+"/lote", map[string]any{"linha_ids": []string{outra["Q1"].ID}, "parcial": true}), 200)
	if cruz.Falhas != 1 || !strings.Contains(cruz.Itens[0].Motivo, "não pertence") {
		t.Fatalf("linha de outro extrato: %+v", cruz)
	}

	// ---- lotes e desfazer tudo de uma vez
	var lotes []struct {
		ID        string `json:"id"`
		Origem    string `json:"origem"`
		Linhas    int    `json:"linhas"`
		Restantes int    `json:"restantes"`
		Criados   int    `json:"criados"`
	}
	c.do("GET", base+"/lotes", nil).JSON(&lotes)
	if len(lotes) != 1 || lotes[0].ID != lote || lotes[0].Origem != "selecionadas" || lotes[0].Linhas != 4 || lotes[0].Restantes != 4 || lotes[0].Criados != 1 {
		t.Fatalf("lotes: %+v", lotes)
	}
	des := loteDe(t, c.do("POST", base+"/lotes/"+lote+"/desfazer", nil), 200)
	if des.Modo != "aplicado" || des.Conciliadas != 4 || des.Falhas != 0 {
		t.Fatalf("desfazer o lote: %+v", des)
	}
	ls, _ = linhasLote(t, c, extrato)
	for _, f := range []string{"T1", "P1", "P2", "B1"} {
		if l := ls[f]; l.Situacao != "pendente" || l.LoteID != nil || l.RegraID != nil || l.LancamentoID != nil {
			t.Fatalf("%s depois de desfazer: %+v", f, l)
		}
	}
	for _, x := range []struct{ tipo, id string }{{"receber", receber4088}, {"receber", receber5121}, {"pagar", pagarAurora}} {
		if statusLanc(t, c, x.tipo, x.id) == "confirmado" {
			t.Fatalf("lançamento %s deveria ter voltado a ficar em aberto", x.id)
		}
	}
	if statusLanc(t, c, "pagar", *criadoID(criado)) != "cancelado" {
		t.Fatal("o lançamento que o lote criou é cancelado ao desfazer")
	}
	expect(t, c.do("POST", base+"/lotes/"+lote+"/desfazer", nil), 409) // já desfeito
	expect(t, c.do("POST", base+"/lotes/00000000-0000-0000-0000-000000000001/desfazer", nil), 404)
	if saldo := contaSaldo(t, c, b.conta); saldo != "0.00" {
		t.Fatalf("o saldo volta a zero: %s", saldo)
	}

	// ---- aceitar tudo acima de N %: só as linhas de confiança alta
	lim := loteDe(t, c.do("POST", base+"/lote", map[string]any{"limite": 90}), 200)
	if lim.Modo != "aplicado" || lim.Conciliadas != 2 || lim.Criados != 1 {
		t.Fatalf("limite 90: %+v", lim)
	}
	ls, _ = linhasLote(t, c, extrato)
	if ls["T1"].Situacao != "conciliada" || ls["P1"].Situacao != "conciliada" || ls["P2"].Situacao != "pendente" || ls["B1"].Situacao != "pendente" {
		t.Fatal("só as de 90% ou mais")
	}
	c.do("GET", base+"/lotes", nil).JSON(&lotes)
	if len(lotes) != 2 || lotes[0].Origem != "limite" {
		t.Fatalf("lotes depois do limite: %+v", lotes)
	}
	// desfazer uma linha à mão tira a linha do lote; o lote desfaz o resto
	expect(t, c.do("POST", base+"/linhas/"+ls["P1"].ID+"/desfazer", nil), 200)
	c.do("GET", base+"/lotes", nil).JSON(&lotes)
	if lotes[0].Restantes != 1 {
		t.Fatalf("restantes: %+v", lotes[0])
	}
	des = loteDe(t, c.do("POST", base+"/lotes/"+lotes[0].ID+"/desfazer", nil), 200)
	if des.Conciliadas != 1 {
		t.Fatalf("só uma linha continuava no lote: %+v", des)
	}
}

func criadoID(m map[string]any) *string {
	s := m["id"].(string)
	return &s
}

// Período fechado (OE-01): uma linha recusada derruba o lote; com parcial, só ela fica de fora; desfazer também respeita o fechamento.
func TestConciliacaoLoteAtomicoEPeriodoFechado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Lote Fecha")
	b := montarFin(t, c)
	l1 := novoLanc(t, c, "pagar", b.pagar(map[string]any{"descricao": "Energia", "valor": "100,00", "vencimento": "2026-11-03"}))
	l2 := novoLanc(t, c, "pagar", b.pagar(map[string]any{"descricao": "Água", "valor": "200,00", "vencimento": "2026-11-10"}))
	extrato, _ := importarOFX(t, c, b.conta, lancOFX{"20261103", "-100.00", "A1", "DEB AUT ENERGIA"}, lancOFX{"20261110", "-200.00", "A2", "DEB AUT AGUA"})
	base := "/v1/financeiro/extratos/" + extrato
	ls, _ := linhasLote(t, c, extrato)
	ids := []string{ls["A1"].ID, ls["A2"].ID}
	fecharArea(t, c, "financeiro", "2026-11-05")

	// padrão: tudo ou nada
	res := loteDe(t, c.do("POST", base+"/lote", map[string]any{"linha_ids": ids}), 200)
	if res.Modo != "revertido" || res.Conciliadas != 0 || res.Falhas != 1 || res.LoteID != nil {
		t.Fatalf("lote com período fechado: %+v", res)
	}
	var falha, certa itemLoteAPI
	for _, it := range res.Itens {
		if it.LinhaID == ls["A1"].ID {
			falha = it
		} else {
			certa = it
		}
	}
	if falha.Situacao != "falha" || !strings.Contains(strings.ToLower(falha.Motivo), "fechad") || certa.Situacao != "revertida" {
		t.Fatalf("itens: falha=%+v certa=%+v", falha, certa)
	}
	ls, _ = linhasLote(t, c, extrato)
	if ls["A2"].Situacao != "pendente" || baixasAtivas(t, c, "pagar", l2) != 0 || baixasAtivas(t, c, "pagar", l1) != 0 {
		t.Fatal("nada pode ficar conciliado pela metade")
	}
	// a simulação mostra a mesma recusa, sem gravar
	sim := loteDe(t, c.do("POST", base+"/lote", map[string]any{"linha_ids": ids, "simular": true}), 200)
	if sim.Modo != "simulado" || sim.Falhas != 1 || sim.Conciliadas != 1 {
		t.Fatalf("simulação: %+v", sim)
	}

	// parcial: a que dá certo fica, a outra é relatada
	res = loteDe(t, c.do("POST", base+"/lote", map[string]any{"linha_ids": ids, "parcial": true}), 200)
	if res.Modo != "aplicado" || res.Conciliadas != 1 || res.Falhas != 1 || res.LoteID == nil || res.Total != "200.00" {
		t.Fatalf("lote parcial: %+v", res)
	}
	ls, _ = linhasLote(t, c, extrato)
	if ls["A1"].Situacao != "pendente" || ls["A2"].Situacao != "conciliada" || baixasAtivas(t, c, "pagar", l2) != 1 {
		t.Fatalf("parcial: A1=%s A2=%s", ls["A1"].Situacao, ls["A2"].Situacao)
	}
	// desfazer também respeita o fechamento: sem desfazer nada
	fecharArea(t, c, "financeiro", "2026-11-22")
	des := loteDe(t, c.do("POST", base+"/lotes/"+*res.LoteID+"/desfazer", nil), 200)
	if des.Modo != "revertido" || des.Conciliadas != 0 || des.Falhas != 1 {
		t.Fatalf("desfazer em período fechado: %+v", des)
	}
	ls, _ = linhasLote(t, c, extrato)
	if ls["A2"].Situacao != "conciliada" || baixasAtivas(t, c, "pagar", l2) != 1 {
		t.Fatal("o desfazer recusado não pode estornar nada")
	}
	fecharArea(t, c, "financeiro", "")
	des = loteDe(t, c.do("POST", base+"/lotes/"+*res.LoteID+"/desfazer", nil), 200)
	if des.Modo != "aplicado" || des.Conciliadas != 1 {
		t.Fatalf("desfazer com o período aberto: %+v", des)
	}
}

// Uma linha do banco que liquida vários lançamentos (a maquininha) e o desfazer dela.
func TestConciliacaoLinhaDividida(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Divisao")
	b := montarFin(t, c)
	v1 := novoLanc(t, c, "receber", b.receber(map[string]any{"descricao": "Venda 4101", "valor": "312,40", "vencimento": "2026-11-03"}))
	v2 := novoLanc(t, c, "receber", b.receber(map[string]any{"descricao": "Venda 4103", "valor": "198,90", "vencimento": "2026-11-05"}))
	v3 := novoLanc(t, c, "receber", b.receber(map[string]any{"descricao": "Venda 4104", "valor": "421,15", "vencimento": "2026-11-08"}))
	p1 := novoLanc(t, c, "pagar", b.pagar(map[string]any{"descricao": "Energia", "valor": "50,00", "vencimento": "2026-11-08"}))
	extrato, _ := importarOFX(t, c, b.conta, lancOFX{"20261110", "932.45", "C1", "CIELO LIQUIDACAO CREDITO"}, lancOFX{"20261111", "932.40", "C2", "CIELO LIQUIDACAO OUTRO"})
	base := "/v1/financeiro/extratos/" + extrato
	ls, _ := linhasLote(t, c, extrato)
	c1, c2 := ls["C1"].ID, ls["C2"].ID
	itens := func(ids ...string) []map[string]any {
		var out []map[string]any
		for _, id := range ids {
			out = append(out, map[string]any{"lancamento_id": id})
		}
		return out
	}

	// candidatos para dividir: só lançamentos em aberto do sentido da linha, de qualquer valor
	var cands []struct {
		LancamentoID string  `json:"lancamento_id"`
		BaixaID      *string `json:"baixa_id"`
	}
	c.do("GET", base+"/linhas/"+c1+"/candidatos?agrupar=true", nil).JSON(&cands)
	if len(cands) != 3 {
		t.Fatalf("candidatos para dividir: %+v", cands)
	}

	expect(t, c.do("POST", base+"/linhas/"+c1+"/agrupar", map[string]any{"itens": itens(v1)}), 422)     // 2 itens no mínimo
	expect(t, c.do("POST", base+"/linhas/"+c1+"/agrupar", map[string]any{"itens": itens(v1, v1)}), 422) // repetido
	expect(t, c.do("POST", base+"/linhas/"+c1+"/agrupar", map[string]any{"itens": itens(v1, p1)}), 422) // pagar numa entrada
	r := c.do("POST", base+"/linhas/"+c1+"/agrupar", map[string]any{"itens": itens(v1, v2)})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "A soma não confere") || !strings.Contains(string(r.Body), "R$ 511,30") {
		t.Fatalf("a soma não fecha: %s", r.Body)
	}
	if baixasAtivas(t, c, "receber", v1) != 0 {
		t.Fatal("a divisão recusada não grava nada")
	}

	r = c.do("POST", base+"/linhas/"+c1+"/agrupar", map[string]any{"itens": itens(v1, v2, v3)})
	expect(t, r, 200)
	var l linhaLoteAPI
	r.JSON(&l)
	if l.Situacao != "conciliada" || !l.Agrupada || l.Regra != "divisao" || len(l.Itens) != 3 || l.Itens[0].LancamentoID != v1 {
		t.Fatalf("linha dividida: %+v", l)
	}
	for _, id := range []string{v1, v2, v3} {
		if statusLanc(t, c, "receber", id) != "confirmado" {
			t.Fatalf("%s deveria estar quitado", id)
		}
	}
	if saldo := contaSaldo(t, c, b.conta); saldo != "932.45" {
		t.Fatalf("saldo depois da divisão: %s", saldo)
	}
	expect(t, c.do("POST", base+"/linhas/"+c1+"/agrupar", map[string]any{"itens": itens(v1, v2, v3)}), 409) // linha já conciliada
	expect(t, c.do("DELETE", base, nil), 409)                                                               // extrato com linha conciliada

	// desfazer a linha estorna a baixa de cada item
	r = c.do("POST", base+"/linhas/"+c1+"/desfazer", nil)
	expect(t, r, 200)
	for _, id := range []string{v1, v2, v3} {
		if baixasAtivas(t, c, "receber", id) != 0 || statusLanc(t, c, "receber", id) == "confirmado" {
			t.Fatalf("%s deveria voltar a ficar em aberto", id)
		}
	}
	if saldo := contaSaldo(t, c, b.conta); saldo != "0.00" {
		t.Fatalf("saldo depois de desfazer: %s", saldo)
	}

	// tolerância: o banco liquidou R$ 0,05 a menos; a diferença vira desconto no maior item
	expect(t, c.do("POST", base+"/linhas/"+c2+"/agrupar", map[string]any{"itens": itens(v1, v2, v3)}), 422)
	r = c.do("POST", base+"/linhas/"+c2+"/agrupar", map[string]any{"itens": itens(v1, v2, v3), "tolerancia": "0,05"})
	expect(t, r, 200)
	var maior map[string]any
	c.do("GET", "/v1/financeiro/contas-a-receber/"+v3, nil).JSON(&maior)
	var ativa map[string]any
	for _, x := range maior["baixas"].([]any) {
		if m := x.(map[string]any); m["estornada"] == false {
			ativa = m
		}
	}
	if ativa == nil || ativa["desconto"] != "0.05" || statusLanc(t, c, "receber", v3) != "confirmado" {
		t.Fatalf("a diferença vai para o maior item: %v", maior)
	}
	if saldo := contaSaldo(t, c, b.conta); saldo != "932.40" {
		t.Fatalf("saldo depois da divisão com tolerância: %s", saldo)
	}
	// a baixa de um item não aparece como candidata a outra linha
	extrato2, _ := importarOFX(t, c, b.conta, lancOFX{"20261112", "198.90", "C3", "OUTRO CREDITO"})
	ls2, _ := linhasLote(t, c, extrato2)
	if ls2["C3"].Proposta != nil {
		t.Fatalf("a baixa de um item de divisão não pode ser proposta de novo: %+v", ls2["C3"].Proposta)
	}
	c.do("GET", "/v1/financeiro/extratos/"+extrato2+"/linhas/"+ls2["C3"].ID+"/candidatos", nil).JSON(&cands)
	for _, k := range cands {
		if k.BaixaID != nil {
			t.Fatalf("baixa de item de divisão entre os candidatos: %+v", cands)
		}
	}
	expect(t, c.do("POST", "/v1/financeiro/extratos/"+extrato2+"/linhas/"+ls2["C3"].ID+"/conciliar", map[string]any{"lancamento_id": v2, "baixa_id": ativa["id"]}), 422)
}

// Regras automáticas valem na importação; baixar em aberto só sozinha com um único candidato; falha não derruba a importação.
func TestConciliacaoRegraAutomaticaNaImportacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Auto")
	b := montarFin(t, c)
	novaRegra(t, c, map[string]any{"nome": "Tarifas", "texto": "tarifa", "sentido": "saida", "acao": "criar", "plano_conta_id": b.despesa, "forma_pagamento_id": b.din, "automatica": true})
	novaRegra(t, c, map[string]any{"nome": "Pix", "texto": "pix recebido", "sentido": "entrada", "acao": "baixar", "automatica": true})
	novaRegra(t, c, map[string]any{"nome": "Manual", "texto": "seguro", "sentido": "saida", "acao": "criar", "plano_conta_id": b.despesa, "forma_pagamento_id": b.din}) // não automática
	unico := novoLanc(t, c, "receber", b.receber(map[string]any{"descricao": "Venda única", "valor": "300,00", "vencimento": "2026-11-10"}))
	novoLanc(t, c, "receber", b.receber(map[string]any{"descricao": "Venda A", "valor": "70,00", "vencimento": "2026-11-10"}))
	novoLanc(t, c, "receber", b.receber(map[string]any{"descricao": "Venda B", "valor": "70,00", "vencimento": "2026-11-11"}))

	extrato, r := importarOFX(t, c, b.conta,
		lancOFX{"20261110", "-39.90", "A1", "TARIFA PACOTE"},
		lancOFX{"20261110", "300.00", "A2", "PIX RECEBIDO CLIENTE"},
		lancOFX{"20261110", "70.00", "A3", "PIX RECEBIDO DOIS CANDIDATOS"}, // ambíguo: dois lançamentos de 70
		lancOFX{"20261110", "-80.00", "A4", "SEGURO DO CARTAO"},            // regra não automática: só propõe
	)
	if r.M()["auto_conciliadas"].(float64) != 2 || r.M()["auto_falhas"].(float64) != 0 {
		t.Fatalf("importação: %v", r.M())
	}
	ls, pg := linhasLote(t, c, extrato)
	if ls["A1"].Situacao != "conciliada" || ls["A2"].Situacao != "conciliada" || ls["A3"].Situacao != "pendente" || ls["A4"].Situacao != "pendente" {
		t.Fatalf("situações: %s %s %s %s", ls["A1"].Situacao, ls["A2"].Situacao, ls["A3"].Situacao, ls["A4"].Situacao)
	}
	if ls["A3"].Proposta == nil || ls["A4"].Proposta == nil || ls["A4"].Proposta.Automatica || pg.ComProposta != 2 {
		t.Fatalf("A3 (ambígua) e A4 só têm proposta: %+v", pg)
	}
	if statusLanc(t, c, "receber", unico) != "confirmado" {
		t.Fatal("o único candidato foi baixado")
	}
	var lotes []struct {
		ID     string `json:"id"`
		Origem string `json:"origem"`
		Linhas int    `json:"linhas"`
	}
	c.do("GET", "/v1/financeiro/extratos/"+extrato+"/lotes", nil).JSON(&lotes)
	if len(lotes) != 1 || lotes[0].Origem != "importacao" || lotes[0].Linhas != 2 {
		t.Fatalf("lote da importação: %+v", lotes)
	}
	des := loteDe(t, c.do("POST", "/v1/financeiro/extratos/"+extrato+"/lotes/"+lotes[0].ID+"/desfazer", nil), 200)
	if des.Conciliadas != 2 || statusLanc(t, c, "receber", unico) == "confirmado" {
		t.Fatalf("desfazer o lote da importação: %+v", des)
	}

	// período fechado: a regra automática falha, a linha fica pendente e a importação continua valendo
	fecharArea(t, c, "financeiro", "2026-11-22")
	_, r = importarOFX(t, c, b.conta, lancOFX{"20261120", "-12.00", "B1", "TARIFA TED"})
	if r.M()["auto_conciliadas"].(float64) != 0 || r.M()["auto_falhas"].(float64) != 1 || r.M()["novas"].(float64) != 1 {
		t.Fatalf("importação com período fechado: %v", r.M())
	}
}

// Isolamento por empresa, permissões e acesso às lojas.
func TestIsolamentoConciliacaoLote(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Lote Iso")
	b := montarFin(t, c)
	regra := novaRegra(t, c, map[string]any{"nome": "Tarifas", "texto": "tarifa", "sentido": "saida", "acao": "criar", "plano_conta_id": b.despesa, "forma_pagamento_id": b.din})
	extrato, _ := importarOFX(t, c, b.conta, lancOFX{"20261110", "-20.00", "I1", "TARIFA"})
	base := "/v1/financeiro/extratos/" + extrato
	ls, _ := linhasLote(t, c, extrato)
	res := loteDe(t, c.do("POST", base+"/lote", map[string]any{"linha_ids": []string{ls["I1"].ID}}), 200)
	lote := *res.LoteID

	// outra empresa não vê nem mexe
	d, _ := h.empresa("Fin Conc Lote Iso B")
	fb := montarFin(t, d)
	var rs []map[string]any
	d.do("GET", "/v1/financeiro/conciliacao/regras", nil).JSON(&rs)
	if len(rs) != 0 {
		t.Fatalf("B viu regras da A: %v", rs)
	}
	expect(t, d.do("PUT", "/v1/financeiro/conciliacao/regras/"+regra, map[string]any{"nome": "X", "acao": "baixar", "texto": "a"}), 404)
	expect(t, d.do("DELETE", "/v1/financeiro/conciliacao/regras/"+regra, nil), 404)
	expect(t, d.do("POST", "/v1/financeiro/conciliacao/regras/ordem", map[string]any{"ids": []string{regra}}), 404)
	expect(t, d.do("POST", base+"/lote", map[string]any{"limite": 50}), 404)
	expect(t, d.do("GET", base+"/lotes", nil), 404)
	expect(t, d.do("POST", base+"/lotes/"+lote+"/desfazer", nil), 404)
	expect(t, d.do("POST", base+"/linhas/"+ls["I1"].ID+"/agrupar", map[string]any{"itens": []map[string]any{{"lancamento_id": regra}, {"lancamento_id": lote}}}), 404)
	// regra da B com plano ou conta da A: recusada
	expect(t, d.do("POST", "/v1/financeiro/conciliacao/regras", map[string]any{"nome": "X", "acao": "criar", "texto": "a", "sentido": "saida", "plano_conta_id": b.despesa, "forma_pagamento_id": fb.din}), 422)
	expect(t, d.do("POST", "/v1/financeiro/conciliacao/regras", map[string]any{"nome": "X", "acao": "baixar", "texto": "a", "conta_id": b.conta}), 422)

	// o banco recusa referências cruzadas e sem tenant
	ctx := context.Background()
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Fin Conc Lote Iso B'`).Scan(&tenantB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO conciliacao_regras (id, tenant_id, nome, acao, texto, plano_conta_id, forma_pagamento_id, sentido) VALUES (gen_random_uuid(), $1, 'x', 'criar', 'a', $2, $3, 'saida')`, tenantB, b.despesa, fb.din)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar regra com plano de outra empresa: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO conciliacao_lotes (id, tenant_id, extrato_id, origem) VALUES (gen_random_uuid(), $1, $2, 'limite')`, tenantB, extrato)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar lote com extrato de outra empresa: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO extrato_linha_itens (id, tenant_id, linha_id, lancamento_id, baixa_id, valor) VALUES (gen_random_uuid(), $1, $2, gen_random_uuid(), gen_random_uuid(), 1)`, tenantB, ls["I1"].ID)
	if err == nil {
		t.Fatal("item de divisão com linha de outra empresa deveria ser barrado")
	}
	for _, tabela := range []string{"conciliacao_regras", "conciliacao_lotes", "extrato_linha_itens"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}

	// quem só vê contas a pagar lê as regras e os lotes, mas não cria regra nem concilia em lote
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	matriz := me["loja_atual"].(map[string]any)["id"].(string)
	leitor := usuarioComLojas(t, h, c, "Leitor Lote", []string{"financeiro.pagar.ver", "financeiro.auxiliares.ver"}, []string{matriz})
	expect(t, leitor.do("GET", "/v1/financeiro/conciliacao/regras", nil), 200)
	expect(t, leitor.do("GET", base+"/lotes", nil), 200)
	expect(t, leitor.do("POST", "/v1/financeiro/conciliacao/regras", map[string]any{"nome": "X", "acao": "baixar", "texto": "a"}), 403)
	expect(t, leitor.do("PUT", "/v1/financeiro/conciliacao/regras/"+regra, map[string]any{"nome": "X", "acao": "baixar", "texto": "a"}), 403)
	expect(t, leitor.do("DELETE", "/v1/financeiro/conciliacao/regras/"+regra, nil), 403)
	expect(t, leitor.do("POST", base+"/lote", map[string]any{"limite": 50}), 403)
	expect(t, leitor.do("POST", base+"/lotes/"+lote+"/desfazer", nil), 403)
	// sem permissão de criar lançamento a pagar, a regra que cria não vale no lote dele: a linha falha, não vira lançamento
	baixador := usuarioComLojas(t, h, c, "Baixador Lote", []string{"financeiro.baixar", "financeiro.pagar.ver", "financeiro.auxiliares.ver"}, []string{matriz})
	extrato2, _ := importarOFX(t, c, b.conta, lancOFX{"20261111", "-21.00", "I2", "TARIFA 2"})
	ls2, _ := linhasLote(t, c, extrato2)
	rb := loteDe(t, baixador.do("POST", "/v1/financeiro/extratos/"+extrato2+"/lote", map[string]any{"linha_ids": []string{ls2["I2"].ID}}), 200)
	if rb.Modo != "revertido" || rb.Falhas != 1 {
		t.Fatalf("sem permissão de criar a linha falha: %+v", rb)
	}

	// loja: quem só alcança a filial não concilia nem lê o que é da matriz (S-04)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Lote"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	gerente := usuarioComLojas(t, h, c, "Gerente Filial Lote", []string{"financeiro.baixar", "financeiro.pagar.ver", "financeiro.receber.ver", "financeiro.auxiliares.ver"}, []string{filial})
	ehProblema403(t, gerente.do("POST", "/v1/financeiro/extratos/"+extrato2+"/lote", map[string]any{"limite": 50}), "lote em extrato de outra loja")
	ehProblema403(t, gerente.do("GET", "/v1/financeiro/extratos/"+extrato2+"/lotes", nil), "lotes de outra loja")
	ehProblema403(t, gerente.do("POST", base+"/lotes/"+lote+"/desfazer", nil), "desfazer lote de outra loja")
	ehProblema403(t, gerente.do("POST", base+"/linhas/"+ls["I1"].ID+"/agrupar", map[string]any{"itens": []map[string]any{{"lancamento_id": regra}, {"lancamento_id": lote}}}), "dividir linha de outra loja")
}

// MCP: as regras e o lote usam o mesmo service; por padrão a ferramenta só simula.
func TestMCPConciliacaoLote(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Lote MCP")
	b := montarFin(t, c)
	extrato, _ := importarOFX(t, c, b.conta, lancOFX{"20261105", "-5.00", "M1", "TARIFA TED"})
	leitura := h.sessaoMCP(t, c)
	escrita := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()

	// a chave só de leitura não grava regra nem lote
	res, _ := leitura.CallTool(ctx, &mcp.CallToolParams{Name: "salvar_regra_conciliacao", Arguments: map[string]any{"nome": "X", "acao": "baixar", "texto": "a"}})
	if res == nil || !res.IsError {
		t.Fatal("a chave de leitura não pode salvar regra")
	}
	novaRegra(t, c, map[string]any{"nome": "Tarifas", "texto": "tarifa", "sentido": "saida", "acao": "criar", "plano_conta_id": b.despesa, "forma_pagamento_id": b.din})
	res, _ = leitura.CallTool(ctx, &mcp.CallToolParams{Name: "listar_regras_conciliacao", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), "Tarifas") {
		t.Fatalf("listar_regras_conciliacao: %s", textoMCP(res))
	}
	res, _ = leitura.CallTool(ctx, &mcp.CallToolParams{Name: "extrato_bancario_pendente", Arguments: map[string]any{"extrato_id": extrato}})
	if res.IsError || !strings.Contains(textoMCP(res), `"origem":"regra"`) {
		t.Fatalf("a proposta da regra aparece no extrato pendente: %s", textoMCP(res))
	}
	// P-01b: com mcp:write a chave de API pode pedir; as ferramentas de escrita da conciliação (classe financeiro) viram pedido
	// pendente de aprovação humana e nada é gravado até alguém aprovar
	regrasMCP(t, c, true, map[string]string{"financeiro": "pedir"})
	for nome, args := range map[string]map[string]any{
		"salvar_regra_conciliacao":  {"nome": "Tarifas", "acao": "criar", "texto": "tarifa", "sentido": "saida", "plano_conta_id": b.despesa, "forma_pagamento_id": b.din},
		"conciliar_lote_extrato":    {"extrato_id": extrato, "limite": 90, "confirmar": true},
		"desfazer_lote_conciliacao": {"extrato_id": extrato, "lote_id": "00000000-0000-0000-0000-000000000001"},
	} {
		res, _ = escrita.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if res == nil {
			t.Fatalf("%s: sem resposta", nome)
		}
		pendenteDe(t, res)
	}
	ls, _ := linhasLote(t, c, extrato)
	if ls["M1"].Situacao != "pendente" {
		t.Fatal("nada foi gravado")
	}
}

// Revisão OE-14: listar 500 linhas pendentes com 5 regras «baixar» não faz uma consulta por linha e regra (os candidatos vêm
// numa consulta só) e as propostas continuam as mesmas: cada uma das 100 primeiras linhas casa com o seu lançamento.
func TestConciliacaoListagemComMuitasLinhasERegras(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Muitas")
	b := montarFin(t, c)
	for i, tol := range []string{"", "0,50", "1,00", "2,00", "5,00"} {
		novaRegra(t, c, map[string]any{"nome": fmt.Sprintf("Pix %d", i+1), "texto": "pix", "sentido": "entrada", "acao": "baixar", "tolerancia": tol})
	}
	lancs := map[string]string{}
	var linhas []lancOFX
	for i := 0; i < 500; i++ {
		valor := fmt.Sprintf("%d.00", 1000+i*10)
		linhas = append(linhas, lancOFX{"20261110", valor, fmt.Sprintf("M%03d", i), "PIX RECEBIDO"})
		if i < 100 {
			lancs[fmt.Sprintf("M%03d", i)] = novoLanc(t, c, "receber", b.receber(map[string]any{"descricao": fmt.Sprintf("Venda %d", i), "valor": fmt.Sprintf("%d,00", 1000+i*10), "vencimento": "2026-11-10"}))
		}
	}
	extrato, _ := importarOFX(t, c, b.conta, linhas...)
	ini := time.Now()
	r := c.do("GET", "/v1/financeiro/extratos/"+extrato+"/linhas?per_page=200", nil)
	expect(t, r, 200)
	if d := time.Since(ini); d > 8*time.Second {
		t.Fatalf("listar 500 linhas com 5 regras levou %v", d)
	}
	var pg paginaLoteAPI
	r.JSON(&pg)
	if pg.ComProposta != 100 || pg.SemProposta != 400 {
		t.Fatalf("propostas: %d com, %d sem", pg.ComProposta, pg.SemProposta)
	}
	for _, l := range pg.Items {
		want, ok := lancs[l.FITID]
		switch {
		case ok && (l.Proposta == nil || l.Proposta.Candidato == nil || l.Proposta.Candidato.LancamentoID != want || l.Proposta.Acao != "baixar"):
			t.Fatalf("%s: proposta errada: %+v", l.FITID, l.Proposta)
		case !ok && l.Proposta != nil:
			t.Fatalf("%s não devia ter proposta: %+v", l.FITID, l.Proposta)
		}
	}
}

// Revisão OE-14: dois lotes simultâneos que propõem os mesmos lançamentos, em ordens de data opostas, não travam em círculo
// (nada de 500): no máximo um concilia cada lançamento e o outro relata a falha.
func TestConciliacaoLotesSimultaneosNaoTravam(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Concorrente")
	b := montarFin(t, c)
	novaRegra(t, c, map[string]any{"nome": "Crédito", "texto": "cred", "sentido": "entrada", "acao": "baixar"})
	const n = 20
	for rodada := 0; rodada < 3; rodada++ {
		var lancs []string
		var l1, l2 []lancOFX
		for i := 0; i < n; i++ {
			v := 100 + rodada*100 + i
			lancs = append(lancs, novoLanc(t, c, "receber", b.receber(map[string]any{"descricao": fmt.Sprintf("V%d", i), "valor": fmt.Sprintf("%d,00", v), "vencimento": "2026-11-10"})))
			// o primeiro extrato percorre os lançamentos em um sentido de data, o segundo no oposto
			l1 = append(l1, lancOFX{fmt.Sprintf("202611%02d", 1+i), fmt.Sprintf("%d.00", v), fmt.Sprintf("A%d-%d", rodada, i), "CRED A"})
			l2 = append(l2, lancOFX{fmt.Sprintf("202611%02d", n-i), fmt.Sprintf("%d.00", v), fmt.Sprintf("B%d-%d", rodada, i), "CRED B"})
		}
		e1, _ := importarOFX(t, c, b.conta, l1...)
		e2, _ := importarOFX(t, c, b.conta, l2...)
		var ids [2][]string
		for i, e := range []string{e1, e2} {
			ls, _ := linhasLote(t, c, e)
			for _, l := range ls {
				if l.Situacao == "pendente" {
					ids[i] = append(ids[i], l.ID)
				}
			}
		}
		var wg sync.WaitGroup
		var res [2]resp
		largada := make(chan struct{})
		for i, e := range []string{e1, e2} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-largada
				res[i] = c.do("POST", "/v1/financeiro/extratos/"+e+"/lote", map[string]any{"linha_ids": ids[i], "parcial": true})
			}()
		}
		close(largada)
		wg.Wait()
		for i, r := range res {
			if r.Status != 200 {
				t.Fatalf("rodada %d, lote %d: esperava 200, veio %d %s", rodada, i+1, r.Status, r.Body)
			}
			var lote resultadoLoteAPI
			r.JSON(&lote)
			for _, it := range lote.Itens {
				// um deadlock do banco não é erro de negócio: aparece como o motivo genérico da linha
				if it.Situacao == "falha" && strings.Contains(it.Motivo, "Não foi possível conciliar esta linha") {
					t.Fatalf("rodada %d, lote %d: falha técnica (deadlock?) em vez de recusa de negócio: %+v", rodada, i+1, it)
				}
			}
		}
		for _, l := range lancs {
			if k := baixasAtivas(t, c, "receber", l); k != 1 {
				t.Fatalf("rodada %d: o lançamento %s tem %d baixas ativas (esperava exatamente 1)", rodada, l, k)
			}
		}
	}
}

// Revisão OE-14: importação em que todas as regras automáticas falham não deixa um lote vazio gravado.
func TestConciliacaoImportacaoSemLoteOrfao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Conc Orfao")
	b := montarFin(t, c)
	novaRegra(t, c, map[string]any{"nome": "Tarifas", "texto": "tarifa", "sentido": "saida", "acao": "criar", "plano_conta_id": b.despesa, "forma_pagamento_id": b.din, "automatica": true})
	fecharArea(t, c, "financeiro", "2026-11-22")
	extrato, r := importarOFX(t, c, b.conta, lancOFX{"20261120", "-12.00", "B1", "TARIFA TED"})
	if r.M()["auto_conciliadas"].(float64) != 0 || r.M()["auto_falhas"].(float64) != 1 {
		t.Fatalf("importação: %v", r.M())
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM conciliacao_lotes WHERE extrato_id = $1`, extrato).Scan(&n); err != nil || n != 0 {
		t.Fatalf("lotes gravados para a importação que não conciliou nada: %d (%v)", n, err)
	}
}
