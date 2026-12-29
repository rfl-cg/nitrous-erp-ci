package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/platform/mail"
)

// TEST-32: chamada, por uma chave de API de verdade, das 13 ferramentas MCP que só apareciam nos padrões de domínio do mcpparidade
// (que confere a existência, não a chamada). Leitura devolve o mesmo que o HTTP; escrita grava o esperado, deixa a auditoria e
// recusa o id de outra empresa. Nada sai da máquina: o e-mail vai para a caixa em memória (@nitrous.test) e nada fala com a SEFAZ.

// auditoriaDe conta os registros de auditoria de uma entidade e ação.
func auditoriaDe(t *testing.T, h *harness, entidade, id, acao string) int {
	t.Helper()
	return contaSQL(t, h, `SELECT count(*) FROM audit_log WHERE entidade = $1 AND entidade_id = $2 AND acao = $3`, entidade, id, acao)
}

func TestMCPFerramentasLancamentos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Dominio Lanc A")
	bc, _ := h.empresa("MCP Dominio Lanc B")
	fa := montarFin(t, c)
	montarFin(t, bc)
	regrasMCP(t, c, true, map[string]string{"financeiro": "liberar"})
	regrasMCP(t, bc, true, map[string]string{"financeiro": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente lançamentos A")
	agB, _ := novoAgente(t, h, bc, "Agente lançamentos B")

	// duplicar_lancamento: a cópia nasce em aberto, com o vencimento novo, igual ao que o HTTP mostra, e deixa a auditoria
	orig := novoLanc(t, c, "pagar", fa.pagar(map[string]any{"descricao": "Aluguel MCP"}))
	copia := mapaMCP(t, ag, "duplicar_lancamento", map[string]any{"tipo": "pagar", "id": orig, "campos": map[string]any{"vencimento": "2027-02-10"}})
	cid, _ := copia["id"].(string)
	if cid == "" || cid == orig {
		t.Fatalf("duplicar: a cópia deveria ter id próprio: %v", copia)
	}
	http := massaLancamento(t, c, "pagar", cid)
	if http["vencimento"] != "2027-02-10" || http["descricao"] != "Aluguel MCP" || http["valor"] != copia["valor"] {
		t.Fatalf("a cópia do HTTP difere da do MCP: %v / %v", http, copia)
	}
	if auditoriaDe(t, h, "lancamento", cid, "criado") != 1 {
		t.Fatal("a cópia deveria deixar o evento «criado» na auditoria")
	}
	if n := len(contasDoTipo(t, c, "pagar")); n != 2 {
		t.Fatalf("esperava o original e a cópia, vieram %d", n)
	}
	// outra empresa: recusada, nada novo em nenhuma das duas
	if r := agB.chama("duplicar_lancamento", map[string]any{"tipo": "pagar", "id": orig, "campos": map[string]any{}}); !r.IsError {
		t.Fatalf("B não pode duplicar o lançamento da A: %s", textoMCP(r))
	}
	if len(contasDoTipo(t, c, "pagar")) != 2 || len(contasDoTipo(t, bc, "pagar")) != 0 {
		t.Fatal("a recusa da B não pode criar lançamento")
	}
	if r := ag.chama("duplicar_lancamento", map[string]any{"tipo": "pagar", "id": "nao-e-uuid", "campos": map[string]any{}}); !r.IsError {
		t.Fatal("id malformado deveria falhar")
	}

	// ajustar_lancamentos_em_massa: cada linha é conferida; o que o HTTP lê depois é o que o MCP gravou
	a := novoLanc(t, c, "pagar", fa.pagar(map[string]any{"descricao": "Ajuste A"}))
	b := novoLanc(t, c, "pagar", fa.pagar(map[string]any{"descricao": "Ajuste B"}))
	res := mapaMCP(t, ag, "ajustar_lancamentos_em_massa", map[string]any{"tipo": "pagar", "campos": map[string]any{
		"ids": []string{a, b}, "plano_conta_id": fa.despesa2, "centro_custo_id": fa.centro, "vencimento": "2027-01-20"}})
	if linhas := mapasDe(res, "itens"); len(linhas) != 2 || linhas[0]["ok"] != true || linhas[1]["ok"] != true {
		t.Fatalf("ajuste: %v", res)
	}
	for _, id := range []string{a, b} {
		m := massaLancamento(t, c, "pagar", id)
		if m["plano_conta_id"] != fa.despesa2 || m["centro_custo_id"] != fa.centro || m["vencimento"] != "2027-01-20" {
			t.Fatalf("o HTTP não vê o ajuste de %s: %v", id, m)
		}
		if auditoriaDe(t, h, "lancamento", id, "atualizado") != 1 {
			t.Fatalf("o ajuste de %s deveria deixar o evento «atualizado»", id)
		}
	}
	// o id da outra empresa não é ajustado (a chamada recusa, ou devolve a linha como não ajustada) e o lançamento fica como estava
	if r := agB.chama("ajustar_lancamentos_em_massa", map[string]any{"tipo": "pagar", "campos": map[string]any{"ids": []string{a}, "vencimento": "2030-05-05"}}); !r.IsError {
		m, _ := r.StructuredContent.(map[string]any)
		for _, l := range mapasDe(m, "itens") {
			if l["ok"] == true {
				t.Fatalf("B não pode ajustar o lançamento da A: %v", l)
			}
		}
	}
	if m := massaLancamento(t, c, "pagar", a); m["vencimento"] != "2027-01-20" {
		t.Fatalf("o lançamento da A mudou pela B: %v", m)
	}
	if r := ag.chama("ajustar_lancamentos_em_massa", map[string]any{"tipo": "pagar", "campos": map[string]any{"ids": []string{a}}}); !r.IsError {
		t.Fatalf("ajuste sem nada para mudar deveria falhar: %s", textoMCP(r))
	}

	// enviar_documento_lancamento: com a classe em «pedir», o pedido fica pendente e nada sai
	r := c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Cliente Documento MCP"))
	expect(t, r, 201)
	rec := novoLanc(t, c, "receber", fa.receber(map[string]any{"pessoa_id": r.M()["id"], "valor": "250,00"}))
	const destino = "cliente.mcp@nitrous.test"
	args := map[string]any{"tipo": "receber", "id": rec, "modelo": "fatura", "para": destino}
	// o envio por e-mail sempre espera uma pessoa (exigeAprovacao), mesmo com a classe em «liberar»
	pid := pendenteDe(t, ag.chama("enviar_documento_lancamento", args))
	if len(mensagensPara(h, destino)) != 0 || len(enviosLanc(t, c, "contas-a-receber", rec)) != 0 {
		t.Fatal("o pedido pendente não pode enviar nada")
	}
	ap := c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{})
	expect(t, ap, 200)
	env, _ := ap.M()["resultado"].(map[string]any)
	if env["enviado"] != true || env["para"] != destino {
		t.Fatalf("envio: %v", env)
	}
	msgs := mensagensPara(h, destino)
	if len(msgs) != 1 || !strings.HasPrefix(msgs[0].Assunto, "Fatura nº") || len(msgs[0].Anexos) != 1 || msgs[0].Anexos[0].Tipo != "application/pdf" {
		t.Fatalf("e-mail da fatura: %+v", msgs)
	}
	if hist := enviosLanc(t, c, "contas-a-receber", rec); len(hist) != 1 || hist[0]["status"] != "enviado" || hist[0]["documento"] != "fatura" || hist[0]["destino"] != destino {
		t.Fatalf("histórico de envios: %v", hist)
	}
	// recibo de lançamento em aberto não existe: recusado, sem e-mail e sem registro novo
	if _, e := aprovada(t, c, ag, "enviar_documento_lancamento", map[string]any{"tipo": "receber", "id": rec, "modelo": "recibo", "para": destino}); e == "" {
		t.Fatal("recibo de lançamento em aberto deveria falhar")
	}
	// outra empresa: recusada, sem e-mail
	antes := len(h.app.Mail.(*mail.Memoria).Todas())
	if _, e := aprovada(t, bc, agB, "enviar_documento_lancamento", args); e == "" {
		t.Fatal("B não pode enviar o documento do lançamento da A")
	}
	if len(h.app.Mail.(*mail.Memoria).Todas()) != antes || len(mensagensPara(h, destino)) != 1 {
		t.Fatal("a recusa da B não pode enviar e-mail")
	}
	if len(enviosLanc(t, c, "contas-a-receber", rec)) != 1 {
		t.Fatal("o histórico da A não pode ganhar registro pela B")
	}
}

