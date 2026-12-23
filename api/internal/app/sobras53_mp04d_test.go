package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/migrations"
)

// linkAtivo grava um link de pagamento ativo (por 24 h) para a conta, sem depender do Mercado Pago.
func linkAtivo(t *testing.T, h *harness, lanc string) {
	t.Helper()
	ctx := context.Background()
	var conexao string
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO integracoes_conexoes (tenant_id, provedor, ext_conta_id) SELECT tenant_id, 'mercadopago', gen_random_uuid()::text FROM lancamentos WHERE id = $1 RETURNING id::text`, lanc).Scan(&conexao); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO mp_cobrancas (id, tenant_id, loja_id, conexao_id, lancamento_id, init_point, valor, situacao, expira_em)
		SELECT gen_random_uuid(), tenant_id, loja_id, $2, id, 'https://mp.nitrous.test/x', 100, 'ativa', now() + interval '1 day' FROM lancamentos WHERE id = $1`, lanc, conexao); err != nil {
		t.Fatal(err)
	}
}

// MP-04d: boleto ou Pix por e-mail para conta com link ativo pede a confirmação de uma pessoa; o link não é cancelado.
func TestSobras53LinkAtivoPedeConfirmacaoNoBoletoENoEmail(t *testing.T) {
	e := montarMP(t, "Link Antes do Boleto")
	ctx := context.Background()
	lancs := []string{e.receber(t, nil)[0], e.receber(t, nil)[0]}
	e.criarLink(t, lancs[0])
	gerar := func(ids []string, confirmar bool) (gerados int, erros []map[string]any) {
		t.Helper()
		r := e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids, "confirmar_link_pagamento_ativo": confirmar})
		expect(t, r, 201)
		for _, x := range r.M()["erros"].([]any) {
			erros = append(erros, x.(map[string]any))
		}
		return len(r.M()["gerados"].([]any)), erros
	}
	n, erros := gerar(lancs, false)
	if n != 1 || len(erros) != 1 || erros[0]["lancamento_id"] != lancs[0] || erros[0]["codigo"] != "link-pagamento-ativo" || !strings.Contains(erros[0]["mensagem"].(string), "link de pagamento ativo") {
		t.Fatalf("só a conta com link pede confirmação: %d %v", n, erros)
	}
	if k := contar(t, e.h, `SELECT count(*) FROM boletos WHERE lancamento_id = $1`, lancs[0]); k != 0 {
		t.Fatalf("sem confirmar, nada é gerado: %d", k)
	}
	if _, err := e.h.app.Financeiro.GerarBoletos(comoChave(t, e, lancs[0]), financeiro.BoletoGerarInput{LancamentoIDs: []uuid.UUID{uuid.MustParse(lancs[0])}, ConfirmarLinkAtivo: true}); err == nil || !strings.Contains(err.Error(), "Só uma pessoa") {
		t.Fatalf("agente confirmou: %v", err)
	}
	if n, erros = gerar(lancs[:1], true); n != 1 || len(erros) != 0 {
		t.Fatalf("a pessoa confirma: %d %v", n, erros)
	}
	if k := contar(t, e.h, `SELECT count(*) FROM audit_log WHERE entidade = 'lancamento' AND acao = 'cobranca_com_link_ativo' AND entidade_id = $1`, lancs[0]); k != 1 {
		t.Fatalf("a confirmação fica no histórico: %d", k)
	}
	if k := contar(t, e.h, `SELECT count(*) FROM mp_cobrancas WHERE lancamento_id = $1 AND situacao = 'ativa'`, lancs[0]); k != 1 {
		t.Fatalf("o link não é cancelado: %d", k)
	}
	// link cancelado não pede nada
	cancelada := e.receber(t, nil)[0]
	linkAtivo(t, e.h, cancelada)
	if _, err := e.h.db.Sys.Exec(ctx, `UPDATE mp_cobrancas SET situacao = 'cancelada' WHERE lancamento_id = $1`, cancelada); err != nil {
		t.Fatal(err)
	}
	if n, erros = gerar([]string{cancelada}, false); n != 1 || len(erros) != 0 {
		t.Fatalf("link cancelado não avisa: %d %v", n, erros)
	}

	// Pix por e-mail: mesma confirmação; o QR estático na tela segue como antes
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.b.conta, map[string]any{"nome": "Banco Teste PJ", "banco": "Banco do Brasil", "agencia": "1234-5", "conta": "12345-6",
		"pix_tipo": "cnpj", "pix_chave": "42407426000104"}), 200)
	mem := e.h.app.Mail.(*mail.Memoria)
	antes := len(mem.Msgs)
	rota := "/v1/financeiro/contas-a-receber/" + lancs[0] + "/enviar-pix"
	recusado(t, e.c.do("POST", rota, map[string]any{"para": "cliente@nitrous.test"}), "link-pagamento-ativo")
	if len(mem.Msgs) != antes {
		t.Fatal("sem confirmar, nenhum e-mail sai")
	}
	expect(t, e.c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": lancs[0]}), 200)
	expect(t, e.c.do("POST", rota, map[string]any{"para": "cliente@nitrous.test", "confirmar_link_pagamento_ativo": true}), 200)
	if len(mem.Msgs) != antes+1 {
		t.Fatalf("confirmado, o e-mail sai: %d", len(mem.Msgs)-antes)
	}
}

