package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/mail"
)

// CD-15, CD-16, CD-18 e CD-20: console do dono, fase 3 (operação). Mesma porta das fases 1 e 2: só o dono, com duas etapas; os demais recebem 404.

func setupOperacao(t *testing.T) *harness {
	t.Helper()
	h := setupNegocio(t)
	execSys(t, h, `TRUNCATE plataforma_recursos, plataforma_alertas, plataforma_lgpd_pedidos`)
	execSys(t, h, `DELETE FROM plataforma_config WHERE chave IN ('resumo_ultimo')`)
	execSys(t, h, `UPDATE plataforma_config SET valor = '{"ativo":false,"hora":8,"alertas":true}' WHERE chave = 'resumo'`)
	return h
}

func TestPlataformaOperacaoAcessoSoDoDono(t *testing.T) {
	h := setupOperacao(t)
	outro, _ := h.empresa("Empresa Comum Operacao")
	dono := cadastroComEmail(t, h, "Empresa do Dono", emailDono)
	id := "00000000-0000-0000-0000-000000000001"
	leituras := []string{"/v1/plataforma/filas", "/v1/plataforma/recursos", "/v1/plataforma/resumo", "/v1/plataforma/lgpd", "/v1/plataforma/lgpd/acessos"}
	escritas := []struct {
		metodo, rota string
		corpo        map[string]any
	}{
		{"POST", "/v1/plataforma/filas/reprocessar", map[string]any{"fila": "mensagens", "motivo": "tentando sem ser o dono da plataforma"}},
		{"PUT", "/v1/plataforma/recursos/novo-recurso", map[string]any{"nome": "Novo recurso", "estado": "todas", "motivo": "tentando sem ser o dono da plataforma"}},
		{"PUT", "/v1/plataforma/resumo", map[string]any{"config": map[string]any{"ativo": true, "hora": 8, "alertas": true}, "motivo": "tentando sem ser o dono da plataforma"}},
		{"POST", "/v1/plataforma/resumo/envio", map[string]any{"motivo": "tentando sem ser o dono da plataforma"}},
		{"POST", "/v1/plataforma/lgpd/pedidos", map[string]any{"empresa_id": id, "tipo": "exclusao", "solicitante": "Fulano", "motivo": "tentando sem ser o dono da plataforma"}},
		{"POST", "/v1/plataforma/lgpd/pedidos/" + id + "/andamento", map[string]any{"estado": "concluido", "motivo": "tentando sem ser o dono da plataforma"}},
	}
	for _, rota := range leituras {
		expect(t, h.anon().do("GET", rota, nil), 401)
		r := outro.do("GET", rota, nil)
		expect(t, r, 404)
		if strings.Contains(string(r.Body), "plataforma") {
			t.Fatalf("o 404 não pode revelar o console: %s", r.Body)
		}
		r = dono.do("GET", rota, nil)
		expect(t, r, 403) // dono sem duas etapas
		if !strings.Contains(string(r.Body), "duas-etapas-necessaria") {
			t.Fatalf("%s: %s", rota, r.Body)
		}
	}
	for _, e := range escritas {
		expect(t, h.anon().do(e.metodo, e.rota, e.corpo), 401)
		expect(t, outro.do(e.metodo, e.rota, e.corpo), 404)
		expect(t, dono.do(e.metodo, e.rota, e.corpo), 403)
	}
	ligarDuasEtapas(t, h, dono)
	for _, rota := range leituras {
		expect(t, dono.do("GET", rota, nil), 200)
	}
}

func msgFull(t *testing.T, h *harness, tn uuid.UUID, chave, estado string, enviando, podeTerEnviado bool, horas int) {
	t.Helper()
	execSys(t, h, `INSERT INTO msg_outbox (id, tenant_id, canal_id, canal_tipo, tipo_mensagem, destino, texto, chave_idempotencia, estado, tentativas, erro, enviando_desde, pode_ter_enviado, criado_em)
		VALUES (gen_random_uuid(), $1, (SELECT id FROM msg_canais WHERE tenant_id = $1), 'whatsapp', 'texto', '5511999990000', 'TEXTO-SECRETO-DO-CLIENTE', $2, $3, 6, 'ERRO-SECRETO-DO-PROVEDOR',
		CASE WHEN $4 THEN now() ELSE NULL END, $5, now() - make_interval(hours => $6))`, tn, chave, estado, enviando, podeTerEnviado, horas)
}

