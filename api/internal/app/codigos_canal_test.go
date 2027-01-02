package app_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
)

// WA-01: canal dos códigos (WhatsApp ou e-mail), reserva automática por e-mail e administração do número da plataforma.

// ultimoCodigoEmail devolve o código do último e-mail com o assunto indicado ("" se nenhum).
func ultimoCodigoEmail(h *harness, para, assunto string) string {
	ms := mensagensPara(h, para)
	for i := len(ms) - 1; i >= 0; i-- {
		if strings.Contains(ms[i].Assunto, assunto) {
			return codigoDoEmail(ms[i])
		}
	}
	return ""
}

func TestCodigosCanalEmailSemCelular(t *testing.T) {
	h := setup(t)
	avancar := relogioWhatsApp(h)
	c, email := h.empresa("Canal Email A")

	// sem celular verificado o canal é o e-mail, que vale sempre
	var st map[string]any
	c.do("GET", "/v1/auth/celular", nil).JSON(&st)
	if st["canal"] != "email" || st["disponivel"] != true || st["whatsapp_agora"] != true || st["email"] == email {
		t.Fatalf("estado inicial: %v", st)
	}
	expect(t, c.do("POST", "/v1/auth/codigos/canal", map[string]any{"canal": "whatsapp"}), 409) // sem celular verificado
	expect(t, c.do("POST", "/v1/auth/codigos/canal", map[string]any{"canal": "lixo"}), 422)
	expect(t, c.do("POST", "/v1/auth/codigos/canal", map[string]any{"canal": "email"}), 204)

	// liga o código como segundo fator só com o e-mail
	r := c.do("POST", "/v1/auth/2fa/codigo/enviar", nil)
	expect(t, r, 200)
	if r.M()["canal"] != "email" || r.M()["reserva"] != false || !strings.Contains(fmt.Sprint(r.M()["destino"]), "•••@") {
		t.Fatalf("o código deveria ir por e-mail, mascarado: %s", r.Body)
	}
	if n := len(h.app.WhatsApp.Enviadas()); n != 0 {
		t.Fatalf("canal e-mail não usa o WhatsApp: %d", n)
	}
	cod := ultimoCodigoEmail(h, email, "confirmação")
	if len(cod) != 6 {
		t.Fatalf("e-mail sem código: %+v", mensagensPara(h, email))
	}
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/ligar", map[string]any{"codigo": "000000"}), 422)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/ligar", map[string]any{"codigo": cod}), 204)

	// entrada: o desafio mostra o canal e o e-mail mascarado, e o código chega por e-mail
	_, d := loginPendente(t, h, email, "senha-forte-123")
	rr := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	v := rr.M()["verificacao"].(map[string]any)
	if v["canal"] != "email" || fmt.Sprint(v["metodos"]) != "[enviado]" || !strings.Contains(fmt.Sprint(v["destino"]), "•••@") {
		t.Fatalf("verificação: %v", v)
	}
	_ = d
	desafio := v["desafio"].(string)
	avancar(61 * time.Second)
	expect(t, h.anon().do("POST", "/v1/auth/2fa/codigo/entrada", map[string]any{"desafio": desafio}), 200)
	entrada := ultimoCodigoEmail(h, email, "entrada")
	if len(entrada) != 6 {
		t.Fatalf("e-mail de entrada sem código: %+v", mensagensPara(h, email))
	}
	ok := h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": desafio, "codigo": entrada, "metodo": "enviado"})
	expect(t, ok, 200)
}

