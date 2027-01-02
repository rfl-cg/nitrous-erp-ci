package app_test

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mail"
)

// CD-00 a CD-07: console do dono. O dono é quem tem o e-mail em NITROUS_ADMIN_PRODUTO_EMAILS.

const emailDono = "dono@nitrous.test"

func consoleCfg(c *config.Config) {
	c.AdminProdutoEmails = []string{emailDono}
	c.Console.SessaoHoras = 8
}

// setupConsole sobe a API com o dono configurado e zera as tabelas da plataforma (o TRUNCATE de tenants do setup não as alcança: não têm tenant_id).
func setupConsole(t *testing.T) *harness {
	t.Helper()
	h := setupCfg(t, consoleCfg)
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_auditoria, plataforma_sessoes, plataforma_metricas`); err != nil {
		t.Fatal(err)
	}
	return h
}

// cadastroComEmail cria uma empresa com o e-mail dado e devolve o cliente logado.
func cadastroComEmail(t *testing.T, h *harness, empresa, email string) *client {
	t.Helper()
	r := h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{"empresa": empresa, "nome": "Admin " + empresa, "email": email, "senha": "senha-forte-123"})
	expect(t, r, 200)
	return &client{h: h, token: r.M()["access_token"].(string)}
}

// donoComDuasEtapas é o dono da plataforma já com a verificação em duas etapas ligada.
func donoComDuasEtapas(t *testing.T, h *harness) *client {
	t.Helper()
	c := cadastroComEmail(t, h, "Empresa do Dono", emailDono)
	ligarDuasEtapas(t, h, c)
	return c
}

func TestPlataformaAcessoSoDoDono(t *testing.T) {
	h := setupConsole(t)
	outro, _ := h.empresa("Empresa Comum")
	dono := cadastroComEmail(t, h, "Empresa do Dono", emailDono)

	rotas := []string{"/v1/plataforma/eu", "/v1/plataforma/visao-geral", "/v1/plataforma/empresas", "/v1/plataforma/vps", "/v1/plataforma/banco",
		"/v1/plataforma/erros", "/v1/plataforma/fiscal", "/v1/plataforma/ia-mensagens", "/v1/plataforma/auditoria"}
	for _, rota := range rotas {
		// sem login: o 401 de toda rota protegida; usuário comum: 404, igual a uma rota que não existe
		expect(t, h.anon().do("GET", rota, nil), 401)
		r := outro.do("GET", rota, nil)
		expect(t, r, 404)
		if strings.Contains(string(r.Body), "dono") || strings.Contains(string(r.Body), "plataforma") {
			t.Fatalf("o 404 não pode revelar o console: %s", r.Body)
		}
		// dono sem a verificação em duas etapas: o console recusa
		r = dono.do("GET", rota, nil)
		expect(t, r, 403)
		if !strings.Contains(string(r.Body), "duas-etapas-necessaria") {
			t.Fatalf("%s: %s", rota, r.Body)
		}
	}
	expect(t, outro.do("POST", "/v1/plataforma/empresas/"+"00000000-0000-0000-0000-000000000001/acoes", map[string]any{"acao": "suspender", "motivo": "tentando sem ser o dono"}), 404)

	ligarDuasEtapas(t, h, dono)
	for _, rota := range rotas {
		expect(t, dono.do("GET", rota, nil), 200)
	}
	// quem é dono também passa pelo 404 quando a lista de donos está vazia
	h2 := setupCfg(t, func(c *config.Config) { c.AdminProdutoEmails = nil })
	d2 := cadastroComEmail(t, h2, "Sem Lista", emailDono)
	ligarDuasEtapas(t, h2, d2)
	expect(t, d2.do("GET", "/v1/plataforma/eu", nil), 404)
}

func TestPlataformaSessaoCurtaEAvisoDeEntrada(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	memoria := h.app.Mail.(*mail.Memoria)
	antes := len(memoria.Todas())

	r := dono.do("GET", "/v1/plataforma/eu", nil)
	expect(t, r, 200)
	if r.M()["email"] != emailDono || r.M()["ambiente"] != "test" {
		t.Fatalf("eu: %s", r.Body)
	}
	dono.do("GET", "/v1/plataforma/visao-geral", nil)
	// o aviso sai uma vez por sessão (em segundo plano)
	var aviso *mail.Msg
	dbtest.Esperar(t, func() bool {
		for _, m := range memoria.Todas()[antes:] {
			if m.Para == emailDono && strings.Contains(m.Assunto, "Nova entrada no console") {
				mm := m
				aviso = &mm
			}
		}
		return aviso != nil
	}, 2*time.Second, func() string { return "faltou o e-mail de aviso da entrada nova" })
	n := 0
	for _, m := range memoria.Todas() {
		if strings.Contains(m.Assunto, "Nova entrada no console") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("o aviso é uma vez por sessão, saíram %d", n)
	}
	var entradas int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'console.entrada' AND ator_email = $1`, emailDono).Scan(&entradas); err != nil || entradas != 1 {
		t.Fatalf("auditoria da entrada: %d %v", entradas, err)
	}

	// passou das horas da sessão: 401 e o refresh não adianta, a família é a mesma
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE refresh_tokens SET created_at = now() - interval '9 hours' WHERE user_id = (SELECT id FROM users WHERE email = $1)`, emailDono); err != nil {
		t.Fatal(err)
	}
	r = dono.do("GET", "/v1/plataforma/eu", nil)
	expect(t, r, 401)
	if !strings.Contains(string(r.Body), "sessão no console expirou") {
		t.Fatalf("mensagem: %s", r.Body)
	}
}

func TestPlataformaEmpresasAgregadosSemDadoDeCliente(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	a, _ := h.empresa("Padaria Alfa Console")
	b, _ := h.empresa("Mercado Beta Console")
	// dado de cliente final da empresa B: nunca pode aparecer no console
	r := b.do("POST", "/v1/clientes", map[string]any{"nome": "ClienteSecretoXYZ da Silva", "tipo_pessoa": "PF", "documento": "52998224725"})
	if r.Status != 201 && r.Status != 200 {
		t.Logf("cliente de apoio não criado (%d): %s", r.Status, r.Body)
	}
	_ = a

	r = dono.do("GET", "/v1/plataforma/empresas?por_pagina=50", nil)
	expect(t, r, 200)
	var pag struct {
		Total  int `json:"total"`
		Itens  []map[string]any
		Resumo map[string]float64
	}
	r.JSON(&pag)
	if pag.Total != 3 || len(pag.Itens) != 3 || pag.Resumo["total"] != 3 {
		t.Fatalf("esperava 3 empresas (dono + 2): %s", r.Body)
	}
	if pag.Resumo["em_teste"] != 3 {
		t.Fatalf("empresas novas entram em teste: %s", r.Body)
	}
	for _, it := range pag.Itens {
		if it["situacao"] != "teste" || it["plano"] != "essencial" || it["teste_ate"] == nil {
			t.Fatalf("empresa nova: %v", it)
		}
		if it["usuarios"].(float64) != 1 || it["lojas"].(float64) != 1 {
			t.Fatalf("contagens: %v", it)
		}
	}
	// filtros
	var f struct{ Total int }
	dono.do("GET", "/v1/plataforma/empresas?q=padaria", nil).JSON(&f)
	if f.Total != 1 {
		t.Fatalf("busca por nome: %d", f.Total)
	}
	dono.do("GET", "/v1/plataforma/empresas?situacao=suspensa", nil).JSON(&f)
	if f.Total != 0 {
		t.Fatalf("filtro por situação: %d", f.Total)
	}
	expect(t, dono.do("GET", "/v1/plataforma/empresas?q=%25", nil), 200) // o curinga do LIKE é escapado
	dono.do("GET", "/v1/plataforma/empresas?q=%25", nil).JSON(&f)
	if f.Total != 0 {
		t.Fatalf("o %% não pode virar curinga: %d", f.Total)
	}
	// texto com dígitos no meio não vira busca por CNPJ (os dígitos soltos casavam com qualquer CNPJ que os contivesse)
	dono.do("GET", "/v1/plataforma/empresas?q=zzz-nao-existe-0123456789", nil).JSON(&f)
	if f.Total != 0 {
		t.Fatalf("texto com dígitos não pode casar por CNPJ: %d", f.Total)
	}

	// nenhuma resposta do console carrega dado de cliente final nem as senhas
	for _, rota := range []string{"/v1/plataforma/visao-geral", "/v1/plataforma/empresas", "/v1/plataforma/fiscal", "/v1/plataforma/ia-mensagens", "/v1/plataforma/banco", "/v1/plataforma/auditoria"} {
		r := dono.do("GET", rota, nil)
		expect(t, r, 200)
		for _, proibido := range []string{"ClienteSecretoXYZ", "52998224725", "senha_hash", "senha-forte-123"} {
			if strings.Contains(string(r.Body), proibido) {
				t.Fatalf("%s vazou %q: %s", rota, proibido, r.Body)
			}
		}
	}
}

func TestPlataformaAcoesAuditadasESuspensaoBloqueia(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	cli, email := h.empresa("Loja Suspensa")
	memoria := h.app.Mail.(*mail.Memoria)

	var pag struct{ Itens []struct{ ID, Nome string } }
	dono.do("GET", "/v1/plataforma/empresas?q=suspensa", nil).JSON(&pag)
	if len(pag.Itens) != 1 {
		t.Fatalf("empresa não achada: %+v", pag)
	}
	id := pag.Itens[0].ID
	acao := func(corpo map[string]any) resp { return dono.do("POST", "/v1/plataforma/empresas/"+id+"/acoes", corpo) }

	// sem motivo ou com motivo curto: recusa
	expect(t, acao(map[string]any{"acao": "suspender", "motivo": "curto"}), 422)
	expect(t, acao(map[string]any{"acao": "suspender"}), 422)
	// não dá para reativar quem não está suspenso
	expect(t, acao(map[string]any{"acao": "reativar", "motivo": "tentativa fora de hora"}), 409)

	// estender teste: soma os dias ao fim atual
	var antes, depois map[string]any
	dono.do("GET", "/v1/plataforma/empresas/"+id, nil).JSON(&antes)
	r := acao(map[string]any{"acao": "estender_teste", "dias": 10, "motivo": "pediu mais dias para importar produtos"})
	expect(t, r, 200)
	r.JSON(&depois)
	t1, _ := time.Parse(time.RFC3339, antes["teste_ate"].(string))
	t2, _ := time.Parse(time.RFC3339, depois["teste_ate"].(string))
	if d := t2.Sub(t1); d < 239*time.Hour || d > 241*time.Hour {
		t.Fatalf("o teste devia somar 10 dias: %v", d)
	}
	// mudar plano
	r = acao(map[string]any{"acao": "mudar_plano", "plano": "pro", "motivo": "contratou o plano Pro por telefone"})
	expect(t, r, 200)
	if r.M()["plano"] != "pro" {
		t.Fatalf("plano: %s", r.Body)
	}
	expect(t, acao(map[string]any{"acao": "mudar_plano", "plano": "pro", "motivo": "mesmo plano outra vez"}), 409)

	// reenviar convite: o link de redefinição vai para o administrador
	n0 := len(memoria.Todas())
	expect(t, acao(map[string]any{"acao": "reenviar_convite", "motivo": "o administrador perdeu o e-mail do convite"}), 200)
	var enviou bool
	for _, m := range memoria.Todas()[n0:] {
		if m.Para == email && strings.Contains(m.Corpo, "/redefinir-senha?token=") {
			enviou = true
		}
	}
	if !enviou {
		t.Fatal("o convite não foi reenviado ao administrador")
	}

	// suspender: o acesso da empresa cai na hora (sessão aberta e login novo)
	expect(t, cli.do("GET", "/v1/auth/me", nil), 200)
	r = acao(map[string]any{"acao": "suspender", "motivo": "inadimplência de três meses seguidos"})
	expect(t, r, 200)
	if r.M()["situacao"] != "suspensa" {
		t.Fatalf("situação: %s", r.Body)
	}
	expect(t, cli.do("GET", "/v1/auth/me", nil), 401)
	l := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, l, 401)
	if !strings.Contains(string(l.Body), "suspenso") {
		t.Fatalf("mensagem do login: %s", l.Body)
	}
	// reativar: volta (a empresa ainda está dentro do prazo do teste)
	r = acao(map[string]any{"acao": "reativar", "motivo": "regularizou o pagamento hoje"})
	expect(t, r, 200)
	if r.M()["situacao"] != "teste" {
		t.Fatalf("situação depois de reativar: %s", r.Body)
	}
	expect(t, h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"}), 200)

	// auditoria: toda ação gravou quem, o quê, por quê, quando e de onde
	rows, err := h.db.Sys.Query(context.Background(), `SELECT acao, ator_email, motivo, ip, ocorrido_em FROM plataforma_auditoria WHERE empresa_id = $1 ORDER BY ocorrido_em`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var acoes []string
	for rows.Next() {
		var a, e, m, ip string
		var q time.Time
		if err := rows.Scan(&a, &e, &m, &ip, &q); err != nil {
			t.Fatal(err)
		}
		if e != emailDono || len(m) < 10 || ip == "" || q.IsZero() {
			t.Fatalf("registro incompleto: %s %s %q %q", a, e, m, ip)
		}
		acoes = append(acoes, a)
	}
	// REG-01: o registro do console leva o código da operação que a resposta devolveu
	if op := r.Header.Get("X-Request-Id"); op == "" || contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE empresa_id = $1 AND acao = 'empresa.reativar' AND operacao_id = $2`, id, op) != 1 {
		t.Fatalf("plataforma_auditoria sem o código da operação %q", op)
	}
	esperadas := "empresa.estender_teste,empresa.mudar_plano,empresa.reenviar_convite,empresa.suspender,empresa.reativar"
	if strings.Join(acoes, ",") != esperadas {
		t.Fatalf("auditoria: %v", acoes)
	}
	// recusas não deixam rastro de ação, e a auditoria aparece na API
	var aud struct{ Total int }
	dono.do("GET", "/v1/plataforma/auditoria", nil).JSON(&aud)
	if aud.Total < len(acoes)+1 { // as ações mais a entrada
		t.Fatalf("auditoria na API: %d", aud.Total)
	}
	// o e-mail do convite não vai inteiro para a auditoria
	var dados string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT dados::text FROM plataforma_auditoria WHERE acao = 'empresa.reenviar_convite'`).Scan(&dados); err != nil || strings.Contains(dados, email) {
		t.Fatalf("o e-mail inteiro não pode ficar na auditoria: %s %v", dados, err)
	}
}

func TestPlataformaOutraEmpresaNaoMexe(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	a, _ := h.empresa("Empresa A Console")
	_, _ = h.empresa("Empresa B Console")
	var pag struct{ Itens []struct{ ID, Nome string } }
	dono.do("GET", "/v1/plataforma/empresas?q=Empresa%20B", nil).JSON(&pag)
	id := pag.Itens[0].ID
	// uma empresa comum não suspende outra (404), e a situação não muda
	expect(t, a.do("POST", "/v1/plataforma/empresas/"+id+"/acoes", map[string]any{"acao": "suspender", "motivo": "ataque de outra empresa comum"}), 404)
	var sit string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT situacao FROM tenants WHERE id = $1`, id).Scan(&sit); err != nil || sit != "teste" {
		t.Fatalf("situação: %s %v", sit, err)
	}
	expect(t, dono.do("GET", "/v1/plataforma/empresas/00000000-0000-0000-0000-0000000000aa", nil), 404)
	// o dono não suspende a própria empresa
	var meus struct{ Itens []struct{ ID string } }
	dono.do("GET", "/v1/plataforma/empresas?q=Empresa%20do%20Dono", nil).JSON(&meus)
	if len(meus.Itens) != 1 {
		t.Fatalf("empresa do dono: %+v", meus)
	}
	expect(t, dono.do("POST", "/v1/plataforma/empresas/"+meus.Itens[0].ID+"/acoes", map[string]any{"acao": "suspender", "motivo": "tentando suspender a própria empresa"}), 409)
}

