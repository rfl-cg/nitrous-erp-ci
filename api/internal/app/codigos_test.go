package app_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail"
)

// Códigos por WhatsApp (Evolution API, aqui o simulado) e e-mail: celular verificado, recuperação de senha, segundo fator, limites e guarda do número.
// Tudo contra o provedor simulado (nada sai para a rede).

const (
	celA = "+5571999991234"
	celB = "+5511988887777"
)

var reSeisDigitos = regexp.MustCompile(`\b(\d{6})\b`)

// relogioWhatsApp troca o relógio do IAM por um que só anda quando o teste manda.
func relogioWhatsApp(h *harness) func(d time.Duration) {
	var desvio atomic.Int64
	base := time.Now()
	h.app.IAM.Now = func() time.Time { return base.Add(time.Duration(desvio.Load())) }
	return func(d time.Duration) { desvio.Add(int64(d)) }
}

func codigoWhatsApp(t *testing.T, h *harness, numero string) string {
	t.Helper()
	m, ok := h.app.WhatsApp.Ultima(numero)
	if !ok {
		t.Fatalf("nenhum WhatsApp para %s", numero)
	}
	g := reSeisDigitos.FindStringSubmatch(m.Texto)
	if g == nil {
		t.Fatalf("WhatsApp sem código: %q", m.Texto)
	}
	return g[1]
}

// codigoDoEmail devolve os 6 dígitos do corpo de um e-mail de código ("" se não houver).
func codigoDoEmail(m mail.Msg) string {
	if g := reSeisDigitos.FindStringSubmatch(m.Corpo); g != nil {
		return g[1]
	}
	return ""
}

func definirCel(c *client, numero string) resp {
	return c.do("POST", "/v1/auth/celular", map[string]any{"numero": numero, "senha_atual": "senha-forte-123"})
}

// celularVerificado cadastra e confirma o celular de quem está logado.
func celularVerificado(t *testing.T, h *harness, c *client, numero string) {
	t.Helper()
	expect(t, definirCel(c, numero), 200)
	expect(t, c.do("POST", "/v1/auth/celular/verificar", map[string]any{"codigo": codigoWhatsApp(t, h, numero)}), 204)
}

