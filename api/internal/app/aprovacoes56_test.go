package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db/dbtest"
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
	if n := contar8(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id = $1::uuid AND acao = 'limite_do_vendedor_liberado'`, id); n != 1 {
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
	if n := contar8(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id = $1::uuid AND acao = 'limite_do_vendedor_liberado'`, id); n != 1 {
		t.Fatalf("auditoria da liberação: %d", n)
	}
	// a aprovação dada no clique vale só minutos, presa ao documento: se o servidor cair antes do desfecho, ela morre sozinha
	if n := contar8(t, h, `SELECT count(*) FROM aprovacoes WHERE alvo_id = $1::uuid AND fluxo IS NOT NULL AND hash_alvo IS NOT NULL
		AND expira_em <= decidida_em + interval '2 minutes'`, orc); n != 1 {
		t.Fatalf("a aprovação do clique deveria nascer com validade curta: %d", n)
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
			if msg.Para == email && strings.Contains(msg.Corpo, "Há um pedido de aprovação aguardando a sua decisão") {
				corpos = append(corpos, msg.Corpo)
			}
		}
		return corpos
	}
	// o aviso sai em segundo plano (o pedido de quem solicita não espera o provedor): o teste espera o desfecho
	pedir := func(zaps, correios int) {
		t.Helper()
		solicitar(t, c, "venda", orcamentoAlcadaVenda(t, c, x, "5", "", "78,00"))
		dbtest.Esperar(t, func() bool { return len(m.fake.Enviadas()) >= zaps && len(emails()) >= correios }, 15*time.Second,
			func() string {
				return fmt.Sprintf("o link não saiu: %d pelo WhatsApp, %d por e-mail", len(m.fake.Enviadas()), len(emails()))
			})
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
	pedir(0, 1)
	corpos := emails()
	if len(corpos) != 1 || !strings.Contains(corpos[0], "O aviso por WhatsApp não foi enviado (você não tem um celular confirmado no Nitrous)") || !strings.Contains(corpos[0], "/a#") {
		t.Fatalf("e-mail de reserva: %v", corpos)
	}
	if n := len(m.fake.Enviadas()); n != 0 {
		t.Fatalf("sem celular nada vai ao WhatsApp: %d", n)
	}

	// com celular e canal: só o WhatsApp, e o link funciona
	celular("+5575999990001")
	pedir(1, 1)
	env := m.fake.Enviadas()
	if len(env) != 1 || !strings.Contains(env[0].Mensagem.Texto, "/a#") || len(emails()) != 1 {
		t.Fatalf("o link deveria ir pelo WhatsApp: %d mensagens, %d e-mails", len(env), len(emails()))
	}
	_, segredo, _ := strings.Cut(env[0].Mensagem.Texto, "/a#")
	// a fila marca o desfecho depois que o provedor responde
	dbtest.Esperar(t, func() bool {
		return contar8(t, h, `SELECT count(*) FROM msg_outbox WHERE origem = 'aprovacao' AND estado = 'em_andamento'`) == 0
	}, 15*time.Second, func() string { return "o envio não terminou" })
	semRastro(segredo)
	m.rodar(t)
	if len(m.fake.Enviadas()) != 1 {
		t.Fatal("a fila não reenvia o link")
	}
	expect(t, aprov.do("POST", "/v1/aprovacoes/link", map[string]any{"token": segredo, "acao": "aprovar"}), 200)

	// o envio falha: e-mail com o motivo, e a fila não tenta de novo
	m.fake.FalharProximas(1)
	pedir(1, 2) // o envio que falha não derruba o pedido de quem solicitou
	corpos = emails()
	if len(corpos) != 2 || !strings.Contains(corpos[1], "O aviso por WhatsApp não foi enviado (o envio falhou)") {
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
	pedir(1, 3)
	corpos = emails()
	if len(corpos) != 3 || !strings.Contains(corpos[2], "O aviso por WhatsApp não foi enviado (a empresa não tem o canal ativado)") {
		t.Fatalf("e-mail com o canal desligado: %v", corpos)
	}
}

// cenarioQ14 é o orçamento acima da alçada de venda que o agente tentou converter, com a liberação ligada: o pedido «falhou».
type cenarioQ14 struct {
	h           *harness
	c, aprov    *client
	x           cenarioVenda
	perms       []string
	orc, pedido string
}

func montarQ14(t *testing.T, nome string) cenarioQ14 {
	t.Helper()
	h := setup(t)
	c, _ := h.empresa(nome)
	k := cenarioQ14{h: h, c: c, x: montarVendas(t, c)}
	k.perms = append(slices.Clone(perfilAprovador), "vendas.orcamentos.ver", "vendas.orcamentos.editar", "vendas.vendas.criar", "vendas.vendas.ver", "vendas.vendas.editar", "alcada.aprovar", "alcada.ver")
	k.aprov, _ = usuarioNoGrupo(t, h, c, "AlcadaQ14", k.perms)
	definirAlcada(t, c, "venda", "70,00", true, nil)
	regrasMCP(t, c, true, map[string]string{"vendas_compras": "pedir"})
	ligarLiberacao(t, c, true)
	return k
}

// gerente cria quem aprova com código de gerente e alçada; devolve também a empresa.
func (k *cenarioQ14) gerente(t *testing.T) (*client, uuid.UUID) {
	t.Helper()
	g := k.c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "GerenteQ14", "permissoes": k.perms})
	expect(t, g, 201)
	var empresa, loja uuid.UUID
	if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT g.tenant_id, l.id FROM grupos_acesso g JOIN lojas l ON l.tenant_id = g.tenant_id WHERE g.id = $1 ORDER BY l.created_at LIMIT 1`, g.M()["id"]).Scan(&empresa, &loja); err != nil {
		t.Fatal(err)
	}
	expect(t, k.c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gil Q14", "email": "gil@q14.nitrous.test", "lojas": []string{loja.String()},
		"codigo_gerente": "7171", "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "gerente-123"}}), 201)
	return login(t, k.h, "gil@q14.nitrous.test", "gerente-123"), empresa
}

// quebrarAVenda faz a gravação da venda falhar depois de a alçada já ter sido dada.
func (k *cenarioQ14) quebrarAVenda(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, err := k.h.db.Sys.Exec(ctx, `CREATE FUNCTION teste_q14_quebra() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
		IF NEW.etapa = 'venda' THEN RAISE EXCEPTION 'quebra de teste'; END IF; RETURN NEW; END $$`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = k.h.db.Sys.Exec(ctx, `DROP FUNCTION IF EXISTS teste_q14_quebra() CASCADE`) })
	if _, err := k.h.db.Sys.Exec(ctx, `CREATE TRIGGER teste_q14_quebra BEFORE UPDATE ON pedidos FOR EACH ROW EXECUTE FUNCTION teste_q14_quebra()`); err != nil {
		t.Fatal(err)
	}
}

// barrar faz o agente pedir a conversão e a alçada recusar a execução.
func (k *cenarioQ14) barrar(t *testing.T) {
	t.Helper()
	ag, _ := novoAgente(t, k.h, k.c, "Agente Q14")
	k.orc = orcamentoAlcadaVenda(t, k.c, k.x, "5", "", "78,00")
	k.pedido = pendenteDe(t, ag.chama("gerar_venda", map[string]any{"orcamento_id": k.orc, "situacao_id": k.x.sitVen["Concretizada"]}))
	r := k.aprov.do("POST", "/v1/aprovacoes-mcp/"+k.pedido+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "falhou" {
		t.Fatalf("a alçada deveria barrar: %s", r.Body)
	}
}

// valendo conta as aprovações do documento que ainda liberariam ou esperam decisão.
func (k *cenarioQ14) valendo(t *testing.T) int {
	t.Helper()
	return contar8(t, k.h, `SELECT count(*) FROM aprovacoes WHERE alvo_id = $1::uuid AND estado IN ('pendente', 'aprovada')`, k.orc)
}

func (k *cenarioQ14) etapa(t *testing.T) int {
	t.Helper()
	return contar8(t, k.h, `SELECT count(*) FROM pedidos WHERE id = $1::uuid AND etapa = 'orcamento'`, k.orc)
}

func TestAcessoQ14NaoLiberaDocumentoMudado(t *testing.T) {
	k := montarQ14(t, "Q14 Mudou")
	k.barrar(t)
	if _, lib := pedidoMCP56(t, k.aprov, k.pedido); lib == nil || lib["mudou"] != false || lib["total"] != "78.00" {
		t.Fatalf("o cartão deveria mostrar o documento barrado: %v", lib)
	}
	// o documento muda entre a recusa e o clique
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET total = total + 10, updated_at = now() WHERE id = $1`, k.orc); err != nil {
		t.Fatal(err)
	}
	if _, lib := pedidoMCP56(t, k.aprov, k.pedido); lib == nil || lib["mudou"] != true || lib["pode_liberar"] != false {
		t.Fatalf("documento mudado não se libera: %v", lib)
	}
	r := liberarMCP(k.aprov, k.pedido)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "O documento mudou") {
		t.Fatalf("a recusa deveria dizer o motivo: %s", r.Body)
	}
	if estado, _ := pedidoMCP56(t, k.aprov, k.pedido); estado != "falhou" || k.valendo(t) != 0 || k.etapa(t) != 1 {
		t.Fatalf("nada muda: estado %s, %d aprovações", estado, k.valendo(t))
	}
}