func TestIsolamentoPlataformaTabelasFechadasAoPapelDaAplicacao(t *testing.T) {
	h := setupConsole(t)
	ctx := context.Background()
	// nenhuma tabela da plataforma tem tenant_id (de propósito) e o papel da aplicação não tem privilégio algum nelas
	for _, tabela := range []string{"plataforma_auditoria", "plataforma_sessoes", "plataforma_metricas", "plataforma_config", "plataforma_planos", "plataforma_servicos", "plataforma_contratos", "plataforma_liberacoes", "plataforma_liberacao_observacoes", "plataforma_whatsapp_estado", "plataforma_whatsapp_transicoes", "plataforma_sino", "plataforma_passkeys", "plataforma_passkey_desafios", "plataforma_issues_vinculos", "plataforma_publicacoes", "plataforma_atualizacoes", "plataforma_ideias", "plataforma_ideias_empresas", "plataforma_assinatura_pedidos", "plataforma_cadastros", "plataforma_cupons", "plataforma_cupom_usos", "plataforma_ia_limites", "plataforma_deteccoes", "plataforma_push_aparelhos", "plataforma_tarefas", "plataforma_contatos", "plataforma_bloqueios", "plataforma_prazos", "plataforma_termos", "plataforma_interessados", "plataforma_assinaturas", "plataforma_faturas", "plataforma_cobranca_eventos", "plataforma_equipe"} {
		var tem bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = $1 AND column_name = 'tenant_id')`, tabela).Scan(&tem); err != nil || tem {
			t.Fatalf("%s não deve ter tenant_id (%v)", tabela, err)
		}
		var priv bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT has_table_privilege('nitrous_app', $1, 'SELECT') OR has_table_privilege('nitrous_app', $1, 'INSERT') OR has_table_privilege('nitrous_app', $1, 'UPDATE') OR has_table_privilege('nitrous_app', $1, 'DELETE')`, tabela).Scan(&priv); err != nil || priv {
			t.Fatalf("%s: nitrous_app não pode ter privilégio (%v)", tabela, err)
		}
		if err := h.api.AppTx(ctx, func(tx pgx.Tx) error { _, e := tx.Exec(ctx, `SELECT * FROM `+tabela); return e }); err == nil {
			t.Fatalf("%s: o papel da aplicação leu a tabela da plataforma", tabela)
		}
	}
	// as funções do Postgres do console só servem ao nitrous_sys
	var app bool
	if err := h.db.Sys.QueryRow(ctx, `SELECT has_function_privilege('nitrous_app', 'app_console_tamanho_empresas()', 'EXECUTE')`).Scan(&app); err != nil || app {
		t.Fatalf("app_console_tamanho_empresas aberta ao nitrous_app (%v)", err)
	}
	// WA-03: as funções de consumo do WhatsApp leem agregados de tabelas de empresa (SECURITY DEFINER): só o nitrous_sys executa
	for _, fn := range []string{"app_console_codigos_consumo(integer)", "app_console_whatsapp_turnos(integer)", "app_contrato_empresa(uuid)",
		"app_console_tenant_transferir_plano(uuid,text)", "app_console_tenants_isentas()", "app_console_nomes_empresas()",
		"app_console_cupom_aplicar(uuid,text,timestamptz)", "app_console_cupom_retirar(uuid,timestamptz,uuid,text)",
		"app_cupom_usar(uuid,text,text,text,text,timestamptz,boolean)", "app_cupom_avaliar(text,text,text,text,timestamptz,boolean,uuid,boolean)",
		"app_console_whatsapp_numeros(timestamptz)", "app_console_whatsapp_envios(timestamptz)", "app_console_ia_feedback(timestamptz)",
		"app_console_alertas_padroes(timestamptz,jsonb,jsonb)", "app_console_saude(timestamptz)",
		"app_console_tenant_cobranca(uuid,text)", "app_console_tenant_isento(uuid,text[])", "app_console_tenants_cobranca()"} {
		if err := h.db.Sys.QueryRow(ctx, `SELECT has_function_privilege('nitrous_app', $1, 'EXECUTE')`, fn).Scan(&app); err != nil || app {
			t.Fatalf("%s aberta ao nitrous_app (%v)", fn, err)
		}
	}
	// a auditoria só se acrescenta: nem o papel sys atualiza ou apaga
	if _, err := h.api.Sys.Exec(ctx, `DELETE FROM plataforma_auditoria`); err == nil {
		t.Fatal("o nitrous_sys não pode apagar a auditoria do console")
	}
	if _, err := h.api.Sys.Exec(ctx, `UPDATE plataforma_auditoria SET motivo = 'x'`); err == nil {
		t.Fatal("o nitrous_sys não pode editar a auditoria do console")
	}
}