func TestWhatsAppCelularCicloDeVida(t *testing.T) {
	h := setup(t)
	avancar := relogioWhatsApp(h)
	c, email := h.empresa("Codigo Celular A")

	// número inválido e senha errada
	expect(t, definirCel(c, "123"), 422)
	expect(t, definirCel(c, "(71) 3333-4444"), 422) // fixo
	expect(t, c.do("POST", "/v1/auth/celular", map[string]any{"numero": celA, "senha_atual": "errada-errada"}), 422)
	if n := len(h.app.WhatsApp.Enviadas()); n != 0 {
		t.Fatalf("WhatsApp enviado sem a senha certa: %d", n)
	}

	// cadastra: fica pendente, normalizado, e só o hash do código vai ao banco
	r := definirCel(c, "(71) 99999-1234")
	expect(t, r, 200)
	if r.M()["destino"] != "(71) •••••-1234" {
		t.Fatalf("o número deve voltar mascarado: %s", r.Body)
	}
	if n := contar(t, h, `SELECT count(*) FROM usuario_celular WHERE numero = $1 AND verificado_em IS NULL`, celA); n != 1 {
		t.Fatal("o número deveria ficar normalizado e pendente")
	}
	msg, _ := h.app.WhatsApp.Ultima(celA)
	cod := codigoWhatsApp(t, h, celA)
	if len(msg.Texto) > 160 || !strings.Contains(msg.Texto, cod) || !strings.Contains(msg.Texto, "Não compartilhe") {
		t.Fatalf("o WhatsApp deve ser curto, trazer o código e o aviso para não compartilhar: %q", msg.Texto)
	}
	if n := contar(t, h, `SELECT count(*) FROM codigos_verificacao WHERE hash LIKE '%' || $1 || '%' OR hash !~ '^[0-9a-f]{64}$'`, cod); n != 0 {
		t.Fatal("o código não pode ficar legível no banco")
	}
	var st map[string]any
	c.do("GET", "/v1/auth/celular", nil).JSON(&st)
	if st["cadastrado"] != true || st["verificado"] != false || st["disponivel"] != true || st["numero"] != "(71) •••••-1234" {
		t.Fatalf("estado pendente: %v", st)
	}
	// pendente não vale como WhatsApp: o canal segue sendo o e-mail (sem WhatsApp enviado)
	if st["canal"] != "email" {
		t.Fatalf("com o celular pendente o canal é o e-mail: %v", st)
	}

	// o código errado gasta tentativas; na quinta o código morre, mesmo o certo
	for i := 0; i < 5; i++ {
		expect(t, c.do("POST", "/v1/auth/celular/verificar", map[string]any{"codigo": "00000" + fmt.Sprint(i)}), 422)
	}
	expect(t, c.do("POST", "/v1/auth/celular/verificar", map[string]any{"codigo": cod}), 422)

	// reenvio: espera de 1 minuto; o código antigo morre ao pedir outro
	expect(t, c.do("POST", "/v1/auth/celular/reenviar", nil), 429)
	avancar(61 * time.Second)
	expect(t, c.do("POST", "/v1/auth/celular/reenviar", nil), 200)
	novo := codigoWhatsApp(t, h, celA)
	avancar(61 * time.Second)
	expect(t, c.do("POST", "/v1/auth/celular/reenviar", nil), 200)
	expect(t, c.do("POST", "/v1/auth/celular/verificar", map[string]any{"codigo": novo}), 422) // o do meio foi invalidado pelo reenvio
	ultimo := codigoWhatsApp(t, h, celA)

	// validade de 10 minutos
	avancar(11 * time.Minute)
	expect(t, c.do("POST", "/v1/auth/celular/verificar", map[string]any{"codigo": ultimo}), 422)
	avancar(61 * time.Second)
	expect(t, c.do("POST", "/v1/auth/celular/reenviar", nil), 200)
	expect(t, c.do("POST", "/v1/auth/celular/verificar", map[string]any{"codigo": codigoWhatsApp(t, h, celA)}), 204)
	c.do("GET", "/v1/auth/celular", nil).JSON(&st)
	if st["verificado"] != true {
		t.Fatalf("estado verificado: %v", st)
	}
	// o mesmo código não vale duas vezes e não há mais número pendente
	expect(t, c.do("POST", "/v1/auth/celular/verificar", map[string]any{"codigo": ultimo}), 422)
	expect(t, c.do("POST", "/v1/auth/celular/reenviar", nil), 409)

	c.token = loginToken(t, h, email, "senha-forte-123") // o relógio andou mais que a validade do access token
	// trocar o número: pede a senha, avisa por e-mail, gera alerta e volta a pendente (o antigo deixa de valer)
	avancar(61 * time.Second)
	expect(t, definirCel(c, celB), 200)
	if n := contar(t, h, `SELECT count(*) FROM usuario_celular WHERE numero = $1 AND verificado_em IS NULL`, celB); n != 1 {
		t.Fatal("o número novo deveria ficar pendente")
	}
	if ms := mensagensPara(h, email); len(ms) == 0 || !strings.Contains(ms[len(ms)-1].Assunto, "Celular") {
		t.Fatalf("faltou o aviso por e-mail da troca de celular: %+v", ms)
	}
	if n := contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE tipo = 'celular_alterado'`); n < 1 {
		t.Fatalf("alertas S-09 do celular: %d", n)
	}
	for _, acao := range []string{"celular_cadastrado", "celular_verificado", "celular_alterado"} {
		if contar(t, h, `SELECT count(*) FROM audit_log WHERE acao = $1`, acao) == 0 {
			t.Errorf("sem auditoria %q", acao)
		}
	}
	// o número nunca vai para a auditoria nem para o alerta
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE dados::text LIKE '%5571999991234%'`); n != 0 {
		t.Fatal("número na auditoria")
	}

	// remover: pede a senha
	expect(t, c.do("POST", "/v1/auth/celular/remover", map[string]any{"senha_atual": "errada-errada"}), 422)
	expect(t, c.do("POST", "/v1/auth/celular/remover", map[string]any{"senha_atual": "senha-forte-123"}), 204)
	expect(t, c.do("POST", "/v1/auth/celular/remover", map[string]any{"senha_atual": "senha-forte-123"}), 409)
	if n := contar(t, h, `SELECT count(*) FROM usuario_celular WHERE numero IS NOT NULL OR verificado_em IS NOT NULL`); n != 0 {
		t.Fatal("o celular não foi removido")
	}
	if n := contar(t, h, `SELECT count(*) FROM usuario_celular WHERE canal = 'email'`); n != 1 {
		t.Fatal("sem celular, os códigos voltam para o e-mail")
	}
	// sem sessão ou com sessão de outro tipo, nada disso funciona
	expect(t, h.anon().do("GET", "/v1/auth/celular", nil), 401)
}

