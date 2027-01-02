package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mail"
)

// CD-08 a CD-14: console do dono, fase 2 (negócio). Mesma porta da fase 1: só o dono, com duas etapas; os demais recebem 404.

func setupNegocio(t *testing.T) *harness {
	t.Helper()
	h := setupConsole(t)
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_avisos`); err != nil {
		t.Fatal(err)
	}
	return h
}

func lojaDoTenant(t *testing.T, h *harness, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM lojas WHERE tenant_id = $1 LIMIT 1`, tenant).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func usuarioPorEmail(t *testing.T, h *harness, email string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM users WHERE email = $1`, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func execSys(t *testing.T, h *harness, sql string, args ...any) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%v: %s", err, sql)
	}
}

func TestPlataformaNegocioAcessoSoDoDono(t *testing.T) {
	h := setupNegocio(t)
	outro, _ := h.empresa("Empresa Comum Negocio")
	dono := cadastroComEmail(t, h, "Empresa do Dono", emailDono)
	id := "00000000-0000-0000-0000-000000000001"
	leituras := []string{"/v1/plataforma/funil", "/v1/plataforma/uso", "/v1/plataforma/custos", "/v1/plataforma/seguranca", "/v1/plataforma/integracoes",
		"/v1/plataforma/suporte", "/v1/plataforma/suporte/" + id, "/v1/plataforma/avisos"}
	escritas := []struct{ metodo, rota string }{
		{"PUT", "/v1/plataforma/custos"}, {"POST", "/v1/plataforma/suporte/" + id + "/respostas"}, {"POST", "/v1/plataforma/suporte/" + id + "/resolucao"},
		{"POST", "/v1/plataforma/avisos"}, {"POST", "/v1/plataforma/avisos/" + id + "/encerrar"},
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
	fim := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	corpos := map[string]map[string]any{
		"PUT /v1/plataforma/custos":                        {"config": map[string]any{"fixos": []any{}, "usd_brl": 5, "gb_brl": 0, "mensagem_brl": 0, "planos_brl": map[string]any{}}, "motivo": "tentando sem ser o dono da plataforma"},
		"POST /v1/plataforma/suporte/" + id + "/respostas": {"texto": "resposta de quem não é dono"},
		"POST /v1/plataforma/suporte/" + id + "/resolucao": {"resolvido": true},
		"POST /v1/plataforma/avisos":                       {"titulo": "Aviso falso", "texto": "Aviso de quem não é dono", "nivel": "info", "termina_em": fim, "alvo": "todas", "motivo": "tentando sem ser o dono da plataforma"},
		"POST /v1/plataforma/avisos/" + id + "/encerrar":   {"motivo": "tentando sem ser o dono da plataforma"},
	}
	for _, e := range escritas {
		expect(t, h.anon().do(e.metodo, e.rota, corpos[e.metodo+" "+e.rota]), 401)
		expect(t, outro.do(e.metodo, e.rota, corpos[e.metodo+" "+e.rota]), 404)
	}
	ligarDuasEtapas(t, h, dono)
	for _, rota := range leituras[:6] {
		expect(t, dono.do("GET", rota, nil), 200)
	}
}

func TestPlataformaFunilDeCadastro(t *testing.T) {
	h := setupNegocio(t)
	dono := donoComDuasEtapas(t, h)
	_, emailA := h.empresa("Funil A")
	_, emailB := h.empresa("Funil B")
	h.empresa("Funil C")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	// A e B confirmaram o e-mail, só A voltou depois do cadastro, A cadastrou produto
	execSys(t, h, `UPDATE users SET email_confirmado = true WHERE tenant_id = ANY($1)`, []uuid.UUID{tA, tB})
	execSys(t, h, `UPDATE users SET email_confirmado = false WHERE tenant_id = (SELECT id FROM tenants WHERE nome = 'Funil C')`)
	execSys(t, h, `UPDATE users SET ultimo_login = now() + interval '1 hour' WHERE tenant_id = $1`, tA)
	execSys(t, h, `INSERT INTO itens (id, tenant_id, tipo, codigo, nome) VALUES (gen_random_uuid(), $1, 'produto', 'P1', 'Produto do Funil')`, tA)

	var f struct {
		Dias   int
		Etapas []struct {
			Etapa     string
			Empresas  int
			PctInicio float64 `json:"pct_do_inicio"`
		}
		MaiorQueda string `json:"maior_queda"`
	}
	r := dono.do("GET", "/v1/plataforma/funil?dias=30", nil)
	expect(t, r, 200)
	r.JSON(&f)
	if f.Dias != 30 || len(f.Etapas) != 7 {
		t.Fatalf("funil: %s", r.Body)
	}
	quer := []int{4, 3, 1, 1, 0, 0, 0} // o dono também é uma empresa nova; ele confirmou o e-mail mas não voltou
	for i, e := range f.Etapas {
		if e.Empresas != quer[i] {
			t.Fatalf("etapa %d (%s): %d, esperava %d (%s)", i+1, e.Etapa, e.Empresas, quer[i], r.Body)
		}
	}
	if f.Etapas[0].PctInicio != 100 || f.MaiorQueda == "" {
		t.Fatalf("percentuais: %s", r.Body)
	}
	// janela curta demais ou valor inválido
	expect(t, dono.do("GET", "/v1/plataforma/funil?dias=5", nil), 422)
	// uma empresa criada há 100 dias fica fora do funil de 30
	execSys(t, h, `UPDATE tenants SET created_at = now() - interval '100 days' WHERE id = $1`, tB)
	dono.do("GET", "/v1/plataforma/funil?dias=30", nil).JSON(&f)
	if f.Etapas[0].Empresas != 3 {
		t.Fatalf("a empresa antiga deveria sair da coorte: %+v", f.Etapas[0])
	}
	dono.do("GET", "/v1/plataforma/funil?dias=90", nil).JSON(&f)
	if f.Etapas[0].Empresas != 3 {
		t.Fatalf("90 dias não alcança 100: %+v", f.Etapas[0])
	}
}

func TestPlataformaUsoEEmpresasEmRisco(t *testing.T) {
	h := setupNegocio(t)
	dono := donoComDuasEtapas(t, h)
	_, emailA := h.empresa("Uso Em Queda")
	_, emailB := h.empresa("Uso Saudavel")
	_, emailC := h.empresa("Uso Parou")
	tA, tB, tC := tenantDe(t, h, emailA), tenantDe(t, h, emailB), tenantDe(t, h, emailC)
	execSys(t, h, `UPDATE tenants SET created_at = now() - interval '90 days' WHERE id = ANY($1)`, []uuid.UUID{tA, tB, tC})
	// o cadastro registra «loja criada» no histórico (REG-75): o registro é do dia em que a empresa nasceu, não desta janela
	execSys(t, h, `UPDATE audit_log SET created_at = now() - interval '90 days' WHERE tenant_id = ANY($1)`, []uuid.UUID{tA, tB, tC})
	semear := func(tid uuid.UUID, email, entidade string, n int, quando string) {
		uid := usuarioPorEmail(t, h, email)
		execSys(t, h, `INSERT INTO audit_log (id, tenant_id, entidade, acao, ator_tipo, ator_id, ator_nome, canal, created_at)
			SELECT gen_random_uuid(), $1, $2, 'criar', 'usuario', $3, 'Alguém', 'web', now() - $4::interval - (g || ' minutes')::interval FROM generate_series(1, $5) g`, tid, entidade, uid, quando, n)
	}
	// A: 40 eventos nas 2 semanas anteriores, 10 nas últimas (queda de 75%); B: estável; C: 30 antes e nenhum depois
	semear(tA, emailA, "pedido", 40, "20 days")
	semear(tA, emailA, "nota_fiscal", 10, "1 day")
	semear(tB, emailB, "pedido", 40, "20 days")
	semear(tB, emailB, "lancamento", 38, "2 days")
	semear(tC, emailC, "boleto", 30, "20 days")

	var u struct {
		UsuariosHoje int `json:"usuarios_hoje"`
		Usuarios30   int `json:"usuarios_30_dias"`
		Empresas30   int `json:"empresas_30_dias"`
		Base         int `json:"empresas_ativas_ou_em_teste"`
		Modulos      []struct {
			Modulo  string
			Eventos int64
		}
		SemUso  []string `json:"sem_uso"`
		EmRisco []struct {
			Empresa  string
			QuedaPct int `json:"queda_pct"`
			Motivo   string
		} `json:"em_risco"`
		PorDia []struct{ Dia string } `json:"por_dia"`
	}
	r := dono.do("GET", "/v1/plataforma/uso", nil)
	expect(t, r, 200)
	r.JSON(&u)
	if len(u.EmRisco) != 2 || u.EmRisco[0].Empresa != "Uso Parou" || u.EmRisco[0].QuedaPct != 100 || u.EmRisco[1].Empresa != "Uso Em Queda" || u.EmRisco[1].QuedaPct != 75 {
		t.Fatalf("empresas em risco: %s", r.Body)
	}
	if !strings.Contains(u.EmRisco[1].Motivo, "75%") {
		t.Fatalf("motivo: %+v", u.EmRisco[1])
	}
	if u.Usuarios30 < 3 || u.Empresas30 < 3 || u.Base != 4 || len(u.PorDia) != 30 {
		t.Fatalf("uso: %s", r.Body)
	}
	if len(u.Modulos) < 3 || u.Modulos[0].Modulo != "Vendas" || u.Modulos[0].Eventos != 80 {
		t.Fatalf("módulos: %+v", u.Modulos)
	}
	achou := false
	for _, m := range u.SemUso {
		achou = achou || m == "Estoque"
		if m == "Vendas" || m == "Financeiro" || m == "Fiscal" {
			t.Fatalf("%s foi usado e não pode estar em «sem uso»", m)
		}
	}
	if !achou {
		t.Fatalf("Estoque ninguém usou: %v", u.SemUso)
	}
	// empresa suspensa sai da lista de risco
	execSys(t, h, `UPDATE tenants SET situacao = 'suspensa' WHERE id = $1`, tC)
	dono.do("GET", "/v1/plataforma/uso", nil).JSON(&u)
	if len(u.EmRisco) != 1 || u.EmRisco[0].Empresa != "Uso Em Queda" {
		t.Fatalf("suspensa não entra no risco: %+v", u.EmRisco)
	}
	// nada do conteúdo do histórico vaza
	if strings.Contains(string(r.Body), "Alguém") {
		t.Fatalf("o nome de quem agiu não pode aparecer: %s", r.Body)
	}
}

func TestPlataformaCustosEditaveisEMargemPorPlano(t *testing.T) {
	h := setupNegocio(t)
	dono := donoComDuasEtapas(t, h)
	outro, emailO := h.empresa("Custo Empresa Pro")
	tO := tenantDe(t, h, emailO)
	execSys(t, h, `UPDATE plataforma_config SET valor = '{"fixos":[],"usd_brl":5.5,"gb_brl":0,"mensagem_brl":0,"planos_brl":{"essencial":0,"pro":0,"plus":0}}' WHERE chave = 'custos'`)

	var c struct {
		Informado bool
		FixosBRL  float64 `json:"fixos_brl"`
		TotalBRL  float64 `json:"total_brl"`
		Alertas   []struct{ Titulo string }
		Planos    []struct {
			Plano     string
			Empresas  int      `json:"empresas_pagantes"`
			MargemPct *float64 `json:"margem_pct"`
			Prejuizo  bool
		}
		Empresas []struct {
			Empresa  string
			TotalBRL float64 `json:"total_brl"`
			IABRL    float64 `json:"ia_brl"`
		}
	}
	r := dono.do("GET", "/v1/plataforma/custos", nil)
	expect(t, r, 200)
	r.JSON(&c)
	if c.Informado || len(c.Alertas) == 0 {
		t.Fatalf("sem custos informados: %s", r.Body)
	}

	valido := map[string]any{"fixos": []map[string]any{{"chave": "vps", "nome": "VPS", "brl": 200}, {"chave": "dominio", "nome": "Domínio", "brl": 10}},
		"usd_brl": 5, "gb_brl": 0, "mensagem_brl": 0.1, "planos_brl": map[string]any{"essencial": 99, "pro": 150, "plus": 300}}
	corpo := func(cfg map[string]any, motivo string) map[string]any {
		return map[string]any{"config": cfg, "motivo": motivo}
	}
	// só o dono; motivo obrigatório; valores impossíveis recusados
	expect(t, outro.do("PUT", "/v1/plataforma/custos", corpo(valido, "tentando sem ser o dono")), 404)
	expect(t, dono.do("PUT", "/v1/plataforma/custos", corpo(valido, "curto")), 422)
	neg := map[string]any{"fixos": []map[string]any{{"chave": "vps", "nome": "VPS", "brl": -5}}, "usd_brl": 5, "gb_brl": 0, "mensagem_brl": 0, "planos_brl": map[string]any{"essencial": 0}}
	expect(t, dono.do("PUT", "/v1/plataforma/custos", corpo(neg, "valor negativo de teste")), 422)
	dup := map[string]any{"fixos": []map[string]any{{"chave": "vps", "nome": "VPS", "brl": 5}, {"chave": "vps", "nome": "Outra", "brl": 5}}, "usd_brl": 5, "gb_brl": 0, "mensagem_brl": 0, "planos_brl": map[string]any{}}
	expect(t, dono.do("PUT", "/v1/plataforma/custos", corpo(dup, "chave repetida de teste")), 422)
	plano := map[string]any{"fixos": []any{}, "usd_brl": 5, "gb_brl": 0, "mensagem_brl": 0, "planos_brl": map[string]any{"gold": 5}}
	expect(t, dono.do("PUT", "/v1/plataforma/custos", corpo(plano, "plano que não existe")), 422)

	expect(t, dono.do("PUT", "/v1/plataforma/custos", corpo(valido, "informei os custos do mês")), 200)

	// a empresa pagante do plano Pro gastou US$ 2 de IA neste mês: custo = infra (210/2 empresas vivas) + 2 × 5
	execSys(t, h, `UPDATE tenants SET situacao = 'ativa', plano = 'pro' WHERE id = $1`, tO)
	execSys(t, h, `INSERT INTO ia_gastos (id, tenant_id, dia, origem, estado, provedor, modelo, custo_microusd) VALUES (gen_random_uuid(), $1, (now() AT TIME ZONE 'America/Sao_Paulo')::date, 'assistente', 'liquidado', 'deepseek', 'deepseek-chat', 2000000)`, tO)
	r = dono.do("GET", "/v1/plataforma/custos", nil)
	r.JSON(&c)
	if !c.Informado || c.FixosBRL != 210 {
		t.Fatalf("custos: %s", r.Body)
	}
	var pro *struct {
		Plano     string
		Empresas  int      `json:"empresas_pagantes"`
		MargemPct *float64 `json:"margem_pct"`
		Prejuizo  bool
	}
	for i := range c.Planos {
		if c.Planos[i].Plano == "pro" {
			pro = &c.Planos[i]
		}
	}
	if pro == nil || pro.Empresas != 1 || pro.MargemPct == nil || pro.Prejuizo {
		t.Fatalf("plano pro: %s", r.Body)
	}
	// custo 105 + 10 = 115 contra 150: margem de 23,3%
	if *pro.MargemPct < 23 || *pro.MargemPct > 23.4 {
		t.Fatalf("margem do plano pro: %v", *pro.MargemPct)
	}
	// preço baixo demais: o plano passa a dar prejuízo
	valido["planos_brl"] = map[string]any{"essencial": 99, "pro": 50, "plus": 300}
	expect(t, dono.do("PUT", "/v1/plataforma/custos", corpo(valido, "baixei o preço do plano Pro")), 200)
	r = dono.do("GET", "/v1/plataforma/custos", nil)
	r.JSON(&c)
	prej := false
	for _, p := range c.Planos {
		prej = prej || (p.Plano == "pro" && p.Prejuizo)
	}
	if !prej {
		t.Fatalf("plano pro deveria dar prejuízo: %s", r.Body)
	}
	// a alteração ficou na auditoria, com o motivo e o antes e depois
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'config.custos' AND motivo <> '' AND dados ? 'antes' AND dados ? 'depois'`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("auditoria dos custos: %d %v", n, err)
	}
}

