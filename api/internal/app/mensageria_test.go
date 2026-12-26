package app_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mensageria"
)

// V-04 (base da mensageria): canais, consentimento, fila com tentativas, limite, isolamento e a automação da situação.

type cenarioMsg struct {
	h      *harness
	c      *client
	tenant uuid.UUID
	ctx    context.Context
	fake   *mensageria.Fake
}

func montarMsg(t *testing.T, h *harness, nome string, limite int) cenarioMsg {
	t.Helper()
	c, email := h.empresa(nome)
	tenant := tenantDe(t, h, email)
	h.app.MensageriaFake.Reiniciar()
	in := map[string]any{"provedor": "fake", "ativo": true, "remetente": "5575900000000", "credenciais": map[string]string{"token": "segredo-do-bot-123"}}
	if limite > 0 {
		in["limite_por_minuto"] = limite
	}
	expect(t, c.do("PUT", "/v1/canais-mensagem/whatsapp", in), 200)
	return cenarioMsg{h: h, c: c, tenant: tenant, ctx: authctx.With(context.Background(), authctx.Principal{TenantID: tenant, Nome: "Teste"}), fake: h.app.MensageriaFake}
}

func (x cenarioMsg) consentir(t *testing.T, contato, situacao string) {
	t.Helper()
	expect(t, x.c.do("POST", "/v1/canais-mensagem/consentimentos", map[string]any{"canal": "whatsapp", "contato": contato, "situacao": situacao, "origem": "manual"}), 201)
}

func (x cenarioMsg) enfileirar(t *testing.T, chave, destino string) mensageria.MensagemFila {
	t.Helper()
	m, err := x.h.app.Mensageria.Enfileirar(x.ctx, mensageria.Entrada{Canal: "whatsapp", Destino: destino, Texto: "Olá, seu pedido saiu.", Chave: chave, Origem: "teste"})
	if err != nil {
		t.Fatalf("enfileirar: %v", err)
	}
	return m
}

func (x cenarioMsg) rodar(t *testing.T) int {
	t.Helper()
	n, err := x.h.app.Mensageria.Rodada(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

type linhaMsg struct {
	estado, erro string
	tentativas   int
	proxima      time.Time
}

func (x cenarioMsg) linha(t *testing.T, id uuid.UUID) linhaMsg {
	t.Helper()
	var l linhaMsg
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT estado, erro, tentativas, proxima_em FROM msg_outbox WHERE id = $1`, id).Scan(&l.estado, &l.erro, &l.tentativas, &l.proxima); err != nil {
		t.Fatal(err)
	}
	return l
}

func (x cenarioMsg) vencer(t *testing.T, id uuid.UUID) {
	t.Helper()
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE msg_outbox SET proxima_em = now() - interval '1 second' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
}

func TestMensageriaCanais(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Msg Canais")
	var canais []map[string]any
	c.do("GET", "/v1/canais-mensagem", nil).JSON(&canais)
	if len(canais) != 2 || canais[0]["ativo"] != false || canais[0]["id"] != nil {
		t.Fatalf("sem configuração: os dois tipos aparecem desligados: %v", canais)
	}
	// provedor real ainda não existe: não liga
	r := c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "whatsmeow", "ativo": true})
	if r.Status != 409 {
		t.Fatalf("whatsmeow não liga: %d %s", r.Status, r.Body)
	}
	expect(t, c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "telegram_bot"}), 422) // não atende o canal
	// pode ficar configurado (desligado) enquanto o adaptador não existe
	expect(t, c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "whatsmeow", "ativo": false}), 200)
	r = c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "credenciais": map[string]string{"token": "segredo-do-bot-123"}})
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "segredo-do-bot-123") || r.M()["tem_credenciais"] != true {
		t.Fatalf("credencial voltou pela API ou não foi guardada: %s", r.Body)
	}
	// regravar sem credenciais mantém as que existem; o banco guarda cifrado
	expect(t, c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "limite_por_minuto": 5}), 200)
	var cif []byte
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT credenciais_cifradas FROM msg_canais WHERE tenant_id = $1 AND tipo = 'whatsapp'`, tenantDe(t, h, email)).Scan(&cif); err != nil || len(cif) == 0 || strings.Contains(string(cif), "segredo-do-bot") {
		t.Fatalf("credenciais: %v %q", err, cif)
	}
	// MCP: a chave lê a fila (só leitura, destino mascarado)
	r = c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Leitura", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, r, 201)
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE entidade = 'canal_mensagem'`); n != 3 {
		t.Fatalf("auditoria dos canais: %d", n)
	}
	s, err := mcpSession(t, h, r.M()["chave"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_fila_mensagens", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"items":[]`) {
		t.Fatalf("listar_fila_mensagens: %v %+v", err, res.Content[0])
	}
}

