package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"nitrous/api/internal/platform/mail"
)

// EMP-03: o dono cria uma empresa pelo console. Mesma criação do cadastro público, sem senha; o administrador recebe o convite.

const cnpjNovaEmpresa = "11.222.333/0001-81"

func corpoNovaEmpresa(email string, extra map[string]any) map[string]any {
	c := map[string]any{
		"razao_social": "Mercearia Console Ltda", "nome_fantasia": "Mercearia Console", "cnpj": cnpjNovaEmpresa, "ie": "123456789", "crt": 1,
		"cep": "40000-000", "logradouro": "Rua das Flores", "numero": "10", "bairro": "Centro", "cidade": "Salvador", "uf": "ba", "codigo_municipio": "2927408",
		"plano": "pro", "teste_dias": 21, "admin_nome": "Ana Admin", "admin_email": email, "motivo": "cliente fechou contrato por telefone",
	}
	for k, v := range extra {
		c[k] = v
	}
	return c
}

type enviadorQueFalha struct{}

func (enviadorQueFalha) Ativo() bool                            { return true }
func (enviadorQueFalha) Enviar(context.Context, mail.Msg) error { return errors.New("smtp fora do ar") }

func TestPlataformaCriarEmpresaConvidaAdministrador(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	memoria := h.app.Mail.(*mail.Memoria)
	email := "ana@criar.nitrous.test"
	n0 := len(memoria.Todas())

	r := dono.do("POST", "/v1/plataforma/empresas", corpoNovaEmpresa(email, nil))
	expect(t, r, 201)
	m := r.M()
	if m["plano"] != "pro" || m["situacao"] != "teste" || m["razao_social"] != "Mercearia Console Ltda" || m["uf"] != "BA" || m["admin_email"] != email {
		t.Fatalf("empresa criada: %s", r.Body)
	}
	if m["teste_ate"] == nil {
		t.Fatalf("sem fim do teste: %s", r.Body)
	}
	id := m["id"].(string)

	// 21 dias de teste gravados
	var dias int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT round(extract(epoch FROM teste_ate - created_at) / 86400)::int FROM tenants WHERE id = $1`, id).Scan(&dias); err != nil || dias != 21 {
		t.Fatalf("dias de teste: %d %v", dias, err)
	}
	// dados fiscais mínimos e primeira loja
	var cnpj, fantasia, ie, cidade, ibge string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT l.cnpj, f.fantasia, f.ie, f.cidade, f.codigo_municipio FROM lojas l JOIN fiscal_lojas f ON f.loja_id = l.id WHERE l.tenant_id = $1`, id).
		Scan(&cnpj, &fantasia, &ie, &cidade, &ibge); err != nil || cnpj != "11222333000181" || fantasia != "Mercearia Console" || ie != "123456789" || cidade != "Salvador" || ibge != "2927408" {
		t.Fatalf("loja/fiscal: %s %s %s %s %s %v", cnpj, fantasia, ie, cidade, ibge, err)
	}
	// o convite saiu, com link de definição de senha
	var convite *mail.Msg
	for _, msg := range memoria.Todas()[n0:] {
		if msg.Para == email && strings.Contains(msg.Corpo, "/redefinir-senha?token=") {
			mm := msg
			convite = &mm
		}
	}
	if convite == nil {
		t.Fatal("faltou o e-mail do convite")
	}
	// o administrador define a senha pelo link e entra
	tok := reTokenRedefinicao.FindStringSubmatch(convite.Corpo)
	if tok == nil {
		t.Fatalf("convite sem token: %s", convite.Corpo)
	}
	expect(t, redefinir(h, tok[1], "senha-forte-123"), 204)
	expect(t, h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"}), 200)

	// auditado (sem o e-mail por inteiro) e na linha do tempo
	var acao, motivo, dados string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT acao, motivo, dados::text FROM plataforma_auditoria WHERE empresa_id = $1`, id).Scan(&acao, &motivo, &dados); err != nil {
		t.Fatal(err)
	}
	if acao != "empresa.criar" || !strings.Contains(motivo, "contrato") || strings.Contains(dados, email) {
		t.Fatalf("auditoria: %s %s %s", acao, motivo, dados)
	}
	if !strings.Contains(string(dono.do("GET", "/v1/plataforma/empresas/"+id, nil).Body), "Empresa criada") {
		t.Fatal("linha do tempo sem «Empresa criada»")
	}
}

func TestPlataformaCriarEmpresaRecusas(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	comum, _ := h.empresa("Empresa Comum Criar")
	email := "recusas@criar.nitrous.test"

	// quem não é dono: 404 (como o resto do console); sem login: 401
	expect(t, comum.do("POST", "/v1/plataforma/empresas", corpoNovaEmpresa(email, nil)), 404)
	expect(t, h.anon().do("POST", "/v1/plataforma/empresas", corpoNovaEmpresa(email, nil)), 401)

	expect(t, dono.do("POST", "/v1/plataforma/empresas", corpoNovaEmpresa(email, map[string]any{"cnpj": "11.111.111/0001-11"})), 422)
	expect(t, dono.do("POST", "/v1/plataforma/empresas", corpoNovaEmpresa(email, map[string]any{"motivo": "curto"})), 422)
	expect(t, dono.do("POST", "/v1/plataforma/empresas", corpoNovaEmpresa(email, map[string]any{"plano": "inexistente"})), 422)
	expect(t, dono.do("POST", "/v1/plataforma/empresas", corpoNovaEmpresa(email, map[string]any{"teste_dias": 200})), 422)
	// e-mail que já tem cadastro
	expect(t, dono.do("POST", "/v1/plataforma/empresas", corpoNovaEmpresa(emailDono, nil)), 422)

	// CNPJ já em uso: a segunda criação é recusada com mensagem clara
	expect(t, dono.do("POST", "/v1/plataforma/empresas", corpoNovaEmpresa(email, nil)), 201)
	r := dono.do("POST", "/v1/plataforma/empresas", corpoNovaEmpresa("outro@criar.nitrous.test", map[string]any{"cnpj": "11222333000181"}))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "CNPJ já está cadastrado") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM users WHERE email = 'outro@criar.nitrous.test'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a recusa não pode deixar usuário: %d %v", n, err)
	}
}

func TestPlataformaCriarEmpresaFalhaNoConviteNaoDeixaNada(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	email := "falha@criar.nitrous.test"

	h.app.IAM.ConfigurarRecuperacao(enviadorQueFalha{}, "http://app.test", false, 0)
	defer h.app.IAM.ConfigurarRecuperacao(h.app.Mail, "http://app.test", false, 0)
	r := dono.do("POST", "/v1/plataforma/empresas", corpoNovaEmpresa(email, nil))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "A empresa não foi criada") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	ctx := context.Background()
	var empresas, usuarios, lojas, aud int
	if err := h.db.Sys.QueryRow(ctx, `SELECT (SELECT count(*) FROM tenants WHERE nome = 'Mercearia Console'), (SELECT count(*) FROM users WHERE email = $1),
		(SELECT count(*) FROM lojas WHERE cnpj = '11222333000181'), (SELECT count(*) FROM plataforma_auditoria WHERE acao = 'empresa.criar')`, email).Scan(&empresas, &usuarios, &lojas, &aud); err != nil {
		t.Fatal(err)
	}
	if empresas+usuarios+lojas+aud != 0 {
		t.Fatalf("sobrou algo pela metade: empresas=%d usuarios=%d lojas=%d auditoria=%d", empresas, usuarios, lojas, aud)
	}
	// com o envio de volta, o mesmo pedido (mesmo CNPJ e e-mail) passa
	h.app.IAM.ConfigurarRecuperacao(h.app.Mail, "http://app.test", false, 0)
	expect(t, dono.do("POST", "/v1/plataforma/empresas", corpoNovaEmpresa(email, nil)), 201)
}

// Duas criações juntas com o mesmo CNPJ: a trava no banco deixa passar só uma.
func TestPlataformaCriarEmpresaCNPJEmParalelo(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	status := make(chan int, 2)
	for _, e := range []string{"par1@criar.nitrous.test", "par2@criar.nitrous.test"} {
		go func(email string) {
			status <- dono.do("POST", "/v1/plataforma/empresas", corpoNovaEmpresa(email, nil)).Status
		}(e)
	}
	a, b := <-status, <-status
	if !((a == 201 && b == 409) || (a == 409 && b == 201)) {
		t.Fatalf("esperava um 201 e um 409, vieram %d e %d", a, b)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lojas WHERE cnpj = '11222333000181'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("lojas com o CNPJ: %d %v", n, err)
	}
}
