package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/integracoes/mercadopago"
	"nitrous/api/internal/platform/authctx"
)

// MP-04c: cobrar na maquininha ou por link uma conta com boleto em aberto pede a confirmação de uma pessoa (o MCP é recusado), nada é
// cancelado, e a maquininha ligada a uma loja só cobra as contas dela.
func TestRecebimentos52BoletoEmAbertoPedeConfirmacao(t *testing.T) {
	e := montarPoint(t, "MP Boleto Aberto")
	e.ligarPoint(t)
	lancs := []string{e.receber(t, nil)[0], e.receber(t, nil)[0]}
	e.gerar(t, lancs...)
	recusa := func(r resp) {
		t.Helper()
		recusado(t, r, "boleto-pix-em-aberto")
		if !strings.Contains(string(r.Body), "Já existe boleto em aberto para esta conta") {
			t.Fatalf("mensagem: %s", r.Body)
		}
	}
	chave := uuid.NewString()
	recusa(e.cobrar(lancs[0], mercadopago.TerminalFalso, chave))
	recusa(e.c.do("POST", "/v1/financeiro/mercado-pago/links", map[string]any{"lancamento_id": lancs[1]}))
	if e.f.Contagem("criar_ordem") != 0 || contar(t, e.h, `SELECT count(*) FROM mp_point_cobrancas`)+contar(t, e.h, `SELECT count(*) FROM mp_cobrancas`) != 0 {
		t.Fatal("sem confirmar, nada é cobrado nem gravado")
	}
	// pelo MCP não há como confirmar: o agente é recusado
	s := e.h.sessaoMCP(t, e.c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "criar_link_pagamento", Arguments: map[string]any{"lancamento_id": lancs[1]}})
	if err != nil || !res.IsError || !strings.Contains(textoMCP(res), "boleto em aberto") || contar(t, e.h, `SELECT count(*) FROM mp_cobrancas`) != 0 {
		t.Fatalf("o agente não confirma: %v %+v", err, res)
	}

	r := e.c.do("POST", "/v1/financeiro/mercado-pago/point/cobrancas", map[string]any{"lancamento_id": lancs[0], "terminal_id": mercadopago.TerminalFalso, "chave": chave, "confirmar_boleto_pix_em_aberto": true})
	expect(t, r, 201)
	r = e.c.do("POST", "/v1/financeiro/mercado-pago/links", map[string]any{"lancamento_id": lancs[1], "confirmar_boleto_pix_em_aberto": true})
	expect(t, r, 201)
	// o link já ativo volta sem perguntar de novo (nada novo é cobrado) e o boleto continua lá
	e.criarLink(t, lancs[1])
	if n := contar(t, e.h, `SELECT count(*) FROM audit_log WHERE entidade = 'lancamento' AND acao = 'cobranca_com_boleto_aberto' AND entidade_id::text = ANY($1)`, lancs); n != 2 {
		t.Fatalf("cada confirmação fica no histórico da conta: %d", n)
	}
	if n := contar(t, e.h, `SELECT count(*) FROM boletos WHERE situacao = 'nao_enviado'`); n != 2 {
		t.Fatalf("nenhum boleto é cancelado: %d", n)
	}
}