func TestMensageriaConsentimentoBloqueiaEnvio(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Msg Consent", 0)
	m := x.enfileirar(t, "k-consent-1", "(75) 99999-1234")
	if m.Estado != "bloqueada" || !strings.Contains(m.Erro, "consentimento") || strings.Contains(m.Destino, "99999") {
		t.Fatalf("sem consentimento: %+v", m)
	}
	if x.rodar(t) != 0 || len(x.fake.Enviadas()) != 0 {
		t.Fatal("mensagem bloqueada saiu")
	}
	// consentir e reenviar pela API
	x.consentir(t, "75 99999-1234", "concedido")
	expect(t, x.c.do("POST", "/v1/canais-mensagem/fila/"+m.ID.String()+"/reenviar", nil), 200)
	if x.rodar(t) != 1 {
		t.Fatal("deveria enviar")
	}
	env := x.fake.Enviadas()
	if len(env) != 1 || env[0].Mensagem.Destino != "5575999991234" || env[0].Conta.Credenciais["token"] != "segredo-do-bot-123" || env[0].Conta.Remetente != "5575900000000" {
		t.Fatalf("enviado: %+v", env)
	}
	if l := x.linha(t, m.ID); l.estado != "enviada" || l.tentativas != 1 {
		t.Fatalf("linha: %+v", l)
	}
	// idempotência: mesma chave não duplica
	d := x.enfileirar(t, "k-consent-1", "75999991234")
	if !d.Duplicada || d.ID != m.ID || contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1`, x.tenant) != 1 {
		t.Fatalf("idempotência: %+v", d)
	}
	// equipe não exige consentimento
	if _, err := h.app.Mensageria.Enfileirar(x.ctx, mensageria.Entrada{Canal: "whatsapp", Finalidade: "equipe", Destino: "75988887777", Texto: "Aviso interno", Chave: "k-equipe"}); err != nil {
		t.Fatal(err)
	}
	if x.rodar(t) != 1 || len(x.fake.Enviadas()) != 2 {
		t.Fatal("mensagem da equipe deveria sair sem consentimento")
	}
	// sem canal ligado, nada é enfileirado
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": false}), 200)
	if _, err := h.app.Mensageria.Enfileirar(x.ctx, mensageria.Entrada{Canal: "whatsapp", Destino: "75999991234", Texto: "x", Chave: "k-off"}); err == nil {
		t.Fatal("canal desligado não deveria enfileirar")
	}
	if ativo, _ := h.app.Mensageria.CanalAtivo(x.ctx, "telegram"); ativo {
		t.Fatal("telegram nunca foi configurado")
	}
}

func TestMensageriaOptOut(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Msg OptOut", 0)
	x.consentir(t, "75999990001", "concedido")
	m := x.enfileirar(t, "k-opt-1", "75999990001")
	if m.Estado != "pendente" {
		t.Fatalf("com consentimento: %+v", m)
	}
	// o contato responde SAIR antes de a fila andar: revoga e a mensagem fica bloqueada no envio
	if ok, err := h.app.Mensageria.RegistrarRespostaEntrante(x.ctx, "whatsapp", "+55 75 99999-0001", " Sair! "); err != nil || !ok {
		t.Fatalf("opt-out: %v %v", ok, err)
	}
	if ok, _ := h.app.Mensageria.RegistrarRespostaEntrante(x.ctx, "whatsapp", "75999990001", "obrigado"); ok {
		t.Fatal("texto comum não revoga")
	}
	x.rodar(t)
	if l := x.linha(t, m.ID); l.estado != "bloqueada" || len(x.fake.Enviadas()) != 0 {
		t.Fatalf("depois do opt-out: %+v", l)
	}
	if m2 := x.enfileirar(t, "k-opt-2", "75999990001"); m2.Estado != "bloqueada" {
		t.Fatalf("novo envio depois do opt-out: %+v", m2)
	}
	var hist []map[string]any
	x.c.do("GET", "/v1/canais-mensagem/consentimentos?canal=whatsapp&contato=75999990001", nil).JSON(&hist)
	if len(hist) != 2 || hist[0]["situacao"] != "revogado" || hist[0]["origem"] != "resposta_do_contato" || hist[1]["situacao"] != "concedido" || hist[1]["registrado_por"] == "" {
		t.Fatalf("histórico (quem, quando, canal, origem): %v", hist)
	}
	// o histórico só acrescenta: nem a aplicação altera ou apaga
	txEmpresa(t, h, x.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE msg_consentimentos SET situacao = 'concedido'`); err == nil {
			return errors.New("a aplicação conseguiu alterar o histórico de consentimento")
		}
		return nil
	})
}

