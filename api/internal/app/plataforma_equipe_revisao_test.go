package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/config"
)

// CD-44, revisão: o que as rotas liberadas devolvem a quem não é dono.

// membroNaEquipe cria o usuário na empresa do dono, com duas etapas, já no papel pedido.
func membroNaEquipe(t *testing.T, h *harness, dono *client, grupo, papel string) (*client, string) {
	t.Helper()
	pessoa, email := pessoaDaEmpresa(t, h, dono, grupo)
	ligarDuasEtapas(t, h, pessoa)
	incluirNaBase(t, h, email, papel)
	return pessoa, email
}

// B1: código e link de cupom são segredo de quem resgata; o financeiro não os recebe nem os descobre pela busca.
func TestPlataformaEquipeFinanceiroNaoVeCodigoDeCupom(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { consoleCfg(c); c.Console.Equipe = true })
	limpar := func() {
		if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_auditoria, plataforma_equipe, plataforma_cupom_usos, plataforma_cupons`); err != nil {
			t.Fatal(err)
		}
	}
	limpar()
	t.Cleanup(limpar)
	dono := cadastroComEmail(t, h, "Empresa do Dono", emailDono)
	seg, _ := ligarDuasEtapas(t, h, dono)
	c := &cuponsTeste{h: h, dono: dono, segredo: seg}
	c.cupom(map[string]any{"tipo": "percentual", "percentual": "10", "meses": 3, "codigo": "SEGREDO10"})
	c.cupom(map[string]any{"tipo": "liberacao", "plano": "plus", "sem_prazo": true, "max_usos": 5})
	var codigos []string
	rows, err := h.db.Sys.Query(context.Background(), `SELECT codigo FROM plataforma_cupons`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		codigos = append(codigos, s)
	}
	rows.Close()
	pessoa, _ := membroNaEquipe(t, h, dono, "Equipe Financeiro", "financeiro")

	total := func(cl *client, q string) float64 {
		r := cl.do("GET", "/v1/plataforma/cupons?q="+q, nil)
		expect(t, r, 200)
		return r.M()["total"].(float64)
	}
	r := pessoa.do("GET", "/v1/plataforma/cupons?ordem=codigo", nil)
	expect(t, r, 200)
	if r.M()["total"].(float64) != 2 || strings.Contains(string(r.Body), "#cupom=") {
		t.Fatalf("lista do financeiro: %s", r.Body)
	}
	for _, cod := range codigos {
		if strings.Contains(string(r.Body), cod) {
			t.Fatalf("o financeiro recebeu o código %s", cod)
		}
		if n := total(pessoa, cod[:5]); n != 0 {
			t.Fatalf("a busca do financeiro revela o código %s (%v)", cod, n)
		}
		if n := total(dono, cod[:5]); n != 1 {
			t.Fatalf("o dono continua buscando pelo código %s: %v", cod, n)
		}
	}
	r = dono.do("GET", "/v1/plataforma/cupons", nil)
	if !strings.Contains(string(r.Body), "SEGREDO10") || !strings.Contains(string(r.Body), "#cupom=") {
		t.Fatalf("o dono continua vendo código e link: %s", r.Body)
	}
}

// B2: a ficha da empresa não leva ao suporte as ações e os motivos do dono.
func TestPlataformaEquipeSuporteNaoVeAuditoriaDoDono(t *testing.T) {
	h, dono := setupEquipe(t, true)
	outra, _ := h.empresa("Ficha do Suporte")
	var me map[string]any
	outra.do("GET", "/v1/auth/me", nil).JSON(&me)
	var empresa string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM tenants WHERE nome = 'Ficha do Suporte' ORDER BY created_at DESC LIMIT 1`).Scan(&empresa); err != nil {
		t.Fatal(err)
	}
	const motivo = "Motivo reservado do proprietário"
	expect(t, dono.do("POST", "/v1/plataforma/empresas/"+empresa+"/acoes", map[string]any{"acao": "estender_teste", "dias": 7, "motivo": motivo}), 200)
	pessoa, _ := membroNaEquipe(t, h, dono, "Equipe Suporte", "suporte")

	r := pessoa.do("GET", "/v1/plataforma/empresas/"+empresa, nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), motivo) || strings.Contains(string(r.Body), `"console"`) {
		t.Fatalf("o suporte recebeu a auditoria do dono: %s", r.Body)
	}
	r = dono.do("GET", "/v1/plataforma/empresas/"+empresa, nil)
	if !strings.Contains(string(r.Body), motivo) {
		t.Fatalf("o dono continua vendo o histórico: %s", r.Body)
	}
}

