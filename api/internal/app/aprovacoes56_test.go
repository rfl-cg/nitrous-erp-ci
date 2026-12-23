package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"nitrous/api/internal/platform/mail"
)

// aprovacoes-56: liberar o limite no clique de aprovar (Q14), aprovação em lote (Q11) e o link de aprovação pelo WhatsApp.

// ligarLiberacao liga (ou desliga) a liberação do limite no clique de aprovar, que nasce desligada.
func ligarLiberacao(t *testing.T, c *client, ligada bool) {
	t.Helper()
	expect(t, c.do("PUT", "/v1/config/mcp", map[string]any{"expira_horas": 24, "dono_aprova": true, "liberar_limite": ligada, "regras": []map[string]any{}}), 200)
}

func liberarMCP(c *client, id string) resp {
	return c.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{"liberar_limite": true})
}

func pedidoMCP56(t *testing.T, c *client, id string) (estado string, liberacao map[string]any) {
	t.Helper()
	r := c.do("GET", "/v1/aprovacoes-mcp/"+id, nil)
	expect(t, r, 200)
	lib, _ := r.M()["liberacao"].(map[string]any)
	return r.M()["estado"].(string), lib
}

func TestAcessoQ14LiberaPeloCodigoDeGerente(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Q14 Codigo")
	c := k.dono
	grupoGanha(t, c, "Vendedor", "config.chaves_api")
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vera Q14", "email": "vera@q14.nitrous.test", "lojas": []string{k.loja},
		"desconto_max_pct": "5", "acesso": map[string]any{"permitir": true, "grupo_id": grupoID(t, c, "Vendedor"), "senha": "vendedor-123"}}), 201)
	vera := login(t, h, "vera@q14.nitrous.test", "vendedor-123")

	perms := append(slices.Clone(perfilAprovador), "vendas.orcamentos.criar", "vendas.orcamentos.ver")
	semCodigo, _ := usuarioNoGrupo(t, h, c, "SemCodigoQ14", perms)
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "ComCodigoQ14", "permissoes": append(slices.Clone(perms), "config.chaves_api")})
	expect(t, g, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Marta Q14", "email": "marta@q14.nitrous.test", "lojas": []string{k.loja}, "codigo_gerente": "7070",
		"desconto_max_pct": "5", "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "gerente-123"}}), 201)
	marta := login(t, h, "marta@q14.nitrous.test", "gerente-123")

	regrasMCP(t, c, true, map[string]string{"vendas_compras": "pedir"})
	ag, _ := novoAgente(t, h, vera, "Agente Vera Q14")
	corpo := func(desc string) map[string]any {
		return map[string]any{"cliente_id": k.x.cliente, "data": "2026-11-08", "condicao": "avista",
			"itens": []map[string]any{{"item_id": k.x.arroz, "quantidade": "2", "desconto": desc, "desconto_tipo": "percentual"}}}
	}
	antes := contarPedidos30(t, h)
	id := pendenteDe(t, ag.chama("criar_orcamento", corpo("10")))

	// pedido pendente não se libera: primeiro a regra do sistema tem de barrar
	expect(t, liberarMCP(marta, id), 409)
	r := semCodigo.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "falhou" || contarPedidos30(t, h) != antes {
		t.Fatalf("sem liberar, o limite do vendedor continua valendo: %s", r.Body)
	}

	// desligada por padrão: nem o campo aparece, nem o gerente libera
	if _, lib := pedidoMCP56(t, marta, id); lib != nil {
		t.Fatalf("desligada, o detalhe fica como era: %v", lib)
	}
	expect(t, liberarMCP(marta, id), 409)
	if contarPedidos30(t, h) != antes {
		t.Fatal("desligada, nada grava")
	}
	expect(t, semCodigo.do("PUT", "/v1/config/mcp", map[string]any{"expira_horas": 24, "dono_aprova": true, "liberar_limite": true, "regras": []map[string]any{}}), 403)
	ligarLiberacao(t, c, true)
	// salvar as regras sem o campo não desliga
	regrasMCP(t, c, true, map[string]string{"vendas_compras": "pedir"})

	// quem não tem o código vê a quem pedir e não libera
	estado, lib := pedidoMCP56(t, semCodigo, id)
	if estado != "falhou" || lib == nil || lib["pode_liberar"] != false || !strings.Contains(fmt.Sprint(lib["pedir_a"]), "Marta Q14") {
		t.Fatalf("quem não pode deveria ver a quem pedir: %s %v", estado, lib)
	}
	r = liberarMCP(semCodigo, id)
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "Marta Q14") || contarPedidos30(t, h) != antes {
		t.Fatalf("a recusa deveria dizer a quem pedir sem gravar: %s", r.Body)
	}
	// chave de API não libera
	if r := h.anon().do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{"liberar_limite": true}); r.Status != 401 {
		t.Fatalf("sem sessão: %d", r.Status)
	}

	// quem tem o código libera e executa num clique, com as duas decisões registradas
	if _, lib = pedidoMCP56(t, marta, id); lib == nil || lib["pode_liberar"] != true {
		t.Fatalf("o gerente deveria poder liberar: %v", lib)
	}
	r = liberarMCP(marta, id)
	expect(t, r, 200)
	if r.M()["estado"] != "aprovada" || r.M()["erro_execucao"] != "" || contarPedidos30(t, h) != antes+1 {
		t.Fatalf("liberar deveria executar: %s", r.Body)
	}
	if n := contar8(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id = $1::uuid AND acao = 'limite_liberado'`, id); n != 1 {
		t.Fatalf("a liberação do limite deveria ficar registrada: %d", n)
	}
	if n := contar8(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id = $1::uuid AND acao = 'aprovada'`, id); n != 2 {
		t.Fatalf("as aprovações do pedido deveriam ficar registradas: %d", n)
	}
	expect(t, liberarMCP(marta, id), 409)

	// quem pediu não libera o próprio limite, nem com código de gerente e com a empresa deixando aprovar o próprio agente
	agMarta, _ := novoAgente(t, h, marta, "Agente Marta Q14")
	id = pendenteDe(t, agMarta.chama("criar_orcamento", corpo("10")))
	r = marta.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "falhou" {
		t.Fatalf("o limite de quem pediu vale: %s", r.Body)
	}
	if _, lib = pedidoMCP56(t, marta, id); lib == nil || lib["pode_liberar"] != false {
		t.Fatalf("quem pediu não libera: %v", lib)
	}
	antes = contarPedidos30(t, h)
	expect(t, liberarMCP(marta, id), 403)
	if contarPedidos30(t, h) != antes {
		t.Fatal("a autoliberação não pode gravar")
	}

	// o agente pediu de novo: o pedido antigo não se libera mais (executaria duas vezes)
	id = pendenteDe(t, ag.chama("criar_orcamento", corpo("12")))
	expect(t, semCodigo.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 200)
	novo := pendenteDe(t, ag.chama("criar_orcamento", corpo("12")))
	if novo == id {
		t.Fatal("o pedido que falhou não é reaproveitado")
	}
	expect(t, liberarMCP(marta, id), 409)
}