func TestAcessoQ14SemPermissaoDaAcaoNaoAprova(t *testing.T) {
	k := montarQ14(t, "Q14 Sem Acao")
	perms := slices.DeleteFunc(slices.Clone(k.perms), func(p string) bool { return p == "vendas.vendas.criar" })
	semAcao, _ := usuarioNoGrupo(t, k.h, k.c, "SemAcaoQ14", perms)
	k.barrar(t)
	if _, lib := pedidoMCP56(t, semAcao, k.pedido); lib == nil || lib["pode_liberar"] != false || !strings.Contains(fmt.Sprint(lib["pedir_a"]), "AlcadaQ14") {
		t.Fatalf("sem a permissão da ação não há botão: %v", lib)
	}
	r := liberarMCP(semAcao, k.pedido)
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "permissão de fazer esta ação") || k.valendo(t) != 0 || k.etapa(t) != 1 {
		t.Fatalf("nenhuma aprovação pode ficar: %d, %s", k.valendo(t), r.Body)
	}
}

func TestAcessoQ14ExecucaoFalhaDesfazAprovacao(t *testing.T) {
	k := montarQ14(t, "Q14 Falha")
	k.barrar(t)
	k.quebrarAVenda(t)
	r := liberarMCP(k.aprov, k.pedido)
	expect(t, r, 200)
	if r.M()["estado"] != "falhou" || k.etapa(t) != 1 {
		t.Fatalf("a execução deveria falhar: %s", r.Body)
	}
	if n := k.valendo(t); n != 0 {
		t.Fatalf("a aprovação do clique não pode ficar valendo: %d", n)
	}
	if n := contar8(t, k.h, `SELECT count(*) FROM aprovacoes WHERE alvo_id = $1::uuid AND estado = 'cancelada'`, k.orc); n != 1 {
		t.Fatalf("a aprovação desfeita fica registrada: %d", n)
	}
	if n := contar8(t, k.h, `SELECT count(*) FROM audit_log WHERE entidade_id = $1::uuid AND acao = 'liberacao_desfeita'`, k.pedido); n != 1 {
		t.Fatalf("auditoria do desfazer: %d", n)
	}
}