func TestWhatsAppRecuperarSenha(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Codigo Recupera A")
	_, emailSem := h.empresa("Codigo Recupera Sem Celular")
	celularVerificado(t, h, c, celA)
	h.app.WhatsApp.Limpar()

	pedir := func(e string) resp {
		r := h.anon().do("POST", "/v1/auth/senha/esqueci-codigo", map[string]any{"email": e})
		h.app.IAM.AguardarRecuperacao()
		return r
	}
	// resposta idêntica: conta com celular, conta sem celular e e-mail inexistente (nada de enumeração)
	a, b, d := pedir(email), pedir(emailSem), pedir("ninguem@nao-existe.com.br")
	for _, r := range []resp{a, b, d} {
		expect(t, r, 200)
	}
	if string(a.Body) != string(b.Body) || string(a.Body) != string(d.Body) {
		t.Fatalf("respostas diferentes revelam a conta:\n%s\n%s\n%s", a.Body, b.Body, d.Body)
	}
	if n := len(h.app.WhatsApp.Enviadas()); n != 1 {
		t.Fatalf("só a conta com celular verificado recebe WhatsApp: %d", n)
	}
	// quem não tem celular recebe o código por e-mail (e o e-mail inexistente não recebe nada)
	if ms := mensagensPara(h, emailSem); len(ms) == 0 || !strings.Contains(ms[len(ms)-1].Assunto, "redefinir") || len(codigoDoEmail(ms[len(ms)-1])) != 6 {
		t.Fatalf("a conta sem celular deveria receber o código por e-mail: %+v", ms)
	}
	if m, _ := h.app.WhatsApp.Ultima(celA); strings.Contains(string(a.Body), "1234") || m.Para != celA {
		t.Fatal("o número não pode aparecer na resposta")
	}
	cod := codigoWhatsApp(t, h, celA)

	redefinir := func(e, codigo, senha string) resp {
		return h.anon().do("POST", "/v1/auth/senha/redefinir-codigo", map[string]any{"email": e, "codigo": codigo, "senha": senha})
	}
	// falhas de código respondem igual para conta real e inexistente
	errado := redefinir(email, "000000", senhaNova)
	inex := redefinir("ninguem@nao-existe.com.br", cod, senhaNova)
	semCel := redefinir(emailSem, cod, senhaNova)
	expect(t, errado, 422)
	if string(errado.Body) != string(inex.Body) || string(errado.Body) != string(semCel.Body) {
		t.Fatalf("falhas diferentes revelam a conta:\n%s\n%s\n%s", errado.Body, inex.Body, semCel.Body)
	}
	// senha fraca não gasta o código
	expect(t, redefinir(email, cod, "curta"), 422)
	// o código certo troca a senha; a antiga deixa de valer; o código não vale de novo
	expect(t, redefinir(email, cod, senhaNova), 204)
	expect(t, h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-forte-123"}), 401)
	expect(t, h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": senhaNova}), 200)
	expect(t, redefinir(email, cod, "outra-senha-789"), 422)
	if c.do("GET", "/v1/auth/me", nil).Status == 200 {
		// o access token vale até expirar (15 min), mas o refresh foi revogado: conferido em refresh_tokens
		if n := contar(t, h, `SELECT count(*) FROM refresh_tokens WHERE revoked_at IS NULL AND user_id = (SELECT id FROM users WHERE email = $1) AND created_at < now() - interval '1 second'`, email); n != 0 {
			t.Fatalf("sessões antigas sobraram: %d", n)
		}
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE acao = 'senha_redefinida' AND dados->>'via' = 'codigo'`); n != 1 {
		t.Fatalf("auditoria da redefinição por WhatsApp: %d", n)
	}
}

func TestWhatsAppRecuperarSenhaCarenciaDaTroca(t *testing.T) {
	h := setupCfg(t, func(cf *config.Config) { cf.WhatsAppCarenciaTrocaH = 24 })
	avancar := relogioWhatsApp(h)
	c, email := h.empresa("Codigo Carencia A")
	celularVerificado(t, h, c, celA)
	h.app.WhatsApp.Limpar()
	pedir := func() {
		expect(t, h.anon().do("POST", "/v1/auth/senha/esqueci-codigo", map[string]any{"email": email}), 200)
		h.app.IAM.AguardarRecuperacao()
	}
	// número recém-confirmado: ainda dentro da carência de 24 h, não recebe código de recuperação
	pedir()
	if n := len(h.app.WhatsApp.Enviadas()); n != 0 {
		t.Fatalf("o número novo não pode recuperar a senha na carência: %d WhatsApp", n)
	}
	if n := len(mensagensPara(h, email)); n < 1 || !strings.Contains(mensagensPara(h, email)[len(mensagensPara(h, email))-1].Assunto, "redefinir") {
		t.Fatalf("na carência o código segue por e-mail: %+v", mensagensPara(h, email))
	}
	var st map[string]any
	c.do("GET", "/v1/auth/celular", nil).JSON(&st)
	if st["recupera_desde"] == nil {
		t.Fatalf("o estado deve informar a carência: %v", st)
	}
	avancar(25 * time.Hour)
	pedir()
	if n := len(h.app.WhatsApp.Enviadas()); n != 1 {
		t.Fatalf("depois da carência o código sai: %d", n)
	}
	// trocar o número recomeça a carência
	c.token = loginToken(t, h, email, "senha-forte-123")
	expect(t, definirCel(c, celB), 200)
	expect(t, c.do("POST", "/v1/auth/celular/verificar", map[string]any{"codigo": codigoWhatsApp(t, h, celB)}), 204)
	h.app.WhatsApp.Limpar()
	avancar(2 * time.Minute)
	pedir()
	if n := len(h.app.WhatsApp.Enviadas()); n != 0 {
		t.Fatalf("a troca do número recomeça a carência: %d", n)
	}
}

func loginToken(t *testing.T, h *harness, email, senha string) string {
	t.Helper()
	r := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": senha})
	expect(t, r, 200)
	tk, _ := r.M()["access_token"].(string)
	if tk == "" {
		t.Fatalf("sem sessão: %s", r.Body)
	}
	return tk
}

func TestWhatsAppComoSegundoFator(t *testing.T) {
	h := setup(t)
	avancar := relogioWhatsApp(h)
	c, email := h.empresa("Codigo 2fa A")

	celularVerificado(t, h, c, celA)
	avancar(61 * time.Second)

	// liga com um código enviado ao celular; código errado recusa
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/enviar", nil), 200)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/ligar", map[string]any{"codigo": "111111"}), 422)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/ligar", map[string]any{"codigo": codigoWhatsApp(t, h, celA)}), 204)
	var st map[string]any
	c.do("GET", "/v1/auth/2fa", nil).JSON(&st)
	if st["codigo_ativo"] != true || st["ativada"] != false {
		t.Fatalf("estado: %v", st)
	}
	// com o WhatsApp ligado o número não pode ser trocado nem removido
	expect(t, definirCel(c, celB), 409)
	expect(t, c.do("POST", "/v1/auth/celular/remover", map[string]any{"senha_atual": "senha-forte-123"}), 409)

	// ENTRADA: a senha certa não abre sessão; o desafio mostra o método e o celular mascarado
	r := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, r, 200)
	v := r.M()["verificacao"].(map[string]any)
	if v["tipo"] != "codigo" || v["destino"] != "(71) •••••-1234" || v["canal"] != "whatsapp" || fmt.Sprint(v["metodos"]) != "[enviado]" {
		t.Fatalf("verificação: %v", v)
	}
	desafio := v["desafio"].(string)
	// senha errada nunca mostra o celular
	r = h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "errada-errada"})
	expect(t, r, 401)
	if strings.Contains(string(r.Body), "1234") {
		t.Fatal("celular vazou antes da senha")
	}
	h.app.WhatsApp.Limpar()
	expect(t, h.anon().do("POST", "/v1/auth/2fa/codigo/entrada", map[string]any{"desafio": "lixo"}), 401)
	expect(t, h.anon().do("POST", "/v1/auth/2fa/codigo/entrada", map[string]any{"desafio": desafio}), 200)
	cod := codigoWhatsApp(t, h, celA)
	verificar := func(codigo string) resp {
		return h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": desafio, "codigo": codigo, "metodo": "enviado"})
	}
	expect(t, verificar("123456"), 422)
	r = verificar(cod)
	expect(t, r, 200)
	if r.M()["access_token"] == "" {
		t.Fatalf("sem sessão: %s", r.Body)
	}
	// o desafio e o código valem uma vez só
	expect(t, verificar(cod), 401)
	// o código de WhatsApp não serve como código do aplicativo
	_, d2 := loginPendente(t, h, email, "senha-forte-123")
	expect(t, h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": d2, "codigo": cod}), 422)

	// desligar exige um código por WhatsApp; depois volta ao e-mail e senha
	avancar(61 * time.Second)
	tok := &client{h: h, token: loginTokenWhatsApp(t, h, email, avancar)}
	expect(t, tok.do("POST", "/v1/auth/2fa/codigo/enviar", nil), 200)
	expect(t, tok.do("POST", "/v1/auth/2fa/codigo/desligar", map[string]any{"codigo": "000000"}), 422)
	expect(t, tok.do("POST", "/v1/auth/2fa/codigo/desligar", map[string]any{"codigo": codigoWhatsApp(t, h, celA)}), 204)
	expect(t, h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-forte-123"}), 200)
	for _, a := range []string{"duas_etapas_codigo_ligada", "duas_etapas_codigo_desligada"} {
		if contar(t, h, `SELECT count(*) FROM audit_log WHERE acao = $1`, a) == 0 {
			t.Errorf("sem auditoria %q", a)
		}
		if contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE tipo = $1`, a) == 0 {
			t.Errorf("sem alerta S-09 %q", a)
		}
	}
}

// loginTokenWhatsApp entra numa conta com o WhatsApp ligado: senha, código por WhatsApp e sessão.
func loginTokenWhatsApp(t *testing.T, h *harness, email string, avancar func(time.Duration)) string {
	t.Helper()
	_, d := loginPendente(t, h, email, "senha-forte-123")
	avancar(61 * time.Second)
	expect(t, h.anon().do("POST", "/v1/auth/2fa/codigo/entrada", map[string]any{"desafio": d}), 200)
	r := h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": d, "codigo": codigoWhatsApp(t, h, celA), "metodo": "enviado"})
	expect(t, r, 200)
	return r.M()["access_token"].(string)
}

func TestWhatsAppGrupoQueExigeAplicativo(t *testing.T) {
	h := setup(t)
	avancar := relogioWhatsApp(h)
	c, email := h.empresa("Codigo Grupo App")
	celularVerificado(t, h, c, celA)
	avancar(61 * time.Second)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/enviar", nil), 200)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/ligar", map[string]any{"codigo": codigoWhatsApp(t, h, celA)}), 204)

	// o grupo passa a exigir o aplicativo: o WhatsApp sozinho não basta, a entrada pede para configurar o aplicativo
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE grupos_acesso SET exige_2fa = true`); err != nil {
		t.Fatal(err)
	}
	tipo, d := loginPendente(t, h, email, "senha-forte-123")
	if tipo != "configurar" {
		t.Fatalf("com o aplicativo exigido o WhatsApp não vale como único fator: %q", tipo)
	}
	// e o desafio de configurar não envia WhatsApp
	expect(t, h.anon().do("POST", "/v1/auth/2fa/codigo/entrada", map[string]any{"desafio": d}), 401)

	// quem tem o aplicativo ligado e o grupo exige: o WhatsApp não é oferecido nem aceito como alternativa
	seg, _ := ligarDuasEtapasPorSenha(t, h, email)
	_ = seg
	r := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	v := r.M()["verificacao"].(map[string]any)
	if fmt.Sprint(v["metodos"]) != "[app]" || v["destino"] != nil {
		t.Fatalf("grupo que exige o aplicativo não oferece WhatsApp: %v", v)
	}
	expect(t, h.anon().do("POST", "/v1/auth/2fa/codigo/entrada", map[string]any{"desafio": v["desafio"]}), 409)
	expect(t, h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": v["desafio"], "codigo": "123456", "metodo": "enviado"}), 409)

	// nem ligar o WhatsApp (conta nova no mesmo grupo)
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM usuario_2fa WHERE true`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE usuario_celular SET codigo_2fa_em = NULL`); err != nil {
		t.Fatal(err)
	}
	c2, _ := h.empresa("Codigo Grupo App B")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE grupos_acesso SET exige_2fa = true`); err != nil {
		t.Fatal(err)
	}
	celularVerificado(t, h, c2, celB)
	avancar(61 * time.Second)
	expect(t, c2.do("POST", "/v1/auth/2fa/codigo/enviar", nil), 200)
	expect(t, c2.do("POST", "/v1/auth/2fa/codigo/ligar", map[string]any{"codigo": codigoWhatsApp(t, h, celB)}), 409)
	var st map[string]any
	c2.do("GET", "/v1/auth/celular", nil).JSON(&st)
	if st["app_exigido"] != true {
		t.Fatalf("o estado deve avisar que o grupo exige o aplicativo: %v", st)
	}
}

