package app_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/shopee/shopeefake"
)

// CV-11: tarifas por pedido, repasses e conciliação. Mercado Livre: relatório de liberações do Mercado Pago importado na Conciliação
// (planilha fictícia). Shopee: detalhe de pagamento da Shopee falsa.

const relatorioMP = "DATE;SOURCE_ID;EXTERNAL_REFERENCE;RECORD_TYPE;DESCRIPTION;NET_CREDIT_AMOUNT;NET_DEBIT_AMOUNT;GROSS_AMOUNT;MP_FEE_AMOUNT;PAYMENT_METHOD\n" +
	"2026-12-01T10:00:00.000-03:00;8000001;2000001;release;payment;120,60;0,00;135,00;0,00;account_money\n" +
	"2026-12-01T10:05:00.000-03:00;777001;;payout;withdrawal;0,00;500,00;0,00;0,00;\n"

func enviarLiberacoes(c *client, conta, nome string, dados []byte) resp {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if conta != "" {
		w.WriteField("conta_bancaria_id", conta)
	}
	fw, _ := w.CreateFormFile("arquivo", nome)
	fw.Write(dados)
	w.Close()
	req, _ := http.NewRequest(http.MethodPost, c.h.srv.URL+"/v1/canais/repasses/liberacoes", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.token)
	return c.send(req)
}

func (x *cenarioPedidos) contaBancaria(t *testing.T) string {
	t.Helper()
	return textoSQL(t, x.h, `SELECT id::text FROM contas_bancarias WHERE tenant_id = $1 AND ativo ORDER BY created_at LIMIT 1`, x.tenant)
}

func (x *cenarioPedidos) planoPagamento(t *testing.T) string {
	t.Helper()
	return textoSQL(t, x.h, `SELECT id::text FROM plano_contas WHERE tenant_id = $1 AND movimentacao = 'pagamento' AND nivel = 3 AND ativo ORDER BY codigo LIMIT 1`, x.tenant)
}

func (x *cenarioPedidos) repasse(t *testing.T, ext string) map[string]any {
	t.Helper()
	r := x.c.do("GET", "/v1/canais/repasses?busca="+ext, nil)
	expect(t, r, 200)
	var pag struct{ Items []map[string]any }
	r.JSON(&pag)
	for _, p := range pag.Items {
		if p["ext_pedido_id"] == ext {
			return p
		}
	}
	t.Fatalf("repasse do pedido %s não encontrado: %s", ext, r.Body)
	return nil
}