// O vendedor já tinha pedido a aprovação na tela: se o clique não termina em execução, o pedido dele volta a esperar.
func TestAcessoQ14FalhaDevolveOPedidoQueJaEsperava(t *testing.T) {
	k := montarQ14(t, "Q14 Devolve")
	k.barrar(t)
	ja := solicitar(t, k.c, "venda", k.orc)
	k.quebrarAVenda(t)
	r := liberarMCP(k.aprov, k.pedido)
	expect(t, r, 200)
	if r.M()["estado"] != "falhou" || k.etapa(t) != 1 {
		t.Fatalf("a execução deveria falhar: %s", r.Body)
	}
	if n := contar8(t, k.h, `SELECT count(*) FROM aprovacoes WHERE alvo_id = $1::uuid AND estado = 'aprovada'`, k.orc); n != 0 {
		t.Fatalf("nada fica aprovado: %d", n)
	}
	if n := contar8(t, k.h, `SELECT count(*) FROM aprovacoes n JOIN aprovacoes o ON o.id = $2::uuid WHERE n.alvo_id = $1::uuid AND n.estado = 'pendente'
		AND n.solicitante_usuario_id = o.solicitante_usuario_id AND n.solicitada_em = o.solicitada_em AND n.decisor_id IS NULL AND o.estado = 'cancelada'`, k.orc, ja); n != 1 {
		t.Fatalf("o pedido de quem solicitou volta a esperar: %d", n)
	}
	// e pode ser decidido, inclusive por quem tentou no clique
	var novo string
	if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM aprovacoes WHERE alvo_id = $1 AND estado = 'pendente'`, k.orc).Scan(&novo); err != nil {
		t.Fatal(err)
	}
	expect(t, k.aprov.do("POST", "/v1/aprovacoes/"+novo+"/aprovar", map[string]any{}), 200)
}

// A conferência feita já com a venda travada: o documento que mudou entre a conferência do clique e a gravação é recusado.
func TestAcessoQ14GravacaoConfereODocumento(t *testing.T) {
	k := montarQ14(t, "Q14 Gravacao")
	k.barrar(t)
	ctx := context.Background()
	var p authctx.Principal
	if err := k.h.db.Sys.QueryRow(ctx, `SELECT tenant_id, loja_id FROM pedidos WHERE id = $1`, k.orc).Scan(&p.TenantID, &p.LojaID); err != nil {
		t.Fatal(err)
	}
	if err := k.h.db.Sys.QueryRow(ctx, `SELECT id FROM users WHERE tenant_id = $1 ORDER BY created_at LIMIT 1`, p.TenantID).Scan(&p.UserID); err != nil {
		t.Fatal(err)
	}
	p.Tipo, p.Canal, p.Perms = "usuario", "api", []string{"*"}
	visto := aprovacao.Documento{Tipo: aprovacao.Venda, Alvo: uuid.MustParse(k.orc), Versao: "outra-versao"}
	_, err := k.h.app.Vendas.GerarVenda(aprovacao.ComRetratos(authctx.With(ctx, p), []aprovacao.Documento{visto}), visto.Alvo, nil)
	if !errors.Is(err, aprovacao.ErrDocumentoMudou) || k.etapa(t) != 1 {
		t.Fatalf("a gravação deveria recusar o documento mudado: %v", err)
	}
}

// O mesmo pelo caminho do código de gerente.
func TestAcessoQ14CodigoNaoLiberaDocumentoMudado(t *testing.T) {
	k := montarQ14(t, "Q14 Codigo Mudou")
	gil, _ := k.gerente(t)
	k.barrar(t)
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE mcp_aprovacoes SET limite_barrado = limite_barrado || '{"gerente": true}' WHERE id = $1`, k.pedido); err != nil {
		t.Fatal(err)
	}
	if _, lib := pedidoMCP56(t, gil, k.pedido); lib == nil || lib["pode_liberar"] != true || lib["pede_codigo"] != false {
		t.Fatalf("abaixo do valor do autenticador o código de gerente serve: %v", lib)
	}
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET total = total + 10, updated_at = now() WHERE id = $1`, k.orc); err != nil {
		t.Fatal(err)
	}
	r := liberarMCP(gil, k.pedido)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "O documento mudou") || k.etapa(t) != 1 {
		t.Fatalf("o código não libera o documento mudado: %s", r.Body)
	}
}

func TestAcessoQ14AutenticadorEDoisCliques(t *testing.T) {
	k := montarQ14(t, "Q14 Autenticador")
	h := k.h
	ctx := context.Background()
	avancar := relogioDe(h)
	// quem libera tem código de gerente e alçada: acima do valor do autenticador, só a alçada com o código dele serve
	gil, empresa := k.gerente(t)
	segredo, _ := ligarDuasEtapas(t, h, gil)
	modosPERM19(t, h, empresa, `{"vendas":"ativo"}`)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE alcada_regras SET fluxo = jsonb_build_object('exige_stepup_acima', '50.00') WHERE tenant_id = $1`, empresa); err != nil {
		t.Fatal(err)
	}
	k.barrar(t)
	// o erro da conversão pelo limite do vendedor aceita os dois caminhos: código de gerente e alçada
	if _, err := h.db.Sys.Exec(ctx, `UPDATE mcp_aprovacoes SET limite_barrado = limite_barrado || '{"gerente": true}' WHERE id = $1`, k.pedido); err != nil {
		t.Fatal(err)
	}
	if _, lib := pedidoMCP56(t, gil, k.pedido); lib == nil || lib["pode_liberar"] != true || lib["pede_codigo"] != true {
		t.Fatalf("o gerente com alçada deveria ir pela alçada, com o código: %v", lib)
	}
	r := liberarMCP(gil, k.pedido)
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "autenticador") || k.valendo(t) != 0 {
		t.Fatalf("sem código nada fica pendente nem aprovado: %d, %s", k.valendo(t), r.Body)
	}
	avancar(2)
	corpo := map[string]any{"liberar_limite": true, "codigo": codigoAgora(t, h, segredo)}
	var status [2]int
	var grupo sync.WaitGroup
	for i := range status {
		grupo.Add(1)
		go func() {
			defer grupo.Done()
			status[i] = gil.do("POST", "/v1/aprovacoes-mcp/"+k.pedido+"/aprovar", corpo).Status
		}()
	}
	grupo.Wait()
	slices.Sort(status[:])
	if status != [2]int{200, 409} {
		t.Fatalf("dois cliques: um executa e o outro é recusado, veio %v", status)
	}
	if estado, _ := pedidoMCP56(t, gil, k.pedido); estado != "aprovada" || k.etapa(t) != 0 {
		t.Fatalf("deveria ter convertido: %s", estado)
	}
	if n := contar8(t, h, `SELECT count(*) FROM aprovacoes WHERE alvo_id = $1::uuid AND estado IN ('aprovada', 'consumida')`, k.orc); n != 1 {
		t.Fatalf("uma decisão só: %d", n)
	}
}