func TestRecebimentos52MaquininhaDaLoja(t *testing.T) {
	e := montarPoint(t, "MP Point Loja")
	e.ligarPoint(t)
	loja1 := lojaDe(t, e.c)
	r := e.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial da Maquininha"})
	expect(t, r, 201)
	loja2 := r.M()["id"].(string)
	rota := "/v1/financeiro/mercado-pago/point/terminais"
	ligar := func(c *client, loja any) resp {
		return c.do("PUT", rota+"/loja", map[string]any{"terminal_id": mercadopago.TerminalFalso, "loja_id": loja})
	}
	lojaDoFalso := func(c *client) (string, bool) {
		t.Helper()
		var ts []map[string]any
		g := c.do("GET", rota, nil)
		expect(t, g, 200)
		g.JSON(&ts)
		for _, x := range ts {
			if x["id"] == mercadopago.TerminalFalso {
				l, _ := x["loja_id"].(string)
				return l, true
			}
		}
		return "", false
	}
	lanc := e.receber(t, nil)[0]

	expect(t, ligar(e.c, uuid.NewString()), 422)
	expect(t, ligar(e.c, loja2), 200)
	if l, ok := lojaDoFalso(e.c); !ok || l != loja2 {
		t.Fatalf("loja gravada: %q %v", l, ok)
	}
	if p := e.pointDe(t, lanc); p["loja_id"] != loja1 {
		t.Fatalf("loja da conta: %v", p["loja_id"])
	}
	r = e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString())
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "outra loja") || e.f.Contagem("criar_ordem") != 0 {
		t.Fatalf("maquininha de outra loja: %s", r.Body)
	}
	// quem só tem a loja 1 não vê a maquininha da filial, nem a tira de lá
	so1 := usuarioComLojas(t, e.h, e.c, "Config loja um", []string{"integracoes.configurar", "integracoes.mercadopago.cobrar"}, []string{loja1})
	if _, ok := lojaDoFalso(so1); ok {
		t.Fatal("maquininha de loja sem acesso não aparece")
	}
	expect(t, ligar(so1, nil), 403)
	expect(t, ligar(so1, loja1), 403)

	expect(t, ligar(e.c, loja1), 200)
	expect(t, ligar(so1, loja2), 403)
	r = e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString())
	expect(t, r, 201)
	// o aparelho só guarda uma cobrança esperando: esta sai para a próxima
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/point/cobrancas/"+r.M()["id"].(string)+"/cancelar", nil), 200)
	// solta: volta a valer para todas
	expect(t, ligar(e.c, nil), 200)
	if l, ok := lojaDoFalso(e.c); !ok || l != "" {
		t.Fatalf("solta: %q %v", l, ok)
	}

	// ligar ou soltar é ato de pessoa: a chave de API nem entra em /v1, e o service recusa quem não é a pessoa na tela
	chave, _ := e.h.chaveMCP(t, e.c, "Agente maquininha", "mcp:read", "mcp:write")
	if r := ligar(&client{h: e.h, token: chave}, loja2); r.Status != 401 && r.Status != 403 {
		t.Fatalf("chave de API ligou a maquininha: %d %s", r.Status, r.Body)
	}
	filial := uuid.MustParse(loja2)
	if _, err := e.h.app.Financeiro.LigarTerminalPointMP(comoChave(t, e, lanc), financeiro.MPPointLojaInput{TerminalID: mercadopago.TerminalFalso, LojaID: &filial}); err == nil || !strings.Contains(err.Error(), "por uma pessoa") {
		t.Fatalf("agente ligou a maquininha: %v", err)
	}

	// loja inativada: o vínculo deixa de valer na tela e na cobrança, e não se liga maquininha a loja inativa
	expect(t, ligar(e.c, loja2), 200)
	expect(t, e.c.do("PUT", "/v1/lojas/"+loja2, map[string]any{"nome": "Filial da Maquininha", "ativo": false}), 200)
	if l, ok := lojaDoFalso(e.c); !ok || l != "" {
		t.Fatalf("loja inativa não prende a maquininha: %q %v", l, ok)
	}
	expect(t, e.cobrar(e.receber(t, nil)[0], mercadopago.TerminalFalso, uuid.NewString()), 201)
	expect(t, ligar(e.c, loja2), 422)
	expect(t, ligar(e.c, nil), 200)
	if n := contar(t, e.h, `SELECT count(*) FROM integracoes_conexoes WHERE config ? $1`, "point_loja:"+mercadopago.TerminalFalso); n != 0 {
		t.Fatalf("«Todas as lojas» apaga o vínculo guardado: %d", n)
	}
}