// ligarDuasEtapasPorSenha liga o aplicativo de quem tem o WhatsApp e o grupo que exige: entra pelo desafio de configurar.
func ligarDuasEtapasPorSenha(t *testing.T, h *harness, email string) (string, []string) {
	t.Helper()
	_, d := loginPendente(t, h, email, "senha-forte-123")
	r := h.anon().do("POST", "/v1/auth/2fa/configurar", map[string]any{"desafio": d})
	expect(t, r, 200)
	seg := r.M()["segredo"].(string)
	r = h.anon().do("POST", "/v1/auth/2fa/configurar/confirmar?modo=token", map[string]any{"desafio": d, "codigo": codigoAgora(t, h, seg)})
	expect(t, r, 200)
	var rec struct {
		Codigos []string `json:"codigos_recuperacao"`
	}
	r.JSON(&rec)
	return seg, rec.Codigos
}

func TestWhatsAppLimitesECustos(t *testing.T) {
	h := setupCfg(t, func(cf *config.Config) { cf.WhatsAppLimiteEmpresa = 3; cf.WhatsAppLimiteGlobal = 5 })
	avancar := relogioWhatsApp(h)
	c, _ := h.empresa("Codigo Limite A")
	expect(t, definirCel(c, celA), 200) // 1
	for i := 0; i < 2; i++ {            // 2 e 3
		avancar(61 * time.Second)
		expect(t, c.do("POST", "/v1/auth/celular/reenviar", nil), 200)
	}
	avancar(61 * time.Second)
	r := c.do("POST", "/v1/auth/celular/reenviar", nil) // 4: acima do teto da empresa
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Fatal("429 sem Retry-After")
	}
	if n := len(h.app.WhatsApp.Enviadas()); n != 3 {
		t.Fatalf("o teto da empresa não pode deixar sair o 4º WhatsApp: %d", n)
	}
	// outra empresa ainda tem o seu teto, mas o da plataforma (5) vale para todas: 3 + 2
	c2, email2 := h.empresa("Codigo Limite B")
	expect(t, c2.do("POST", "/v1/auth/celular", map[string]any{"numero": celB, "senha_atual": "senha-forte-123"}), 200) // 4
	avancar(61 * time.Second)
	expect(t, c2.do("POST", "/v1/auth/celular/reenviar", nil), 200) // 5
	avancar(61 * time.Second)
	expect(t, c2.do("POST", "/v1/auth/celular/reenviar", nil), 429)
	if n := len(h.app.WhatsApp.Enviadas()); n != 5 {
		t.Fatalf("teto da plataforma: %d", n)
	}
	// passadas 24 h o teto libera
	avancar(25 * time.Hour)
	c2.token = loginToken(t, h, email2, "senha-forte-123")
	expect(t, c2.do("POST", "/v1/auth/celular/reenviar", nil), 200)
}

