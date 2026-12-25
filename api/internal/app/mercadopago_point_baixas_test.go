package app_test

import (
	"strings"
	"sync"
	"testing"

	"github.com/shopspring/decimal"
)

// recebimentos-51: a regra da maquininha vale também nas liberações dos canais e nos repasses das outras adquirentes; link em
// conferência não baixa sozinho; «Já resolvi» só o que a pessoa viu; pagamento em dobro aparece na lista.

// cobrancaNaMaquininhaFalsa grava uma cobrança aberta na maquininha para a conta, sem passar pelo Mercado Pago.
func cobrancaNaMaquininhaFalsa(t *testing.T, h *harness, lanc string) {
	t.Helper()
	contar(t, h, `WITH c AS (INSERT INTO integracoes_conexoes (tenant_id, provedor, ext_conta_id) SELECT tenant_id, 'mp', 'falsa-' || id FROM lancamentos WHERE id = $1 RETURNING id),
		n AS (INSERT INTO mp_point_cobrancas (id, tenant_id, loja_id, conexao_id, lancamento_id, chave, terminal_id, valor, situacao)
			SELECT gen_random_uuid(), l.tenant_id, l.loja_id, c.id, l.id, gen_random_uuid(), 'T1', 1, 'aberta' FROM lancamentos l, c WHERE l.id = $1 RETURNING 1)
		SELECT count(*) FROM n`, lanc)
}

func TestMPPointRepasseDeAdquirentePedeConfirmacao(t *testing.T) {
	e := montarCartoes(t, "MP Point Repasse Cielo")
	lanc := e.conta(t, e.credito, "Venda PED-1001", "100,00", "2026-12-16")
	e.configCielo(t, map[string]any{"conta_bancaria_id": e.b.conta, "plano_taxa_id": e.b.despesa, "codigo_afiliacao": "1234567890"})
	e.importarCielo(t, "captura-03.txt")
	e.importarCielo(t, "liquidacao-04.txt")
	extrato, _ := importarOFX(t, e.c, e.b.conta, lancOFX{"20261216", "98.00", "CLO1", "CIELO LIQUIDACAO VISA"})
	id := ""
	for _, r := range e.repassesCielo(t) {
		if r["carteira"] == "Visa Crédito" {
			id = r["id"].(string)
		}
	}
	cobrancaNaMaquininhaFalsa(t, e.h, lanc)
	baixas := func() int {
		return contar(t, e.h, `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL`, lanc)
	}

	// o lote nunca confirma: a linha fica pendente, com o motivo
	r := e.c.do("POST", "/v1/financeiro/cartoes/adquirentes/cielo/repasses/conciliar", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "maquininha") || !strings.Contains(string(r.Body), `"falha"`) || baixas() != 0 {
		t.Fatalf("lote: %s", r.Body)
	}
	// «aceitar propostas» não confirma: a recusa diz onde confirmar
	r = e.c.do("POST", "/v1/financeiro/extratos/"+extrato+"/lote", map[string]any{"linha_ids": []string{linhasDe(t, e.c, extrato)["CLO1"].ID}})
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "Conciliação de cartões") || baixas() != 0 {
		t.Fatalf("aceitar proposta: %s", r.Body)
	}
	rota := "/v1/financeiro/cartoes/repasses/" + id + "/conciliar"
	recusado(t, e.c.do("POST", rota, map[string]any{}), "cobranca-na-maquininha")
	if baixas() != 0 {
		t.Fatal("baixou sem confirmar")
	}
	expect(t, e.c.do("POST", rota, map[string]any{"confirmar_cobranca_na_maquininha": true}), 200)
	if baixas() != 1 {
		t.Fatal("com a confirmação, uma baixa")
	}
}