func TestCanaisRepassesMercadoLivreRelatorioDeLiberacoes(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Repasses ML", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "30", "60", "MLB1")
	x.mundo.AdicionarPedido(pedidoML("2000001", "pago", "MLB1", "CAM-01", 2, "60", "15", cpfComprador))
	p2 := pedidoML("2000002", "pago", "MLB1", "CAM-01", 1, "60", "0", cpfComprador)
	p2.PagamentoIDs = []string{"8000002"}
	x.mundo.AdicionarPedido(p2)
	x.importarPedidos(t, conta)

	// o repasse nasce «previsto» pelo líquido: mercadorias e frete cobrado, menos a comissão do pedido
	r := x.repasse(t, "2000001")
	if r["estado"] != "previsto" || r["bruto"] != "135.00" || r["comissao"] != "14.40" || r["tarifas"] != "14.40" || r["esperado"] != "120.60" || r["recebido"] != nil || r["conciliavel"] != false {
		t.Fatalf("repasse previsto: %v", r)
	}
	conf := x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config-tarifas", map[string]any{"plano_conta_id": x.planoPagamento(t), "conta_bancaria_id": x.contaBancaria(t)})
	expect(t, conf, 200)
	expect(t, x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config-tarifas", map[string]any{"plano_conta_id": uuid.NewString()}), 422)

	// sem a conta bancária, planilha ruim e sem arquivo são recusados com o erro padrão
	expect(t, enviarLiberacoes(x.c, "", "r.csv", []byte(relatorioMP)), 422)
	expect(t, enviarLiberacoes(x.c, x.contaBancaria(t), "r.csv", []byte("a;b\n1;2\n")), 422)
	expect(t, enviarLiberacoes(x.c, x.contaBancaria(t), "r.csv", []byte(strings.Repeat("x", 5<<20+10))), 422)

	// importa: a liberação do pagamento 8000001 casa com o pedido 2000001; o saque fica só na conciliação
	imp := enviarLiberacoes(x.c, x.contaBancaria(t), "liberacoes.csv", []byte(relatorioMP))
	expect(t, imp, 201)
	m := imp.M()
	if m["linhas"] != 2.0 || m["casadas"] != 1.0 || m["sem_pedido"] != 1.0 || m["novas"] != 2.0 || m["repetido"] != false || m["divergentes"] != 0.0 {
		t.Fatalf("relatório: %v", m)
	}
	r = x.repasse(t, "2000001")
	if r["estado"] != "recebido" || r["recebido"] != "120.60" || r["diferenca"] != "0.00" || r["liberado_em"] != "2026-12-01" || r["origem"] != "relatorio_mp" || r["conciliavel"] != true || r["extrato_linha_id"] == nil {
		t.Fatalf("repasse recebido: %v", r)
	}

	// o mesmo arquivo de novo (e um que se sobrepõe, com uma linha a mais) não duplica nada
	again := enviarLiberacoes(x.c, x.contaBancaria(t), "liberacoes-copia.csv", []byte(relatorioMP))
	expect(t, again, 201)
	if again.M()["repetido"] != true {
		t.Fatalf("o mesmo arquivo é reconhecido: %v", again.M())
	}
	maior := relatorioMP + "2026-12-02T09:00:00.000-03:00;777002;;payout;withdrawal;0,00;50,00;0,00;0,00;\n"
	sob := enviarLiberacoes(x.c, x.contaBancaria(t), "liberacoes-maior.csv", []byte(maior))
	expect(t, sob, 201)
	if sob.M()["novas"] != 1.0 || sob.M()["casadas"] != 1.0 {
		t.Fatalf("só a linha nova entra: %v", sob.M())
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM extrato_linhas WHERE tenant_id = $1`, x.tenant) != 3 || contaSQL(t, x.h, `SELECT count(*) FROM mkt_repasse_linhas WHERE tenant_id = $1`, x.tenant) != 1 {
		t.Fatal("as linhas do extrato e do repasse não duplicam")
	}
	if p := x.repasse(t, "2000001"); p["recebido"] != "120.60" {
		t.Fatalf("o repasse não soma duas vezes: %v", p)
	}

	// conciliar: baixa o recebível pelo valor cheio e leva a diferença para a tarifa, no plano configurado
	id := r["id"].(string)
	venda := x.pedido(t, "2000001")["pedido_id"].(string)
	c := x.c.do("POST", "/v1/canais/repasses/"+id+"/conciliar", map[string]any{})
	expect(t, c, 200)
	if c.M()["estado"] != "conciliado" || c.M()["conciliavel"] != false {
		t.Fatalf("conciliado: %v", c.M())
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id WHERE l.origem = 'venda' AND l.origem_id = $1 AND b.estornada_em IS NULL
		AND b.valor = 135.00 AND b.tarifa = 14.40 AND b.tarifa_plano_id = $2`, venda, x.planoPagamento(t)) != 1 {
		t.Fatal("a baixa tem o valor cheio e a tarifa de R$ 14,40 no plano das tarifas")
	}
	if textoSQL(t, x.h, `SELECT situacao FROM extrato_linhas WHERE id = $1`, r["extrato_linha_id"]) != "conciliada" {
		t.Fatal("a linha do extrato ficou conciliada")
	}
	expect(t, x.c.do("POST", "/v1/canais/repasses/"+id+"/conciliar", map[string]any{}), 409)

	// o outro pedido ainda está previsto: não dá para conciliar
	r2 := x.repasse(t, "2000002")
	expect(t, x.c.do("POST", "/v1/canais/repasses/"+r2["id"].(string)+"/conciliar", map[string]any{}), 409)

	// resumo
	rs := x.c.do("GET", "/v1/canais/repasses/resumo", nil)
	expect(t, rs, 200)
	if s := rs.M(); s["pedidos"] != 2.0 || s["conciliados"] != 1.0 || s["previstos"] != 1.0 || s["comissao"] != "21.60" || s["valor_previsto"] != "52.80" {
		t.Fatalf("resumo: %v", s)
	}
	expect(t, x.c.do("GET", "/v1/canais/repasses?estado=x", nil), 422)
	expect(t, x.c.do("GET", "/v1/canais/repasses/"+uuid.NewString(), nil), 404)
}

func TestCanaisRepassesDivergenciaEDesfazer(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Repasses Divergencia", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "30", "60", "MLB1")
	p := pedidoML("2100001", "pago", "MLB1", "CAM-01", 1, "100", "0", cpfComprador)
	p.PagamentoIDs = []string{"9100001"}
	x.mundo.AdicionarPedido(p)
	x.importarPedidos(t, conta)
	r := x.repasse(t, "2100001")
	if r["esperado"] != "88.00" {
		t.Fatalf("100 menos 12%% de comissão: %v", r)
	}
	// o canal liberou menos que o esperado: a referência vem vazia, o pagamento casa o pedido
	csv := "DATE;SOURCE_ID;EXTERNAL_REFERENCE;RECORD_TYPE;DESCRIPTION;NET_CREDIT_AMOUNT;NET_DEBIT_AMOUNT;GROSS_AMOUNT;MP_FEE_AMOUNT;PAYMENT_METHOD\n" +
		"2026-12-03;9100001;;release;payment;80,00;0,00;100,00;3,99;credit_card\n"
	imp := enviarLiberacoes(x.c, x.contaBancaria(t), "liberacoes.csv", []byte(csv))
	expect(t, imp, 201)
	if imp.M()["casadas"] != 1.0 || imp.M()["divergentes"] != 1.0 {
		t.Fatalf("divergente: %v", imp.M())
	}
	r = x.repasse(t, "2100001")
	if r["estado"] != "divergente" || r["diferenca"] != "-8.00" || r["recebido"] != "80.00" || r["taxa_pagamento"] != "3.99" {
		t.Fatalf("repasse divergente: %v", r)
	}
	venda := x.pedido(t, "2100001")["pedido_id"].(string)
	// uma entrada parcial (a liberação veio em duas partes) não pode virar «tarifa»: a linha tem de ser o valor liberado
	parcial := r["extrato_linha_id"].(string)
	h0 := x.h
	h0.db.Sys.Exec(context.Background(), `UPDATE extrato_linhas SET valor = 40.00 WHERE id = $1`, parcial)
	expect(t, x.c.do("POST", "/v1/canais/repasses/"+r["id"].(string)+"/conciliar", map[string]any{}), 409)
	h0.db.Sys.Exec(context.Background(), `UPDATE extrato_linhas SET valor = 80.00 WHERE id = $1`, parcial)
	// repasse divergente: a diferença vira tarifa só com a confirmação, e a recusa explica o valor
	sem := x.c.do("POST", "/v1/canais/repasses/"+r["id"].(string)+"/conciliar", map[string]any{})
	expect(t, sem, 422)
	if corpo := string(sem.Body); !strings.Contains(corpo, "confirmar_diferenca") || !(strings.Contains(corpo, "20,00") || strings.Contains(corpo, "20.00")) {
		t.Fatalf("a recusa informa o valor da tarifa: %s", sem.Body)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id WHERE l.origem_id = $1 AND b.estornada_em IS NULL`, venda) != 0 {
		t.Fatal("recusado: nenhuma baixa")
	}
	expect(t, x.c.do("POST", "/v1/canais/repasses/"+r["id"].(string)+"/conciliar", map[string]any{"confirmar_diferenca": true}), 200)
	// sem plano configurado e sem «Comissões de marketplace»: a categoria padrão da DRE; a tarifa é tudo o que o canal reteve (R$ 20,00)
	if contaSQL(t, x.h, `SELECT count(*) FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id WHERE l.origem_id = $1 AND l.tipo = 'receber' AND b.estornada_em IS NULL AND b.valor = 100.00 AND b.tarifa = 20.00`, venda) != 1 {
		t.Fatal("a tarifa da baixa é o que o canal reteve")
	}
	// desfazer na Conciliação estorna a baixa e o repasse volta a ser conciliável
	linha := textoSQL(t, x.h, `SELECT x.id::text FROM mkt_repasse_linhas l JOIN extrato_linhas x ON x.id = l.extrato_linha_id WHERE l.tenant_id = $1`, x.tenant)
	extrato := textoSQL(t, x.h, `SELECT extrato_id::text FROM extrato_linhas WHERE id = $1`, linha)
	expect(t, x.c.do("POST", "/v1/financeiro/extratos/"+extrato+"/linhas/"+linha+"/desfazer", nil), 200)
	if p := x.repasse(t, "2100001"); p["estado"] != "divergente" || p["conciliavel"] != true {
		t.Fatalf("o repasse volta a ser conciliável: %v", p)
	}
	// o canal liberou MAIS que o saldo a receber: não dá para chamar a diferença de tarifa
	h := x.h
	h.db.Sys.Exec(context.Background(), `UPDATE extrato_linhas SET valor = 150.00 WHERE id = $1`, linha)
	expect(t, x.c.do("POST", "/v1/canais/repasses/"+x.repasse(t, "2100001")["id"].(string)+"/conciliar", map[string]any{"confirmar_diferenca": true}), 409)
}

func TestCanaisRepassesShopeeDetalheDePagamento(t *testing.T) {
	x := novoCenarioShopee(t, "Canais Repasses Shopee")
	conta := x.conectarShopee(t, "7001")
	prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "30", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.sh.AdicionarAnuncio(anuncioFake("1001", "CAM-01", "60", 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.sh.AdicionarPedido(pedidoShopee("SHP0001", "pago", "1001", "CAM-01", 2, "60", "15", cpfComprador))
	x.sh.DefinirEscrow("SHP0001", shopeefake.Escrow{Comissao: decimal.RequireFromString("18.00"), Servico: decimal.RequireFromString("6.00"), Transacao: decimal.RequireFromString("2.40"), FreteReal: decimal.RequireFromString("25.00"), DescontoFrete: decimal.RequireFromString("5.00"), FretePagoComprador: decimal.RequireFromString("15.00"),
		Liquido: decimal.RequireFromString("103.60")})
	x.importarPedidos(t, conta)
	p := x.pedido(t, "SHP0001")
	if p["comissao"] != "18.00" || p["tarifa_fixa"] != "8.40" || p["frete_vendedor"] != "5.00" || p["liquido"] != "103.60" {
		t.Fatalf("tarifas do detalhe de pagamento: %v", p)
	}
	r := x.repasse(t, "SHP0001")
	if r["estado"] != "previsto" || r["tarifas_fonte"] != "pagamento" || r["esperado"] != "103.60" || r["tarifas"] != "31.40" {
		t.Fatalf("previsto pelo detalhe: %v", r)
	}
	// uma nova importação do pedido não troca as tarifas do pagamento pelas do pedido (zeradas)
	x.importarPedidos(t, conta)
	if p := x.pedido(t, "SHP0001"); p["comissao"] != "18.00" || p["liquido"] != "103.60" {
		t.Fatalf("as tarifas do pagamento permanecem: %v", p)
	}

	// a Shopee liberou: «atualizar» traz o repasse; o extrato (OFX) tem a entrada, e a conciliação escolhe a linha sozinha
	x.sh.DefinirEscrow("SHP0001", shopeefake.Escrow{Comissao: decimal.RequireFromString("18.00"), Servico: decimal.RequireFromString("6.00"), Transacao: decimal.RequireFromString("2.40"), FreteReal: decimal.RequireFromString("25.00"), DescontoFrete: decimal.RequireFromString("5.00"), FretePagoComprador: decimal.RequireFromString("15.00"),
		Liquido: decimal.RequireFromString("103.60"), LiberadoEm: time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)})
	expect(t, x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config-tarifas", map[string]any{"conta_bancaria_id": x.contaBancaria(t)}), 200)
	at := x.c.do("POST", "/v1/canais/repasses/atualizar", map[string]any{"conta_id": conta})
	expect(t, at, 200)
	if at.M()["consultados"] != 1.0 {
		t.Fatalf("atualizar: %v", at.M())
	}
	r = x.repasse(t, "SHP0001")
	if r["estado"] != "recebido" || r["origem"] != "shopee" || r["recebido"] != "103.60" || r["liberado_em"] != "2026-12-02" {
		t.Fatalf("recebido pela Shopee: %v", r)
	}
	// sem linha no extrato, a conciliação explica o que falta
	expect(t, x.c.do("POST", "/v1/canais/repasses/"+r["id"].(string)+"/conciliar", map[string]any{}), 409)
	expect(t, x.c.enviarOFX("/v1/financeiro/extratos", x.contaBancaria(t), "shopee.ofx", sgmlOFX("0001", lancOFX{"20261203", "103.60", "SHP-1", "Repasse Shopee"})), 201)
	c := x.c.do("POST", "/v1/canais/repasses/"+r["id"].(string)+"/conciliar", map[string]any{})
	expect(t, c, 200)
	if c.M()["estado"] != "conciliado" {
		t.Fatalf("conciliado com o OFX: %v", c.M())
	}
	venda := x.pedido(t, "SHP0001")["pedido_id"].(string)
	if contaSQL(t, x.h, `SELECT count(*) FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id WHERE l.origem_id = $1 AND b.estornada_em IS NULL AND b.valor = 135.00 AND b.tarifa = 31.40`, venda) != 1 {
		t.Fatal("a baixa traz o que a Shopee reteve: 135,00 - 93,60 = 41,40")
	}
}

func TestCanaisRepassesPermissoesIsolamentoEMCP(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Repasses Perm", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "30", "60", "MLB1")
	x.mundo.AdicionarPedido(pedidoML("2200001", "pago", "MLB1", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	r := x.repasse(t, "2200001")
	id := r["id"].(string)
	h := x.h

	sem, _ := usuarioNoGrupo(t, h, x.c, "Sem repasses", []string{})
	ver, _ := usuarioNoGrupo(t, h, x.c, "Ver repasses", []string{"canais.ver", "canais.repasses.ver"})
	con, _ := usuarioNoGrupo(t, h, x.c, "Conciliar repasses", []string{"canais.ver", "canais.repasses.ver", "canais.repasses.conciliar"})
	cfg, _ := usuarioNoGrupo(t, h, x.c, "Configurar tarifas", []string{"canais.ver", "canais.configurar"})
	for nome, rq := range map[string]resp{
		"listar":    sem.do("GET", "/v1/canais/repasses", nil),
		"resumo":    sem.do("GET", "/v1/canais/repasses/resumo", nil),
		"obter":     sem.do("GET", "/v1/canais/repasses/"+id, nil),
		"conciliar": ver.do("POST", "/v1/canais/repasses/"+id+"/conciliar", map[string]any{}),
		"atualizar": ver.do("POST", "/v1/canais/repasses/atualizar", map[string]any{"conta_id": conta}),
		"importar":  enviarLiberacoes(ver, x.contaBancaria(t), "r.csv", []byte(relatorioMP)),
		"cfg-ler":   sem.do("GET", "/v1/canais/contas/"+conta.String()+"/config-tarifas", nil),
		"cfg-salva": ver.do("PUT", "/v1/canais/contas/"+conta.String()+"/config-tarifas", map[string]any{}),
	} {
		if rq.Status != 403 {
			t.Fatalf("%s deveria dar 403: %d %s", nome, rq.Status, rq.Body)
		}
	}
	expect(t, ver.do("GET", "/v1/canais/repasses", nil), 200)
	expect(t, ver.do("GET", "/v1/canais/repasses/resumo", nil), 200)
	expect(t, cfg.do("PUT", "/v1/canais/contas/"+conta.String()+"/config-tarifas", map[string]any{}), 200)
	// o Mercado Livre não tem detalhe de pagamento: atualizar explica
	expect(t, con.do("POST", "/v1/canais/repasses/atualizar", map[string]any{"conta_id": conta}), 409)
	// importar exige também a permissão de importar extrato do Financeiro
	expect(t, enviarLiberacoes(con, x.contaBancaria(t), "r.csv", []byte(relatorioMP)), 403)

	// loja sem acesso
	rl := x.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Repasses"})
	expect(t, rl, 201)
	h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET loja_id = $2 WHERE id = $1`, conta, rl.M()["id"])
	expect(t, ver.do("GET", "/v1/canais/repasses/"+id, nil), 403)
	if n := ver.do("GET", "/v1/canais/repasses", nil); n.M()["total"] != 0.0 {
		t.Fatalf("quem não acessa a loja não vê o repasse: %s", n.Body)
	}
	h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET loja_id = $2 WHERE id = $1`, conta, x.loja)

	// outra empresa
	outra := h.outraEmpresaCanais(t, "Canais Repasses Outra", nil)
	expect(t, outra.c.do("GET", "/v1/canais/repasses/"+id, nil), 404)
	expect(t, outra.c.do("POST", "/v1/canais/repasses/"+id+"/conciliar", map[string]any{}), 404)
	if n := outra.c.do("GET", "/v1/canais/repasses", nil); n.M()["total"] != 0.0 {
		t.Fatalf("a outra empresa não vê repasses: %s", n.Body)
	}

	// MCP: leitura passa; a escrita é recusada com a chave só de leitura
	sl := h.sessaoMCP(t, x.c)
	ctx := context.Background()
	res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "listar_repasses_canais", Arguments: map[string]any{"estado": "previsto"}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "2200001") {
		t.Fatalf("listar_repasses_canais: %v %+v", err, res)
	}
	res, err = sl.CallTool(ctx, &mcp.CallToolParams{Name: "resumo_repasses_canais", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "valor_previsto") {
		t.Fatalf("resumo_repasses_canais: %v %+v", err, res)
	}
	if res, _ = sl.CallTool(ctx, &mcp.CallToolParams{Name: "atualizar_repasses_canais", Arguments: map[string]any{"conta_id": conta.String()}}); res != nil && !res.IsError {
		t.Fatal("atualizar_repasses_canais não pode rodar com a chave só de leitura")
	}
}

func TestIsolamentoRepassesCanais(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Repasses Isolamento", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "30", "60", "MLB1")
	x.mundo.AdicionarPedido(pedidoML("2300001", "pago", "MLB1", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	expect(t, enviarLiberacoes(x.c, x.contaBancaria(t), "r.csv", []byte(strings.Replace(relatorioMP, "2000001", "2300001", 1))), 201)
	outra := x.h.outraEmpresaCanais(t, "Canais Repasses Isolamento B", nil)
	for _, tabela := range []string{"mkt_repasses", "mkt_repasse_linhas", "mkt_repasse_arquivos"} {
		if contaSQL(t, x.h, `SELECT count(*) FROM `+tabela+` WHERE tenant_id = $1`, x.tenant) == 0 {
			t.Fatalf("%s deveria ter linhas da empresa A", tabela)
		}
		if n := contaSQL(t, x.h, `SELECT count(*) FROM `+tabela+` WHERE tenant_id = $1`, outra.tenant); n != 0 {
			t.Fatalf("%s da empresa B deveria estar vazia: %d", tabela, n)
		}
	}
	// a FK composta barra o repasse que liga o pedido de uma empresa a outra (um pedido sem repasse, para a chave única não barrar antes)
	x.mundo.AdicionarPedido(pedidoML("2300002", "pago", "MLB1", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	x.h.db.Sys.Exec(context.Background(), `DELETE FROM mkt_repasses WHERE pedido_canal_id = (SELECT id FROM mkt_pedidos WHERE tenant_id = $1 AND ext_pedido_id = '2300002')`, x.tenant)
	_, err := x.h.db.Sys.Exec(context.Background(), `INSERT INTO mkt_repasses (tenant_id, conta_id, pedido_canal_id) SELECT $2, conta_id, id FROM mkt_pedidos WHERE tenant_id = $1 AND ext_pedido_id = '2300002'`, x.tenant, outra.tenant)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("a FK composta barra o repasse entre empresas: %v", err)
	}
}

// Conciliar com uma linha de outra entrada não toma o vínculo de outra liberação; a importação só casa pedidos das lojas da conta bancária.
func TestCanaisRepassesVinculoAlheioEEscopoDaImportacao(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Repasses Vinculo", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "30", "60", "MLB1")
	x.mundo.AdicionarPedido(pedidoML("2300001", "pago", "MLB1", "CAM-01", 2, "60", "15", cpfComprador))
	x.importarPedidos(t, conta)
	csv := "DATE;SOURCE_ID;EXTERNAL_REFERENCE;RECORD_TYPE;DESCRIPTION;NET_CREDIT_AMOUNT;NET_DEBIT_AMOUNT;GROSS_AMOUNT;MP_FEE_AMOUNT;PAYMENT_METHOD\n" +
		"2026-12-01T10:00:00.000-03:00;8300001;2300001;release;payment;120,60;0,00;135,00;0,00;account_money\n"
	h := x.h
	bancaria := x.contaBancaria(t)

	// escopo: a conta bancária só atende outra loja, então o pedido da loja do canal não é ligado
	rl := x.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Importacao"})
	expect(t, rl, 201)
	h.db.Sys.Exec(context.Background(), `DELETE FROM conta_bancaria_lojas WHERE conta_id = $1`, bancaria)
	h.db.Sys.Exec(context.Background(), `INSERT INTO conta_bancaria_lojas (tenant_id, conta_id, loja_id) VALUES ($1, $2, $3)`, x.tenant, bancaria, rl.M()["id"])
	imp := enviarLiberacoes(x.c, bancaria, "fora.csv", []byte(csv))
	expect(t, imp, 201)
	if imp.M()["casadas"] != 0.0 || imp.M()["sem_pedido"] != 1.0 {
		t.Fatalf("a conta bancária de outra loja não casa o pedido: %v", imp.M())
	}
	h.db.Sys.Exec(context.Background(), `INSERT INTO conta_bancaria_lojas (tenant_id, conta_id, loja_id) VALUES ($1, $2, $3)`, x.tenant, bancaria, x.loja)
	h.db.Sys.Exec(context.Background(), `DELETE FROM mkt_repasse_arquivos WHERE conta_bancaria_id = $1`, bancaria)
	imp = enviarLiberacoes(x.c, bancaria, "dentro.csv", []byte(csv))
	expect(t, imp, 201)
	if imp.M()["casadas"] != 1.0 {
		t.Fatalf("com a loja na conta bancária, casa: %v", imp.M())
	}

	// uma entrada manual do mesmo valor: conciliar com ela não rouba o vínculo da liberação (que segue na linha do relatório)
	r := x.repasse(t, "2300001")
	original := r["extrato_linha_id"].(string)
	outra := uuid.NewString()
	h.db.Sys.Exec(context.Background(), `INSERT INTO extrato_linhas (id, tenant_id, extrato_id, conta_id, chave, data, valor, descricao)
		SELECT $2::uuid, tenant_id, extrato_id, conta_id, 'manual-'||$2::text, data, valor, 'Entrada manual' FROM extrato_linhas WHERE id = $1`, original, outra)
	c := x.c.do("POST", "/v1/canais/repasses/"+r["id"].(string)+"/conciliar", map[string]any{"extrato_linha_id": outra})
	expect(t, c, 200)
	if textoSQL(t, x.h, `SELECT extrato_linha_id::text FROM mkt_repasse_linhas WHERE tenant_id = $1`, x.tenant) != original {
		t.Fatal("o vínculo da liberação continua na linha do relatório")
	}
	if textoSQL(t, x.h, `SELECT situacao FROM extrato_linhas WHERE id = $1`, outra) != "conciliada" {
		t.Fatal("a linha escolhida ficou conciliada")
	}
}
