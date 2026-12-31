package app_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	bancoapi "nitrous/api/internal/bancos/api"
)

// X-36c: seletor «Pix do Inter» (cobranças pagas do banco simulado, sem chamada externa) e selo «Pronto para 14/12».

type pixInterResp struct {
	ContaConfigurada bool `json:"conta_configurada"`
	Items            []struct {
		ID          string `json:"id"`
		IDTransacao string `json:"id_transacao"`
		Valor       string `json:"valor"`
		PagoEm      string `json:"pago_em"`
		CNPJBasePSP string `json:"cnpj_base_psp"`
	} `json:"items"`
}

func TestFiscalVinculoPixInterSeletor(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Seletor Vinculo")
	path := e.avisoPath(t)
	ids := e.receber(t, nil)

	var vazio pixInterResp
	expect(t, e.c.do("GET", "/v1/fiscal/transacoes-pagamento/pix-inter", nil), 200)
	e.c.do("GET", "/v1/fiscal/transacoes-pagamento/pix-inter", nil).JSON(&vazio)
	if !vazio.ContaConfigurada || len(vazio.Items) != 0 {
		t.Fatalf("conta do Inter configurada, nenhuma cobrança paga ainda: %+v", vazio)
	}

	// cobrança ativa (não paga) não entra; depois de paga, entra
	r := e.c.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": ids[0]})
	expect(t, r, 201)
	txid := r.M()["txid"].(string)
	var lista pixInterResp
	e.c.do("GET", "/v1/fiscal/transacoes-pagamento/pix-inter", nil).JSON(&lista)
	if len(lista.Items) != 0 {
		t.Fatalf("Pix ativo não pode aparecer: %+v", lista)
	}
	bancoapi.Simulado.PagarPix(txid, decimal.RequireFromString("500.00"), time.Now())
	expect(t, e.aviso(t, path, map[string]any{"pix": []map[string]any{{"txid": txid, "valor": "500.00", "endToEndId": "E1"}}}), 204)
	e.c.do("GET", "/v1/fiscal/transacoes-pagamento/pix-inter", nil).JSON(&lista)
	if len(lista.Items) != 1 || lista.Items[0].IDTransacao != txid || lista.Items[0].Valor != "500.00" || lista.Items[0].CNPJBasePSP != "00416968" || lista.Items[0].PagoEm == "" {
		t.Fatalf("Pix pago: %+v", lista)
	}

	// escolhido, vira a transação (txid, meio 17, valor, base do PSP) e sai do seletor
	tr := e.c.do("POST", "/v1/fiscal/transacoes-pagamento", map[string]any{"banco_api_pix_id": lista.Items[0].ID, "cnpj_receb": cnpjRecebedorVinculo})
	expect(t, tr, 201)
	if tr.M()["id_transacao"] != txid || tr.M()["meio"] != "17" || tr.M()["cnpj_base_psp"] != "00416968" || tr.M()["origem"] != "banco_api_pix" || tr.M()["valor"] != "500.00" {
		t.Fatalf("transação do Pix: %v", tr.M())
	}
	e.c.do("GET", "/v1/fiscal/transacoes-pagamento/pix-inter", nil).JSON(&lista)
	if len(lista.Items) != 0 {
		t.Fatalf("o Pix já usado não pode voltar ao seletor: %+v", lista)
	}

	// outra empresa não vê o Pix e, sem a conta do Inter, o seletor fica escondido
	outra, _ := h.empresa("Sem Inter Vinculo")
	var b pixInterResp
	expect(t, outra.do("GET", "/v1/fiscal/transacoes-pagamento/pix-inter", nil), 200)
	outra.do("GET", "/v1/fiscal/transacoes-pagamento/pix-inter", nil).JSON(&b)
	if b.ContaConfigurada || len(b.Items) != 0 {
		t.Fatalf("outra empresa sem Inter: %+v", b)
	}
}

type prontidaoResp struct {
	Pronto       bool   `json:"pronto"`
	DataAlvo     string `json:"data_alvo"`
	ChaveLigada  bool   `json:"chave_ligada"`
	Transacoes   int    `json:"transacoes"`
	Pacote       string `json:"pacote"`
	Verificacoes []struct {
		Codigo   string `json:"codigo"`
		Situacao string `json:"situacao"`
	} `json:"verificacoes"`
}

func (p prontidaoResp) situacao(codigo string) string {
	for _, v := range p.Verificacoes {
		if v.Codigo == codigo {
			return v.Situacao
		}
	}
	return ""
}

func TestFiscalVinculoProntidao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Vinculo Prontidao")
	montarFiscal(t, c)
	ler := func() prontidaoResp {
		var p prontidaoResp
		r := c.do("GET", "/v1/fiscal/vinculo-pagamento/prontidao", nil)
		expect(t, r, 200)
		r.JSON(&p)
		return p
	}
	// chave desligada (padrão) e sem transações: pronto, com aviso no cadastro
	p := ler()
	if !p.Pronto || p.ChaveLigada || p.DataAlvo != "2026-12-14" || p.Pacote != "PL 010h v1.03" || p.situacao("xsd_embutido") != "ok" || p.situacao("chave") != "ok" || p.situacao("cadastro_transacoes") != "atencao" {
		t.Fatalf("chave desligada: %+v", p)
	}
	// chave ligada sem nenhuma transação: vermelho
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"vincular_pagamento": true})), 200)
	p = ler()
	if p.Pronto || !p.ChaveLigada || p.situacao("cadastro_transacoes") != "erro" {
		t.Fatalf("chave ligada sem transações: %+v", p)
	}
	// com a transação cadastrada: verde
	novaTransacaoPagamento(t, c, nil)
	p = ler()
	if !p.Pronto || p.Transacoes != 1 || p.situacao("cadastro_transacoes") != "ok" {
		t.Fatalf("chave ligada com transação: %+v", p)
	}
	// outra empresa não enxerga a transação desta
	outra, _ := h.empresa("Vinculo Prontidao B")
	montarFiscal(t, outra)
	var pb prontidaoResp
	outra.do("GET", "/v1/fiscal/vinculo-pagamento/prontidao", nil).JSON(&pb)
	if pb.Transacoes != 0 || pb.ChaveLigada {
		t.Fatalf("isolamento: %+v", pb)
	}
}