func TestMensageriaTentativasEFilaDosMortos(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Msg Retry", 0)
	x.consentir(t, "75999990002", "concedido")
	m := x.enfileirar(t, "k-retry", "75999990002")

	x.fake.FalharProximas(2)
	x.rodar(t)
	l1 := x.linha(t, m.ID)
	if l1.estado != "pendente" || l1.tentativas != 1 || l1.erro == "" || time.Until(l1.proxima) < 20*time.Second {
		t.Fatalf("1ª falha: %+v", l1)
	}
	if x.rodar(t) != 0 {
		t.Fatal("antes do prazo não tenta de novo")
	}
	x.vencer(t, m.ID)
	x.rodar(t)
	l2 := x.linha(t, m.ID)
	if l2.estado != "pendente" || l2.tentativas != 2 || time.Until(l2.proxima) < 50*time.Second {
		t.Fatalf("2ª falha deveria esperar mais (backoff): %+v", l2)
	}
	x.vencer(t, m.ID)
	x.rodar(t)
	if l := x.linha(t, m.ID); l.estado != "enviada" || l.tentativas != 3 || l.erro != "" {
		t.Fatalf("3ª tentativa: %+v", l)
	}

	// caixa dos mortos por excesso de tentativas
	m2 := x.enfileirar(t, "k-morta", "75999990002")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_outbox SET max_tentativas = 2 WHERE id = $1`, m2.ID); err != nil {
		t.Fatal(err)
	}
	x.fake.FalharSempre(errors.New("provedor fora do ar"))
	x.rodar(t)
	x.vencer(t, m2.ID)
	x.rodar(t)
	if l := x.linha(t, m2.ID); l.estado != "morta" || l.tentativas != 2 {
		t.Fatalf("caixa dos mortos: %+v", l)
	}
	if contar(t, h, `SELECT count(*) FROM audit_log WHERE entidade = 'mensagem' AND acao = 'morta' AND entidade_id = $1`, m2.ID) != 1 {
		t.Fatal("a morte da mensagem não foi auditada")
	}
	if contar(t, h, `SELECT count(*) FROM msg_outbox WHERE id = $1 AND pode_ter_enviado`, m2.ID) != 1 {
		t.Fatal("falha depois da chamada ao provedor precisa marcar pode_ter_enviado (o console não reprocessa)")
	}
	// erro definitivo: morre na primeira
	m3 := x.enfileirar(t, "k-permanente", "75999990002")
	x.fake.FalharSempre(mensageria.Permanente(mensageria.Falha("numero_sem_whatsapp", "número sem WhatsApp", errors.New("detalhe 5575999990002 do provedor"))))
	x.rodar(t)
	if l := x.linha(t, m3.ID); l.estado != "morta" || l.tentativas != 1 || l.erro != "numero_sem_whatsapp: número sem WhatsApp" {
		t.Fatalf("erro definitivo: %+v", l)
	}
	// reenviar da caixa dos mortos
	x.fake.FalharSempre(nil)
	expect(t, x.c.do("POST", "/v1/canais-mensagem/fila/"+m3.ID.String()+"/reenviar", nil), 200)
	x.rodar(t)
	if l := x.linha(t, m3.ID); l.estado != "enviada" || l.tentativas != 1 {
		t.Fatalf("reenvio: %+v", l)
	}
	expect(t, x.c.do("POST", "/v1/canais-mensagem/fila/"+m3.ID.String()+"/reenviar", nil), 409) // enviada não volta

	// a lista mostra o resumo por estado e filtra
	var pg struct {
		Items  []map[string]any `json:"items"`
		Total  int              `json:"total"`
		Resumo map[string]int   `json:"resumo"`
	}
	x.c.do("GET", "/v1/canais-mensagem/fila?estado=morta", nil).JSON(&pg)
	if pg.Total != 1 || pg.Resumo["enviada"] != 2 || pg.Resumo["morta"] != 1 || strings.Contains(string(x.c.do("GET", "/v1/canais-mensagem/fila", nil).Body), "Olá, seu pedido") {
		t.Fatalf("lista: %+v", pg)
	}
}

func TestMensageriaStatusDoProvedor(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Msg Status", 0)
	x.consentir(t, "75999990003", "concedido")
	m := x.enfileirar(t, "k-status", "75999990003")
	x.rodar(t)
	id := x.fake.Enviadas()[0].IDExterno
	svc := h.app.Mensageria
	for _, st := range []mensageria.Status{mensageria.StatusEntregue, mensageria.StatusLida, mensageria.StatusEntregue} {
		if err := svc.RegistrarStatus(x.ctx, id, st); err != nil {
			t.Fatal(err)
		}
	}
	if l := x.linha(t, m.ID); l.estado != "lida" {
		t.Fatalf("o estado só avança: %+v", l)
	}
	if err := svc.RegistrarStatus(x.ctx, "nao-existe", mensageria.StatusLida); err == nil {
		t.Fatal("id externo desconhecido deveria falhar")
	}
}

func TestMensageriaLimitePorMinuto(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Msg Limite", 2)
	var ids []uuid.UUID
	for i := 0; i < 3; i++ {
		m, err := h.app.Mensageria.Enfileirar(x.ctx, mensageria.Entrada{Canal: "whatsapp", Finalidade: "equipe", Destino: fmt.Sprintf("7598888000%d", i), Texto: "aviso", Chave: fmt.Sprintf("k-lim-%d", i)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}
	x.rodar(t)
	if n := len(x.fake.Enviadas()); n != 2 {
		t.Fatalf("o limite de 2 por minuto deixou passar %d", n)
	}
	l := x.linha(t, ids[2])
	if l.estado != "pendente" || l.tentativas != 0 || time.Until(l.proxima) < 5*time.Second {
		t.Fatalf("a terceira espera sem gastar tentativa: %+v", l)
	}
}

func TestIsolamentoMensageria(t *testing.T) {
	h := setup(t)
	a := montarMsg(t, h, "Msg Iso A", 0)
	b, emailB := h.empresa("Msg Iso B")
	tB := tenantDe(t, h, emailB)
	a.consentir(t, "75999990004", "concedido")
	m := a.enfileirar(t, "k-iso", "75999990004")
	a.rodar(t)

	for _, tabela := range []string{"msg_canais", "msg_consentimentos", "msg_outbox"} {
		txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("a empresa B enxerga %d linha(s) de %s da empresa A", n, tabela)
			}
			return nil
		})
	}
	// B não grava com o tenant da A, nem aponta para o canal da A (FK composta)
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO msg_consentimentos (id, tenant_id, canal_tipo, contato, situacao, origem) VALUES (gen_random_uuid(), $1, 'whatsapp', '5575900', 'concedido', 'manual')`, a.tenant); err == nil {
			return errors.New("B gravou consentimento com o tenant da A")
		}
		return nil
	})
	txEmpresa(t, h, a.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO msg_outbox (id, tenant_id, canal_id, canal_tipo, tipo_mensagem, destino, chave_idempotencia)
			SELECT gen_random_uuid(), $1, gen_random_uuid(), 'whatsapp', 'texto', '5575', 'x'`, a.tenant); err == nil {
			return errors.New("a fila aceitou canal inexistente")
		}
		return nil
	})
	var pg struct{ Total int }
	b.do("GET", "/v1/canais-mensagem/fila", nil).JSON(&pg)
	if pg.Total != 0 {
		t.Fatalf("B vê a fila da A: %+v", pg)
	}
	expect(t, b.do("POST", "/v1/canais-mensagem/fila/"+m.ID.String()+"/reenviar", nil), 404)
	var hist []any
	b.do("GET", "/v1/canais-mensagem/consentimentos?canal=whatsapp&contato=75999990004", nil).JSON(&hist)
	if len(hist) != 0 {
		t.Fatalf("B vê o consentimento da A: %v", hist)
	}
	// B configura o próprio canal sem afetar o da A
	expect(t, b.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": false}), 200)
	var canais []map[string]any
	a.c.do("GET", "/v1/canais-mensagem", nil).JSON(&canais)
	if canais[0]["ativo"] != true {
		t.Fatalf("o canal da A mudou: %v", canais)
	}
}

// A automação «Envio de mensagem» da situação também enfileira o WhatsApp, só com a chave ligada, o canal ligado e
// (para sair) o consentimento do cliente.
func TestMensageriaAutomacaoDaSituacao(t *testing.T) {
	rodarSituacao := func(t *testing.T, h *harness, c *client, x cenarioVenda, tenant uuid.UUID, nome string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET telefone = '(75) 99999-0005' WHERE id = $1`, x.cliente); err != nil {
			t.Fatal(err)
		}
		ligarMensagemSituacao(t, c, x.sitVen["Em andamento"])
		r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-12", "situacao_id": x.sitVen["Em aberto"], "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
		expect(t, r, 201)
		expect(t, c.do("PUT", "/v1/vendas/"+r.M()["id"].(string)+"/situacao", map[string]any{"situacao_id": x.sitVen["Em andamento"]}), 200)
	}
	fila := func(h *harness, tenant uuid.UUID) int {
		return contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND origem = 'situacao'`, tenant)
	}

	t.Run("chave desligada (padrão): não enfileira", func(t *testing.T) {
		h := setup(t)
		x := montarMsg(t, h, "Msg Auto Off", 0)
		cen := montarVendas(t, x.c)
		x.consentir(t, "75999990005", "concedido")
		rodarSituacao(t, h, x.c, cen, x.tenant, "off")
		if n := fila(h, x.tenant); n != 0 {
			t.Fatalf("com a chave desligada enfileirou %d", n)
		}
	})

	t.Run("chave ligada", func(t *testing.T) {
		h := setupCfg(t, func(c *config.Config) { c.MensageriaSituacao = true })
		// sem canal configurado: nada
		c0, e0 := h.empresa("Msg Auto Sem Canal")
		cen0 := montarVendas(t, c0)
		rodarSituacao(t, h, c0, cen0, tenantDe(t, h, e0), "sem canal")
		if n := fila(h, tenantDe(t, h, e0)); n != 0 {
			t.Fatalf("sem canal ligado enfileirou %d", n)
		}
		// com canal e sem consentimento: fica bloqueada e visível
		x := montarMsg(t, h, "Msg Auto On", 0)
		cen := montarVendas(t, x.c)
		rodarSituacao(t, h, x.c, cen, x.tenant, "on")
		if contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND origem = 'situacao' AND estado = 'bloqueada'`, x.tenant) != 1 {
			t.Fatal("sem consentimento a mensagem deveria ficar bloqueada")
		}
		x.rodar(t)
		if len(x.fake.Enviadas()) != 0 {
			t.Fatal("saiu sem consentimento")
		}
		// com consentimento: outra mudança de situação envia o texto do WhatsApp
		x.consentir(t, "75999990005", "concedido")
		r := x.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cen.cliente, "data": "2026-11-13", "situacao_id": cen.sitVen["Em aberto"], "itens": []map[string]any{{"item_id": cen.arroz, "quantidade": "1"}}})
		expect(t, r, 201)
		expect(t, x.c.do("PUT", "/v1/vendas/"+r.M()["id"].(string)+"/situacao", map[string]any{"situacao_id": cen.sitVen["Em andamento"]}), 200)
		x.rodar(t)
		env := x.fake.Enviadas()
		if len(env) != 1 || !strings.Contains(env[0].Mensagem.Texto, "Mercado Serra") || env[0].Mensagem.Destino != "5575999990005" {
			t.Fatalf("mensagem da situação: %+v", env)
		}
	})
}

