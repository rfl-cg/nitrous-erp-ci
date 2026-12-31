package app_test

import (
	"context"
	"strings"
	"testing"
)

// ROB-134: CNPJ com letras não vai ao banco só com os números (que aqui formam um CPF válido de outra pessoa).
func TestBoletosCNPJComLetrasEhRecusado(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Alfa")
	const msg = "O CNPJ do cliente tem letras, e o boleto ainda não aceita este formato."
	erroDe := func(res map[string]any) string {
		erros := res["erros"].([]any)
		if len(erros) != 1 || len(res["gerados"].([]any)) != 0 {
			t.Fatalf("esperava uma recusa: %v", res)
		}
		return erros[0].(map[string]any)["mensagem"].(string)
	}
	mudarCadastro := func(id, doc any) {
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET documento = $2 WHERE id = $1`, id, doc); err != nil {
			t.Fatal(err)
		}
	}
	mudarDocumento := func(doc string) { mudarCadastro(e.cliente, doc) }

	r := e.c.do("POST", "/v1/clientes", clientePJ("12.AHD.345/0001-98", "Alfa Teste"))
	expect(t, r, 201)
	ids := e.receber(t, map[string]any{"pessoa_id": r.M()["id"]})
	if m := erroDe(e.gerar(t, ids...)); m != msg {
		t.Fatalf("gerar: %q", m)
	}
	el := e.c.do("GET", "/v1/financeiro/boletos/elegiveis", nil).M()["items"].([]any)
	if len(el) != 1 || el[0].(map[string]any)["aviso"] != msg {
		t.Fatalf("elegíveis: %v", el)
	}
	// libera o documento: o cadastro não aceita repetido e o outro cliente vai recebê-lo abaixo
	mudarCadastro(r.M()["id"], nil)

	// o cadastro ganha letras depois do boleto emitido: a entrada não sai no arquivo
	ids = e.receber(t, nil)
	e.gerar(t, ids...)
	bid := e.boletos(t, "lancamento_id="+ids[0])[0]["id"].(string)
	mudarDocumento("12AHD345000198")
	rr := e.c.do("POST", "/v1/financeiro/boletos/remessas", map[string]any{"forma_pagamento_id": e.forma, "boleto_ids": []string{bid}})
	expect(t, rr, 409)
	if !strings.Contains(texto(rr), msg) {
		t.Fatalf("remessa de entrada: %s", rr.Body)
	}

	// já enviado: a baixa continua saindo, para retirar o título do banco
	mudarDocumento("11444777000161")
	e.remessa(t, bid)
	mudarDocumento("12AHD345000198")
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+bid+"/cancelar", nil), 200)
	if itens := e.remessa(t, bid)["itens"].([]any); len(itens) != 1 || itens[0].(map[string]any)["movimento"] != "baixa" {
		t.Fatalf("remessa de baixa: %v", itens)
	}

	// loja com CNPJ de letras
	mudarDocumento("11444777000161")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lojas SET cnpj = '12ABC34501DE35' WHERE razao_social = 'Loja Boleto Teste Ltda'`); err != nil {
		t.Fatal(err)
	}
	if m := erroDe(e.gerar(t, e.receber(t, nil)...)); m != "O CNPJ da loja tem letras, e o boleto ainda não aceita este formato." {
		t.Fatalf("loja: %q", m)
	}
}

// ROB-139: o protesto de pagador que ganhou letras no CNPJ é recusado na hora, sem gravar o pedido (com ele gravado a
// remessa inteira falharia). O CNPJ só com números protesta como antes. Vale para a rota e para o agente (MCP).
func TestBoletosProtestoCNPJComLetras(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Protesto Alfa")
	const msg = "O CNPJ do cliente tem letras, e o boleto ainda não aceita este formato."
	mudarDocumento := func(doc string) {
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET documento = $2 WHERE id = $1`, e.cliente, doc); err != nil {
			t.Fatal(err)
		}
	}
	ids := e.receber(t, map[string]any{"vencimento": "2026-01-10"})
	e.gerar(t, ids...)
	bid := e.boletos(t, "lancamento_id="+ids[0])[0]["id"].(string)
	e.remessa(t, bid) // enviado e vencido
	protestar := "/v1/financeiro/boletos/" + bid + "/protestar"
	semPedido := func() {
		t.Helper()
		if b := e.boletos(t, "lancamento_id="+ids[0])[0]; b["instrucao"] != "" || b["situacao"] != "enviado" {
			t.Fatalf("a recusa não pode gravar o pedido: %v", b)
		}
		ev := e.c.do("GET", "/v1/financeiro/boletos/"+bid+"/eventos", nil)
		expect(t, ev, 200)
		if strings.Contains(texto(ev), "protesto_solicitado") {
			t.Fatalf("a recusa não pode deixar evento: %s", ev.Body)
		}
	}

	mudarDocumento("12AHD345000198")
	// quem não tem a loja do boleto recebe 403, sem saber da situação dele nem do cadastro do cliente
	filial := e.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial B"})
	expect(t, filial, 201)
	outra := usuarioComLojas(t, h, e.c, "So filial", gruposAmplos, []string{filial.M()["id"].(string)})
	ehProblema403(t, outra.do("POST", protestar, nil), "protestar")
	ehProblema403(t, outra.do("GET", "/v1/financeiro/boletos/"+bid+"/eventos", nil), "eventos")

	r := e.c.do("POST", protestar, nil)
	expect(t, r, 409)
	if !strings.Contains(texto(r), msg) {
		t.Fatalf("protestar: %s", r.Body)
	}
	semPedido()

	// pelo agente: o pedido aprovado falha com a mesma frase
	regrasMCP(t, e.c, true, map[string]string{"financeiro": "liberar", "sistema": "liberar"})
	ag, _ := novoAgente(t, h, e.c, "Agente protesto")
	pedido := pendenteDe(t, ag.chama("protestar_boleto", map[string]any{"id": bid}))
	a := e.c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
	expect(t, a, 200)
	if m := a.M(); m["estado"] != "falhou" || !strings.Contains(m["erro_execucao"].(string), msg) {
		t.Fatalf("protestar pelo agente: %s", a.Body)
	}
	semPedido()

	mudarDocumento("11444777000161")
	r = e.c.do("POST", protestar, nil)
	expect(t, r, 200)
	if r.M()["instrucao"] != "protesto" {
		t.Fatalf("CNPJ numérico protesta como antes: %s", r.Body)
	}
}