func TestAcessoQ14LiberaPelaAlcada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Q14 Alcada")
	x := montarVendas(t, c)
	perms := append(slices.Clone(perfilAprovador), "vendas.orcamentos.ver", "vendas.orcamentos.editar", "vendas.vendas.criar", "vendas.vendas.ver", "vendas.vendas.editar", "alcada.aprovar", "alcada.ver")
	aprov, _ := usuarioNoGrupo(t, h, c, "AlcadaQ14", perms)
	grupo := grupoID(t, c, "AlcadaQ14")
	definirAlcada(t, c, "venda", "70,00", true, nil)
	regrasMCP(t, c, true, map[string]string{"vendas_compras": "pedir"})
	ligarLiberacao(t, c, true)
	ag, _ := novoAgente(t, h, c, "Agente Q14 Alcada")

	orc := orcamentoAlcadaVenda(t, c, x, "5", "", "78,00")
	id := pendenteDe(t, ag.chama("gerar_venda", map[string]any{"orcamento_id": orc, "situacao_id": x.sitVen["Concretizada"]}))
	r := aprov.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "falhou" {
		t.Fatalf("a alçada deveria barrar: %s", r.Body)
	}
	if _, lib := pedidoMCP56(t, aprov, id); lib == nil || lib["pode_liberar"] != true {
		t.Fatalf("quem aprova alçada deveria poder liberar: %v", lib)
	}

	// o teto de quem aprova não aumenta: acima do máximo, recusa e o pedido fica como estava
	expect(t, limites8(c, "grupo", grupo, linha8("alcada.aprovacao_valor_max", "valor", "1", "")), 200)
	r = liberarMCP(aprov, id)
	expect(t, r, 403)
	if estado, _ := pedidoMCP56(t, aprov, id); estado != "falhou" {
		t.Fatalf("o pedido deveria continuar «falhou»: %s", estado)
	}
	if n := contar8(t, h, `SELECT count(*) FROM aprovacoes WHERE alvo_id = $1::uuid AND estado = 'aprovada'`, orc); n != 0 {
		t.Fatalf("nada aprovado acima do máximo: %d", n)
	}
	expect(t, limites8(c, "grupo", grupo), 200)

	// o dono conectou o agente: não libera o próprio pedido
	expect(t, liberarMCP(c, id), 403)

	r = liberarMCP(aprov, id)
	expect(t, r, 200)
	if r.M()["estado"] != "aprovada" || r.M()["erro_execucao"] != "" {
		t.Fatalf("liberar deveria converter: %s", r.Body)
	}
	if n := contar8(t, h, `SELECT count(*) FROM aprovacoes a JOIN users u ON u.id = a.solicitante_usuario_id
		WHERE a.alvo_id = $1::uuid AND a.estado IN ('aprovada', 'consumida') AND a.decisor_id IS DISTINCT FROM u.id`, orc); n != 1 {
		t.Fatalf("a decisão da alçada deveria ficar registrada em nome de outra pessoa: %d", n)
	}
	if n := contar8(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id = $1::uuid AND acao = 'limite_liberado'`, id); n != 1 {
		t.Fatalf("auditoria da liberação: %d", n)
	}
}

func TestAcessoQ11AprovacaoEmLote(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Q11 Lote")
	x := montarAlcada(t, c)
	aprovador, _ := usuarioNoGrupo(t, h, c, "LoteQ11", []string{"alcada.aprovar", "alcada.ver"})
	definirAlcada(t, c, "compra", "100,00", true, nil)
	pedir := func(qtd string) string {
		r := c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, qtd))
		expect(t, r, 201)
		return solicitar(t, c, "compra", r.M()["id"].(string))
	}
	a, b, grande := pedir("12"), pedir("15"), pedir("60") // R$ 120, R$ 150 e R$ 600
	lote := func(quem *client, total, frase string, ids ...string) resp {
		return quem.do("POST", "/v1/aprovacoes/lote", map[string]any{"ids": ids, "total": total, "confirmacao": frase})
	}
	opcoes := func(valor string) resp {
		return c.do("PUT", "/v1/config/alcada/opcoes", map[string]any{"links_por_mensagem": false, "exportacao": map[string]any{"motivo_acima": nil, "aprovar_acima": nil, "marca": false}, "lote_abaixo_de": valor})
	}
	emLote := func() map[string]bool {
		var p struct{ Items []map[string]any }
		aprovador.do("GET", "/v1/aprovacoes?estado=pendente", nil).JSON(&p)
		out := map[string]bool{}
		for _, it := range p.Items {
			out[it["id"].(string)] = it["em_lote"] == true
		}
		return out
	}
	pendentes := func() int {
		return contar8(t, h, `SELECT count(*) FROM aprovacoes WHERE id = ANY($1::uuid[]) AND estado = 'pendente'`, []string{a, b, grande})
	}

	// vazio por padrão: sem lote
	if m := emLote(); m[a] || m[b] {
		t.Fatalf("sem valor definido nada entra no lote: %v", m)
	}
	expect(t, lote(aprovador, "270.00", "APROVAR 2", a, b), 409)
	expect(t, opcoes("0"), 422)
	expect(t, aprovador.do("PUT", "/v1/config/alcada/opcoes", map[string]any{"links_por_mensagem": false, "exportacao": map[string]any{"motivo_acima": nil, "aprovar_acima": nil, "marca": false}, "lote_abaixo_de": "900"}), 403)
	r := opcoes("500,00")
	expect(t, r, 200)
	if r.M()["lote_abaixo_de"] != "500.00" {
		t.Fatalf("opções: %s", r.Body)
	}
	if m := emLote(); !m[a] || !m[b] || m[grande] {
		t.Fatalf("só abaixo do valor por item: %v", m)
	}

	expect(t, lote(aprovador, "270.00", "APROVAR", a, b), 422)
	expect(t, lote(aprovador, "120.00", "APROVAR 2", a, b), 422)
	expect(t, lote(aprovador, "720.00", "APROVAR 2", a, grande), 422)
	expect(t, lote(aprovador, "240.00", "APROVAR 2", a, a), 422)
	if n := pendentes(); n != 3 {
		t.Fatalf("confirmação recusada não decide nada: %d pendentes", n)
	}
	// quem pediu não aprova o próprio, nem em lote
	r = lote(c, "270.00", "APROVAR 2", a, b)
	expect(t, r, 200)
	if r.M()["aprovadas"] != float64(0) || pendentes() != 3 {
		t.Fatalf("o próprio pedido não se aprova: %s", r.Body)
	}

	r = lote(aprovador, "270.00", "APROVAR 2", a, b)
	expect(t, r, 200)
	if r.M()["aprovadas"] != float64(2) || pendentes() != 1 {
		t.Fatalf("lote: %s", r.Body)
	}
	if n := contar8(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id = ANY($1::uuid[]) AND acao = 'aprovada'`, []string{a, b}); n != 2 {
		t.Fatalf("cada decisão registrada: %d", n)
	}
	if n := contar8(t, h, `SELECT count(*) FROM aprovacoes WHERE id = ANY($1::uuid[]) AND decisao_motivo = 'Aprovada em lote (2 pedidos)'`, []string{a, b}); n != 2 {
		t.Fatalf("o lote fica anotado em cada pedido: %d", n)
	}
}