func TestPlataformaSegurancaSoNumerosEMascarado(t *testing.T) {
	h := setupNegocio(t)
	dono := donoComDuasEtapas(t, h)
	_, emailA := h.empresa("Seg Empresa A")
	_, emailB := h.empresa("Seg Empresa B")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	alerta := func(tid uuid.UUID, tipo, ip string, tent int, ha string) {
		execSys(t, h, `INSERT INTO seguranca_alertas (id, tenant_id, tipo, severidade, titulo, texto, detalhe, ip_mascarado, chave, janela, ocorrido_em)
			VALUES (gen_random_uuid(), $1, $2, 'alta', 'Titulo secreto de empresa', 'senha-forte-123 vazada aqui', jsonb_build_object('tentativas', $3::int), $4, gen_random_uuid()::text, 1, now() - $5::interval)`,
			tid, tipo, tent, ip, ha)
	}
	alerta(tA, "login_forca_bruta", "203.0.113.0/24", 20, "1 hour")
	alerta(tB, "login_forca_bruta", "203.0.113.0/24", 20, "2 hours")
	alerta(tA, "login_bloqueado", "198.51.100.0/24", 0, "3 hours")
	alerta(tA, "varredura_rotas", "198.51.100.0/24", 0, "30 hours")
	alerta(tA, "permissao_alterada", "192.0.2.0/24", 0, "1 hour") // não é ataque

	var s struct {
		ForcaBruta24h  int     `json:"forca_bruta_24h"`
		Tentativas24h  int     `json:"tentativas_24h"`
		Bloqueios24h   int     `json:"bloqueios_24h"`
		Varreduras24h  int     `json:"varreduras_24h"`
		UsuariosAtivos int     `json:"usuarios_ativos"`
		Usuarios2FA    int     `json:"usuarios_2fa"`
		Adocao         float64 `json:"adocao_2fa_pct"`
		Sessoes        int     `json:"sessoes_ativas"`
		EmpresasSem2FA int     `json:"empresas_sem_2fa"`
		Redes          []struct {
			Rede     string
			Alertas  int
			Empresas int
		} `json:"redes_suspeitas"`
		Empresas []struct {
			Empresa   string
			Alertas7d int `json:"alertas_7_dias"`
		}
		PorDia     []struct{ Dia string }    `json:"por_dia"`
		Varreduras struct{ Disponivel bool } `json:"varreduras_ci"`
	}
	r := dono.do("GET", "/v1/plataforma/seguranca", nil)
	expect(t, r, 200)
	r.JSON(&s)
	if s.ForcaBruta24h != 2 || s.Tentativas24h != 40 || s.Bloqueios24h != 1 || s.Varreduras24h != 0 {
		t.Fatalf("contagens: %s", r.Body)
	}
	if s.UsuariosAtivos != 3 || s.Usuarios2FA != 1 || s.Adocao < 33 || s.Adocao > 33.4 || s.EmpresasSem2FA != 2 || s.Sessoes < 3 {
		t.Fatalf("2FA e sessões: %s", r.Body)
	}
	if len(s.Redes) != 2 || s.Redes[0].Rede != "198.51.100.0/24" && s.Redes[0].Rede != "203.0.113.0/24" || len(s.PorDia) != 14 {
		t.Fatalf("redes: %s", r.Body)
	}
	var topo string
	if len(s.Empresas) > 0 {
		topo = s.Empresas[0].Empresa
	}
	if topo != "Seg Empresa A" {
		t.Fatalf("a empresa com mais avisos vem primeiro: %s", r.Body)
	}
	if s.Varreduras.Disponivel {
		t.Fatal("as varreduras da CI ainda não têm integração")
	}
	for _, proibido := range []string{"Titulo secreto", "senha-forte-123", "@", "203.0.113.5"} {
		if strings.Contains(string(r.Body), proibido) {
			t.Fatalf("a tela de segurança vazou %q: %s", proibido, r.Body)
		}
	}
}