func TestPlataformaVencimentosDaVPSEFiscalEIA(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	var vps struct {
		Vencimentos []struct {
			Chave string
			Dias  *int
		}
		Agora    struct{ Disponivel bool }
		Producao struct {
			UltimaMigration string `json:"ultima_migration"`
		}
	}
	dono.do("GET", "/v1/plataforma/vps", nil).JSON(&vps)
	if vps.Agora.Disponivel {
		t.Fatal("sem /proc do host montado, a VPS aparece indisponível")
	}
	if len(vps.Vencimentos) < 2 || vps.Vencimentos[0].Chave != "vps" || vps.Vencimentos[0].Dias == nil {
		t.Fatalf("vencimentos: %+v", vps.Vencimentos)
	}
	if !regexp.MustCompile(`^[0-9]{4}(_[a-z0-9_]+)?$`).MatchString(vps.Producao.UltimaMigration) {
		t.Fatalf("última migration: %q", vps.Producao.UltimaMigration)
	}
	// informar as datas exige motivo e entra na auditoria
	expect(t, dono.do("PUT", "/v1/plataforma/vencimentos", map[string]any{"vps_vence_em": "2027-01-10", "motivo": "x"}), 422)
	r := dono.do("PUT", "/v1/plataforma/vencimentos", map[string]any{"vps_vence_em": "2027-01-10", "dominio_vence_em": "2027-03-14", "motivo": "renovei a VPS e o domínio hoje"})
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "2027-01-10") || !strings.Contains(string(r.Body), "2027-03-14") {
		t.Fatalf("datas: %s", r.Body)
	}
	expect(t, dono.do("PUT", "/v1/plataforma/vencimentos", map[string]any{"vps_vence_em": "2027-13-45", "motivo": "data impossível de gravar"}), 422)

	// banco: degrada sem pg_stat_statements e sem pasta de backup
	var b struct {
		Tamanho int64 `json:"tamanho_bytes"`
		Backup  struct{ Configurado bool }
		Alertas []struct{ Titulo string }
	}
	dono.do("GET", "/v1/plataforma/banco", nil).JSON(&b)
	if b.Tamanho <= 0 || b.Backup.Configurado {
		t.Fatalf("banco: %+v", b)
	}
	// erros: sem Sentry, «não configurado»
	var e struct{ Sentry struct{ Configurado bool } }
	dono.do("GET", "/v1/plataforma/erros", nil).JSON(&e)
	if e.Sentry.Configurado {
		t.Fatal("o Sentry não está configurado nos testes")
	}
	// IA e mensagens: WhatsApp não configurado
	var m struct{ WhatsApp struct{ Configurado bool } }
	dono.do("GET", "/v1/plataforma/ia-mensagens", nil).JSON(&m)
	if m.WhatsApp.Configurado {
		t.Fatal("o WhatsApp não está configurado")
	}
}