// N2 e N3: ideias sem comentários nem anexos; visão geral sem os prazos da agenda.
func TestPlataformaEquipeSemConteudoDeTelasDoDono(t *testing.T) {
	h, dono := setupEquipe(t, true)
	ctx := context.Background()
	id := uuid.New()
	for _, q := range []string{`TRUNCATE plataforma_ideias CASCADE`, `TRUNCATE plataforma_prazos`} {
		if _, err := h.db.Sys.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO plataforma_ideias (id, titulo, estado, issue_numero, imagem, audio, criado_em, atualizado_em)
		VALUES ($1, 'Ideia com anexos', 'aprovada', 987654, 'imagem-reservada.png', 'audio-reservado.ogg', now(), now())`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO plataforma_prazos (id, tipo, titulo, vence_em, dia_base, criado_em, atualizado_em)
		VALUES (gen_random_uuid(), 'chave', 'Chave reservada do servidor', current_date - 2, 1, now(), now())`); err != nil {
		t.Fatal(err)
	}
	pessoa, _ := membroNaEquipe(t, h, dono, "Equipe Leitura", "leitura")
	r := dono.do("GET", "/v1/plataforma/visao-geral", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "Chave reservada do servidor") {
		t.Fatalf("o dono continua vendo o prazo: %s", r.Body)
	}
	r = pessoa.do("GET", "/v1/plataforma/visao-geral", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "Chave reservada") {
		t.Fatalf("somente leitura vê o prazo: %s", r.Body)
	}

	trocarPapelNaBase(t, h, "suporte")
	r = pessoa.do("GET", "/v1/plataforma/ideias/"+id.String(), nil)
	expect(t, r, 200)
	var ideia struct {
		Imagem, Audio string
		Respostas     []json.RawMessage `json:"respostas"`
		Disponiveis   bool              `json:"respostas_disponiveis"`
	}
	r.JSON(&ideia)
	if ideia.Imagem != "" || ideia.Audio != "" || len(ideia.Respostas) != 0 || !ideia.Disponiveis {
		t.Fatalf("ideia do suporte: %s", r.Body)
	}
	r = dono.do("GET", "/v1/plataforma/ideias/"+id.String(), nil)
	if !strings.Contains(string(r.Body), "imagem-reservada.png") {
		t.Fatalf("o dono continua vendo o anexo: %s", r.Body)
	}
}

// N1: com o Cloudflare Access conferido, a pessoa da equipe só entra na conta do mesmo e-mail; o dono segue como antes.
func TestPlataformaEquipeEmailDoAccess(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.Console.Equipe = true
		c.Console.Host, c.Console.CFAccessTeam, c.Console.CFAccessAUD = "console.nitrous.test", "time.cloudflareaccess.com", "aud-123"
	})
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_auditoria, plataforma_equipe`); err != nil {
		t.Fatal(err)
	}
	dono := donoComDuasEtapas(t, h)
	_, email := membroNaEquipe(t, h, dono, "Equipe Access", "leitura")
	eu := func(conta, doAccess string) error {
		var id, sessao uuid.UUID
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT u.id, t.id FROM users u JOIN refresh_tokens t ON t.user_id = u.id WHERE u.email = $1 ORDER BY t.created_at DESC LIMIT 1`, conta).Scan(&id, &sessao); err != nil {
			t.Fatal(err)
		}
		ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "usuario", UserID: id, FamiliaSessao: sessao})
		// o portão só aceita a equipe numa rota. O pedido é montado aqui porque o teste não assina um JWT das chaves do Cloudflare
		_, err := h.app.Plataforma.Eu(plataforma.NaRotaDoConsole(authctx.WithEmailDoAccess(ctx, doAccess), "plataforma-eu"))
		return err
	}
	if err := eu(email, strings.ToUpper(email)); err != nil {
		t.Fatalf("mesmo e-mail: %v", err)
	}
	for _, outro := range []string{"outra.pessoa@nitrous.test", "", emailDono} {
		if err := eu(email, outro); err == nil {
			t.Fatalf("e-mail do Access %q abriu a conta da equipe", outro)
		}
	}
	if err := eu(emailDono, "outra.pessoa@nitrous.test"); err != nil {
		t.Fatalf("o dono segue como antes: %v", err)
	}
}

// N7: conta desativada, ou empresa sem conta dona ativa, é recusada e aparece como «conta sem acesso».
func TestPlataformaEquipeContaInvalida(t *testing.T) {
	h, dono := setupEquipe(t, true)
	pessoa, email := membroNaEquipe(t, h, dono, "Equipe Desativada", "leitura")
	outra, _ := h.empresa("Sem Conta Dona")
	var me map[string]any
	outra.do("GET", "/v1/auth/me", nil).JSON(&me)
	expect(t, pessoa.do("GET", "/v1/plataforma/eu", nil), 200)

	recusada := func(quando string) {
		t.Helper()
		if st := pessoa.do("GET", "/v1/plataforma/eu", nil).Status; st != 401 && st != 404 {
			t.Fatalf("%s: %d", quando, st)
		}
	}
	ativar := func(conta string, ativo bool) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE users SET ativo = $2 WHERE email = $1`, conta, ativo); err != nil {
			t.Fatal(err)
		}
	}
	ativar(email, false)
	recusada("usuário desativado")
	r := dono.do("GET", "/v1/plataforma/equipe", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), `"conta_valida":false`) {
		t.Fatalf("conta desativada: %s", r.Body)
	}
	ativar(email, true)
	ativar(emailDono, false)
	recusada("empresa sem conta dona ativa")
	ativar(emailDono, true)
}