func TestPlataformaIntegracoesSemSegredos(t *testing.T) {
	h := setupNegocio(t)
	dono := donoComDuasEtapas(t, h)
	_, emailA := h.empresa("Integra Empresa A")
	_, emailB := h.empresa("Integra Empresa B")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	lA, lB := lojaDoTenant(t, h, tA), lojaDoTenant(t, h, tB)
	// A: canal de venda com o token do canal vencendo em 5 dias; B: canal bom e webhook falhando (URL e segredo nunca saem)
	var conta uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO mkt_contas (tenant_id, canal, apelido, loja_id, ext_conta_id, ultima_sync_em) VALUES ($1, 'mercadolivre', 'Apelido Secreto', $2, 'ext-1', now() - interval '4 minutes') RETURNING id`, tA, lA).Scan(&conta); err != nil {
		t.Fatal(err)
	}
	execSys(t, h, `INSERT INTO mkt_credenciais (tenant_id, conta_id, access_cifrado, refresh_cifrado, expira_em, refresh_expira_em) VALUES ($1, $2, '\xdeadbeef', '\xcafebabe', now() + interval '1 hour', now() + interval '5 days')`, tA, conta)
	var conta2 uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO mkt_contas (tenant_id, canal, loja_id, ext_conta_id, ultima_sync_em) VALUES ($1, 'shopee', $2, 'ext-2', now() - interval '1 minute') RETURNING id`, tB, lB).Scan(&conta2); err != nil {
		t.Fatal(err)
	}
	execSys(t, h, `INSERT INTO mkt_credenciais (tenant_id, conta_id, access_cifrado, refresh_cifrado, expira_em, refresh_expira_em) VALUES ($1, $2, '\x01', '\x02', now() + interval '1 hour', now() + interval '90 days')`, tB, conta2)
	execSys(t, h, `INSERT INTO webhooks (id, tenant_id, nome, url, eventos, segredo_cifrado, falhas_seguidas, ultima_entrega_em) VALUES (gen_random_uuid(), $1, 'ERP interno', 'https://cliente.example/hook-secreto?token=abc123', '{*}', '\x00', 4, now() - interval '2 hours')`, tB)
	// canal desconectado não conta
	execSys(t, h, `INSERT INTO mkt_contas (tenant_id, canal, loja_id, ext_conta_id, situacao) VALUES ($1, 'shopee', $2, 'ext-3', 'desconectada')`, tA, lA)

	var in struct {
		Total            int
		Conectadas       int
		ComProblema      int `json:"com_problema"`
		TokensVencendo   int `json:"tokens_vencendo"`
		WebhooksFalhando int `json:"webhooks_falhando"`
		Itens            []struct {
			Empresa  string
			Tipo     string
			Nome     string
			Estado   string
			Situacao string
			Aviso    string
			Dias     *int `json:"dias_para_expirar"`
		}
	}
	r := dono.do("GET", "/v1/plataforma/integracoes", nil)
	expect(t, r, 200)
	r.JSON(&in)
	if in.Total != 3 || in.Conectadas != 1 || in.ComProblema != 2 || in.TokensVencendo != 1 || in.WebhooksFalhando != 1 {
		t.Fatalf("resumo: %s", r.Body)
	}
	if in.Itens[0].Situacao != "critico" || in.Itens[0].Tipo != "webhook" || in.Itens[1].Situacao != "atencao" || in.Itens[1].Nome != "mercadolivre" || in.Itens[1].Dias == nil || *in.Itens[1].Dias != 4 {
		t.Fatalf("ordem (problemas primeiro): %s", r.Body)
	}
	for _, proibido := range []string{"hook-secreto", "abc123", "deadbeef", "cafebabe", "Apelido Secreto", "ext-1", "ERP interno"} {
		if strings.Contains(string(r.Body), proibido) {
			t.Fatalf("a tela de integrações vazou %q: %s", proibido, r.Body)
		}
	}
	// a leitura entre empresas foi auditada uma vez só, mesmo abrindo a tela de novo
	dono.do("GET", "/v1/plataforma/integracoes", nil)
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'console.ler' AND alvo_nome = 'integracoes' AND ator_email = $1`, emailDono).Scan(&n); err != nil || n != 1 {
		t.Fatalf("auditoria da leitura: %d %v", n, err)
	}
}

func TestPlataformaSuporteFilaRespostaEEmail(t *testing.T) {
	h := setupNegocio(t)
	dono := donoComDuasEtapas(t, h)
	a, emailA := h.empresa("Suporte Empresa A")
	b, _ := h.empresa("Suporte Empresa B")
	memoria := h.app.Mail.(*mail.Memoria)

	// só quem está logado reporta; relato curto demais é recusado
	expect(t, h.anon().do("POST", "/v1/suporte/chamados", map[string]any{"mensagem": "algo deu errado"}), 401)
	expect(t, a.do("POST", "/v1/suporte/chamados", map[string]any{"mensagem": "x"}), 422)
	r := a.do("POST", "/v1/suporte/chamados", map[string]any{"mensagem": "Cupom não imprime\nJá tentei duas vezes e nada.", "origem_id": "abc123"})
	expect(t, r, 201)
	var ch struct {
		ID, Assunto, Estado string
		Numero              int64
	}
	r.JSON(&ch)
	if ch.Assunto != "Cupom não imprime" || ch.Estado != "aberto" || ch.Numero < 1 {
		t.Fatalf("chamado: %s", r.Body)
	}
	// reenviar o mesmo relato não abre outro
	r = a.do("POST", "/v1/suporte/chamados", map[string]any{"mensagem": "Cupom não imprime\nJá tentei duas vezes e nada.", "origem_id": "abc123"})
	expect(t, r, 201)
	var de struct{ ID string }
	r.JSON(&de)
	if de.ID != ch.ID {
		t.Fatalf("o relato repetido abriu outro chamado: %s", r.Body)
	}
	if n := contar(t, h, `SELECT count(*) FROM suporte_chamados`); n != 1 {
		t.Fatalf("chamados gravados: %d", n)
	}
	// a empresa B não vê o chamado da A
	var minhas []struct{ ID string }
	b.do("GET", "/v1/suporte/chamados", nil).JSON(&minhas)
	if len(minhas) != 0 {
		t.Fatalf("a empresa B vê o chamado da A: %+v", minhas)
	}

	// o dono vê a fila, sem o e-mail de quem reportou
	var fila struct {
		Abertos int
		Itens   []struct{ ID, Empresa, Estado, Autor string }
	}
	r = dono.do("GET", "/v1/plataforma/suporte", nil)
	expect(t, r, 200)
	r.JSON(&fila)
	if fila.Abertos != 1 || len(fila.Itens) != 1 || fila.Itens[0].Empresa != "Suporte Empresa A" {
		t.Fatalf("fila: %s", r.Body)
	}
	if strings.Contains(string(r.Body), emailA) {
		t.Fatalf("o e-mail de quem reportou não vai para a tela: %s", r.Body)
	}
	r = dono.do("GET", "/v1/plataforma/suporte/"+ch.ID, nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "Já tentei duas vezes") || strings.Contains(string(r.Body), emailA) {
		t.Fatalf("conversa: %s", r.Body)
	}
	expect(t, dono.do("GET", "/v1/plataforma/suporte/"+uuid.NewString(), nil), 404)

	// responder: marca respondido, audita e manda e-mail a quem reportou
	expect(t, dono.do("POST", "/v1/plataforma/suporte/"+ch.ID+"/respostas", map[string]any{"texto": "x"}), 422)
	n0 := len(memoria.Todas())
	r = dono.do("POST", "/v1/plataforma/suporte/"+ch.ID+"/respostas", map[string]any{"texto": "Reinicie a impressora e tente de novo, por favor."})
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), `"respondido"`) {
		t.Fatalf("estado: %s", r.Body)
	}
	var enviou bool
	dbtest.Esperar(t, func() bool {
		for _, m := range memoria.Todas()[n0:] {
			enviou = enviou || (m.Para == emailA && strings.Contains(m.Corpo, "Reinicie a impressora"))
		}
		return enviou
	}, 2*time.Second, func() string { return "a resposta não foi enviada por e-mail a quem reportou" })
	// a empresa A vê a resposta
	var meus []struct {
		Estado    string
		Mensagens []struct{ Autor, Texto string }
	}
	a.do("GET", "/v1/suporte/chamados", nil).JSON(&meus)
	if len(meus) != 1 || meus[0].Estado != "respondido" || len(meus[0].Mensagens) != 2 || meus[0].Mensagens[1].Autor != "plataforma" {
		t.Fatalf("a empresa não vê a resposta: %+v", meus)
	}
	// resolver e reabrir
	expect(t, dono.do("POST", "/v1/plataforma/suporte/"+ch.ID+"/resolucao", map[string]any{"resolvido": true}), 200)
	dono.do("GET", "/v1/plataforma/suporte?estado=resolvido", nil).JSON(&fila)
	if len(fila.Itens) != 1 {
		t.Fatalf("resolvidos: %+v", fila)
	}
	expect(t, dono.do("POST", "/v1/plataforma/suporte/"+ch.ID+"/resolucao", map[string]any{"resolvido": false}), 200)
	// a empresa não responde nem resolve pelo console
	expect(t, a.do("POST", "/v1/plataforma/suporte/"+ch.ID+"/respostas", map[string]any{"texto": "eu mesmo respondo"}), 404)
	// auditoria
	for _, acao := range []string{"suporte.responder", "suporte.resolver", "suporte.reabrir"} {
		if n := contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = $1 AND empresa_id IS NOT NULL`, acao); n != 1 {
			t.Fatalf("auditoria %s: %d", acao, n)
		}
	}
	// limite de relatos por pessoa por dia
	for i := 0; i < 19; i++ {
		expect(t, a.do("POST", "/v1/suporte/chamados", map[string]any{"mensagem": fmt.Sprintf("relato número %d", i)}), 201)
	}
	expect(t, a.do("POST", "/v1/suporte/chamados", map[string]any{"mensagem": "relato de excesso"}), 409)
}

