package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/integracoes/mercadopago"
)

// MP-04, terceira revisão: link ativo e não pago não prende nada (como antes do pacote); dinheiro recebido sem baixa prende e tem
// saída («já resolvido» ou estorno no Mercado Pago); conciliação bancária e cheque pedem confirmação com a maquininha cobrando.

func (e mpEnv) pendentesLink(t *testing.T) string {
	t.Helper()
	r := e.c.do("GET", "/v1/financeiro/mercado-pago/links/pendentes", nil)
	expect(t, r, 200)
	return string(r.Body)
}

// resolver marca os pagamentos que a tela mostraria agora (sem nenhum, manda um id que não existe: a recusa é do servidor).
func (e mpEnv) resolver(id, motivo string) resp {
	vistos := []string{}
	recebidos, _ := e.c.do("GET", "/v1/financeiro/mercado-pago/links/"+id, nil).M()["recebidos"].([]any)
	for _, x := range recebidos {
		vistos = append(vistos, x.(map[string]any)["pagamento_id"].(string))
	}
	if len(vistos) == 0 {
		vistos = []string{"nenhum"}
	}
	return e.resolverVistos(id, motivo, vistos...)
}

func (e mpEnv) resolverVistos(id, motivo string, pagamentos ...string) resp {
	return e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+id+"/resolver", map[string]any{"motivo": motivo, "pagamentos": pagamentos})
}

func TestMPLinkAtivoNaoPrendeNada(t *testing.T) {
	e := montarMP(t, "MP Link Livre")
	x := montarVendas(t, e.c)
	base := "/v1/financeiro/contas-a-receber"
	venda := func() (string, string) {
		t.Helper()
		r := e.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}},
			"parcelas": []map[string]any{{"vencimento": diaRelogio(10), "valor": "31,20", "forma_id": e.forma}}})
		expect(t, r, 201)
		id := r.M()["id"].(string)
		lanc := e.vivas(t, id)[0]
		e.criarLink(t, lanc)
		return id, lanc
	}
	// reabrir e cancelar a venda
	for _, sit := range []string{"Em aberto", "Cancelada"} {
		v, _ := venda()
		expect(t, e.c.do("PUT", "/v1/vendas/"+v+"/situacao", map[string]any{"situacao_id": x.sitVen[sit]}), 200)
	}
	// devolução que abate a parcela
	v, _ := venda()
	expect(t, e.c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": v, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	// mudar o valor e o cliente, cancelar e excluir a conta
	lancs := []string{e.receber(t, nil)[0], e.receber(t, nil)[0], e.receber(t, nil)[0]}
	for _, l := range lancs {
		e.criarLink(t, l)
	}
	expect(t, e.c.do("PUT", base+"/"+lancs[0], e.b.receber(map[string]any{"pessoa_id": x.cliente, "vencimento": diaRelogio(10), "valor": "400,00"})), 200)
	expect(t, e.c.do("POST", base+"/"+lancs[1]+"/cancelar", nil), 200)
	expect(t, e.c.do("POST", base+"/excluir", map[string]any{"ids": []string{lancs[2]}}), 200)
}