func TestPlataformaFilasSoContagensEReprocessaComMotivo(t *testing.T) {
	h := setupOperacao(t)
	dono := donoComDuasEtapas(t, h)
	_, emailA := h.empresa("Filas A")
	_, emailB := h.empresa("Filas B")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	for _, tn := range []uuid.UUID{tA, tB} {
		execSys(t, h, `INSERT INTO msg_canais (id, tenant_id, tipo, provedor, ativo) VALUES (gen_random_uuid(), $1, 'whatsapp', 'fake', true)`, tn)
	}
	msg := func(tn uuid.UUID, chave, estado string, enviando bool) {
		msgFull(t, h, tn, chave, estado, enviando, false, 0)
	}
	msg(tA, "a1", "morta", false) // falha que nunca chegou ao provedor: volta
	msg(tA, "a2", "morta", false)
	msg(tA, "a3", "morta", true)                       // marca «enviando» presente: pode ter saído
	msgFull(t, h, tA, "a5", "morta", false, true, 0)   // falha ambígua (depois da chamada), sem marca: não volta
	msgFull(t, h, tA, "a6", "morta", false, false, 25) // segura, mas com mais de 24 h: não volta
	msg(tA, "a4", "pendente", false)
	msg(tB, "b1", "morta", false)

	var f struct {
		Filas []struct {
			Fila          string
			Pendentes     int
			ComErro       int `json:"com_erro"`
			Reprocessavel bool
			Situacao      string
		}
		Empresas []struct {
			Fila, Empresa string
			ComErro       int `json:"com_erro"`
		}
		ComErro int `json:"com_erro"`
		Tarefas []struct{ Nome string }
	}
	r := dono.do("GET", "/v1/plataforma/filas", nil)
	expect(t, r, 200)
	r.JSON(&f)
	var m struct {
		Pendentes, ComErro int
		Reproc             bool
		Situacao           string
	}
	for _, x := range f.Filas {
		if x.Fila == "mensagens" {
			m.Pendentes, m.ComErro, m.Reproc, m.Situacao = x.Pendentes, x.ComErro, x.Reprocessavel, x.Situacao
		}
		if x.Fila == "notas-lote" && x.Reprocessavel {
			t.Fatal("a fila de notas não pode ser reprocessada pelo console")
		}
	}
	if len(f.Filas) != 7 || m.Pendentes != 1 || m.ComErro != 6 || !m.Reproc || m.Situacao != "critico" || len(f.Tarefas) < 2 {
		t.Fatalf("filas: %s", r.Body)
	}
	for _, proibido := range []string{"TEXTO-SECRETO", "ERRO-SECRETO", "5511999990000"} {
		if strings.Contains(string(r.Body), proibido) {
			t.Fatalf("a tela de filas vazou %q: %s", proibido, r.Body)
		}
	}
	if n := contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'console.ler' AND alvo_nome = 'filas'`); n != 1 {
		t.Fatalf("auditoria da leitura: %d", n)
	}

	// o motivo é obrigatório; fila fora da lista não passa
	expect(t, dono.do("POST", "/v1/plataforma/filas/reprocessar", map[string]any{"fila": "mensagens", "motivo": "curto"}), 422)
	expect(t, dono.do("POST", "/v1/plataforma/filas/reprocessar", map[string]any{"fila": "notas-lote", "motivo": "reemitir as notas rejeitadas"}), 422)
	expect(t, dono.do("POST", "/v1/plataforma/filas/reprocessar", map[string]any{"fila": "mensagens", "empresa_id": "00000000-0000-0000-0000-000000000009", "motivo": "empresa que não existe"}), 404)

	// só a empresa A: a mensagem que talvez já tenha saído fica de fora e a empresa B não é tocada
	r = dono.do("POST", "/v1/plataforma/filas/reprocessar", map[string]any{"fila": "mensagens", "empresa_id": tA.String(), "motivo": "o provedor voltou ao ar depois da queda"})
	expect(t, r, 200)
	var rp struct{ Reprocessados, Ignorados int }
	r.JSON(&rp)
	if rp.Reprocessados != 2 || rp.Ignorados != 3 {
		t.Fatalf("reprocessar: %s", r.Body)
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND estado = 'pendente' AND tentativas = 0 AND erro = ''`, tA); n != 2 {
		t.Fatalf("empresa A: %d", n) // as duas reprocessadas
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND estado = 'morta'`, tB); n != 1 {
		t.Fatalf("a empresa B não podia ser tocada: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND estado = 'morta' AND chave_idempotencia IN ('a3', 'a5', 'a6')`, tA); n != 3 {
		t.Fatalf("mensagem ambígua, marcada ou velha foi repetida: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'fila.reprocessar' AND empresa_id = $1 AND motivo <> ''`, tA); n != 1 {
		t.Fatalf("auditoria do reprocessar: %d", n)
	}
	// todas as empresas: agora só a B
	r = dono.do("POST", "/v1/plataforma/filas/reprocessar", map[string]any{"fila": "mensagens", "motivo": "reprocessar o que sobrou na fila"})
	expect(t, r, 200)
	r.JSON(&rp)
	if rp.Reprocessados != 1 || rp.Ignorados != 3 {
		t.Fatalf("reprocessar todas: %s", r.Body)
	}
}