func TestAcessoQ11LoteUmItemRecusado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Q11 Parcial")
	x := montarAlcada(t, c)
	aprovador, _ := usuarioNoGrupo(t, h, c, "LoteParcialQ11", []string{"alcada.aprovar", "alcada.ver"})
	definirAlcada(t, c, "compra", "100,00", true, nil)
	pedir := func(qtd string) string {
		r := c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, qtd))
		expect(t, r, 201)
		return solicitar(t, c, "compra", r.M()["id"].(string))
	}
	a, b, comCodigo := pedir("12"), pedir("15"), pedir("14") // R$ 120, R$ 150 e R$ 140
	expect(t, c.do("PUT", "/v1/config/alcada/opcoes", map[string]any{"links_por_mensagem": false, "exportacao": map[string]any{"motivo_acima": nil, "aprovar_acima": nil, "marca": false}, "lote_abaixo_de": "500,00"}), 200)
	// acima do valor do autenticador o lote falharia sempre (não há campo de código): o pedido nem entra
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE aprovacoes SET fluxo = '{"exige_stepup_acima":"130"}'::jsonb, expira_em = now() + interval '1 day',
		hash_alvo = app_hash_aprovacao_v2(tipo, alvo_id) WHERE id = $1`, comCodigo); err != nil {
		t.Fatal(err)
	}
	var p struct{ Items []map[string]any }
	aprovador.do("GET", "/v1/aprovacoes?estado=pendente", nil).JSON(&p)
	for _, it := range p.Items {
		if quer := it["id"] != comCodigo; (it["em_lote"] == true) != quer {
			t.Fatalf("em_lote de %v: %v", it["valor"], it["em_lote"])
		}
	}
	lote := func(total, frase string, ids ...string) resp {
		return aprovador.do("POST", "/v1/aprovacoes/lote", map[string]any{"ids": ids, "total": total, "confirmacao": frase})
	}
	expect(t, lote("140.00", "APROVAR 1", comCodigo), 422)

	// o máximo de quem aprova recusa o segundo: o primeiro continua decidido
	expect(t, limites8(c, "grupo", grupoID(t, c, "LoteParcialQ11"), linha8("alcada.aprovacao_valor_max", "valor", "130", "")), 200)
	r := lote("270.00", "APROVAR 2", a, b)
	expect(t, r, 200)
	itens := r.M()["itens"].([]any)
	if r.M()["aprovadas"] != float64(1) || itens[0].(map[string]any)["erro"] != "" || itens[1].(map[string]any)["erro"] == "" {
		t.Fatalf("um passa e o outro diz por quê: %s", r.Body)
	}
	if n := contar8(t, h, `SELECT count(*) FROM aprovacoes WHERE id = $1 AND estado = 'pendente'`, b); n != 1 {
		t.Fatal("o recusado segue pendente")
	}
}

// Aprovar não é o mesmo que fazer: quando a ação falha, o Telegram e o aviso (sino, e-mail, WhatsApp e celular levam o mesmo texto) dizem
// que não executou, sem o erro interno que também não pode aparecer na tela.
func TestAcessoAprovacaoQueFalhaDizAVerdade(t *testing.T) {
	h, f := novoTelegram(t, "ok")
	ctx := context.Background()
	c, _ := h.empresa("Aprovação Que Falha")
	tgLigaEmpresa(t, c)
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente")
	aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador Falha", perfilAprovador)
	tgConecta(t, h, f, aprov, 2001)
	expect(t, aprov.do("PUT", "/v1/telegram/preferencias", map[string]any{"espelhar": true, "categorias": []map[string]any{{"categoria": "sistema", "ativo": true}}}), 200)
	pedido := pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Que Falha"}))
	entregaTudo(t, h)
	if _, err := h.app.Mensageria.Rodada(ctx); err != nil {
		t.Fatal(err)
	}
	var aprovar string
	for _, m := range f.Enviadas("2001") {
		if len(m.Botoes) > 0 && strings.Contains(m.Texto, "Aprovação pedida") {
			aprovar = m.Botoes[0][0].CallbackData
		}
	}
	if aprovar == "" {
		t.Fatalf("o aprovador deveria receber os botões: %+v", f.Enviadas("2001"))
	}
	if _, err := h.db.Sys.Exec(ctx, `CREATE FUNCTION teste_desfecho_quebra() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
		IF NEW.nome = 'Cliente Que Falha' THEN RAISE EXCEPTION 'quebra de teste'; END IF; RETURN NEW; END $$`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = h.db.Sys.Exec(ctx, `DROP FUNCTION IF EXISTS teste_desfecho_quebra() CASCADE`) })
	if _, err := h.db.Sys.Exec(ctx, `CREATE TRIGGER teste_desfecho_quebra BEFORE INSERT ON pessoas FOR EACH ROW EXECUTE FUNCTION teste_desfecho_quebra()`); err != nil {
		t.Fatal(err)
	}

	resposta := tgTextos(tgClica(t, h, f, 2001, aprovar))
	var estado, motivo string
	if err := h.db.Sys.QueryRow(ctx, `SELECT estado, coalesce(erro_execucao, '') FROM mcp_aprovacoes WHERE id = $1`, pedido).Scan(&estado, &motivo); err != nil {
		t.Fatal(err)
	}
	if estado != "falhou" || !strings.HasPrefix(motivo, "Ocorreu um erro interno ao executar a ação.") {
		t.Fatalf("a tela deveria mostrar o erro sem detalhe interno: %s %q", estado, motivo)
	}
	if !strings.Contains(resposta, "Aprovado, mas não executou:") || !strings.Contains(resposta, motivo) || strings.Contains(resposta, "Aprovado e executado") {
		t.Fatalf("o Telegram deveria dizer que não executou, com o motivo da tela: %s", resposta)
	}
	entregaTudo(t, h)
	var titulo, texto string
	if err := h.db.Sys.QueryRow(ctx, `SELECT titulo, texto FROM notificacoes WHERE aviso = 'mcp_aprovacao_decidida' AND link LIKE '%' || $1`, pedido).Scan(&titulo, &texto); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(titulo, "Aprovado, mas não executou:") || texto != motivo {
		t.Fatalf("o aviso deveria dizer o mesmo: %q %q", titulo, texto)
	}
	for _, s := range []string{motivo, resposta, texto} {
		if strings.Contains(s, "quebra de teste") || strings.Contains(s, "SQLSTATE") {
			t.Fatalf("erro interno vazou: %s", s)
		}
	}
}

// O documento que a gravação aprovada muda antes de conferir a aprovação (R3-1): o orçamento perde as opcionais não aceitas ao virar venda, e
// a compra em custo médio ganha a marca do custo aplicado antes da baixa automática. A aprovação tem de continuar valendo, na tela e no
// clique, com a alçada nos dois modos.
var modosAlcada = []string{"compat", "ativo"}

// orcamentoComOpcional é um orçamento de R$ 78,00 (menos o desconto da linha) com uma linha opcional de R$ 50,00 que o cliente não aceitou.
func orcamentoComOpcional(t *testing.T, c *client, x cenarioVenda, descPct, total string) string {
	t.Helper()
	normal := map[string]any{"item_id": x.arroz, "quantidade": "5"}
	if descPct != "" {
		normal["desconto"], normal["desconto_tipo"] = descPct, "percentual"
	}
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08",
		"itens":    []map[string]any{normal, {"item_id": x.limao, "quantidade": "1", "valor_unit": "50.00", "opcional": true}},
		"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": total, "forma_id": x.formaDinheiro}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func TestAlcadaVendaOrcamentoComOpcional(t *testing.T) {
	// a regra de desconto olha o desconto médio do que vale: com a opcional não aceita na conta ele cairia de 30% para 18%
	regras := []struct {
		nome, desconto, total string
		regra                 map[string]any
	}{
		{"valor", "", "78,00", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true}},
		{"desconto", "30", "54,60", map[string]any{"tipo": "venda", "limite_desconto": "10,00", "ativo": true}},
	}
	for _, modo := range modosAlcada {
		for _, k := range regras {
			t.Run(modo+" "+k.nome, func(t *testing.T) {
				h := setup(t)
				c, email := h.empresa("Alcada Opcional")
				x := montarVendas(t, c)
				aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador Opcional", []string{"alcada.aprovar", "alcada.ver"})
				expect(t, c.do("PUT", "/v1/config/alcada", k.regra), 200)
				modosPERM19(t, h, tenantDe(t, h, email), `{"vendas":"`+modo+`"}`)
				id := orcamentoComOpcional(t, c, x, k.desconto, k.total)
				expect(t, gerarVendaAlcada(c, x, id), 409)
				expect(t, aprov.do("POST", "/v1/aprovacoes/"+solicitar(t, c, "venda", id)+"/aprovar", map[string]any{}), 200)
				expect(t, gerarVendaAlcada(c, x, id), 200)
				if n := contar8(t, h, `SELECT count(*) FROM pedido_itens WHERE pedido_id = $1::uuid`, id); n != 1 {
					t.Fatalf("a opcional não aceita sai da venda: %d linhas", n)
				}
			})
		}
	}
}

// compraEmCustoMedio prepara a empresa: custo médio, Pix com baixa automática e alçadas de compra e de pagamento de R$ 500,00.
func compraEmCustoMedio(t *testing.T, h *harness, c *client, email, modo string) cenarioAlcada {
	t.Helper()
	x := montarAlcada(t, c)
	cfg := c.do("GET", "/v1/estoque/configuracoes", nil).M()
	cfg["custo_compra"] = "medio"
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	pix := formasPorTipo(t, c)["pix"]
	expect(t, c.do("PUT", "/v1/financeiro/formas-pagamento/"+pix, map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
	definirAlcada(t, c, "compra", "500,00", true, nil)
	definirAlcada(t, c, "pagamento", "500,00", true, nil)
	modosPERM19(t, h, tenantDe(t, h, email), `{"compras":"`+modo+`","financeiro":"`+modo+`"}`)
	return x
}

func comprasPagas(t *testing.T, c *client, id string) {
	t.Helper()
	cs := contasDaOrigem(t, c, "pagar", "compra", id)
	if len(cs) != 2 || cs[0]["status"] != "confirmado" || cs[1]["status"] != "confirmado" {
		t.Fatalf("a compra aprovada deveria lançar as contas já pagas: %v", cs)
	}
}

func TestAlcadaCompraCustoMedioComBaixaAutomatica(t *testing.T) {
	for _, modo := range modosAlcada {
		t.Run(modo, func(t *testing.T) {
			h := setup(t)
			c, email := h.empresa("Alcada Custo Medio")
			x := compraEmCustoMedio(t, h, c, email, modo)
			aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador Custo", []string{"alcada.aprovar", "alcada.ver"})
			r := c.do("POST", "/v1/compras-produtos", x.compraAuto(x.emAberto, "100"))
			expect(t, r, 201)
			id := r.M()["id"].(string)
			expect(t, aprov.do("POST", "/v1/aprovacoes/"+solicitar(t, c, "compra", id)+"/aprovar", map[string]any{}), 200)
			expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)
			comprasPagas(t, c, id)
		})
	}
}

func TestAcessoQ14LiberaOrcamentoComOpcional(t *testing.T) {
	for _, modo := range modosAlcada {
		t.Run(modo, func(t *testing.T) {
			k := montarQ14(t, "Q14 Opcional")
			var empresa uuid.UUID
			if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM grupos_acesso WHERE nome = 'AlcadaQ14'`).Scan(&empresa); err != nil {
				t.Fatal(err)
			}
			modosPERM19(t, k.h, empresa, `{"vendas":"`+modo+`"}`)
			ag, _ := novoAgente(t, k.h, k.c, "Agente Q14")
			k.orc = orcamentoComOpcional(t, k.c, k.x, "", "78,00")
			k.pedido = pendenteDe(t, ag.chama("gerar_venda", map[string]any{"orcamento_id": k.orc, "situacao_id": k.x.sitVen["Concretizada"]}))
			expect(t, k.aprov.do("POST", "/v1/aprovacoes-mcp/"+k.pedido+"/aprovar", map[string]any{}), 200)
			r := liberarMCP(k.aprov, k.pedido)
			expect(t, r, 200)
			if r.M()["estado"] != "aprovada" || k.etapa(t) != 0 {
				t.Fatalf("o clique deveria gerar a venda: %s", r.Body)
			}
		})
	}
}

