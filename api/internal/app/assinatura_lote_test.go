package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail/mailtest"
)

// novoOrcamentoAss cria um orçamento do cliente na situação (vazio = «Em aberto») e devolve id e token.
func novoOrcamentoAss(t *testing.T, c *client, x cenarioVenda, cliente, situacao string) (string, string) {
	t.Helper()
	body := map[string]any{"cliente_id": cliente, "data": "2026-11-09", "observacoes": "Entrega em 5 dias úteis", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}}
	if situacao != "" {
		body["situacao_id"] = situacao
	}
	r := c.do("POST", "/v1/orcamentos", body)
	expect(t, r, 201)
	return r.M()["id"].(string), r.M()["token"].(string)
}

type loteAssinaturas struct {
	Enviados  int
	Falhas    []string
	Ignorados []struct {
		ID     string
		Motivo string
	}
	SemEmail bool `json:"sem_email"`
}

func enviarAssinaturas(t *testing.T, c *client, etapa string, ids ...string) loteAssinaturas {
	t.Helper()
	r := c.do("POST", "/v1/"+etapa+"s/enviar-assinatura", map[string]any{"ids": ids})
	expect(t, r, 200)
	var out loteAssinaturas
	r.JSON(&out)
	return out
}

func (l loteAssinaturas) motivo(id string) string {
	for _, i := range l.Ignorados {
		if i.ID == id {
			return i.Motivo
		}
	}
	return ""
}

// aceitarPeloLink assina o orçamento como o cliente, pelo link público.
func aceitarPeloLink(t *testing.T, h *harness, tok string) {
	t.Helper()
	pub := "/v1/publico/pedidos/" + tok
	r := h.anon().do("GET", pub, nil)
	expect(t, r, 200)
	expect(t, aceite(h, pub+"/assinar", map[string]any{"nome": "Maria da Silva", "concordo": true, "hash": assinaturaDe(r)["hash_atual"]}), 200)
}