// comoChave é o contexto de uma chave de API com todas as permissões, na empresa da conta dada.
func comoChave(t *testing.T, e mpEnv, lanc string) context.Context {
	t.Helper()
	var tenant, loja uuid.UUID
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id, loja_id FROM lancamentos WHERE id = $1`, lanc).Scan(&tenant, &loja); err != nil {
		t.Fatal(err)
	}
	return authctx.With(context.Background(), authctx.Principal{TenantID: tenant, LojaID: loja, UserID: uuid.New(), Nome: "Chave", Tipo: "chave_api", Canal: "api", Perms: []string{"*"}})
}

// MP-04c: o que conta como título em aberto. Pix do banco ativo e boleto cancelado aqui com a baixa ainda por ir ao banco avisam;
// boleto pago, rejeitado ou cancelado de vez e Pix vencido ou cancelado não avisam.
func TestRecebimentos52OQueContaComoEmAberto(t *testing.T) {
	e := montarPoint(t, "MP Titulos Abertos")
	sql := func(consulta string, args ...any) {
		t.Helper()
		if _, err := e.h.db.Sys.Exec(context.Background(), consulta, args...); err != nil {
			t.Fatal(err)
		}
	}
	novo := func() string { return e.receber(t, nil)[0] }
	comBoleto := func(situacao string, instrucao any) string {
		t.Helper()
		l := novo()
		e.gerar(t, l)
		sql(`UPDATE boletos SET situacao = $2, instrucao = $3 WHERE lancamento_id = $1`, l, situacao, instrucao)
		return l
	}
	var conexao string
	pix := 0
	comPix := func(l, situacao string, horas int) string {
		t.Helper()
		if conexao == "" {
			if err := e.h.db.Sys.QueryRow(context.Background(), `INSERT INTO banco_api_conexoes (id, tenant_id, conta_bancaria_id, banco, ambiente, client_id_cifrado, client_secret_cifrado, certificado_cifrado, chave_cifrada)
				SELECT gen_random_uuid(), tenant_id, conta_bancaria_id, '077', 'sandbox', '\x01', '\x01', '\x01', '\x01' FROM lancamentos WHERE id = $1 RETURNING id::text`, l).Scan(&conexao); err != nil {
				t.Fatal(err)
			}
		}
		pix++
		sql(`INSERT INTO banco_api_pix (id, tenant_id, loja_id, conexao_id, conta_bancaria_id, lancamento_id, txid, valor, copia_e_cola, situacao, expira_em)
			SELECT gen_random_uuid(), tenant_id, loja_id, $2, conta_bancaria_id, id, $3, 100, '000201', $4, now() + make_interval(hours => $5) FROM lancamentos WHERE id = $1`,
			l, conexao, fmt.Sprintf("recebimentos52%016d", pix), situacao, horas)
		return l
	}
	link := func(c *client, l string, confirmar bool) resp {
		return c.do("POST", "/v1/financeiro/mercado-pago/links", map[string]any{"lancamento_id": l, "confirmar_boleto_pix_em_aberto": confirmar})
	}
	avisa := func(l, oQue string) {
		t.Helper()
		r := link(e.c, l, false)
		recusado(t, r, "boleto-pix-em-aberto")
		if !strings.Contains(string(r.Body), "Já existe "+oQue+" em aberto") {
			t.Fatalf("esperava %s: %s", oQue, r.Body)
		}
	}

	comOsDois := comBoleto("enviado", nil)
	avisa(comOsDois, "boleto")
	avisa(comPix(comOsDois, "ativa", 24), "boleto e Pix")
	soPix := comPix(novo(), "ativa", 24)
	avisa(soPix, "Pix")

	// boleto registrado e cancelado aqui: o banco ainda o recebe até a baixa ir na remessa
	registrado := comBoleto("enviado", nil)
	var boleto string
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM boletos WHERE lancamento_id = $1`, registrado).Scan(&boleto); err != nil {
		t.Fatal(err)
	}
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+boleto+"/cancelar", nil), 200)
	avisa(registrado, "boleto")

	for _, l := range []string{comBoleto("pago", nil), comBoleto("rejeitado", nil), comBoleto("cancelado", nil), comPix(novo(), "ativa", -1), comPix(novo(), "cancelada", 24)} {
		expect(t, link(e.c, l, false), 201)
	}

	// chave de API não confirma: nem entra em /v1, nem passa pelo service
	chave, _ := e.h.chaveMCP(t, e.c, "Agente boleto", "mcp:read", "mcp:write")
	if r := link(&client{h: e.h, token: chave}, soPix, true); r.Status != 401 && r.Status != 403 {
		t.Fatalf("chave de API confirmou: %d %s", r.Status, r.Body)
	}
	if _, err := e.h.app.Financeiro.CriarLinkMP(comoChave(t, e, soPix), financeiro.MPLinkInput{LancamentoID: uuid.MustParse(soPix), ConfirmarBoletoPix: true}); err == nil || !strings.Contains(err.Error(), "Só uma pessoa") {
		t.Fatalf("agente confirmou: %v", err)
	}
	if n := contar(t, e.h, `SELECT count(*) FROM mp_cobrancas WHERE lancamento_id = $1`, soPix); n != 0 {
		t.Fatalf("nada é cobrado sem a pessoa: %d", n)
	}
	expect(t, link(e.c, soPix, true), 201)
}