func TestAcessoQ14LiberaCompraEmCustoMedio(t *testing.T) {
	for _, modo := range modosAlcada {
		t.Run(modo, func(t *testing.T) {
			h := setup(t)
			c, email := h.empresa("Q14 Custo Medio")
			x := compraEmCustoMedio(t, h, c, email, modo)
			aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador Compra", append(slices.Clone(perfilAprovador), "alcada.aprovar", "alcada.ver", "estoque.compras.ver", "estoque.compras.editar"))
			regrasMCP(t, c, true, map[string]string{"vendas_compras": "pedir"})
			ligarLiberacao(t, c, true)
			ag, _ := novoAgente(t, h, c, "Agente Compra")
			r := c.do("POST", "/v1/compras-produtos", x.compraAuto(x.emAberto, "100"))
			expect(t, r, 201)
			id := r.M()["id"].(string)
			pedido := pendenteDe(t, ag.chama("trocar_situacao_compra", map[string]any{"id": id, "situacao_id": x.confirm}))
			r = aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
			expect(t, r, 200)
			if r.M()["estado"] != "falhou" {
				t.Fatalf("a alçada deveria barrar: %s", r.Body)
			}
			r = liberarMCP(aprov, pedido)
			expect(t, r, 200)
			if r.M()["estado"] != "aprovada" {
				t.Fatalf("o clique deveria lançar a compra: %s", r.Body)
			}
			comprasPagas(t, c, id)
		})
	}
}