func TestCodigosReservaPorEmailQuandoWhatsAppCai(t *testing.T) {
	h := setup(t)
	avancar := relogioWhatsApp(h)
	c, email := h.empresa("Reserva Email A")
	celularVerificado(t, h, c, celA)
	avancar(61 * time.Second)

	// WhatsApp conectado: o código vai por WhatsApp
	r := c.do("POST", "/v1/auth/2fa/codigo/enviar", nil)
	expect(t, r, 200)
	if r.M()["canal"] != "whatsapp" || r.M()["reserva"] != false {
		t.Fatalf("deveria ir por WhatsApp: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/ligar", map[string]any{"codigo": codigoWhatsApp(t, h, celA)}), 204)

	// o número cai: o mesmo pedido segue por e-mail, avisando
	h.anon().do("POST", "/v1/teste/whatsapp/conexao", map[string]any{"conectado": false})
	h.app.WhatsApp.Limpar()
	_, d := loginPendente(t, h, email, "senha-forte-123")
	avancar(61 * time.Second)
	r = h.anon().do("POST", "/v1/auth/2fa/codigo/entrada", map[string]any{"desafio": d})
	expect(t, r, 200)
	if r.M()["canal"] != "email" || r.M()["reserva"] != true {
		t.Fatalf("com o WhatsApp fora do ar deveria ir por e-mail como reserva: %s", r.Body)
	}
	if n := len(h.app.WhatsApp.Enviadas()); n != 0 {
		t.Fatalf("nada pode sair pelo WhatsApp desconectado: %d", n)
	}
	cod := ultimoCodigoEmail(h, email, "entrada")
	if len(cod) != 6 {
		t.Fatalf("sem e-mail de reserva: %+v", mensagensPara(h, email))
	}
	expect(t, h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": d, "codigo": cod, "metodo": "enviado"}), 200)

	// a recuperação da senha também segue por e-mail
	avancar(2 * time.Minute)
	expect(t, h.anon().do("POST", "/v1/auth/senha/esqueci-codigo", map[string]any{"email": email}), 200)
	h.app.IAM.AguardarRecuperacao()
	rec := ultimoCodigoEmail(h, email, "redefinir")
	if len(rec) != 6 {
		t.Fatalf("recuperação sem e-mail: %+v", mensagensPara(h, email))
	}
	expect(t, h.anon().do("POST", "/v1/auth/senha/redefinir-codigo", map[string]any{"email": email, "codigo": rec, "senha": senhaNova}), 204)

	// confirmar o número só vale por WhatsApp: derrubado, não há reserva por e-mail
	c2, email2 := h.empresa("Reserva Email B")
	expect(t, definirCel(c2, celB), 409)
	if len(ultimoCodigoEmail(h, email2, "celular")) != 0 {
		t.Fatal("o e-mail não pode confirmar a posse do número")
	}
	// religado, volta ao WhatsApp
	h.anon().do("POST", "/v1/teste/whatsapp/conexao", map[string]any{"conectado": true})
	avancar(2 * time.Minute)
	c2.token = loginToken(t, h, email2, "senha-forte-123")
	expect(t, c2.do("POST", "/v1/auth/celular/reenviar", nil), 200)
}

func TestCodigosReservaQuandoOProvedorRecusa(t *testing.T) {
	h := setup(t)
	avancar := relogioWhatsApp(h)
	c, email := h.empresa("Reserva Recusa A")
	celularVerificado(t, h, c, celA)
	avancar(61 * time.Second)
	h.app.WhatsApp.Falhar = errors.New("recusou")
	r := c.do("POST", "/v1/auth/2fa/codigo/enviar", nil)
	expect(t, r, 200)
	if r.M()["canal"] != "email" || r.M()["reserva"] != true {
		t.Fatalf("a recusa do WhatsApp deveria cair no e-mail: %s", r.Body)
	}
	if n := contar(t, h, `SELECT count(*) FROM codigos_envios WHERE canal = 'whatsapp' AND status = 'falhou'`); n != 1 {
		t.Fatalf("o envio recusado precisa ficar registrado: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM codigos_envios WHERE canal = 'email' AND status = 'enviado'`); n != 1 {
		t.Fatalf("o envio de reserva precisa ficar registrado: %d", n)
	}
	cod := ultimoCodigoEmail(h, email, "confirmação")
	h.app.WhatsApp.Falhar = nil
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/ligar", map[string]any{"codigo": cod}), 204)
	if n := contar(t, h, `SELECT count(*) FROM codigos_verificacao WHERE canal = 'email'`); n != 1 {
		t.Fatalf("o código de reserva fica marcado como e-mail: %d", n)
	}
}

func TestCodigosTetoDoWhatsAppCaiNoEmail(t *testing.T) {
	// estourado o teto da empresa, o código de recuperar/entrar segue por e-mail em vez de falhar
	h := setupCfg(t, nil)
	h.app.IAM.ConfigurarCodigos(h.app.WhatsApp, 1, 100, 0, 100000)
	avancar := relogioWhatsApp(h)
	c, email := h.empresa("Teto Email A")
	celularVerificado(t, h, c, celA) // 1 WhatsApp (verificação)
	avancar(61 * time.Second)
	r := c.do("POST", "/v1/auth/2fa/codigo/enviar", nil)
	expect(t, r, 200)
	if r.M()["canal"] != "email" || r.M()["reserva"] != true {
		t.Fatalf("acima do teto de WhatsApp o código vai por e-mail: %s", r.Body)
	}
	if len(ultimoCodigoEmail(h, email, "confirmação")) != 6 {
		t.Fatal("sem e-mail de reserva")
	}
}

func TestCodigosLimitePorEmail(t *testing.T) {
	h := setup(t)
	avancar := relogioWhatsApp(h)
	c, _ := h.empresa("Limite Email A")
	expect(t, c.do("POST", "/v1/auth/codigos/canal", map[string]any{"canal": "email"}), 204)
	for i := 0; i < 5; i++ {
		avancar(61 * time.Second)
		expect(t, c.do("POST", "/v1/auth/2fa/codigo/enviar", nil), 200)
	}
	avancar(61 * time.Second)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/enviar", nil), 429) // o sexto na mesma hora
}

func TestCodigosSemProvedorSoEmail(t *testing.T) {
	h := setupCfg(t, func(cf *config.Config) { cf.WhatsAppProvedor = "nenhum" })
	c, email := h.empresa("So Email A")
	var st map[string]any
	c.do("GET", "/v1/auth/celular", nil).JSON(&st)
	if st["disponivel"] != false || st["whatsapp_agora"] != false {
		t.Fatalf("sem provedor: %v", st)
	}
	var pub map[string]any
	h.anon().do("GET", "/v1/auth/codigos", nil).JSON(&pub)
	if pub["disponivel"] != true || pub["whatsapp"] != false {
		t.Fatalf("o e-mail vale sempre: %v", pub)
	}
	expect(t, c.do("POST", "/v1/auth/codigos/canal", map[string]any{"canal": "whatsapp"}), 409)
	expect(t, c.do("POST", "/v1/auth/codigos/canal", map[string]any{"canal": "email"}), 204)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/enviar", nil), 200)
	if len(ultimoCodigoEmail(h, email, "confirmação")) != 6 {
		t.Fatal("sem e-mail")
	}
}

func TestCodigosAdminDaPlataformaDoWhatsApp(t *testing.T) {
	h := setup(t)
	admin, emailAdmin := h.empresa("Plataforma Admin A")
	comum, emailComum := h.empresa("Plataforma Comum B")
	_ = emailComum

	// ninguém é administrador da plataforma sem estar na lista, nem o administrador da empresa
	passo := map[string]any{"senha_atual": "senha-forte-123"}
	expect(t, admin.do("GET", "/v1/plataforma/whatsapp", nil), 404)
	expect(t, admin.do("POST", "/v1/plataforma/whatsapp/conectar", passo), 404)
	expect(t, admin.do("POST", "/v1/plataforma/whatsapp/desconectar", passo), 404)
	expect(t, h.anon().do("GET", "/v1/plataforma/whatsapp", nil), 401)
	h.app.IAM.ConfigurarAdminProduto([]string{strings.ToLower(emailAdmin)})
	expect(t, comum.do("GET", "/v1/plataforma/whatsapp", nil), 404)
	var st map[string]any
	comum.do("GET", "/v1/auth/celular", nil).JSON(&st)
	if st["admin_plataforma"] != false {
		t.Fatalf("a conta comum não administra a plataforma: %v", st)
	}

	// o administrador da plataforma vê o estado, conecta (QR) e desconecta
	admin.do("GET", "/v1/auth/celular", nil).JSON(&st)
	if st["admin_plataforma"] != true {
		t.Fatalf("o administrador da plataforma deveria ser reconhecido: %v", st)
	}
	r := admin.do("GET", "/v1/plataforma/whatsapp", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "conectado" || r.M()["disponivel"] != true || r.M()["provedor"] != "simulado" {
		t.Fatalf("estado: %s", r.Body)
	}
	// step-up: sem a senha atual (ou com a errada) nada muda
	expect(t, admin.do("POST", "/v1/plataforma/whatsapp/desconectar", map[string]any{"senha_atual": "errada-errada"}), 422)
	expect(t, admin.do("POST", "/v1/plataforma/whatsapp/desconectar", map[string]any{}), 422)
	if r := admin.do("GET", "/v1/plataforma/whatsapp", nil); r.M()["situacao"] != "conectado" {
		t.Fatalf("sem o step-up o número não pode cair: %s", r.Body)
	}
	expect(t, admin.do("POST", "/v1/plataforma/whatsapp/desconectar", passo), 204)
	r = admin.do("GET", "/v1/plataforma/whatsapp", nil)
	if r.M()["situacao"] != "desconectado" || r.M()["conectado"] != false {
		t.Fatalf("desconectado: %s", r.Body)
	}
	// e o cache do estado é descartado: o código já segue por e-mail
	expect(t, admin.do("POST", "/v1/auth/codigos/canal", map[string]any{"canal": "email"}), 204)
	r = admin.do("POST", "/v1/plataforma/whatsapp/conectar", passo)
	expect(t, r, 200)
	if !strings.HasPrefix(fmt.Sprint(r.M()["imagem"]), "data:image/png;base64,") {
		t.Fatalf("QR: %s", r.Body)
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE acao IN ('whatsapp_plataforma_conectar', 'whatsapp_plataforma_desconectar')`); n != 2 {
		t.Fatalf("auditoria da conexão: %d", n)
	}
}

func TestCodigosComAplicativoLigadoNaoEOferecido(t *testing.T) {
	h := setup(t)
	avancar := relogioWhatsApp(h)
	c, email := h.empresa("App Ligado A")
	expect(t, c.do("POST", "/v1/auth/codigos/canal", map[string]any{"canal": "email"}), 204)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/enviar", nil), 200)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/ligar", map[string]any{"codigo": ultimoCodigoEmail(h, email, "confirmação")}), 204)
	// liga o aplicativo por cima: o código enviado deixa de ser oferecido na entrada (sem rebaixar o segundo fator)
	ligarDuasEtapas(t, h, c)
	rr := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, rr, 200)
	v := rr.M()["verificacao"].(map[string]any)
	if fmt.Sprint(v["metodos"]) != "[app]" {
		t.Fatalf("com o aplicativo ligado só ele vale: %v", v)
	}
	avancar(61 * time.Second)
	expect(t, h.anon().do("POST", "/v1/auth/2fa/codigo/entrada", map[string]any{"desafio": v["desafio"]}), 409)
	expect(t, h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": v["desafio"], "codigo": "123456", "metodo": "enviado"}), 409)

	// quem tem o aplicativo não pode ligar o código enviado
	c2, _ := h.empresa("App Ligado B")
	ligarDuasEtapas(t, h, c2)
	expect(t, c2.do("POST", "/v1/auth/codigos/canal", map[string]any{"canal": "email"}), 204)
	expect(t, c2.do("POST", "/v1/auth/2fa/codigo/enviar", nil), 200)
	r := c2.do("POST", "/v1/auth/2fa/codigo/ligar", map[string]any{"codigo": "000000"})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Com o aplicativo autenticador ativado, ele é o seu segundo fator.") {
		t.Fatalf("mensagem: %s", r.Body)
	}
}

func TestCodigosGrupoPrivilegiadoRecebeAviso(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Privilegiado A") // o criador da empresa é administrador (permissão *)
	var st map[string]any
	c.do("GET", "/v1/auth/2fa", nil).JSON(&st)
	if st["grupo_privilegiado"] != true || st["exigida_pelo_grupo"] != false {
		t.Fatalf("grupo de administração deve ser marcado, sem bloquear: %v", st)
	}
	// não bloqueia: o código enviado continua permitido
	expect(t, c.do("POST", "/v1/auth/codigos/canal", map[string]any{"canal": "email"}), 204)
	expect(t, c.do("POST", "/v1/auth/2fa/codigo/enviar", nil), 200)
}