func TestMPPointRepasseDeCanalPedeConfirmacao(t *testing.T) {
	x := novoCenarioPedidos(t, "MP Point Canal", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "30", "60", "MLB1")
	x.mundo.AdicionarPedido(pedidoML("2000001", "pago", "MLB1", "CAM-01", 2, "60", "15", cpfComprador))
	x.importarPedidos(t, conta)
	expect(t, x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config-tarifas", map[string]any{"plano_conta_id": x.planoPagamento(t), "conta_bancaria_id": x.contaBancaria(t)}), 200)
	expect(t, enviarLiberacoes(x.c, x.contaBancaria(t), "liberacoes.csv", []byte(relatorioMP)), 201)
	venda := x.pedido(t, "2000001")["pedido_id"].(string)
	lanc := textoSQL(t, x.h, `SELECT id::text FROM lancamentos WHERE origem = 'venda' AND origem_id = $1 AND tipo = 'receber' AND deleted_at IS NULL`, venda)
	cobrancaNaMaquininhaFalsa(t, x.h, lanc)

	rota := "/v1/canais/repasses/" + x.repasse(t, "2000001")["id"].(string) + "/conciliar"
	recusado(t, x.c.do("POST", rota, map[string]any{}), "cobranca-na-maquininha")
	if contar(t, x.h, `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1`, lanc) != 0 {
		t.Fatal("baixou sem confirmar")
	}
	// pelo MCP (sempre com aprovação): sem a confirmação falha ao executar, com ela concilia
	regrasMCP(t, x.c, true, map[string]string{"sistema": "liberar", "financeiro": "liberar"})
	ag, _ := novoAgente(t, x.h, x.c, "Agente repasse maquininha")
	args := map[string]any{"repasse_id": x.repasse(t, "2000001")["id"].(string)}
	p := pendenteDe(t, ag.chama("conciliar_repasse_canal", args))
	r := x.c.do("POST", "/v1/aprovacoes-mcp/"+p+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "falhou" || !strings.Contains(r.M()["erro_execucao"].(string), "maquininha") {
		t.Fatalf("sem confirmação: %s", r.Body)
	}
	args["confirmar_cobranca_na_maquininha"] = true
	aprovarPedidoMCP(t, x.c, pendenteDe(t, ag.chama("conciliar_repasse_canal", args)))
	if contar(t, x.h, `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL`, lanc) != 1 {
		t.Fatal("com a confirmação, uma baixa")
	}
}

// link em conferência (pago depois de cancelado): nem a disputa desfeita nem um segundo pagamento, repetidos, fora de ordem e
// ao mesmo tempo, baixam sozinhos; «Já resolvi» só vale para o que a pessoa viu.
func TestMPLinkEmConferenciaNuncaBaixaSozinho(t *testing.T) {
	e := montarMP(t, "MP Link Conferencia")
	lanc := e.receber(t, nil)[0]
	link := e.criarLink(t, lanc)
	id := link["id"].(string)
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+id+"/cancelar", nil), 200)
	consultar := func() {
		t.Helper()
		expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+id+"/consultar", nil), 200)
	}
	primeiro, err := e.f.PagarPorReferencia(id, decimal.Zero, true)
	if err != nil {
		t.Fatal(err)
	}
	e.f.DefinirStatus(primeiro, "in_mediation")
	consultar()
	e.f.DefinirStatus(primeiro, "approved")
	consultar()
	if baixasDe(e.lanc(t, lanc)) != 0 {
		t.Fatal("aprovado, em disputa e aprovado de novo: não baixa sozinho")
	}
	segundo, err := e.f.PagarPorReferencia(id, decimal.Zero, false)
	if err != nil {
		t.Fatal(err)
	}
	aviso := e.f.NotificacaoDe(id)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() { defer wg.Done(); e.f.Entregar(aviso, segundo) }()
		go func() { defer wg.Done(); e.f.Entregar(aviso, primeiro) }()
	}
	wg.Wait()
	consultar()
	if baixasDe(e.lanc(t, lanc)) != 0 {
		t.Fatal("o segundo pagamento de um link em conferência não baixa sozinho")
	}
	if n := len(e.link(t, id)["recebidos"].([]any)); n != 2 {
		t.Fatalf("recebidos: %d", n)
	}
	// a pessoa só viu o primeiro: entrou outro, nada é marcado
	expect(t, e.resolverVistos(id, "devolvido", primeiro), 409)
	if n := len(e.link(t, id)["recebidos"].([]any)); n != 2 {
		t.Fatalf("o conflito não marca nada: %d", n)
	}
	r := e.resolverVistos(id, "devolvido", segundo, primeiro)
	expect(t, r, 200)
	if r.M()["sem_baixa"] != false {
		t.Fatalf("resolvido: %s", r.Body)
	}
	// com o dinheiro resolvido, a conta em aberto volta a aceitar um link
	if novo := e.criarLink(t, lanc); novo["id"] == id {
		t.Fatal("esperava um link novo")
	}
}