// trocarDepoisDoClique simula a edição de outra pessoa que grava logo depois da decisão dada no clique e antes da execução.
func trocarDepoisDoClique(t *testing.T, h *harness, comando string) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`CREATE FUNCTION teste_q14_troca() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN ` + comando + `; RETURN NEW; END $$`,
		`CREATE TRIGGER teste_q14_troca AFTER UPDATE ON aprovacoes FOR EACH ROW
			WHEN (OLD.estado = 'aprovada' AND NEW.estado = 'aprovada' AND NEW.consumida_em IS NULL) EXECUTE FUNCTION teste_q14_troca()`,
	} {
		if _, err := h.db.Sys.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _, _ = h.db.Sys.Exec(ctx, `DROP FUNCTION IF EXISTS teste_q14_troca() CASCADE`) })
}

// Q14: o que muda entre a decisão do clique e a execução não é executado, na compra e no pagamento, com a alçada em qualquer modo.
func TestAcessoQ14CliqueNaoExecutaDocumentoTrocado(t *testing.T) {
	for _, modo := range modosAlcada {
		for _, caso := range []string{"fornecedor da compra", "valor do pagamento", "beneficiario do pagamento",
			"recebimento da compra", "envio do pedido", "edicao da compra", "devolucao de credito"} {
			t.Run(modo+" "+caso, func(t *testing.T) {
				h := setup(t)
				c, email := h.empresa("Q14 Clique Trocado")
				x := montarAlcada(t, c)
				outro := fornecedor(t, c, "11222333000181", "Outro Fornecedor")
				modosPERM19(t, h, tenantDe(t, h, email), `{"compras":"`+modo+`","financeiro":"`+modo+`"}`)
				aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador Troca", append(slices.Clone(perfilAprovador), "alcada.aprovar", "alcada.ver",
					"estoque.compras.ver", "estoque.compras.editar", "financeiro.baixar", "financeiro.pagar.ver", "financeiro.pagar.criar"))
				var credito string
				if caso == "devolucao de credito" {
					v := montarVendas(t, c)
					r := c.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": v.cliente, "valor": "900,00", "data": br.Hoje(), "conta_bancaria_id": x.fin.conta, "forma_pagamento_id": x.fin.din})
					expect(t, r, 201)
					credito = r.M()["id"].(string)
				}
				regrasMCP(t, c, true, map[string]string{"vendas_compras": "pedir", "financeiro": "pedir", "estoque": "pedir"})
				ligarLiberacao(t, c, true)
				ag, _ := novoAgente(t, h, c, "Agente Troca")

				// compra em aberto de R$ 1.000, acima da alçada de R$ 500
				compra := func() string {
					definirAlcada(t, c, "compra", "500,00", true, nil)
					r := c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, "100"))
					expect(t, r, 201)
					return r.M()["id"].(string)
				}
				const trocaFornecedor = `UPDATE compras SET fornecedor_id = '%s' WHERE id = NEW.alvo_id`
				const lancados = `SELECT count(*) FROM lancamentos WHERE origem_id = $1::uuid AND deleted_at IS NULL`
				var alvo, pedido, comando, efeito string
				switch caso {
				case "fornecedor da compra":
					alvo = compra()
					pedido = pendenteDe(t, ag.chama("trocar_situacao_compra", map[string]any{"id": alvo, "situacao_id": x.confirm}))
					comando, efeito = fmt.Sprintf(trocaFornecedor, outro), lancados
				case "recebimento da compra":
					alvo = compra()
					pedido = pendenteDe(t, ag.chama("registrar_recebimento_compra", map[string]any{"compra_id": alvo, "restante": true}))
					comando, efeito = fmt.Sprintf(trocaFornecedor, outro), `SELECT count(*) FROM compra_recebimentos WHERE compra_id = $1::uuid`
				case "envio do pedido":
					alvo = compra()
					pedido = pendenteDe(t, ag.chama("enviar_pedido_compra", map[string]any{"compra_id": alvo, "email": "compras@espumil.nitrous.test"}))
					comando, efeito = fmt.Sprintf(trocaFornecedor, outro), `SELECT count(*) FROM compra_envios WHERE compra_id = $1::uuid`
				case "edicao da compra":
					alvo = compra()
					pedido = pendenteDe(t, ag.chama("atualizar_compra", map[string]any{"tipo": "produto", "id": alvo, "compra": x.compra(x.confirm, "100")}))
					comando, efeito = fmt.Sprintf(trocaFornecedor, outro), lancados
				case "devolucao de credito":
					definirAlcada(t, c, "pagamento", "500,00", true, nil)
					alvo = credito
					pedido = pendenteDe(t, ag.chama("devolver_adiantamento_cliente", map[string]any{"credito_id": alvo, "campos": map[string]any{}}))
					comando = `UPDATE creditos_cliente SET valor = valor - 100 WHERE id = NEW.alvo_id`
					efeito = `SELECT count(*) FROM credito_devolucoes WHERE credito_id = $1::uuid`
				default:
					definirAlcada(t, c, "pagamento", "500,00", true, nil)
					r := c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(nil)) // R$ 1.000
					expect(t, r, 201)
					alvo = r.M()["id"].(string)
					pedido = pendenteDe(t, ag.chama("baixar_lancamento", map[string]any{"tipo": "pagar", "id": alvo, "campos": map[string]any{}}))
					comando = `UPDATE lancamentos SET valor = valor - 100 WHERE id = NEW.alvo_id`
					if caso == "beneficiario do pagamento" {
						comando = `UPDATE lancamentos SET pessoa_id = '` + outro + `' WHERE id = NEW.alvo_id`
					}
					efeito = `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1::uuid`
				}
				r := aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
				expect(t, r, 200)
				if r.M()["estado"] != "falhou" {
					t.Fatalf("a alçada deveria barrar: %s", r.Body)
				}

				trocarDepoisDoClique(t, h, comando)
				r = liberarMCP(aprov, pedido)
				// 409 «o documento mudou»: recusado pela gravação, com o documento já travado, antes de escrever
				expect(t, r, 409)
				if !strings.Contains(string(r.Body), "O documento mudou") {
					t.Fatalf("a recusa deveria dizer o motivo: %s", r.Body)
				}
				if n := contar8(t, h, efeito, alvo); n != 0 {
					t.Fatalf("o clique executou um documento que quem liberou não viu: %d", n)
				}
				estado, _ := pedidoMCP56(t, aprov, pedido)
				valendo := contar8(t, h, `SELECT count(*) FROM aprovacoes WHERE alvo_id = $1::uuid AND estado = 'aprovada'`, alvo)
				if estado != "falhou" || valendo != 0 {
					t.Fatalf("o pedido volta como estava, sem aprovação valendo: estado %s, %d aprovações", estado, valendo)
				}
			})
		}
	}
}