// voltaDias leva os envios para assinatura alguns dias para trás (a regra do reenvio e do lembrete é por dia).
func voltaDias(t *testing.T, h *harness, dias int) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE assinatura_envios SET dia = dia - $1::int, enviado_em = enviado_em - make_interval(days => $1)`, dias); err != nil {
		t.Fatal(err)
	}
}

func TestEnviarAssinaturasLote(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Assinaturas Lote")
	x := montarVendas(t, c)
	idA, tokA := novoOrcamentoAss(t, c, x, x.cliente, "")
	idB, tokB := novoOrcamentoAss(t, c, x, x.cliente, "")
	idC, _ := novoOrcamentoAss(t, c, x, x.cliente, x.sitOrc["Concretizado"]) // a situação não exige assinatura
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+x.sitOrc["Em aberto"])

	// o filtro e o selo da lista: só os que esperam o aceite
	var lista struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/orcamentos?aguardando_assinatura=true", nil).JSON(&lista)
	if lista.Total != 2 {
		t.Fatalf("filtro aguardando assinatura: %+v", lista)
	}
	c.do("GET", "/v1/orcamentos", nil).JSON(&lista)
	selos := map[string]bool{}
	for _, it := range lista.Items {
		selos[it["id"].(string)] = it["assinatura_pendente"].(bool)
	}
	if lista.Total != 3 || !selos[idA] || !selos[idB] || selos[idC] {
		t.Fatalf("selo da lista: %v", selos)
	}

	// só pendentes recebem; o que não exige é listado com o motivo, sem enviar
	antes := len(emailsDoCliente(h, "compras@serra.nitrous.test"))
	r := enviarAssinaturas(t, c, "orcamento", idA, idB, idC, idA)
	if r.Enviados != 2 || len(r.Ignorados) != 1 || !strings.Contains(r.motivo(idC), "não exige assinatura") {
		t.Fatalf("lote: %+v", r)
	}
	msgs := emailsDoCliente(h, "compras@serra.nitrous.test")
	if len(msgs) != antes+2 || !strings.Contains(msgs[antes].Corpo, "/p/"+tokA) && !strings.Contains(msgs[antes].Corpo, "/p/"+tokB) {
		t.Fatalf("e-mails: %+v", msgs)
	}
	var envs []map[string]any
	c.do("GET", "/v1/orcamentos/"+idA+"/envios", nil).JSON(&envs)
	if len(envs) != 1 || envs[0]["status"] != "enviado" {
		t.Fatalf("histórico de envios: %v", envs)
	}
	var evs []map[string]any
	c.do("GET", "/v1/orcamentos/"+idA+"/eventos", nil).JSON(&evs)
	if n := len(evs); n == 0 || evs[0]["acao"] != "assinatura_enviada" {
		t.Fatalf("auditoria: %v", evs)
	}

	// reenvio no mesmo dia: nada sai, com o motivo
	r = enviarAssinaturas(t, c, "orcamento", idA, idB, idC)
	if r.Enviados != 0 || len(r.Ignorados) != 3 || !strings.Contains(r.motivo(idA), "já foi enviado hoje") {
		t.Fatalf("reenvio no mesmo dia: %+v", r)
	}
	if n := len(emailsDoCliente(h, "compras@serra.nitrous.test")); n != antes+2 {
		t.Fatalf("o reenvio do dia mandou e-mail: %d", n)
	}

	// no dia seguinte: o assinado fica de fora, o alterado depois do aceite recebe de novo
	aceitarPeloLink(t, h, tokA)
	aceitarPeloLink(t, h, tokB)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET observacoes = 'Mudou depois do aceite' WHERE id = $1`, idB); err != nil {
		t.Fatal(err)
	}
	r2 := c.do("GET", "/v1/orcamentos/"+idB, nil)
	if assinaturaDe(r2)["estado"] != "alterado" {
		t.Fatalf("estado do B: %v", assinaturaDe(r2))
	}
	voltaDias(t, h, 1)
	r = enviarAssinaturas(t, c, "orcamento", idA, idB)
	if r.Enviados != 1 || len(r.Ignorados) != 1 || !strings.Contains(r.motivo(idA), "Já assinado") {
		t.Fatalf("segundo dia: %+v", r)
	}
	c.do("GET", "/v1/orcamentos/"+idB+"/envios", nil).JSON(&envs)
	if len(envs) != 2 {
		t.Fatalf("reenvio registrado no histórico: %v", envs)
	}
	c.do("GET", "/v1/orcamentos?aguardando_assinatura=true", nil).JSON(&lista)
	if lista.Total != 0 {
		t.Fatalf("depois do aceite nada aguarda: %+v", lista)
	}

	// documento de outra empresa ou inexistente não quebra o lote
	r = enviarAssinaturas(t, c, "orcamento", uuid.NewString())
	if r.Enviados != 0 || len(r.Ignorados) != 1 || r.Ignorados[0].Motivo != "Documento não encontrado." {
		t.Fatalf("id desconhecido: %+v", r)
	}

	// permissão: quem só vê não gera e-Assinaturas
	leitor, _ := usuarioNoGrupo(t, h, c, "Leitor Assinatura", []string{"vendas.orcamentos.ver"})
	expect(t, leitor.do("POST", "/v1/orcamentos/enviar-assinatura", map[string]any{"ids": []string{idA}}), 403)
	// documento de outra loja a que a pessoa não tem acesso: vai para os ignorados e o lote segue
	var filial map[string]any
	r3 := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Assinaturas"})
	expect(t, r3, 201)
	r3.JSON(&filial)
	grupo := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Editor Filial", "permissoes": []string{"vendas.orcamentos.ver", "vendas.orcamentos.editar"}})
	expect(t, grupo, 201)
	emailF := "editorfilial-" + uuid.NewString() + "@nitrous.test"
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Editor Filial", "email": emailF, "lojas": []string{filial["id"].(string)},
		"horario": map[string]any{"entrada": "00:00", "inicio_almoco": "12:00", "fim_almoco": "12:00", "saida": "23:59", "dias": []int{0, 1, 2, 3, 4, 5, 6}},
		"acesso":  map[string]any{"permitir": true, "grupo_id": grupo.M()["id"], "senha": "senha-do-grupo-123"}}), 201)
	editor := login(t, h, emailF, "senha-do-grupo-123")
	var lj struct {
		Enviados  int
		Ignorados []struct{ ID, Motivo string }
	}
	rr := editor.do("POST", "/v1/orcamentos/enviar-assinatura", map[string]any{"ids": []string{idA, idB}})
	expect(t, rr, 200)
	rr.JSON(&lj)
	if lj.Enviados != 0 || len(lj.Ignorados) != 2 || !strings.Contains(lj.Ignorados[0].Motivo, "Sem acesso à loja") {
		t.Fatalf("outra loja: %s", rr.Body)
	}
	// o lembrete: ver pede só leitura de auxiliares; gravar, edição
	expect(t, leitor.do("PUT", "/v1/vendas/assinaturas/lembrete", map[string]any{"ativo": true, "dias": 3, "maximo": 2}), 403)
}

