package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/integracoes/mercadopago"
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
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()), 201)
	// solta: volta a valer para todas
	expect(t, ligar(e.c, nil), 200)
	if l, ok := lojaDoFalso(e.c); !ok || l != "" {
		t.Fatalf("solta: %q %v", l, ok)
	}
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