func TestWhatsAppLimitePorNumero(t *testing.T) {
	h := setup(t)
	avancar := relogioWhatsApp(h)
	c, _ := h.empresa("Codigo Numero A")
	expect(t, definirCel(c, celA), 200)
	for i := 0; i < 4; i++ {
		avancar(61 * time.Second)
		expect(t, c.do("POST", "/v1/auth/celular/reenviar", nil), 200)
	}
	avancar(61 * time.Second)
	expect(t, c.do("POST", "/v1/auth/celular/reenviar", nil), 429) // o 6º WhatsApp para o mesmo número na hora
	// outra empresa tentando o mesmo número também esbarra no teto por número
	c2, _ := h.empresa("Codigo Numero B")
	expect(t, definirCel(c2, celA), 429)
}

func TestWhatsAppFalhaDoProvedor(t *testing.T) {
	h := setup(t)
	avancar := relogioWhatsApp(h)
	c, _ := h.empresa("Codigo Falha A")
	h.app.WhatsApp.Falhar = errors.New("provedor fora do ar")
	expect(t, definirCel(c, celA), 409) // número salvo como pendente, mas o código não saiu
	if n := contar(t, h, `SELECT count(*) FROM codigos_envios WHERE status = 'falhou'`); n != 1 {
		t.Fatalf("o envio falho precisa ficar registrado: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM codigos_verificacao WHERE usado_em IS NULL`); n != 0 {
		t.Fatal("um código que ninguém recebeu não pode ficar valendo")
	}
	h.app.WhatsApp.Falhar = nil
	avancar(61 * time.Second)
	expect(t, c.do("POST", "/v1/auth/celular/reenviar", nil), 200)
	expect(t, c.do("POST", "/v1/auth/celular/verificar", map[string]any{"codigo": codigoWhatsApp(t, h, celA)}), 204)
}

func TestWhatsAppDesligadoSemProvedor(t *testing.T) {
	h := setupCfg(t, func(cf *config.Config) { cf.WhatsAppProvedor = "nenhum" })
	c, email := h.empresa("Codigo Desligado A")
	var st map[string]any
	c.do("GET", "/v1/auth/celular", nil).JSON(&st)
	if st["disponivel"] != false {
		t.Fatalf("sem provedor o WhatsApp não está disponível: %v", st)
	}
	expect(t, definirCel(c, celA), 409)
	// o pedido de recuperação responde igual, sem enviar nada
	expect(t, h.anon().do("POST", "/v1/auth/senha/esqueci-codigo", map[string]any{"email": email}), 200)
	expect(t, h.anon().do("POST", "/v1/auth/senha/redefinir-codigo", map[string]any{"email": email, "codigo": "123456", "senha": senhaNova}), 422)
}

func TestWhatsAppSimuladoRecusadoEmProducao(t *testing.T) {
	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "simulado") {
			t.Fatalf("o provedor simulado deveria derrubar a subida em produção: %v", r)
		}
	}()
	setupCfg(t, func(cf *config.Config) { cf.Env = "prod"; cf.WhatsAppProvedor = "simulado" })
}