func TestEnviarAssinaturasEtapaECancelado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Assinaturas Etapa")
	x := montarVendas(t, c)
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+x.sitOrc["Em aberto"])
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+x.sitOrc["Cancelado"])
	cancelado, _ := novoOrcamentoAss(t, c, x, x.cliente, x.sitOrc["Cancelado"])
	rv := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": diaRelogio(0), "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, rv, 201)
	venda := rv.M()["id"].(string)

	antes := len(emailsDoCliente(h, "compras@serra.nitrous.test"))
	r := enviarAssinaturas(t, c, "orcamento", cancelado, venda)
	if r.Enviados != 0 || len(r.Ignorados) != 2 || !strings.Contains(r.motivo(cancelado), "cancelado") || !strings.Contains(r.motivo(venda), "etapa") {
		t.Fatalf("cancelado e etapa errada: %+v", r)
	}
	if n := len(emailsDoCliente(h, "compras@serra.nitrous.test")); n != antes {
		t.Fatalf("nada podia ser enviado: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM assinatura_envios`); n != 0 {
		t.Fatalf("ignorado não reserva o dia: %d", n)
	}
}

func TestEnviarAssinaturasRespeitaSupressao(t *testing.T) {
	srv := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, func(cfg *config.Config) {
		cfg.Env = "dev"
		cfg.SMTPAddr = fmt.Sprintf("%s:%d", srv.Host, srv.Porta)
		cfg.SMTPFrom = "envio@nitrous.test"
		cfg.PublicURL = "https://api.nitrous.test"
		cfg.SMTPBrevoWebhookSecret = "segredo-webhook-de-teste"
	})
	h.app.IAM.ConfigurarConfirmacao(nil, "") // sem a confirmação do e-mail do admin: o teste mede só os envios das assinaturas
	c, _ := h.empresa("Assinaturas Supressao")
	x := montarVendas(t, c)
	email := "suprimido-" + uuid.NewString() + "@nitrous.test"
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Suprimido", "email": email})
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	id, _ := novoOrcamentoAss(t, c, x, cli, "")
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+x.sitOrc["Em aberto"])

	body := fmt.Sprintf(`{"event":"hard_bounce","email":%q}`, email)
	expect(t, requisicaoJSON(t, h, http.MethodPost, webhookBrevo, body, map[string]string{"Authorization": "Bearer segredo-webhook-de-teste"}), 204)
	antes := len(srv.Mensagens())
	lote := enviarAssinaturas(t, c, "orcamento", id)
	if lote.Enviados != 0 || len(lote.Falhas) != 1 || !strings.Contains(lote.Falhas[0], "o endereço não aceita e-mails da plataforma") || len(srv.Mensagens()) != antes {
		t.Fatalf("supressão: %+v", lote)
	}
	// a falha não conta como enviado: o botão continua valendo no mesmo dia e o histórico guarda o motivo
	if n := contar(t, h, `SELECT count(*) FROM assinatura_envios WHERE pedido_id = $1`, id); n != 0 {
		t.Fatalf("envio falho não pode manter a reserva do dia: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id = $1 AND acao = 'assinatura_enviada'`, id); n != 0 {
		t.Fatalf("envio falho não pode entrar na auditoria: %d", n)
	}
	// e pode ser tentado de novo no mesmo dia
	if again := enviarAssinaturas(t, c, "orcamento", id); len(again.Ignorados) != 0 || len(again.Falhas) != 1 {
		t.Fatalf("nova tentativa no mesmo dia: %+v", again)
	}
	var envs []map[string]any
	c.do("GET", "/v1/orcamentos/"+id+"/envios", nil).JSON(&envs)
	if len(envs) != 2 || envs[0]["status"] != "falhou" {
		t.Fatalf("histórico: %v", envs)
	}
}