// ENT-07b: o WhatsApp da situação vai para o celular quando há; o telefone fixo só vale na falta dele.
func TestMensageriaSituacaoPreferesCelular(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.MensageriaSituacao = true })
	x := montarMsg(t, h, "Msg Situacao Celular", 0)
	cen := montarVendas(t, x.c)
	for i, c := range []struct{ cel, tel, want string }{
		{"(75) 99999-0007", "(75) 3333-0007", "5575999990007"},
		{"", "(75) 99999-0008", "5575999990008"},
	} {
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET celular = $2, telefone = $3 WHERE id = $1`, cen.cliente, c.cel, c.tel); err != nil {
			t.Fatal(err)
		}
		ligarMensagemSituacao(t, x.c, cen.sitVen["Em andamento"])
		r := x.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cen.cliente, "data": "2026-11-12", "situacao_id": cen.sitVen["Em aberto"], "itens": []map[string]any{{"item_id": cen.arroz, "quantidade": "1"}}})
		expect(t, r, 201)
		expect(t, x.c.do("PUT", "/v1/vendas/"+r.M()["id"].(string)+"/situacao", map[string]any{"situacao_id": cen.sitVen["Em andamento"]}), 200)
		var got string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT destino FROM msg_outbox WHERE tenant_id = $1 AND origem = 'situacao' AND origem_id::text = $2`, x.tenant, r.M()["id"].(string)).Scan(&got); err != nil {
			t.Fatalf("caso %d: %v", i, err)
		}
		if got != c.want {
			t.Fatalf("caso %d: destino %s, esperado %s", i, got, c.want)
		}
	}
}