func TestPlataformaFilasEventosEWebhooksReprocessam(t *testing.T) {
	h := setupOperacao(t)
	dono := donoComDuasEtapas(t, h)
	_, emailA := h.empresa("Filas Eventos A")
	tA := tenantDe(t, h, emailA)
	var ev, wh uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO eventos (id, tenant_id, tipo, agregado, agregado_id, canal) VALUES (gen_random_uuid(), $1, 'venda.criada', 'pedido', gen_random_uuid(), 'api') RETURNING id`, tA).Scan(&ev); err != nil {
		t.Fatal(err)
	}
	execSys(t, h, `INSERT INTO evento_entregas (tenant_id, evento_id, consumidor, seq, agregado, agregado_id, estado, tentativas, ultimo_erro)
		SELECT tenant_id, id, 'teste', seq, agregado, agregado_id, 'falhou', 5, 'erro-interno-secreto' FROM eventos WHERE id = $1`, ev)
	if err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO webhooks (id, tenant_id, nome, url, eventos, segredo_cifrado) VALUES (gen_random_uuid(), $1, 'Hook', 'https://exemplo.nitrous.test/hook', ARRAY['*'], '\xbeef') RETURNING id`, tA).Scan(&wh); err != nil {
		t.Fatal(err)
	}
	recente := uuid.New()
	execSys(t, h, `INSERT INTO webhook_entregas (id, tenant_id, webhook_id, evento_tipo, estado, tentativas, erro, corpo) VALUES ($3, $1, $2, 'venda.criada', 'falhou', 8, 'erro-do-webhook', '{"segredo":"corpo-secreto"}')`, tA, wh, recente)
	// Mesmo em estado final, uma entrega recente ainda não está disponível para expurgo.
	var visivel bool
	if err := h.api.Sys.QueryRow(context.Background(), `SELECT EXISTS (SELECT id FROM webhook_entregas WHERE id = $1)`, recente).Scan(&visivel); err != nil || visivel {
		t.Fatalf("leitura da entrega recente pelo nitrous_sys: visível=%v erro=%v", visivel, err)
	}
	execSys(t, h, `INSERT INTO webhook_entregas (id, tenant_id, webhook_id, evento_tipo, estado, teste) VALUES (gen_random_uuid(), $1, $2, 'teste', 'falhou', true)`, tA, wh)

	r := dono.do("GET", "/v1/plataforma/filas", nil)
	expect(t, r, 200)
	for _, proibido := range []string{"erro-interno-secreto", "erro-do-webhook", "corpo-secreto", "exemplo.nitrous.test"} {
		if strings.Contains(string(r.Body), proibido) {
			t.Fatalf("vazou %q: %s", proibido, r.Body)
		}
	}
	for _, fila := range []string{"eventos", "webhooks"} {
		r = dono.do("POST", "/v1/plataforma/filas/reprocessar", map[string]any{"fila": fila, "motivo": "consumidor corrigido, repetir as entregas"})
		expect(t, r, 200)
	}
	if n := contar(t, h, `SELECT count(*) FROM evento_entregas WHERE estado = 'pendente' AND tentativas = 0 AND ultimo_erro IS NULL`); n != 1 {
		t.Fatalf("evento_entregas: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM webhook_entregas WHERE estado = 'pendente' AND tentativas = 0 AND NOT teste`); n != 1 {
		t.Fatalf("webhook_entregas: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM webhook_entregas WHERE estado = 'falhou' AND teste`); n != 1 {
		t.Fatalf("o envio de teste não é reprocessado: %d", n)
	}
}

func TestPlataformaRecursosPorEmpresa(t *testing.T) {
	h := setupOperacao(t)
	dono := donoComDuasEtapas(t, h)
	a, emailA := h.empresa("Recursos A")
	b, _ := h.empresa("Recursos B")
	tA := tenantDe(t, h, emailA).String()
	ligados := func(c *client) []string {
		var out struct{ Ligados []string }
		r := c.do("GET", "/v1/recursos-plataforma", nil)
		expect(t, r, 200)
		r.JSON(&out)
		return out.Ligados
	}
	if len(ligados(a)) != 0 || len(ligados(b)) != 0 {
		t.Fatal("recurso novo nasce desligado")
	}
	rota := "/v1/plataforma/recursos/assistente-ia"
	// motivo, estado e a lista de empresas são conferidos
	expect(t, dono.do("PUT", rota, map[string]any{"nome": "Assistente de IA", "estado": "algumas", "empresas": []string{tA}, "motivo": "curto"}), 422)
	expect(t, dono.do("PUT", rota, map[string]any{"nome": "Assistente de IA", "estado": "algumas", "empresas": []string{}, "motivo": "liberar só para a empresa piloto"}), 422)
	expect(t, dono.do("PUT", rota, map[string]any{"nome": "Assistente de IA", "estado": "algumas", "empresas": []string{"00000000-0000-0000-0000-000000000009"}, "motivo": "liberar só para a empresa piloto"}), 422)
	expect(t, dono.do("PUT", "/v1/plataforma/recursos/A_B", map[string]any{"nome": "Assistente de IA", "estado": "todas", "motivo": "chave com caractere inválido"}), 422)

	r := dono.do("PUT", rota, map[string]any{"nome": "Assistente de IA", "descricao": "Piloto do assistente", "estado": "algumas", "empresas": []string{tA}, "motivo": "liberar só para a empresa piloto"})
	expect(t, r, 200)
	var rec struct {
		Chave, Estado string
		Alcance       int
		Empresas      []struct{ ID, Nome string }
	}
	r.JSON(&rec)
	if rec.Chave != "assistente-ia" || rec.Estado != "algumas" || rec.Alcance != 1 || len(rec.Empresas) != 1 || rec.Empresas[0].ID != tA {
		t.Fatalf("recurso: %s", r.Body)
	}
	if l := ligados(a); len(l) != 1 || l[0] != "assistente-ia" {
		t.Fatalf("empresa A: %v", l)
	}
	if len(ligados(b)) != 0 {
		t.Fatal("a empresa B não foi liberada")
	}
	// todas, depois desligado (sem a lista)
	expect(t, dono.do("PUT", rota, map[string]any{"nome": "Assistente de IA", "estado": "todas", "motivo": "o piloto deu certo, abrir para todos"}), 200)
	if len(ligados(b)) != 1 {
		t.Fatal("estado «todas» vale para a empresa B")
	}
	expect(t, dono.do("PUT", rota, map[string]any{"nome": "Assistente de IA", "estado": "desligado", "motivo": "apareceu um defeito, desligar já"}), 200)
	if len(ligados(a)) != 0 || len(ligados(b)) != 0 {
		t.Fatal("desligado vale para todas")
	}
	var lista []struct{ Chave, Estado string }
	dono.do("GET", "/v1/plataforma/recursos", nil).JSON(&lista)
	if len(lista) != 1 || lista[0].Estado != "desligado" {
		t.Fatalf("lista: %+v", lista)
	}
	if n := contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'recurso.salvar' AND alvo_nome = 'assistente-ia' AND motivo <> ''`); n != 3 {
		t.Fatalf("auditoria dos recursos: %d", n)
	}
	// a empresa não lê nem muda a tabela da plataforma
	expect(t, a.do("PUT", rota, map[string]any{"nome": "Assistente de IA", "estado": "todas", "motivo": "empresa tentando se liberar"}), 404)
	if err := h.api.AppTx(context.Background(), func(tx pgx.Tx) error {
		_, e := tx.Exec(context.Background(), `SELECT * FROM plataforma_recursos`)
		return e
	}); err == nil {
		t.Fatal("o papel da aplicação leu plataforma_recursos")
	}
}

func TestPlataformaResumoDiarioEAlertasSemRepetir(t *testing.T) {
	h := setupOperacao(t)
	dono := donoComDuasEtapas(t, h)
	memoria := h.app.Mail.(*mail.Memoria)
	svc := h.app.Plataforma
	ctx := context.Background()
	assuntos := func(prefixo string) int {
		n := 0
		for _, m := range memoria.Todas() {
			if m.Para == emailDono && strings.HasPrefix(m.Assunto, prefixo) {
				n++
			}
		}
		return n
	}
	// desligado: nada sai
	if err := svc.Avisar(ctx); err != nil {
		t.Fatal(err)
	}
	if assuntos("Resumo diário") != 0 {
		t.Fatal("com o resumo desligado nada é enviado")
	}
	expect(t, dono.do("PUT", "/v1/plataforma/resumo", map[string]any{"config": map[string]any{"ativo": true, "hora": 24, "alertas": true}, "motivo": "ligar o resumo diário"}), 422)
	expect(t, dono.do("PUT", "/v1/plataforma/resumo", map[string]any{"config": map[string]any{"ativo": true, "hora": 0, "alertas": false}, "motivo": "x"}), 422)
	r := dono.do("PUT", "/v1/plataforma/resumo", map[string]any{"config": map[string]any{"ativo": true, "hora": 0, "alertas": false}, "motivo": "ligar o resumo diário"})
	expect(t, r, 200)
	var est struct {
		Config        struct{ Ativo bool }
		Destinatarios []string
		EmailAtivo    bool `json:"email_ativo"`
		WhatsApp      string
	}
	r.JSON(&est)
	if !est.Config.Ativo || len(est.Destinatarios) != 1 || !est.EmailAtivo || est.WhatsApp == "" {
		t.Fatalf("estado: %s", r.Body)
	}
	if err := svc.Avisar(ctx); err != nil {
		t.Fatal(err)
	}
	if assuntos("Resumo diário") != 1 {
		t.Fatalf("o resumo do dia sai uma vez: %d", assuntos("Resumo diário"))
	}
	if err := svc.Avisar(ctx); err != nil {
		t.Fatal(err)
	}
	if assuntos("Resumo diário") != 1 {
		t.Fatal("o resumo não se repete no mesmo dia")
	}
	for _, m := range memoria.Todas() {
		if strings.HasPrefix(m.Assunto, "Resumo diário") && (!strings.Contains(m.Corpo, "Cadastros:") || !strings.Contains(m.Corpo, "Notas hoje")) {
			t.Fatalf("corpo do resumo: %s", m.Corpo)
		}
	}
	// no dia seguinte sai de novo
	svc.Now = func() time.Time { return time.Now().Add(26 * time.Hour) }
	defer func() { svc.Now = time.Now }()
	if err := svc.Avisar(ctx); err != nil {
		t.Fatal(err)
	}
	if assuntos("Resumo diário") != 2 {
		t.Fatalf("no dia seguinte: %d", assuntos("Resumo diário"))
	}
	svc.Now = time.Now

	// alertas: um alerta de filas (mensagem morta) sai uma vez e só volta depois de resolvido
	_, emailA := h.empresa("Alerta Fila")
	tA := tenantDe(t, h, emailA)
	execSys(t, h, `INSERT INTO msg_canais (id, tenant_id, tipo, provedor, ativo) VALUES (gen_random_uuid(), $1, 'whatsapp', 'fake', true)`, tA)
	execSys(t, h, `INSERT INTO msg_outbox (id, tenant_id, canal_id, canal_tipo, tipo_mensagem, destino, texto, chave_idempotencia, estado)
		VALUES (gen_random_uuid(), $1, (SELECT id FROM msg_canais WHERE tenant_id = $1), 'whatsapp', 'texto', '5511999990000', 'oi', 'k1', 'morta')`, tA)
	dono.do("PUT", "/v1/plataforma/resumo", map[string]any{"config": map[string]any{"ativo": false, "hora": 0, "alertas": true}, "motivo": "só os alertas agora"})
	rodar := func() {
		svc.ResetarPassoAlertas()
		if err := svc.Avisar(ctx); err != nil {
			t.Fatal(err)
		}
	}
	antes := assuntos("Alerta do Nitrous") + assuntos("[CRÍTICO]")
	rodar()
	depois := assuntos("Alerta do Nitrous") + assuntos("[CRÍTICO]")
	if depois != antes+1 {
		t.Fatalf("o alerta novo sai uma vez: %d -> %d", antes, depois)
	}
	rodar()
	if assuntos("Alerta do Nitrous")+assuntos("[CRÍTICO]") != depois {
		t.Fatal("o mesmo alerta não repete dentro da janela")
	}
	execSys(t, h, `UPDATE msg_outbox SET estado = 'enviada' WHERE tenant_id = $1`, tA)
	rodar() // resolvido
	execSys(t, h, `UPDATE msg_outbox SET estado = 'morta' WHERE tenant_id = $1`, tA)
	rodar() // voltou: avisa na hora
	if assuntos("Alerta do Nitrous")+assuntos("[CRÍTICO]") != depois+1 {
		t.Fatal("o alerta que volta depois de resolvido avisa de novo")
	}
	var estado struct {
		Alertas []struct{ Titulo string } `json:"alertas_recentes"`
	}
	dono.do("GET", "/v1/plataforma/resumo", nil).JSON(&estado)
	if len(estado.Alertas) == 0 {
		t.Fatal("o histórico de alertas enviados está vazio")
	}

	// «Enviar agora» vai só para quem pediu e exige motivo
	expect(t, dono.do("POST", "/v1/plataforma/resumo/envio", map[string]any{"motivo": "x"}), 422)
	n := assuntos("Resumo diário")
	var env struct {
		Enviado bool
		Para    string
	}
	r = dono.do("POST", "/v1/plataforma/resumo/envio", map[string]any{"motivo": "conferir o texto do resumo"})
	expect(t, r, 200)
	r.JSON(&env)
	if !env.Enviado || env.Para != emailDono || assuntos("Resumo diário") != n+1 {
		t.Fatalf("enviar agora: %s", r.Body)
	}
}

func TestPlataformaLGPDPedidosRetencaoEAcessos(t *testing.T) {
	h := setupOperacao(t)
	dono := donoComDuasEtapas(t, h)
	_, emailA := h.empresa("LGPD A")
	_, emailB := h.empresa("LGPD B")
	tA, tB := tenantDe(t, h, emailA).String(), tenantDe(t, h, emailB).String()

	corpo := func(emp, tipo, quem, motivo string) map[string]any {
		return map[string]any{"empresa_id": emp, "tipo": tipo, "solicitante": quem, "motivo": motivo}
	}
	expect(t, dono.do("POST", "/v1/plataforma/lgpd/pedidos", corpo(tA, "exclusao", "Administradora", "curto")), 422)
	expect(t, dono.do("POST", "/v1/plataforma/lgpd/pedidos", corpo(tA, "apagar-tudo", "Administradora", "tipo que não existe")), 422)
	expect(t, dono.do("POST", "/v1/plataforma/lgpd/pedidos", corpo("00000000-0000-0000-0000-000000000009", "exclusao", "Administradora", "empresa que não existe")), 404)
	r := dono.do("POST", "/v1/plataforma/lgpd/pedidos", corpo(tA, "exclusao", "Administradora da LGPD A", "pedido chegou por e-mail em 01/12"))
	expect(t, r, 201)
	var p struct {
		ID, Estado string
		PrazoEm    time.Time `json:"prazo_em"`
	}
	r.JSON(&p)
	if p.Estado != "aberto" || time.Until(p.PrazoEm) < 14*24*time.Hour || time.Until(p.PrazoEm) > 16*24*time.Hour {
		t.Fatalf("pedido: %s", r.Body)
	}
	rr := dono.do("POST", "/v1/plataforma/lgpd/pedidos", corpo(tB, "exportacao", "Sócio da LGPD B", "pedido de cópia dos dados"))
	expect(t, rr, 201)
	var p2 struct{ ID string }
	rr.JSON(&p2)

	// recusar exige explicação; concluir encerra e não reabre
	rota := "/v1/plataforma/lgpd/pedidos/" + p.ID + "/andamento"
	expect(t, dono.do("POST", rota, map[string]any{"estado": "recusado", "motivo": "pedido sem comprovação"}), 422)
	expect(t, dono.do("POST", rota, map[string]any{"estado": "em_andamento", "motivo": "x"}), 422)
	expect(t, dono.do("POST", rota, map[string]any{"estado": "em_andamento", "motivo": "começando a conferir o pedido"}), 200)
	r = dono.do("POST", rota, map[string]any{"estado": "concluido", "resposta": "Dados exportados e enviados.", "motivo": "entregue ao solicitante"})
	expect(t, r, 200)
	expect(t, dono.do("POST", rota, map[string]any{"estado": "em_andamento", "motivo": "tentando reabrir o pedido"}), 409)
	expect(t, dono.do("POST", "/v1/plataforma/lgpd/pedidos/00000000-0000-0000-0000-000000000009/andamento", map[string]any{"estado": "concluido", "motivo": "pedido que não existe"}), 404)

	// um pedido vencido aparece como tal
	execSys(t, h, `UPDATE plataforma_lgpd_pedidos SET prazo_em = now() - interval '2 days' WHERE id = $1`, p2.ID)
	// conta cancelada há 400 dias entra na retenção; a de 10 dias não
	execSys(t, h, `UPDATE tenants SET situacao = 'cancelada', situacao_em = now() - interval '400 days' WHERE id = $1`, tA)
	execSys(t, h, `UPDATE tenants SET situacao = 'cancelada', situacao_em = now() - interval '10 days' WHERE id = $1`, tB)
	var l struct {
		Pedidos []struct {
			Estado, Empresa string
			Vencido         bool
		}
		Abertos      int
		Vencidos     int
		RetencaoDias int `json:"retencao_dias"`
		Retencao     []struct{ Empresa string }
	}
	r = dono.do("GET", "/v1/plataforma/lgpd", nil)
	expect(t, r, 200)
	r.JSON(&l)
	if len(l.Pedidos) != 2 || l.Abertos != 1 || l.Vencidos != 1 || l.RetencaoDias != 180 || len(l.Retencao) != 1 || l.Retencao[0].Empresa != "LGPD A" {
		t.Fatalf("lgpd: %s", r.Body)
	}
	expect(t, dono.do("GET", "/v1/plataforma/lgpd?dias=5", nil), 422)

	// quem acessou o quê: só ações que tocam empresa, com motivo
	var ac struct {
		Itens []struct{ Acao, Motivo, Quem string }
		Total int
	}
	r = dono.do("GET", "/v1/plataforma/lgpd/acessos?empresa_id="+tA, nil)
	expect(t, r, 200)
	r.JSON(&ac)
	if ac.Total != 3 {
		t.Fatalf("acessos da empresa A: %s", r.Body)
	}
	for _, x := range ac.Itens {
		if x.Motivo == "" || x.Quem != emailDono || !strings.HasPrefix(x.Acao, "lgpd.") {
			t.Fatalf("item de acesso: %+v", x)
		}
	}
	dono.do("GET", "/v1/plataforma/lgpd/acessos", nil).JSON(&ac)
	if ac.Total != 4 { // 3 da empresa A (registro e dois andamentos) e 1 da B
		t.Fatalf("acessos gerais: %d", ac.Total)
	}
}

// As funções do console são só do nitrous_sys, com colunas fixas: SECURITY DEFINER e search_path fixo (sem isso, um objeto num schema
// do chamador poderia sequestrar a função). O nitrous_sys continua sem ler tabela de empresa por conta própria.
func TestIsolamentoPlataformaFuncoesDefinerSemAbrirTabelas(t *testing.T) {
	h := setupOperacao(t)
	ctx := context.Background()
	rows, err := h.db.Sys.Query(ctx, `SELECT p.proname, p.prosecdef, coalesce(array_to_string(p.proconfig, ','), ''), has_function_privilege('nitrous_app', p.oid, 'EXECUTE'),
		has_function_privilege('nitrous_sys', p.oid, 'EXECUTE'), has_function_privilege('public', p.oid, 'EXECUTE')
		FROM pg_proc p WHERE p.pronamespace = 'public'::regnamespace AND p.proname LIKE 'app\_console\_%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	novas := map[string]bool{"app_console_filas": false, "app_console_filas_empresas": false, "app_console_reprocessar": false}
	for rows.Next() {
		var nome, cfg string
		var definer, app, sys, publico bool
		if err := rows.Scan(&nome, &definer, &cfg, &app, &sys, &publico); err != nil {
			t.Fatal(err)
		}
		n++
		if !definer || !strings.Contains(cfg, "search_path=public, pg_temp") {
			t.Errorf("%s: precisa ser SECURITY DEFINER com search_path fixo (definer=%v, config=%q)", nome, definer, cfg)
		}
		if app || publico || !sys {
			t.Errorf("%s: só o nitrous_sys executa (app=%v público=%v sys=%v)", nome, app, publico, sys)
		}
		if _, ok := novas[nome]; ok {
			novas[nome] = true
		}
	}
	if n < 20 {
		t.Fatalf("achei só %d funções app_console_*", n)
	}
	for nome, achou := range novas {
		if !achou {
			t.Errorf("a função %s não existe", nome)
		}
	}
	// a empresa só executa a função que lê a própria liberação, e ela também é definer com search_path fixo
	var definer, app bool
	var cfg string
	if err := h.db.Sys.QueryRow(ctx, `SELECT prosecdef, coalesce(array_to_string(proconfig, ','), ''), has_function_privilege('nitrous_app', oid, 'EXECUTE') FROM pg_proc WHERE proname = 'app_recursos_plataforma'`).Scan(&definer, &cfg, &app); err != nil {
		t.Fatal(err)
	}
	if !definer || !app || !strings.Contains(cfg, "search_path=public, pg_temp") {
		t.Fatalf("app_recursos_plataforma: definer=%v app=%v cfg=%q", definer, app, cfg)
	}
	// SAAS-06: a empresa lê a própria assinatura e as próprias faturas, sem ler as tabelas da plataforma
	for _, fn := range []string{"app_mensalidade_assinatura", "app_mensalidade_faturas"} {
		if err := h.db.Sys.QueryRow(ctx, `SELECT prosecdef, coalesce(array_to_string(proconfig, ','), ''), has_function_privilege('nitrous_app', oid, 'EXECUTE') FROM pg_proc WHERE proname = $1`, fn).Scan(&definer, &cfg, &app); err != nil {
			t.Fatal(err)
		}
		if !definer || !app || !strings.Contains(cfg, "search_path=public, pg_temp") {
			t.Fatalf("%s: definer=%v app=%v cfg=%q", fn, definer, app, cfg)
		}
	}
	// o papel sys lê as funções, mas não as tabelas de empresa que elas consultam
	for _, tabela := range []string{"webhook_entregas", "mkt_jobs", "mkt_avisos", "notas_lote_itens"} {
		// webhook_entregas tem leitura parcial só para o expurgo por prazo (migration 1535: id, estado, criado_em, e só das linhas
		// já vencidas); as outras três continuam sem nenhuma leitura direta
		if _, err := h.api.Sys.Exec(ctx, `SELECT 1 FROM `+tabela+` LIMIT 1`); err == nil && tabela != "webhook_entregas" {
			t.Errorf("o nitrous_sys leu %s direto", tabela)
		}
		if _, err := h.api.Sys.Exec(ctx, `UPDATE `+tabela+` SET tenant_id = tenant_id WHERE false`); err == nil {
			t.Errorf("o nitrous_sys escreveu em %s direto", tabela)
		}
	}
	// o expurgo de webhook_entregas lê só as colunas do filtro: nunca o corpo enviado, o erro, o trecho da resposta nem a quem pertence
	for _, col := range []string{"corpo", "erro", "resposta_trecho", "webhook_id", "tenant_id", "evento_tipo"} {
		var lê bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT has_column_privilege('nitrous_sys', 'webhook_entregas', $1, 'SELECT') OR has_column_privilege('nitrous_sys', 'webhook_entregas', $1, 'UPDATE')`, col).Scan(&lê); err != nil || lê {
			t.Errorf("o nitrous_sys não pode ler nem escrever webhook_entregas.%s direto (%v)", col, err)
		}
	}
	// msg_outbox, evento_entregas e mk_envios já tinham leitura parcial do nitrous_sys (migrations 0060, 0165, 0204): o que não pode
	// existir é leitura do conteúdo (texto, destino, e-mail) nem escrita fora das colunas de controle de cada fila
	for _, col := range [][2]string{{"msg_outbox", "texto"}, {"msg_outbox", "destino"}, {"msg_outbox", "erro"}} {
		var lê bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT has_column_privilege('nitrous_sys', $1, $2, 'SELECT') OR has_column_privilege('nitrous_sys', $1, $2, 'UPDATE')`, col[0], col[1]).Scan(&lê); err != nil || lê {
			t.Errorf("o nitrous_sys não pode ler nem escrever %s.%s direto (%v)", col[0], col[1], err)
		}
	}
	if _, err := h.api.Sys.Exec(ctx, `SELECT * FROM app_console_filas()`); err != nil {
		t.Errorf("o nitrous_sys deveria executar a função: %v", err)
	}
	// as tabelas novas da plataforma: sem tenant_id e sem nenhum privilégio para a aplicação
	for _, tabela := range []string{"plataforma_recursos", "plataforma_alertas", "plataforma_lgpd_pedidos"} {
		var tem, priv bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = $1 AND column_name = 'tenant_id')`, tabela).Scan(&tem); err != nil || tem {
			t.Fatalf("%s não deve ter tenant_id (%v)", tabela, err)
		}
		if err := h.db.Sys.QueryRow(ctx, `SELECT has_table_privilege('nitrous_app', $1, 'SELECT') OR has_table_privilege('nitrous_app', $1, 'INSERT') OR has_table_privilege('nitrous_app', $1, 'UPDATE') OR has_table_privilege('nitrous_app', $1, 'DELETE')`, tabela).Scan(&priv); err != nil || priv {
			t.Fatalf("%s: nitrous_app não pode ter privilégio (%v)", tabela, err)
		}
		if _, err := h.api.Sys.Exec(ctx, `DELETE FROM `+tabela); err == nil {
			t.Errorf("%s: o nitrous_sys não pode apagar", tabela)
		}
	}
}