func TestPlataformaAvisosParaTodasOuAlgumasEmpresas(t *testing.T) {
	h := setupNegocio(t)
	dono := donoComDuasEtapas(t, h)
	a, emailA := h.empresa("Aviso Empresa A")
	b, emailB := h.empresa("Aviso Empresa B")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	_ = tA
	vigentes := func(c *client) []string {
		var l []struct{ Titulo string }
		expect(t, c.do("GET", "/v1/avisos-plataforma", nil), 200)
		c.do("GET", "/v1/avisos-plataforma", nil).JSON(&l)
		var t []string
		for _, x := range l {
			t = append(t, x.Titulo)
		}
		return t
	}
	if len(vigentes(a)) != 0 {
		t.Fatal("sem avisos publicados a lista é vazia")
	}
	fim := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	novo := func(c *client, corpo map[string]any) resp { return c.do("POST", "/v1/plataforma/avisos", corpo) }

	// só o dono publica, com motivo e fim válido
	base := map[string]any{"titulo": "Manutenção programada", "texto": "O sistema fica fora do ar das 02h às 03h.", "nivel": "manutencao", "termina_em": fim, "alvo": "todas", "motivo": "janela de manutenção do banco"}
	expect(t, novo(a, base), 404)
	curto := map[string]any{}
	for k, v := range base {
		curto[k] = v
	}
	curto["motivo"] = "curto"
	expect(t, novo(dono, curto), 422)
	passado := map[string]any{}
	for k, v := range base {
		passado[k] = v
	}
	passado["termina_em"] = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	expect(t, novo(dono, passado), 422)
	semEmpresas := map[string]any{}
	for k, v := range base {
		semEmpresas[k] = v
	}
	semEmpresas["alvo"] = "algumas"
	expect(t, novo(dono, semEmpresas), 422)
	semEmpresas["empresas"] = []string{uuid.NewString()}
	expect(t, novo(dono, semEmpresas), 422) // empresa que não existe

	r := novo(dono, base)
	expect(t, r, 201)
	var todas struct{ ID, Estado string }
	r.JSON(&todas)
	if todas.Estado != "no_ar" {
		t.Fatalf("estado: %s", r.Body)
	}
	if got := vigentes(a); len(got) != 1 || got[0] != "Manutenção programada" {
		t.Fatalf("empresa A: %v", got)
	}
	if got := vigentes(b); len(got) != 1 {
		t.Fatalf("empresa B: %v", got)
	}

	// um aviso só para a B
	so := map[string]any{"titulo": "Novidade só para a B", "texto": "Liberamos o novo módulo para vocês.", "nivel": "info", "termina_em": fim, "alvo": "algumas", "empresas": []string{tB.String()}, "motivo": "liberação antecipada do módulo"}
	r = novo(dono, so)
	expect(t, r, 201)
	var soB struct{ ID string }
	r.JSON(&soB)
	if got := vigentes(a); len(got) != 1 {
		t.Fatalf("a empresa A não pode ver o aviso da B: %v", got)
	}
	if got := vigentes(b); len(got) != 2 {
		t.Fatalf("a empresa B vê os dois: %v", got)
	}
	// agendado para depois: ainda não aparece
	fut := map[string]any{}
	for k, v := range base {
		fut[k] = v
	}
	fut["titulo"] = "Aviso do futuro"
	fut["inicio_em"] = time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	r = novo(dono, fut)
	expect(t, r, 201)
	if !strings.Contains(string(r.Body), `"agendado"`) {
		t.Fatalf("agendado: %s", r.Body)
	}
	if got := vigentes(a); len(got) != 1 {
		t.Fatalf("o aviso agendado não pode aparecer: %v", got)
	}

	// listar no console e encerrar
	var l []struct{ Titulo, Estado string }
	dono.do("GET", "/v1/plataforma/avisos", nil).JSON(&l)
	if len(l) != 3 {
		t.Fatalf("avisos no console: %+v", l)
	}
	expect(t, dono.do("POST", "/v1/plataforma/avisos/"+soB.ID+"/encerrar", map[string]any{"motivo": "curto"}), 422)
	expect(t, a.do("POST", "/v1/plataforma/avisos/"+soB.ID+"/encerrar", map[string]any{"motivo": "empresa comum tentando encerrar"}), 404)
	expect(t, dono.do("POST", "/v1/plataforma/avisos/"+soB.ID+"/encerrar", map[string]any{"motivo": "o módulo já foi liberado a todos"}), 204)
	expect(t, dono.do("POST", "/v1/plataforma/avisos/"+soB.ID+"/encerrar", map[string]any{"motivo": "encerrar de novo não existe"}), 404)
	if got := vigentes(b); len(got) != 1 {
		t.Fatalf("depois de encerrar: %v", got)
	}
	// empresa suspensa não lê nada (o acesso cai); e a auditoria tem criar e encerrar
	if n := contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE acao IN ('aviso.criar', 'aviso.encerrar')`); n != 4 {
		t.Fatalf("auditoria dos avisos: %d", n)
	}
}

func TestIsolamentoSuporteEAvisosDaPlataforma(t *testing.T) {
	h := setupNegocio(t)
	ctx := context.Background()
	a, emailA := h.empresa("Iso Suporte A")
	_, emailB := h.empresa("Iso Suporte B")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	uA := usuarioPorEmail(t, h, emailA)
	var chA uuid.UUID
	expect(t, a.do("POST", "/v1/suporte/chamados", map[string]any{"mensagem": "relato da empresa A"}), 201)
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM suporte_chamados WHERE tenant_id = $1`, tA).Scan(&chA); err != nil {
		t.Fatal(err)
	}

	for _, tabela := range []string{"suporte_chamados", "suporte_mensagens"} {
		// a empresa B não enxerga as linhas da A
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
		// nem grava com o tenant da A
		txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			if tabela == "suporte_chamados" {
				_, err = tx.Exec(ctx, `INSERT INTO suporte_chamados (id, tenant_id, user_id, autor_nome, autor_email, assunto) VALUES (gen_random_uuid(), $1, $2, 'x', 'x@nitrous.test', 'x')`, tA, uA)
			} else {
				_, err = tx.Exec(ctx, `INSERT INTO suporte_mensagens (id, tenant_id, chamado_id, autor, texto) VALUES (gen_random_uuid(), $1, $2, 'empresa', 'x')`, tA, chA)
			}
			if err == nil {
				return fmt.Errorf("a empresa B gravou em %s com o tenant da A", tabela)
			}
			return nil
		})
		// a tabela existe com tenant_id e RLS ligado
		var rls bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT relrowsecurity FROM pg_class WHERE relname = $1`, tabela).Scan(&rls); err != nil || !rls {
			t.Fatalf("%s sem RLS (%v)", tabela, err)
		}
	}
	// a empresa não apaga nem edita chamado (só insere e lê)
	for _, sql := range []string{`DELETE FROM suporte_chamados`, `UPDATE suporte_chamados SET assunto = 'y'`, `DELETE FROM suporte_mensagens`} {
		txEmpresa(t, h, tA, false, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, sql); err == nil {
				return fmt.Errorf("a empresa executou: %s", sql)
			}
			return nil
		})
	}
	// o papel da aplicação não toca na tabela de avisos da plataforma
	if err := h.api.AppTx(ctx, func(tx pgx.Tx) error { _, e := tx.Exec(ctx, `SELECT * FROM plataforma_avisos`); return e }); err == nil {
		t.Fatal("o papel da aplicação leu plataforma_avisos")
	}
	var tem bool
	if err := h.db.Sys.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'plataforma_avisos' AND column_name = 'tenant_id')`).Scan(&tem); err != nil || tem {
		t.Fatalf("plataforma_avisos não tem tenant_id (%v)", err)
	}
}