func TestMPLinkDinheiroSemBaixaTemSaida(t *testing.T) {
	e := montarMP(t, "MP Link Saida")
	base := "/v1/financeiro/contas-a-receber"
	excluir := func(l string) resp { return e.c.do("POST", base+"/excluir", map[string]any{"ids": []string{l}}) }
	lancs := []string{e.receber(t, nil)[0], e.receber(t, nil)[0], e.receber(t, nil)[0]}

	// conta excluída com o link aberto e paga depois: aparece para uma pessoa
	link := e.criarLink(t, lancs[0])
	id := link["id"].(string)
	expect(t, excluir(lancs[0]), 200)
	if _, err := e.f.PagarPorReferencia(id, decimal.Zero, true); err != nil {
		t.Fatal(err)
	}
	if b := e.pendentesLink(t); !strings.Contains(b, id) || !strings.Contains(b, `"conta_excluida":true`) {
		t.Fatalf("pendentes: %s", b)
	}
	s := e.h.sessaoMCP(t, e.c, "mcp:read")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_links_pagamento_pendentes", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("listar_links_pagamento_pendentes: %v %+v", err, res)
	}
	if b, _ := json.Marshal(res); !strings.Contains(string(b), id) || strings.Contains(string(b), "APP_USR") {
		t.Fatalf("pendentes pelo MCP: %s", b)
	}
	expect(t, e.resolver(id, "devolvido em dinheiro"), 200)

	// conta cancelada e paga depois: a exclusão pede a saída; chave de API e motivo vazio não passam
	link = e.criarLink(t, lancs[1])
	id = link["id"].(string)
	expect(t, e.c.do("POST", base+"/"+lancs[1]+"/cancelar", nil), 200)
	if _, err := e.f.PagarPorReferencia(id, decimal.Zero, true); err != nil {
		t.Fatal(err)
	}
	recusado(t, excluir(lancs[1]), "link de pagamento")
	recusado(t, excluir(lancs[1]), "Conta a receber nº")
	chave, _ := e.h.chaveMCP(t, e.c, "Agente", "mcp:read", "mcp:write")
	agente := &client{h: e.h, token: chave}
	if st := agente.do("POST", "/v1/financeiro/mercado-pago/links/"+id+"/resolver", map[string]any{"motivo": "x", "pagamentos": []string{"1"}}).Status; st != 401 && st != 403 {
		t.Fatalf("chave de API: %d", st)
	}
	expect(t, e.resolver(id, "   "), 422)
	r := e.resolver(id, "devolvido por Pix fora do Mercado Pago")
	expect(t, r, 200)
	if r.M()["sem_baixa"] != false || r.M()["resolvido_motivo"] != "devolvido por Pix fora do Mercado Pago" {
		t.Fatalf("resolvido: %s", r.Body)
	}
	expect(t, e.resolver(id, "de novo"), 409)
	// consultar de novo não baixa o que a pessoa já resolveu
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+id+"/consultar", nil), 200)
	if baixasDe(e.lanc(t, lancs[1])) != 0 {
		t.Fatal("baixou o que já estava resolvido")
	}
	expect(t, excluir(lancs[1]), 200)

	// devolvido no Mercado Pago sem aviso: consultar solta
	link = e.criarLink(t, lancs[2])
	id = link["id"].(string)
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+id+"/cancelar", nil), 200)
	pg, err := e.f.PagarPorReferencia(id, decimal.Zero, true)
	if err != nil {
		t.Fatal(err)
	}
	// olhar de novo não baixa o que chegou depois do cancelamento
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+id+"/consultar", nil), 200)
	if baixasDe(e.lanc(t, lancs[2])) != 0 {
		t.Fatal("baixou o pagamento de um link cancelado")
	}
	recusado(t, excluir(lancs[2]), "link de pagamento")
	if err := e.f.Reembolsar(pg, decimal.RequireFromString(link["valor"].(string)), false); err != nil {
		t.Fatal(err)
	}
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+id+"/consultar", nil), 200)
	expect(t, excluir(lancs[2]), 200)
}

func TestMPPointConciliacaoEChequePedemConfirmacao(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Concilia")
	id := e.cobrarOk(t, lanc)
	dia := strings.ReplaceAll(diaRelogio(0), "-", "")
	ext, _ := importarOFX(t, e.c, e.b.conta, lancOFX{dia, "450.00", "mp1", "CREDITO"})
	linha := linhasDe(t, e.c, ext)["mp1"].ID
	rota := "/v1/financeiro/extratos/" + ext + "/linhas/" + linha + "/conciliar"
	recusado(t, e.c.do("POST", rota, map[string]any{"lancamento_id": lanc}), "cobranca-na-maquininha")
	expect(t, e.c.do("POST", rota, map[string]any{"lancamento_id": lanc, "confirmar_cobranca_na_maquininha": true}), 200)

	e.agir(t, id, "expirar", "") // a maquininha fica livre para a próxima
	outra := e.receber(t, nil)[0]
	r := e.c.do("POST", "/v1/financeiro/cheques", map[string]any{"lancamento_id": outra, "cliente_id": e.cliente, "numero": "000123", "banco": "341", "agencia": "0712", "conta": "45678-9",
		"emitente": "Cliente Point", "valor": "450,00", "bom_para": diaRelogio(0)})
	expect(t, r, 201)
	cheque := r.M()["id"].(string)
	expect(t, e.c.do("POST", "/v1/financeiro/cheques/"+cheque+"/depositar", map[string]any{"conta_bancaria_id": e.b.conta, "confirmar_antecipado": true}), 200)
	expect(t, e.cobrar(outra, mercadopago.TerminalFalso, uuid.NewString()), 201)
	recusado(t, e.c.do("POST", "/v1/financeiro/cheques/"+cheque+"/compensar", map[string]any{}), "cobranca-na-maquininha")
	expect(t, e.c.do("POST", "/v1/financeiro/cheques/"+cheque+"/compensar", map[string]any{"confirmar_cobranca_na_maquininha": true}), 200)
}