func TestMCPEnviarPedidosParaAssinatura(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Assinaturas")
	x := montarVendas(t, c)
	id, _ := novoOrcamentoAss(t, c, x, x.cliente, "")
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+x.sitOrc["Em aberto"])
	regrasMCP(t, c, true, map[string]string{"vendas_compras": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente assinaturas")
	leitura, _ := novoAgente(t, h, c, "Agente leitura assinaturas", "mcp:read")

	args := map[string]any{"etapa": "orcamento", "ids": []string{id}, "justificativa_pedido": "Cliente pediu o link"}
	if res := leitura.chama("enviar_pedidos_para_assinatura", args); !res.IsError {
		t.Fatalf("mcp:read não envia: %s", textoMCP(res))
	}
	antes := len(emailsDoCliente(h, "compras@serra.nitrous.test"))
	pedido := pendenteDe(t, ag.chama("enviar_pedidos_para_assinatura", args))
	if n := len(emailsDoCliente(h, "compras@serra.nitrous.test")); n != antes {
		t.Fatalf("o pedido não pode enviar antes da aprovação: %d", n)
	}
	if res := ag.chama("enviar_pedidos_para_assinatura", map[string]any{"etapa": "compra", "ids": []string{id}}); !res.IsError {
		t.Fatalf("etapa inválida: %s", textoMCP(res))
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{}), 200)
	if n := len(emailsDoCliente(h, "compras@serra.nitrous.test")); n != antes+1 {
		t.Fatalf("a aprovação deveria enviar o link: %d", n)
	}
	var evs []map[string]any
	c.do("GET", "/v1/orcamentos/"+id+"/eventos", nil).JSON(&evs)
	if len(evs) == 0 || evs[0]["acao"] != "assinatura_enviada" {
		t.Fatalf("auditoria: %v", evs)
	}
}