func TestWhatsAppRotasTesteSoComSimulado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Codigo Teste A")
	expect(t, definirCel(c, celA), 200)
	r := h.anon().do("GET", "/v1/teste/whatsapp?numero=%2B5571999991234", nil)
	expect(t, r, 200)
	if r.M()["codigo"] != codigoWhatsApp(t, h, celA) {
		t.Fatalf("a rota de teste devolve o código: %s", r.Body)
	}
	expect(t, h.anon().do("GET", "/v1/teste/whatsapp?numero=%2B5511900000000", nil), 404)
}

func TestIsolamentoWhatsApp(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Codigo Iso A")
	_, emailB := h.empresa("Codigo Iso B")
	celularVerificado(t, h, a, celA)
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	for _, tabela := range []string{"usuario_celular", "codigos_verificacao", "codigos_envios"} {
		if contar(t, h, `SELECT count(*) FROM `+tabela) == 0 {
			t.Fatalf("%s sem linhas da empresa A", tabela)
		}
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
		// e a B não grava com o tenant da A
		txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			switch tabela {
			case "usuario_celular":
				_, err = tx.Exec(ctx, `INSERT INTO usuario_celular (tenant_id, user_id, numero) SELECT $1, id, '+5571988887777' FROM users LIMIT 1`, tA)
			case "codigos_verificacao":
				_, err = tx.Exec(ctx, `INSERT INTO codigos_verificacao (id, tenant_id, user_id, finalidade, numero, hash, expira_em) SELECT gen_random_uuid(), $1, id, 'verificar', '+5571988887777', 'x', now() FROM users LIMIT 1`, tA)
			default:
				_, err = tx.Exec(ctx, `INSERT INTO codigos_envios (id, tenant_id, user_id, finalidade, numero_hash, provedor) SELECT gen_random_uuid(), $1, id, 'verificar', 'x', 'simulado' FROM users LIMIT 1`, tA)
			}
			if err == nil {
				return fmt.Errorf("a empresa B gravou em %s com o tenant da A", tabela)
			}
			return nil
		})
	}
	// o papel da aplicação sem empresa não enxerga nada
	var n int
	if err := h.api.App.QueryRow(context.Background(), `SELECT count(*) FROM usuario_celular`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("papel da aplicação sem empresa vê %d celular(es): %v", n, err)
	}
}

func TestWhatsAppAvisoPorEmailNaoVazaNumeroInteiro(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Codigo Email A")
	expect(t, definirCel(c, celA), 200)
	for _, m := range h.app.Mail.(*mail.Memoria).Todas() {
		if strings.EqualFold(m.Para, email) && strings.Contains(m.Corpo, "5571999991234") {
			t.Fatalf("o e-mail de aviso não pode trazer o número inteiro: %s", m.Corpo)
		}
	}
}