func TestPlataformaFiscalCertificadosEIAPorEmpresa(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	c, _ := h.empresa("Empresa Certificado")
	ctx := context.Background()
	var tid, lid string
	if err := h.db.Sys.QueryRow(ctx, `SELECT t.id::text, l.id::text FROM tenants t JOIN lojas l ON l.tenant_id = t.id WHERE t.nome = 'Empresa Certificado'`).Scan(&tid, &lid); err != nil {
		t.Fatal(err)
	}
	_ = c
	// um certificado vencendo em 5 dias e outro (outra empresa) em 25
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO fiscal_lojas (tenant_id, loja_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, tid, lid); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO fiscal_certificados (tenant_id, loja_id, tipo, titular, documento, valido_de, valido_ate, impressao, pfx_cifrado, senha_cifrada, enviado_por)
		VALUES ($1,$2,'A1','Titular Teste','12345678000199', now() - interval '300 days', now() + interval '5 days', 'abc', '\x00', '\x00', 'teste')`, tid, lid); err != nil {
		t.Fatalf("certificado de apoio: %v", err)
	}
	// custo de IA: US$ 1,20 hoje, acima do teto padrão de US$ 1
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO ia_gastos (id, tenant_id, dia, origem, estado, provedor, modelo, custo_microusd)
		VALUES (gen_random_uuid(), $1, (now() AT TIME ZONE 'America/Sao_Paulo')::date, 'assistente', 'liquidado', 'deepseek', 'deepseek-chat', 1200000)`, tid); err != nil {
		t.Fatalf("gasto de IA de apoio: %v", err)
	}

	var f struct {
		Certs []struct {
			Empresa string
			Dias    int
			Faixa   string
		} `json:"certificados_vencendo"`
		SemCSC  []struct{ Empresa string } `json:"sem_csc"`
		Alertas []struct{ Nivel, Titulo string }
	}
	dono.do("GET", "/v1/plataforma/fiscal", nil).JSON(&f)
	if len(f.Certs) != 1 || f.Certs[0].Empresa != "Empresa Certificado" || f.Certs[0].Faixa != "7" || f.Certs[0].Dias < 4 || f.Certs[0].Dias > 5 {
		t.Fatalf("certificados: %+v", f)
	}
	if len(f.SemCSC) != 1 {
		t.Fatalf("sem CSC: %+v", f.SemCSC)
	}
	critico := false
	for _, a := range f.Alertas {
		critico = critico || a.Nivel == "critico"
	}
	if !critico {
		t.Fatalf("certificado em 7 dias é alerta crítico: %+v", f.Alertas)
	}

	var m struct {
		CustoHoje float64                    `json:"custo_hoje_usd"`
		NoTeto    []struct{ Empresa string } `json:"no_teto"`
	}
	dono.do("GET", "/v1/plataforma/ia-mensagens", nil).JSON(&m)
	if m.CustoHoje < 1.19 || m.CustoHoje > 1.21 || len(m.NoTeto) != 1 || m.NoTeto[0].Empresa != "Empresa Certificado" {
		t.Fatalf("IA: %+v", m)
	}
	// a visão geral junta tudo e fica vermelha por causa do certificado
	var v struct {
		Semaforo string
		IA       struct {
			EmpresasNoTeto int `json:"empresas_no_teto"`
		}
	}
	dono.do("GET", "/v1/plataforma/visao-geral", nil).JSON(&v)
	if v.Semaforo != "vermelho" || v.IA.EmpresasNoTeto != 1 {
		t.Fatalf("visão geral: %+v", v)
	}
}

func TestPlataformaMedidorEColetaDeMetricas(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	for i := 0; i < 6; i++ {
		dono.do("GET", "/v1/auth/me", nil)
	}
	if err := h.app.Plataforma.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	var reqs int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(sum(reqs), 0) FROM plataforma_metricas WHERE resolucao = 'min'`).Scan(&reqs); err != nil || reqs < 6 {
		t.Fatalf("requisições contadas: %d %v", reqs, err)
	}
	var e struct {
		RotasLentas []struct{ Rota string } `json:"rotas_lentas"`
		ReqMin      int                     `json:"requisicoes_por_minuto"`
	}
	dono.do("GET", "/v1/plataforma/erros", nil).JSON(&e)
	if e.ReqMin < 1 {
		t.Fatalf("erros: %+v", e)
	}
	_ = http.StatusOK
}