// MP-04d: o Pix dinâmico pelo banco também pede a confirmação; devolver o QR que já existe não pergunta.
func TestSobras53LinkAtivoPedeConfirmacaoNoPixDoBanco(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Link Antes do Pix")
	lanc := e.receber(t, nil)[0]
	linkAtivo(t, h, lanc)
	recusado(t, e.c.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": lanc}), "link-pagamento-ativo")
	s := h.sessaoMCP(t, e.c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "emitir_pix_banco_api", Arguments: map[string]any{"lancamento_id": lanc}})
	if err != nil || !res.IsError || !strings.Contains(textoMCP(res), "link de pagamento ativo") {
		t.Fatalf("o agente não confirma: %v %+v", err, res)
	}
	if k := contar(t, h, `SELECT count(*) FROM banco_api_pix WHERE lancamento_id = $1`, lanc); k != 0 {
		t.Fatalf("sem confirmar, nada é criado: %d", k)
	}
	r := e.c.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": lanc, "confirmar_link_pagamento_ativo": true})
	expect(t, r, 201)
	deNovo := e.c.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": lanc})
	expect(t, deNovo, 201)
	if deNovo.M()["id"] != r.M()["id"] {
		t.Fatal("o QR ativo deveria voltar")
	}
}

// MP-04d: mensagem que falha de vez deixa de constar como «enviado»; os envios antigos só se ligam à fila quando não há dúvida.
func TestSobras53FalhaDeVezNoHistoricoEEnviosAntigos(t *testing.T) {
	h, _ := setupCH(t)
	x := montarMsg(t, h, "Falha no Envio", 0)
	cen := montarVendas(t, x.c)
	ctx := context.Background()
	sql := func(q string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	sql(`UPDATE pessoas SET celular = '(75) 99999-0102' WHERE id = $1`, cen.cliente)
	r := x.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cen.cliente, "data": "2026-12-01", "situacao_id": cen.sitVen["Em aberto"], "itens": []map[string]any{{"item_id": cen.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	x.consentir(t, "75999990102", "concedido")
	enviar := func(chave string) string {
		t.Helper()
		r := x.c.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"chave": chave})
		expect(t, r, 201)
		return r.M()["mensagem"].(map[string]any)["id"].(string)
	}
	mensagem := enviar("falha-de-vez")
	situacoes := func() (out []string) {
		t.Helper()
		g := x.c.do("GET", "/v1/vendas/"+venda+"/envios", nil)
		expect(t, g, 200)
		var envios []map[string]any
		g.JSON(&envios)
		for _, v := range envios {
			s := v["status"].(string)
			if s == "falhou" {
				s += ":" + v["erro"].(string)
			}
			out = append(out, s)
		}
		return out
	}
	morrer := func() {
		sql(`UPDATE msg_outbox SET estado = 'morta', erro = 'número não existe' WHERE id = $1`, mensagem)
	}
	morrer()
	if s := situacoes(); len(s) != 1 || s[0] != "falhou:número não existe" {
		t.Fatalf("histórico: %v", s)
	}
	g := x.c.do("GET", "/v1/vendas?colunas=atividade", nil)
	expect(t, g, 200)
	if !strings.Contains(string(g.Body), `"tipo":"falha_envio"`) {
		t.Fatalf("última atividade: %s", g.Body)
	}
	falhaNaLinha := false
	for _, i := range linhaTempo(t, x.c, cen.cliente, "", 200).Itens {
		if strings.HasPrefix(i.ID, "m-ped:") {
			falhaNaLinha = strings.Contains(i.Titulo, "falha no envio")
		}
	}
	if !falhaNaLinha {
		t.Fatal("linha do tempo sem a falha")
	}
	expect(t, x.c.do("POST", "/v1/canais-mensagem/fila/"+mensagem+"/reenviar", nil), 200)
	if s := situacoes(); len(s) != 1 || s[0] != "enviado" {
		t.Fatalf("reenviada: %v", s)
	}

	// envio de antes da migration 1845 (sem vínculo): liga quando há um só de cada lado
	carga, err := migrations.FS.ReadFile("1860_envio_vinculo_fila_antigos.sql")
	if err != nil {
		t.Fatal(err)
	}
	up := reGooseUp.FindSubmatch(carga)
	if up == nil {
		t.Fatal("migration sem Up")
	}
	religar := func() (ligados int) {
		sql(`UPDATE pedido_envios SET outbox_id = NULL WHERE pedido_id = $1`, venda)
		sql(string(up[1]))
		return contar(t, h, `SELECT count(*) FROM pedido_envios WHERE pedido_id = $1 AND outbox_id IS NOT NULL`, venda)
	}
	if n := religar(); n != 1 || contar(t, h, `SELECT count(*) FROM pedido_envios WHERE pedido_id = $1 AND outbox_id = $2`, venda, mensagem) != 1 {
		t.Fatalf("um para um deveria ligar: %d", n)
	}
	// com dois envios do mesmo arquivo não há como saber qual é qual: ficam como estão
	enviar("segundo-envio")
	if n := religar(); n != 0 {
		t.Fatalf("na dúvida, nada é ligado: %d", n)
	}
}