// ENT-07c: o envio manual por WhatsApp usa a mesma regra do automático (celular, senão telefone); «para» manda no destino.
func TestVendasEnvioManualWhatsAppPrefereCelular(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Envio Manual Celular", 0)
	cen := montarVendas(t, x.c)
	for i, c := range []struct{ cel, tel, para, want string }{
		{"(75) 99999-0017", "(75) 3333-0017", "", "(75) 99999-0017"},
		{"(75) 99999-0017", "(75) 3333-0017", "(75) 98888-0000", "(75) 98888-0000"},
		{"", "(75) 3333-0018", "", "(75) 3333-0018"},
	} {
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET celular = $2, telefone = $3 WHERE id = $1`, cen.cliente, c.cel, c.tel); err != nil {
			t.Fatal(err)
		}
		r := x.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cen.cliente, "data": "2026-11-12", "situacao_id": cen.sitVen["Em aberto"], "itens": []map[string]any{{"item_id": cen.arroz, "quantidade": "1"}}})
		expect(t, r, 201)
		id := r.M()["id"].(string)
		corpo := map[string]any{"ids": []string{id}, "canal": "whatsapp"}
		if c.para != "" {
			corpo["para"] = c.para
		}
		expect(t, x.c.do("POST", "/v1/vendas/enviar", corpo), 200)
		var got string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT destino FROM pedido_envios WHERE tenant_id = $1 AND pedido_id::text = $2 AND canal = 'whatsapp'`, x.tenant, id).Scan(&got); err != nil {
			t.Fatalf("caso %d: %v", i, err)
		}
		if got != c.want {
			t.Fatalf("caso %d: destino %q, esperado %q", i, got, c.want)
		}
	}
}