// Q14: o clique libera um documento, o que quem libera viu. No lote com duas contas acima da alçada não há botão: a mensagem diz o
// caminho. Com uma só acima, o clique libera o lote inteiro.
func TestAcessoQ14LoteDeBaixaAcimaDaAlcada(t *testing.T) {
	for _, modo := range modosAlcada {
		for _, caso := range []struct {
			nome    string
			valores []string
			libera  bool
		}{{"uma acima", []string{"1.000,00", "100,00"}, true}, {"duas acima", []string{"100,00", "1.000,00", "800,00"}, false}} {
			t.Run(modo+" "+caso.nome, func(t *testing.T) {
				h := setup(t)
				c, email := h.empresa("Q14 Lote Baixa")
				x := montarAlcada(t, c)
				modosPERM19(t, h, tenantDe(t, h, email), `{"financeiro":"`+modo+`"}`)
				aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador Lote", append(slices.Clone(perfilAprovador), "alcada.aprovar", "alcada.ver",
					"financeiro.baixar", "financeiro.pagar.ver"))
				regrasMCP(t, c, true, map[string]string{"financeiro": "pedir"})
				ligarLiberacao(t, c, true)
				ag, _ := novoAgente(t, h, c, "Agente Lote")
				definirAlcada(t, c, "pagamento", "500,00", true, nil)
				ids := []string{}
				for _, v := range caso.valores {
					r := c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"valor": v}))
					expect(t, r, 201)
					ids = append(ids, r.M()["id"].(string))
				}
				baixas := func() int {
					return contar8(t, h, `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = ANY($1::uuid[])`, ids)
				}
				pedido := pendenteDe(t, ag.chama("baixar_lancamentos_em_massa", map[string]any{"tipo": "pagar", "ids": ids}))
				r := aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
				expect(t, r, 200)
				if r.M()["estado"] != "falhou" || baixas() != 0 {
					t.Fatalf("a alçada deveria barrar o lote inteiro: %s", r.Body)
				}
				motivo := fmt.Sprint(r.M()["erro_execucao"])
				_, lib := pedidoMCP56(t, aprov, pedido)
				if caso.libera {
					if lib == nil || lib["pode_liberar"] != true {
						t.Fatalf("com uma conta acima o clique libera: %v", lib)
					}
					r = liberarMCP(aprov, pedido)
					expect(t, r, 200)
					if r.M()["estado"] != "aprovada" || baixas() != len(ids) {
						t.Fatalf("a liberação deveria baixar o lote: %s", r.Body)
					}
					return
				}
				if lib != nil || !strings.Contains(motivo, "2 contas deste lote estão acima da alçada") || !strings.Contains(motivo, "baixar uma por vez também pede a aprovação") {
					t.Fatalf("sem botão, com o caminho na mensagem: %v, %s", lib, motivo)
				}
				expect(t, liberarMCP(aprov, pedido), 409)
				if n := contar8(t, h, `SELECT count(*) FROM aprovacoes WHERE alvo_id = ANY($1::uuid[]) AND estado = 'aprovada'`, ids); n != 0 || baixas() != 0 {
					t.Fatalf("nada aprovado nem baixado: %d aprovações, %d baixas", n, baixas())
				}
				// o caminho que a mensagem dá funciona: aprovadas as contas acima, o lote baixa inteiro
				for i, v := range caso.valores {
					if v != "100,00" {
						expect(t, aprov.do("POST", "/v1/aprovacoes/"+solicitar(t, c, "pagamento", ids[i])+"/aprovar", map[string]any{}), 200)
					}
				}
				expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/baixar-lote", map[string]any{"ids": ids}), 200)
				if n := baixas(); n != len(ids) {
					t.Fatalf("aprovadas as contas, o lote deveria baixar: %d", n)
				}
			})
		}
	}
}

// Com a alçada já tendo recusado uma conta do lote, o erro que não é do produto numa conta seguinte aparece (e vai para o log).
func TestAcessoQ14LoteErroInternoNaoSome(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Q14 Lote Erro")
	x := montarAlcada(t, c)
	definirAlcada(t, c, "pagamento", "500,00", true, nil)
	ids := []string{}
	for _, v := range []string{"1.000,00", "100,00"} {
		r := c.do("POST", "/v1/financeiro/contas-a-pagar", x.fin.pagar(map[string]any{"valor": v}))
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	ctx := context.Background()
	for _, q := range []string{
		`CREATE FUNCTION teste_q14_lote() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'quebra de teste'; END $$`,
		`CREATE TRIGGER teste_q14_lote BEFORE INSERT ON lancamento_baixas FOR EACH ROW EXECUTE FUNCTION teste_q14_lote()`,
	} {
		if _, err := h.db.Sys.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _, _ = h.db.Sys.Exec(ctx, `DROP FUNCTION IF EXISTS teste_q14_lote() CASCADE`) })
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/baixar-lote", map[string]any{"ids": ids}), 500)
}