func TestMCPFerramentasVendas(t *testing.T) {
	h := setup(t)
	preparaTempo(t, h)
	c, _ := h.empresa("MCP Dominio Vendas A")
	bc, _ := h.empresa("MCP Dominio Vendas B")
	x := montarVendas(t, c)
	montarVendas(t, bc)
	for _, cl := range []*client{c, bc} {
		regrasMCP(t, cl, true, map[string]string{"vendas_compras": "liberar", "cadastros": "liberar"})
	}
	ag, _ := novoAgente(t, h, c, "Agente vendas A")
	agB, _ := novoAgente(t, h, bc, "Agente vendas B")

	orc := func(extra map[string]any) string {
		in := map[string]any{"cliente_id": x.cliente, "data": diaRelogio(0), "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}}
		for k, v := range extra {
			in[k] = v
		}
		r := c.do("POST", "/v1/orcamentos", in)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}

	// listar_orcamentos: os mesmos documentos do HTTP; a outra empresa não vê nenhum
	o1, o2 := orc(nil), orc(nil)
	var http struct {
		Total int              `json:"total"`
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/orcamentos", nil).JSON(&http)
	lista := mapaMCP(t, ag, "listar_orcamentos", map[string]any{})
	if int(lista["total"].(float64)) != http.Total || http.Total != 2 || !listaTemID(mapasDe(lista, "items"), o1) || !listaTemID(mapasDe(lista, "items"), o2) {
		t.Fatalf("listar_orcamentos difere do HTTP (%d): %v", http.Total, lista)
	}
	if outra := mapaMCP(t, agB, "listar_orcamentos", map[string]any{}); outra["total"].(float64) != 0 {
		t.Fatalf("B viu orçamento da A: %v", outra)
	}

	// listar_orcamentos_para_retomar: desligada a lista vem vazia; ligada, traz o parado e é a mesma do HTTP; outra empresa vazia
	if vazia := mapaMCP(t, ag, "listar_orcamentos_para_retomar", map[string]any{}); len(mapasDe(vazia, "itens")) != 0 {
		t.Fatalf("rotina desligada deveria vir vazia: %v", vazia)
	}
	var tenant string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id::text FROM pedidos WHERE id = $1`, o1).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE vendas_config SET config = config || '{"retomar_ativo": true}'::jsonb WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	semGatilhos(t, h, `UPDATE pedidos SET updated_at = now() - interval '8 days' WHERE id = $1`, o1)
	retomar := mapaMCP(t, ag, "listar_orcamentos_para_retomar", map[string]any{})
	itens := mapasDe(retomar, "itens")
	if len(itens) != 1 || itens[0]["id"] != o1 || itens[0]["motivo"] != "sem_resposta" {
		t.Fatalf("retomar: %v", retomar)
	}
	var viaHTTP orcRetomar
	expect(t, c.do("GET", "/v1/orcamentos/retomar", nil), 200)
	c.do("GET", "/v1/orcamentos/retomar", nil).JSON(&viaHTTP)
	if len(viaHTTP.Itens) != 1 || viaHTTP.Itens[0].ID != o1 {
		t.Fatalf("o HTTP deveria trazer o mesmo orçamento: %+v", viaHTTP)
	}
	if outra := mapaMCP(t, agB, "listar_orcamentos_para_retomar", map[string]any{}); len(mapasDe(outra, "itens")) != 0 {
		t.Fatalf("B viu orçamento da A para retomar: %v", outra)
	}

	// consultar_garantia: o item vendido hoje com 12 meses está em garantia; o HTTP responde o mesmo; a outra empresa não enxerga
	expect(t, c.do("PUT", "/v1/produtos/"+x.arroz, produto(x.b, "Arroz 5 kg", map[string]any{"garantia_meses": 12})), 200)
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": diaRelogio(0), "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	venda := r.M()
	gar := mapaMCP(t, ag, "consultar_garantia", map[string]any{"numero": venda["numero_venda"]})
	linhas := mapasDe(gar, "items")
	if len(linhas) != 1 || linhas[0]["situacao"] != "em_garantia" || linhas[0]["pode_devolver"] != true || linhas[0]["nome"] != "Arroz 5 kg" {
		t.Fatalf("garantia: %v", gar)
	}
	var pg struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", fmt.Sprintf("/v1/garantias?numero=%v", venda["numero_venda"]), nil).JSON(&pg)
	if len(pg.Items) != 1 || pg.Items[0]["situacao"] != linhas[0]["situacao"] || pg.Items[0]["garantia_ate"] != linhas[0]["garantia_ate"] {
		t.Fatalf("o HTTP difere do MCP: %v / %v", pg.Items, linhas)
	}
	if outra := mapaMCP(t, agB, "consultar_garantia", map[string]any{"busca": "11222333000181"}); outra["total"].(float64) != 0 {
		t.Fatalf("B viu a garantia da A: %v", outra)
	}
	if r := ag.chama("consultar_garantia", map[string]any{}); !r.IsError {
		t.Fatalf("sem cliente nem número deveria falhar: %s", textoMCP(r))
	}

	// recompra_venda: gera um ORÇAMENTO a partir da venda, com o preço de hoje, sem tocar o estoque; a outra empresa não refaz
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE item_precos SET valor = 18.00 WHERE item_id = $1`, x.arroz); err != nil {
		t.Fatal(err)
	}
	estoqueAntes := saldo(t, c, x.b.loja, x.arroz)
	rc := mapaMCP(t, ag, "recompra_venda", map[string]any{"venda_id": venda["id"]})
	ped, _ := rc["pedido"].(map[string]any)
	if ped == nil || ped["etapa"] != "orcamento" || ped["id"] == venda["id"] || rc["precos_atualizados"] != float64(1) {
		t.Fatalf("recompra: %v", rc)
	}
	var novo map[string]any
	c.do("GET", "/v1/orcamentos/"+ped["id"].(string), nil).JSON(&novo)
	if novo["id"] != ped["id"] || novo["itens"].([]any)[0].(map[string]any)["valor_unit"] != "18.00" {
		t.Fatalf("o orçamento da recompra não está no HTTP com o preço de hoje: %v", novo)
	}
	if saldo(t, c, x.b.loja, x.arroz) != estoqueAntes {
		t.Fatal("o rascunho da recompra não mexe no estoque")
	}
	if auditoriaDe(t, h, "pedido", ped["id"].(string), "criado") < 1 {
		t.Fatal("o orçamento da recompra deveria deixar o evento «criado» na auditoria")
	}
	if r := agB.chama("recompra_venda", map[string]any{"venda_id": venda["id"]}); !r.IsError {
		t.Fatalf("B não pode refazer a venda da A: %s", textoMCP(r))
	}
	if r := ag.chama("recompra_venda", map[string]any{"venda_id": o1}); !r.IsError {
		t.Fatalf("orçamento não é refeito: %s", textoMCP(r))
	}

	// definir_situacao_venda_cliente: grava a situação, o motivo e o histórico; o HTTP lê o mesmo; outra empresa e entrada inválida recusadas
	cli := "/v1/clientes/" + x.cliente
	if f := c.do("GET", cli, nil).M(); f["venda_situacao"] != "liberado" {
		t.Fatalf("cliente novo deve estar liberado: %v", f["venda_situacao"])
	}
	cl := mapaMCP(t, ag, "definir_situacao_venda_cliente", map[string]any{"id": x.cliente, "situacao": "bloqueado", "motivo": "Cheque devolvido", "libera_em": "2099-12-31"})
	f := c.do("GET", cli, nil).M()
	if cl["venda_situacao"] != "bloqueado" || f["venda_situacao"] != "bloqueado" || f["venda_motivo"] != "Cheque devolvido" || f["venda_libera_em"] != "2099-12-31" {
		t.Fatalf("a situação do MCP não bate com a do HTTP: %v / %v", cl, f)
	}
	var ev []map[string]any
	c.do("GET", cli+"/eventos", nil).JSON(&ev)
	achou := false
	for _, e := range ev {
		achou = achou || e["acao"] == "situacao_venda_alterada"
	}
	if !achou {
		t.Fatalf("faltou «situacao_venda_alterada» no histórico do cliente: %v", ev)
	}
	for nome, in := range map[string]map[string]any{
		"sem motivo":                     {"id": x.cliente, "situacao": "em_espera"},
		"situação inválida":              {"id": x.cliente, "situacao": "talvez", "motivo": "x"},
		"voltar sem o código de gerente": {"id": x.cliente, "situacao": "liberado"},
		"id malformado":                  {"id": "nao-e-uuid", "situacao": "liberado"},
	} {
		if r := ag.chama("definir_situacao_venda_cliente", in); !r.IsError {
			t.Fatalf("%s deveria falhar: %s", nome, textoMCP(r))
		}
	}
	if r := agB.chama("definir_situacao_venda_cliente", map[string]any{"id": x.cliente, "situacao": "liberado", "codigo_gerente": "0000"}); !r.IsError {
		t.Fatalf("B não pode mexer no cliente da A: %s", textoMCP(r))
	}
	if f := c.do("GET", cli, nil).M(); f["venda_situacao"] != "bloqueado" {
		t.Fatalf("as recusas não podem mudar o cliente: %v", f["venda_situacao"])
	}
}

func TestMCPFerramentasEstoqueECompras(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Dominio Estoque A")
	bc, _ := h.empresa("MCP Dominio Estoque B")
	b := carregarBase(t, c)
	carregarBase(t, bc)
	for _, cl := range []*client{c, bc} {
		regrasMCP(t, cl, true, map[string]string{"estoque": "liberar", "vendas_compras": "liberar"})
	}
	ag, _ := novoAgente(t, h, c, "Agente estoque A")
	agB, _ := novoAgente(t, h, bc, "Agente estoque B")

	// listar_compras: as mesmas compras do HTTP, filtro por fornecedor, tipo serviço sem compra de produto, outra empresa vazia
	forn := fornecedorEm(t, c, "04221987000125", "Fornecedor Dominio", "SP")
	outroForn := fornecedorEm(t, c, "11444777000161", "Outro Fornecedor Dominio", "SP")
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	confirmada := sits[2]["id"].(string)
	c1 := comprarPara(t, c, b, forn, confirmada, "1", "10,00")["id"].(string)
	c2 := comprarPara(t, c, b, outroForn, confirmada, "2", "12,00")["id"].(string)
	var http struct{ Total int }
	c.do("GET", "/v1/compras-produtos", nil).JSON(&http)
	todas := mapaMCP(t, ag, "listar_compras", map[string]any{})
	if int(todas["total"].(float64)) != http.Total || http.Total != 2 || !listaTemID(mapasDe(todas, "items"), c1) || !listaTemID(mapasDe(todas, "items"), c2) {
		t.Fatalf("listar_compras difere do HTTP (%d): %v", http.Total, todas)
	}
	soUm := mapasDe(mapaMCP(t, ag, "listar_compras", map[string]any{"fornecedor_id": forn}), "items")
	if len(soUm) != 1 || soUm[0]["id"] != c1 {
		t.Fatalf("filtro por fornecedor: %v", soUm)
	}
	if srv := mapaMCP(t, ag, "listar_compras", map[string]any{"tipo": "servico"}); srv["total"].(float64) != 0 {
		t.Fatalf("não há compra de serviço: %v", srv)
	}
	if outra := mapaMCP(t, agB, "listar_compras", map[string]any{}); outra["total"].(float64) != 0 {
		t.Fatalf("B viu compra da A: %v", outra)
	}

	// receber_transferencia: a mercadoria em trânsito chega com divergência; saldos, situação e auditoria conferem com o HTTP
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Destino MCP"})
	expect(t, r, 201)
	destino := r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Sabão MCP", map[string]any{"lojas": []map[string]string{{"loja_id": b.loja, "atual": "20"}}}))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	ligarTransito(t, c)
	nova := func(q string) string {
		r := c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": destino, "itens": []map[string]any{{"item_id": item, "quantidade": q}}})
		expect(t, r, 201)
		if r.M()["situacao"] != "em_transito" {
			t.Fatalf("a transferência deveria sair em trânsito: %v", r.M()["situacao"])
		}
		return r.M()["id"].(string)
	}
	tr := nova("6") // origem 14
	rec := mapaMCP(t, ag, "receber_transferencia", map[string]any{"id": tr, "itens": []map[string]any{{"ordem": 1, "qtd_recebida": "4", "motivo": "Caixa avariada"}}})
	if rec["situacao"] != "recebida_com_divergencia" {
		t.Fatalf("recebimento: %v", rec)
	}
	var viaHTTP map[string]any
	c.do("GET", "/v1/transferencias/"+tr, nil).JSON(&viaHTTP)
	it := viaHTTP["itens"].([]any)[0].(map[string]any)
	if viaHTTP["situacao"] != "recebida_com_divergencia" || it["qtd_recebida"] != "4" || it["motivo"] != "Caixa avariada" {
		t.Fatalf("o HTTP não vê o recebimento do MCP: %v", viaHTTP)
	}
	if saldo(t, c, destino, item) != "4" || saldo(t, c, b.loja, item) != "14" {
		t.Fatalf("saldos: destino=%s origem=%s", saldo(t, c, destino, item), saldo(t, c, b.loja, item))
	}
	if auditoriaDe(t, h, "transferencia", tr, "recebido") != 1 {
		t.Fatal("o recebimento deveria deixar o evento «recebido» na auditoria")
	}
	// receber de novo, falta sem motivo e id malformado: recusados, saldo igual
	if r := ag.chama("receber_transferencia", map[string]any{"id": tr}); !r.IsError {
		t.Fatalf("receber duas vezes deveria falhar: %s", textoMCP(r))
	}
	tr2 := nova("3") // origem 11
	if r := ag.chama("receber_transferencia", map[string]any{"id": tr2, "itens": []map[string]any{{"ordem": 1, "qtd_recebida": "1"}}}); !r.IsError {
		t.Fatalf("falta sem motivo deveria falhar: %s", textoMCP(r))
	}
	if r := ag.chama("receber_transferencia", map[string]any{"id": "nao-e-uuid"}); !r.IsError {
		t.Fatal("id malformado deveria falhar")
	}
	// outra empresa: recusada; a transferência da A segue em trânsito e o destino não ganha saldo
	if r := agB.chama("receber_transferencia", map[string]any{"id": tr2}); !r.IsError {
		t.Fatalf("B não pode receber a transferência da A: %s", textoMCP(r))
	}
	c.do("GET", "/v1/transferencias/"+tr2, nil).JSON(&viaHTTP)
	if viaHTTP["situacao"] != "em_transito" || saldo(t, c, destino, item) != "4" {
		t.Fatalf("as recusas não podem receber a transferência: %v destino=%s", viaHTTP["situacao"], saldo(t, c, destino, item))
	}
	// quem tem a chave certa recebe a que ficou (o resto chegou como enviado)
	mapaMCP(t, ag, "receber_transferencia", map[string]any{"id": tr2})
	if saldo(t, c, destino, item) != "7" {
		t.Fatalf("saldo do destino depois do recebimento total: %s", saldo(t, c, destino, item))
	}
}

func TestMCPFerramentasFiscalEGrupo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Dominio Fiscal A")
	bc, _ := h.empresa("MCP Dominio Fiscal B")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	ym, _ := mesCT()
	semearSPED(t, h, ctTenant(t, h, "MCP Dominio Fiscal A"), x.b.loja, ym, "")
	ag, _ := novoAgente(t, h, c, "Agente fiscal A")
	agB, _ := novoAgente(t, h, bc, "Agente fiscal B")

	// fiscal_divergencias_cadastro: as mesmas divergências do HTTP (item sem NCM), de todas as lojas; outra empresa sem nenhuma delas
	http := c.do("GET", "/v1/fiscal/divergencias?competencia="+ym, nil)
	expect(t, http, 200)
	div := mapaMCP(t, ag, "fiscal_divergencias_cadastro", map[string]any{"competencia": ym})
	if div["bloqueantes"] != http.M()["bloqueantes"] || div["avisos"] != http.M()["avisos"] || len(mapasDe(div, "itens")) != len(http.M()["itens"].([]any)) || div["bloqueantes"].(float64) < 1 {
		t.Fatalf("as divergências do MCP diferem das do HTTP: %v / %s", div, http.Body)
	}
	if txt := string(mustJSON(div)); !strings.Contains(txt, "item_ncm") || !strings.Contains(txt, `"onde":"itens"`) {
		t.Fatalf("faltou o item sem NCM com o lugar de corrigir: %s", txt)
	}
	outraDiv := mapaMCP(t, agB, "fiscal_divergencias_cadastro", map[string]any{"competencia": ym})
	if strings.Contains(string(mustJSON(outraDiv)), "item_ncm") {
		t.Fatalf("B viu divergência da A: %v", outraDiv)
	}
	if r := ag.chama("fiscal_divergencias_cadastro", map[string]any{"competencia": "abc"}); !r.IsError {
		t.Fatalf("competência inválida deveria falhar: %s", textoMCP(r))
	}

	// explicar_rejeicao_sefaz: só lê o catálogo (nada de SEFAZ); o MCP e o HTTP dizem o mesmo; código fora do catálogo não inventa texto
	via := c.do("GET", "/v1/fiscal/rejeicoes/778", nil)
	expect(t, via, 200)
	exp := mapaMCP(t, ag, "explicar_rejeicao_sefaz", map[string]any{"cstat": 778})
	e, _ := exp["explicacao"].(map[string]any)
	h2, _ := via.M()["explicacao"].(map[string]any)
	if exp["conhecida"] != true || e == nil || e["causa"] == "" || e["correcao"] == "" || e["fonte"] == "" || e["causa"] != h2["causa"] || e["repetir"] != h2["repetir"] {
		t.Fatalf("rejeição 778: %v / %s", exp, via.Body)
	}
	if desc := mapaMCP(t, agB, "explicar_rejeicao_sefaz", map[string]any{"cstat": 999}); desc["conhecida"] != false || desc["explicacao"] != nil {
		t.Fatalf("código fora do catálogo: %v", desc)
	}
	if r := ag.chama("explicar_rejeicao_sefaz", map[string]any{"cstat": 5000}); !r.IsError {
		t.Fatal("cStat fora de 0 a 999 deveria falhar")
	}

	// listar_empresas_do_grupo: o grupo é da pessoa, não da chave de API: o MCP recusa sem vazar empresa nenhuma; a sessão da pessoa lista
	_, membro, _, tenB := grupoPessoaComMembro(t, h, "MCP Dominio Grupo")
	var grupo struct {
		Empresas []map[string]any `json:"empresas"`
	}
	membro.do("GET", "/v1/auth/empresas", nil).JSON(&grupo)
	if len(grupo.Empresas) != 2 {
		t.Fatalf("a sessão da pessoa deveria listar as 2 empresas do grupo: %v", grupo)
	}
	agG, _ := novoAgente(t, h, membro, "Agente grupo")
	res := agG.chama("listar_empresas_do_grupo", map[string]any{})
	if txt := textoMCP(res); !res.IsError || !strings.Contains(txt, "chave de API") || strings.Contains(txt, tenB) {
		t.Fatalf("a chave de API não lista o grupo: %v %s", res.IsError, txt)
	}
	if r := agB.chama("listar_empresas_do_grupo", map[string]any{}); !r.IsError {
		t.Fatalf("a chave da B também não lista grupo: %s", textoMCP(r))
	}
}