func TestLembreteAssinatura(t *testing.T) {
	h := setup(t)
	preparaTempo(t, h)
	c, email := h.empresa("Lembrete Assinatura")
	tenant := tenantDe(t, h, email)
	x := montarVendas(t, c)
	idA, tokA := novoOrcamentoAss(t, c, x, x.cliente, "")
	idB, tokB := novoOrcamentoAss(t, c, x, x.cliente, "")
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+x.sitOrc["Em aberto"])
	enviarAssinaturas(t, c, "orcamento", idA, idB)
	aceitarPeloLink(t, h, tokB) // B assinou: não recebe lembrete
	_ = tokA

	// desligado por padrão
	var cfg map[string]any
	expect(t, c.do("GET", "/v1/vendas/assinaturas/lembrete", nil), 200)
	c.do("GET", "/v1/vendas/assinaturas/lembrete", nil).JSON(&cfg)
	if cfg["ativo"] != false || cfg["dias"].(float64) != 3 || cfg["maximo"].(float64) != 2 {
		t.Fatalf("padrão: %v", cfg)
	}
	expect(t, c.do("PUT", "/v1/vendas/assinaturas/lembrete", map[string]any{"ativo": true, "dias": 0, "maximo": 2}), 422)
	voltaDias(t, h, 4)
	if r := rodaTempo(t, h, time.Now()); r.Assinatura != 0 {
		t.Fatalf("desligado não publica: %+v", r)
	}

	// ligado: um lembrete para o A depois de 3 dias, nunca para o B (assinado)
	expect(t, c.do("PUT", "/v1/vendas/assinaturas/lembrete", map[string]any{"ativo": true, "dias": 3, "maximo": 2}), 200)
	novaRodada(t, h)
	antes := len(emailsDoCliente(h, "compras@serra.nitrous.test"))
	if r := rodaTempo(t, h, time.Now()); r.Assinatura != 1 {
		t.Fatalf("lembrete: %+v", r)
	}
	ev := eventosDe(t, h, tenant, eventos.AssinaturaLembrete)
	if len(ev) != 1 || ev[0].Agregado.String() != idA {
		t.Fatalf("eventos: %+v", ev)
	}
	rodadas(t, h, 3)
	if n := len(emailsDoCliente(h, "compras@serra.nitrous.test")); n != antes+1 {
		t.Fatalf("o lembrete deveria mandar um e-mail: %d", n)
	}
	var envs []map[string]any
	c.do("GET", "/v1/orcamentos/"+idA+"/envios", nil).JSON(&envs)
	if len(envs) != 2 {
		t.Fatalf("o lembrete entra no histórico de envios: %v", envs)
	}

	// o mesmo dia não repete (marca) e o próximo ainda não venceu (3 dias contados do lembrete)
	novaRodada(t, h)
	if r := rodaTempo(t, h, time.Now()); r.Assinatura != 0 {
		t.Fatalf("sem repetir: %+v", r)
	}
	// 4 dias depois, o segundo (e último) lembrete; depois disso, o máximo de 2 barra
	voltaDias(t, h, 4)
	novaRodada(t, h)
	if r := rodaTempo(t, h, time.Now()); r.Assinatura != 1 {
		t.Fatalf("segundo lembrete: %+v", r)
	}
	rodadas(t, h, 3)
	voltaDias(t, h, 4)
	novaRodada(t, h)
	if r := rodaTempo(t, h, time.Now()); r.Assinatura != 0 {
		t.Fatalf("passou do máximo: %+v", r)
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id = $1 AND acao = 'assinatura_enviada'`, idA); n != 3 {
		t.Fatalf("envios do A (1 + 2 lembretes): %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id = $1 AND acao = 'assinatura_enviada' AND dados->>'lembrete' = 'true'`, idA); n != 2 {
		t.Fatalf("lembretes do A: %d", n)
	}
}

func TestIsolamentoAssinaturaLembretes(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.empresa("Assinatura Lembrete Iso A")
	b, emailB := h.empresa("Assinatura Lembrete Iso B")
	tenantB := tenantDe(t, h, emailB)
	expect(t, a.do("PUT", "/v1/vendas/assinaturas/lembrete", map[string]any{"ativo": true, "dias": 7, "maximo": 3}), 200)

	// a B continua com o padrão desligado e não enxerga a linha da A
	var cfg map[string]any
	b.do("GET", "/v1/vendas/assinaturas/lembrete", nil).JSON(&cfg)
	if cfg["ativo"] != false || cfg["dias"].(float64) != 3 {
		t.Fatalf("B viu a configuração da A: %v", cfg)
	}
	// a A tem um envio de assinatura; a B não enxerga a linha e a FK composta barra o documento da A
	x := montarVendas(t, a)
	idA, _ := novoOrcamentoAss(t, a, x, x.cliente, "")
	ligarAssinatura(t, a, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+x.sitOrc["Em aberto"])
	if r := enviarAssinaturas(t, a, "orcamento", idA); r.Enviados != 1 {
		t.Fatalf("envio da A: %+v", r)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO assinatura_envios (tenant_id, pedido_id, dia) VALUES ($1, $2, current_date)`, tenantB, idA); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar o documento de outra empresa: %v", err)
	}
	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		for _, tabela := range []string{"assinatura_lembretes", "assinatura_envios"} {
			var outras int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
				return err
			}
			if outras != 0 {
				return fmt.Errorf("a empresa B enxerga %d linha(s) de %s da A", outras, tabela)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO assinatura_lembretes (tenant_id, ativo) VALUES ($1, true)`, uuid.New()); err == nil {
			return fmt.Errorf("B gravou lembrete em nome de outra empresa")
		}
		return nil
	})
	if n := contar(t, h, `SELECT count(*) FROM assinatura_lembretes`); n == 0 {
		t.Fatal("a linha da A sumiu")
	}
	_ = ctx
}