func TestAcessoAprovacaoLinkPeloWhatsApp(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	m := montarMsg(t, h, "Link WhatsApp", 0)
	c, tenant := m.c, m.tenant
	x := montarVendas(t, c)
	aprov, _ := usuarioNoGrupo(t, h, c, "LinkZap", []string{"alcada.aprovar", "alcada.ver"})
	var me map[string]any
	aprov.do("GET", "/v1/auth/me", nil).JSON(&me)
	uid, email := me["user_id"].(string), ""
	if err := h.db.Sys.QueryRow(ctx, `UPDATE users SET email_confirmado = true WHERE id = $1 RETURNING email`, uid).Scan(&email); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("PUT", "/v1/config/alcada/opcoes", map[string]any{"links_por_mensagem": true, "exportacao": map[string]any{"motivo_acima": nil, "aprovar_acima": nil, "marca": false}}), 200)
	definirAlcada(t, c, "venda", "70,00", true, nil)
	modosPERM19(t, h, tenant, `{"vendas":"ativo"}`)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE alcada_regras SET fluxo = jsonb_build_object('canal','whatsapp','niveis',jsonb_build_array(jsonb_build_object('pessoa',$2::text))) WHERE tenant_id = $1`, tenant, uid); err != nil {
		t.Fatal(err)
	}
	celular := func(numero string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO usuario_celular (tenant_id, user_id, numero, verificado_em) VALUES ($1, $2, $3, now())
			ON CONFLICT (user_id) DO UPDATE SET numero = EXCLUDED.numero, verificado_em = now()`, tenant, uid, numero); err != nil {
			t.Fatal(err)
		}
	}
	memoria := h.app.Mail.(*mail.Memoria)
	emails := func() (corpos []string) {
		for _, msg := range memoria.Todas() {
			if msg.Para == email && strings.Contains(msg.Corpo, "Há um pedido de aprovação esperando por você") {
				corpos = append(corpos, msg.Corpo)
			}
		}
		return corpos
	}
	pedir := func() {
		t.Helper()
		solicitar(t, c, "venda", orcamentoAlcadaVenda(t, c, x, "5", "", "78,00"))
	}
	// o segredo não fica em fila, conversa, auditoria, eventos nem webhooks
	semRastro := func(segredo string) {
		t.Helper()
		if len(segredo) != 22 {
			t.Fatalf("token: %q", segredo)
		}
		for _, tabela := range []string{"msg_outbox", "msg_conversas", "msg_conversa_msgs", "audit_log", "eventos", "evento_entregas", "webhook_entregas", "aprovacoes"} {
			if n := contar8(t, h, `SELECT count(*) FROM `+tabela+` t WHERE to_jsonb(t)::text LIKE '%' || $1::text || '%'`, segredo); n != 0 {
				t.Fatalf("o link apareceu em %s", tabela)
			}
		}
	}

	// sem celular confirmado: vai por e-mail, com o motivo
	pedir()
	corpos := emails()
	if len(corpos) != 1 || !strings.Contains(corpos[0], "O aviso por WhatsApp não saiu (você não tem um celular confirmado no Nitrous)") || !strings.Contains(corpos[0], "/a#") {
		t.Fatalf("e-mail de reserva: %v", corpos)
	}
	if n := len(m.fake.Enviadas()); n != 0 {
		t.Fatalf("sem celular nada vai ao WhatsApp: %d", n)
	}

	// com celular e canal: só o WhatsApp, e o link funciona
	celular("5575999990001")
	pedir()
	env := m.fake.Enviadas()
	if len(env) != 1 || !strings.Contains(env[0].Mensagem.Texto, "/a#") || len(emails()) != 1 {
		t.Fatalf("o link deveria ir pelo WhatsApp: %d mensagens, %d e-mails", len(env), len(emails()))
	}
	_, segredo, _ := strings.Cut(env[0].Mensagem.Texto, "/a#")
	semRastro(segredo)
	m.rodar(t)
	if len(m.fake.Enviadas()) != 1 {
		t.Fatal("a fila não reenvia o link")
	}
	expect(t, aprov.do("POST", "/v1/aprovacoes/link", map[string]any{"token": segredo, "acao": "aprovar"}), 200)

	// o envio falha: e-mail com o motivo, e a fila não tenta de novo
	m.fake.FalharProximas(1)
	pedir()
	corpos = emails()
	if len(corpos) != 2 || !strings.Contains(corpos[1], "O aviso por WhatsApp não saiu (o envio falhou)") {
		t.Fatalf("e-mail depois da falha: %v", corpos)
	}
	_, segredo, _ = strings.Cut(corpos[1], "/a#")
	semRastro(strings.TrimSpace(segredo))
	m.rodar(t)
	if len(m.fake.Enviadas()) != 1 {
		t.Fatal("o que falhou não sai de novo pela fila")
	}

	// canal desligado: e-mail com o motivo
	expect(t, c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": false, "remetente": "5575900000000"}), 200)
	pedir()
	corpos = emails()
	if len(corpos) != 3 || !strings.Contains(corpos[2], "O aviso por WhatsApp não saiu (a empresa não tem o canal ligado)") {
		t.Fatalf("e-mail com o canal desligado: %v", corpos)
	}
}