// Revisão V-04: o papel entre empresas não lê o conteúdo; o erro gravado é sanitizado; a reserva tem dono; o limite aguenta
// rodadas concorrentes; e a tentativa que caiu depois de chamar o provedor chega ao adaptador marcada como possível duplicata.
func TestMensageriaRevisao(t *testing.T) {
	h := setup(t)
	ctx := context.Background()

	t.Run("nitrous_sys só lê colunas de controle", func(t *testing.T) {
		x := montarMsg(t, h, "Msg Rev Sys", 0)
		x.enfileirar(t, "k-sys", "75999990010")
		for _, col := range []string{"texto", "destino", "erro", "arquivo_ref", "id_externo"} {
			var v any
			if err := h.api.Sys.QueryRow(ctx, `SELECT `+col+` FROM msg_outbox LIMIT 1`).Scan(&v); err == nil || !strings.Contains(err.Error(), "permission denied") {
				t.Fatalf("nitrous_sys leu %s: %v", col, err)
			}
		}
		var n int
		if err := h.api.Sys.QueryRow(ctx, `SELECT count(*) FROM msg_outbox WHERE estado = 'bloqueada'`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("a reserva precisa continuar funcionando: %v %d", err, n)
		}
	})

	t.Run("erro sanitizado", func(t *testing.T) {
		x := montarMsg(t, h, "Msg Rev Erro", 0)
		x.consentir(t, "75999990011", "concedido")
		m := x.enfileirar(t, "k-erro", "75999990011")
		x.fake.FalharSempre(errors.New("HTTP 500 para 5575999990011 token abcdefghijklmnopqrstuvwxyz0123456789"))
		x.rodar(t)
		l := x.linha(t, m.ID)
		if l.erro != "falha_no_envio: o provedor não confirmou o envio" {
			t.Fatalf("erro gravado: %q", l.erro)
		}
	})

	t.Run("reserva perdida durante o envio não vira enviada", func(t *testing.T) {
		x := montarMsg(t, h, "Msg Rev Reserva", 0)
		x.consentir(t, "75999990012", "concedido")
		m := x.enfileirar(t, "k-reserva", "75999990012")
		x.fake.Gancho = func() { // outra rodada assumiu a mensagem
			if _, err := h.db.Sys.Exec(ctx, `UPDATE msg_outbox SET reserva_token = gen_random_uuid() WHERE id = $1`, m.ID); err != nil {
				t.Error(err)
			}
		}
		defer func() { x.fake.Gancho = nil }()
		x.rodar(t)
		if l := x.linha(t, m.ID); l.estado != "em_andamento" {
			t.Fatalf("quem perdeu a reserva gravou o resultado: %+v", l)
		}
	})

	t.Run("queda depois de chamar o provedor", func(t *testing.T) {
		x := montarMsg(t, h, "Msg Rev Queda", 0)
		x.consentir(t, "75999990013", "concedido")
		m := x.enfileirar(t, "k-queda", "75999990013")
		// o processo caiu com a marca «enviando» gravada e a reserva vencida
		if _, err := h.db.Sys.Exec(ctx, `UPDATE msg_outbox SET estado = 'em_andamento', tentativas = 1, enviando_desde = now() - interval '5 minutes',
			reservado_ate = now() - interval '1 minute', reserva_token = gen_random_uuid() WHERE id = $1`, m.ID); err != nil {
			t.Fatal(err)
		}
		x.rodar(t)
		env := x.fake.Enviadas()
		if len(env) != 1 || !env[0].Mensagem.PossivelDuplicata || env[0].Mensagem.Chave != "k-queda" {
			t.Fatalf("o adaptador precisa receber a chave e o aviso de possível duplicata: %+v", env)
		}
		// uma primeira tentativa normal não leva o aviso
		m2 := x.enfileirar(t, "k-normal", "75999990013")
		x.rodar(t)
		if env := x.fake.Enviadas(); len(env) != 2 || env[1].Mensagem.PossivelDuplicata {
			t.Fatalf("primeira tentativa marcada como duplicata: %+v", env)
		}
		_ = m2
	})

	t.Run("limite com rodadas concorrentes", func(t *testing.T) {
		x := montarMsg(t, h, "Msg Rev Limite", 3)
		for i := 0; i < 10; i++ {
			if _, err := h.app.Mensageria.Enfileirar(x.ctx, mensageria.Entrada{Canal: "whatsapp", Finalidade: "equipe", Destino: fmt.Sprintf("7597777000%d", i), Texto: "aviso", Chave: fmt.Sprintf("k-conc-%d", i)}); err != nil {
				t.Fatal(err)
			}
		}
		antes := mensageria.Lote
		mensageria.Lote = 2
		defer func() { mensageria.Lote = antes }()
		var wg sync.WaitGroup
		for i := 0; i < 5; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := h.app.Mensageria.Rodada(ctx); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		if n := len(x.fake.Enviadas()); n != 3 {
			t.Fatalf("o limite de 3 por minuto deixou passar %d com rodadas concorrentes", n)
		}
		if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND estado = 'pendente' AND tentativas = 0`, x.tenant); n != 7 {
			t.Fatalf("as outras 7 deveriam esperar sem gastar tentativa: %d", n)
		}
	})
}