func TestIsolamentoConsoleNegocioSoPorFuncoes(t *testing.T) {
	h := setupNegocio(t)
	ctx := context.Background()
	// o nitrous_sys não lê nenhuma tabela de empresa que a fase 2 usa; só executa as funções com colunas fixas
	for _, tabela := range []string{"suporte_chamados", "suporte_mensagens", "audit_log", "mkt_contas", "mkt_credenciais", "webhooks", "webhook_entregas", "itens"} {
		if _, err := h.api.Sys.Exec(ctx, `SELECT * FROM `+tabela+` LIMIT 1`); err == nil {
			t.Fatalf("o nitrous_sys leu %s sem passar por função", tabela)
		}
	}
	for _, col := range []struct{ tabela, coluna string }{{"banco_api_conexoes", "client_secret_cifrado"}, {"banco_api_conexoes", "certificado_cifrado"}, {"seguranca_alertas", "detalhe"}, {"seguranca_alertas", "ip_mascarado"}} {
		var ok bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT has_column_privilege('nitrous_sys', $1, $2, 'SELECT')`, col.tabela, col.coluna).Scan(&ok); err != nil || ok {
			t.Fatalf("o nitrous_sys lê %s.%s (%v)", col.tabela, col.coluna, err)
		}
	}
	// toda função app_console_*: SECURITY DEFINER com search_path fixo, só o nitrous_sys executa, o papel da aplicação e o público não
	rows, err := h.db.Sys.Query(ctx, `SELECT p.oid::regprocedure::text, p.prosecdef, coalesce(array_to_string(p.proconfig, ','), ''),
		has_function_privilege('nitrous_sys', p.oid, 'EXECUTE'), has_function_privilege('nitrous_app', p.oid, 'EXECUTE')
		FROM pg_proc p WHERE p.pronamespace = 'public'::regnamespace AND p.proname LIKE 'app_console_%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var nome, cfg string
		var def, sys, app bool
		if err := rows.Scan(&nome, &def, &cfg, &sys, &app); err != nil {
			t.Fatal(err)
		}
		n++
		if !def || !strings.Contains(cfg, "search_path") || !sys || app {
			t.Fatalf("%s: security definer=%v config=%q sys=%v app=%v", nome, def, cfg, sys, app)
		}
	}
	if n < 20 {
		t.Fatalf("esperava as funções da fase 1 e da fase 2, achei %d", n)
	}
	// as funções devolvem só colunas fixas: a de integrações não tem coluna de segredo, URL ou texto
	cols, err := h.db.Sys.Query(ctx, `SELECT unnest(string_to_array(pg_get_function_result('app_console_integracoes'::regproc), ','))`)
	if err != nil {
		t.Fatal(err)
	}
	defer cols.Close()
	for cols.Next() {
		var c string
		_ = cols.Scan(&c)
		for _, proibido := range []string{"url", "segredo", "token", "cifrado", "erro", "apelido"} {
			if strings.Contains(strings.ToLower(c), proibido) {
				t.Fatalf("a função de integrações devolve %q", c)
			}
		}
	}
}