func TestMPPagamentoEmDobroApareceNosPendentes(t *testing.T) {
	e := montarMP(t, "MP Link Dobro")
	lanc := e.receber(t, nil)[0]
	id := e.criarLink(t, lanc)["id"].(string)
	if _, err := e.f.PagarPorReferencia(id, decimal.Zero, true); err != nil {
		t.Fatal(err)
	}
	if baixasDe(e.lanc(t, lanc)) != 1 {
		t.Fatal("o primeiro pagamento baixa")
	}
	if strings.Contains(e.pendentesLink(t), id) {
		t.Fatal("link pago e baixado não é pendência")
	}
	segundo, err := e.f.PagarPorReferencia(id, decimal.Zero, true)
	if err != nil {
		t.Fatal(err)
	}
	if b := e.pendentesLink(t); !strings.Contains(b, id) || !strings.Contains(b, segundo) {
		t.Fatalf("o pagamento em dobro entra na lista: %s", b)
	}
	expect(t, e.resolver(id, "devolvido no Mercado Pago por fora"), 200)
	if strings.Contains(e.pendentesLink(t), id) || baixasDe(e.lanc(t, lanc)) != 1 {
		t.Fatal("resolvido, sem mexer na baixa")
	}
}

// o dobro devolvido, contestado ou em disputa nunca manda estornar a baixa do pagamento legítimo.
func TestMPReembolsoDoPagamentoEmDobroNaoMandaEstornarABaixa(t *testing.T) {
	e := montarMP(t, "MP Dobro Reembolso")
	for _, caso := range []string{"reembolso", "parcial", "disputa", "disputa desfeita"} {
		lanc := e.receber(t, nil)[0]
		link := e.criarLink(t, lanc)
		id := link["id"].(string)
		if _, err := e.f.PagarPorReferencia(id, decimal.Zero, true); err != nil {
			t.Fatal(err)
		}
		dobro, err := e.f.PagarPorReferencia(id, decimal.Zero, true)
		if err != nil {
			t.Fatal(err)
		}
		valor := decimal.RequireFromString(link["valor"].(string))
		switch caso {
		case "reembolso":
			err = e.f.Reembolsar(dobro, valor, false)
		case "parcial":
			err = e.f.Reembolsar(dobro, decimal.RequireFromString("1.00"), false)
		default:
			e.f.DefinirStatus(dobro, "in_mediation")
		}
		if err != nil {
			t.Fatal(err)
		}
		consultar := func() {
			t.Helper()
			expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+id+"/consultar", nil), 200)
		}
		consultar()
		if caso == "disputa desfeita" {
			e.f.DefinirStatus(dobro, "approved")
			consultar()
		}
		l := e.link(t, id)
		msg, _ := l["mensagem"].(string)
		if !strings.Contains(msg, "em dobro ("+dobro+")") || strings.Contains(msg, "estorne a baixa,") || strings.Contains(msg, "estorne, se") {
			t.Fatalf("%s: mensagem %q", caso, msg)
		}
		if l["valor_reembolsado"] != "0.00" || baixasDe(e.lanc(t, lanc)) != 1 {
			t.Fatalf("%s: a baixa do primeiro pagamento fica como está: %v", caso, l)
		}
	}
}

// cobrança paga na maquininha cuja conta foi baixada por outro caminho aparece nas pendências; e a lista de links é paginada.
func TestMPPendenciasDaMaquininhaBaixadaPorForaEPaginaDosLinks(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Por Fora")
	id := e.cobrarOk(t, lanc)
	e.agir(t, id, "pagar", "")
	pendentes := func() string {
		t.Helper()
		r := e.c.do("GET", "/v1/financeiro/mercado-pago/point/pendentes", nil)
		expect(t, r, 200)
		return string(r.Body)
	}
	if strings.Contains(pendentes(), id) {
		t.Fatal("paga e sem baixa: segue o caminho normal")
	}
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+lanc+"/baixas", map[string]any{
		"confirmar_cobranca_na_maquininha": true}), 200)
	if b := pendentes(); !strings.Contains(b, id) || !strings.Contains(b, `"conta_baixada_por_fora":true`) {
		t.Fatalf("baixada por fora: %s", b)
	}

	for _, l := range []string{e.receber(t, nil)[0], e.receber(t, nil)[0]} {
		link := e.criarLink(t, l)
		expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+link["id"].(string)+"/cancelar", nil), 200)
		if _, err := e.f.PagarPorReferencia(link["id"].(string), decimal.Zero, true); err != nil {
			t.Fatal(err)
		}
	}
	r := e.c.do("GET", "/v1/financeiro/mercado-pago/links/pendentes?per_page=1&page=2", nil)
	expect(t, r, 200)
	if r.M()["total"] != 2.0 || len(r.M()["items"].([]any)) != 1 {
		t.Fatalf("página: %s", r.Body)
	}
}