// APROV-01: a mensagem que a fila segura só na hora de enviar não continua «enviado» no histórico do pedido.
func TestRecebimentos52RetidoNaHoraDeEnviar(t *testing.T) {
	h, _ := setupCH(t)
	x := montarMsg(t, h, "Retido no Envio", 0)
	cen := montarVendas(t, x.c)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET celular = '(75) 99999-0101' WHERE id = $1`, cen.cliente); err != nil {
		t.Fatal(err)
	}
	r := x.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cen.cliente, "data": "2026-12-01", "situacao_id": cen.sitVen["Em aberto"], "itens": []map[string]any{{"item_id": cen.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	x.consentir(t, "75999990101", "concedido")
	r = x.c.do("POST", "/v1/vendas/"+venda+"/enviar-whatsapp", map[string]any{"chave": "retido-no-envio"})
	expect(t, r, 201)
	if r.M()["bloqueada"] != false {
		t.Fatalf("na hora de enfileirar ainda pode: %s", r.Body)
	}
	mensagem := r.M()["mensagem"].(map[string]any)["id"].(string)
	conferir := func(status, atividade string) {
		t.Helper()
		g := x.c.do("GET", "/v1/vendas/"+venda+"/envios", nil)
		expect(t, g, 200)
		var envios []map[string]any
		g.JSON(&envios)
		if len(envios) != 1 || envios[0]["status"] != status {
			t.Fatalf("histórico: esperava %s: %s", status, g.Body)
		}
		if status == "retido" && envios[0]["erro"] != "o contato pediu para não receber mensagens" && envios[0]["erro"] != "sem consentimento do contato" {
			t.Fatalf("motivo: %s", g.Body)
		}
		g = x.c.do("GET", "/v1/vendas?colunas=atividade", nil)
		expect(t, g, 200)
		if !strings.Contains(string(g.Body), `"tipo":"`+atividade+`"`) {
			t.Fatalf("última atividade na lista: esperava %s: %s", atividade, g.Body)
		}
		p := linhaTempo(t, x.c, cen.cliente, "", 200)
		retido := false
		for _, i := range p.Itens {
			if strings.HasPrefix(i.ID, "m-ped:") {
				retido = strings.Contains(i.Titulo, "envio retido")
			}
		}
		if retido != (status == "retido") {
			t.Fatalf("linha do tempo: %+v", p.Itens)
		}
	}
	conferir("enviado", "enviado")

	x.consentir(t, "75999990101", "revogado")
	x.rodarTudo(t)
	if l := x.linha(t, uuid.MustParse(mensagem)); l.estado != "bloqueada" {
		t.Fatalf("a fila deveria segurar: %+v", l)
	}
	conferir("retido", "falha_envio")

	// reenviada pela fila, volta a constar como enviada
	x.consentir(t, "75999990101", "concedido")
	expect(t, x.c.do("POST", "/v1/canais-mensagem/fila/"+mensagem+"/reenviar", nil), 200)
	conferir("enviado", "enviado")
}

// APROV-01: sem o canal de WhatsApp ligado a chave do aviso fica indisponível, e a escolha guardada não se perde.
func TestRecebimentos52ChaveDeWhatsAppSemCanal(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Zap Sem Canal")
	aviso := func() (ligado, semCanal bool) {
		t.Helper()
		g := c.do("GET", "/v1/notificacoes/preferencias", nil)
		expect(t, g, 200)
		for _, a := range g.M()["avisos"].([]any) {
			m := a.(map[string]any)
			if m["chave"] == "aprovacao_pedida" {
				return m["whatsapp"] == true, m["whatsapp_sem_canal"] == true
			}
			if m["whatsapp_sem_canal"] == true {
				t.Fatalf("só o aviso com WhatsApp fala de canal: %v", m)
			}
		}
		t.Fatal("aviso sumiu")
		return false, false
	}
	if ligado, sem := aviso(); ligado || !sem {
		t.Fatalf("sem canal: %v %v", ligado, sem)
	}
	canal := map[string]any{"provedor": "fake", "ativo": true, "remetente": "5575900000000", "credenciais": map[string]string{"token": "segredo-do-bot-123"}}
	expect(t, c.do("PUT", "/v1/canais-mensagem/whatsapp", canal), 200)
	if _, sem := aviso(); sem {
		t.Fatal("com canal, a chave vale")
	}
	expect(t, c.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "aprovacao_pedida", "sino": true, "whatsapp": true}}}), 200)
	canal["ativo"] = false
	expect(t, c.do("PUT", "/v1/canais-mensagem/whatsapp", canal), 200)
	if ligado, sem := aviso(); !ligado || !sem {
		t.Fatalf("desligado o canal, a escolha fica: %v %v", ligado, sem)
	}
}
