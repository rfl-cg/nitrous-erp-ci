package app_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/correio"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail"
)

// CD-35 (73B): a tela do e-mail da empresa. Os e-mails entram pela rota pública (o «Worker falso» de correio_test.go) e saem pelo
// servidor de e-mail falso (mail.Memoria): nenhuma mensagem real.

type telaCorreio struct {
	correioCenario
	dono *client
	mem  *mail.Memoria
}

func setupTelaCorreio(t *testing.T, envio bool) telaCorreio {
	t.Helper()
	var pasta string
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.CorreioSegredo, c.CorreioDominio, c.CorreioEnvio = segredoCorreio, "nitrous.test", envio
		pasta = c.UploadDir
	})
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_auditoria, plataforma_sessoes, plataforma_metricas,
		plataforma_correio_conversas, plataforma_correio_bloqueios, plataforma_correio_modelos CASCADE`); err != nil {
		t.Fatal(err)
	}
	return telaCorreio{correioCenario{h, pasta}, donoComDuasEtapas(t, h), h.app.Mail.(*mail.Memoria)}
}

const rotaCorreio = "/v1/plataforma/correio"

// enviadas são as mensagens do e-mail da empresa (os avisos do console saem pelo mesmo servidor falso).
func (x telaCorreio) enviadas() []mail.Msg {
	var out []mail.Msg
	for _, m := range x.mem.Todas() {
		if m.MessageID != "" {
			out = append(out, m)
		}
	}
	return out
}

func (x telaCorreio) lista(t *testing.T, caixa string) correio.CorreioPagina {
	t.Helper()
	var p correio.CorreioPagina
	r := x.dono.do("GET", rotaCorreio+"/conversas?caixa="+caixa, nil)
	expect(t, r, 200)
	r.JSON(&p)
	return p
}

func (x telaCorreio) abrir(t *testing.T, id uuid.UUID) correio.CorreioConversaConsole {
	t.Helper()
	var d correio.CorreioConversaConsole
	r := x.dono.do("GET", rotaCorreio+"/conversas/"+id.String(), nil)
	expect(t, r, 200)
	r.JSON(&d)
	return d
}

func mensagemDe(cabecalhos ...string) []byte {
	return email(cabecalhos, "Bom dia. Preciso de ajuda com o sistema.")
}

func TestCorreioConsoleSoDoDono(t *testing.T) {
	x := setupTelaCorreio(t, true)
	x.receber(t, "contato@nitrous.test", "ana@cliente.nitrous.test", comAnexo("so-dono", "Comprovante"), correio.Guardada)
	c := x.lista(t, "contato").Items[0]
	d := x.abrir(t, c.ID)
	m, anexo := d.Itens[0], d.Itens[0].Anexos[0]
	outro, _ := x.h.empresa("Empresa Comum do Correio")
	id := c.ID.String()
	for _, r := range [][2]string{{"GET", "/configuracao"}, {"GET", "/conversas"}, {"GET", "/conversas/" + id}, {"POST", "/conversas/" + id + "/lida"},
		{"GET", "/conversas/" + id + "/chamado?mensagem=" + m.ID.String()}, {"GET", "/anexos/" + anexo.ID.String()}, {"GET", "/bloqueios"}, {"GET", "/modelos"}} {
		expect(t, x.h.anon().do(r[0], rotaCorreio+r[1], nil), 401)
		expect(t, outro.do(r[0], rotaCorreio+r[1], nil), 404)
	}
	motivo := "tentando sem ser o dono da plataforma"
	for _, r := range []struct {
		metodo, caminho string
		corpo           map[string]any
	}{
		{"POST", "/conversas/" + id + "/arquivar", map[string]any{}},
		{"POST", "/conversas/" + id + "/descartar", map[string]any{}},
		{"DELETE", "/conversas/" + id, map[string]any{"motivo": motivo}},
		{"POST", "/conversas/" + id + "/responder", map[string]any{"id": uuid.NewString(), "mensagem_id": m.ID, "para": "ana@cliente.nitrous.test", "texto": "Olá"}},
		{"POST", "/mensagens", map[string]any{"id": uuid.NewString(), "de": "contato", "para": "ana@cliente.nitrous.test", "assunto": "Oi", "texto": "Olá"}},
		{"POST", "/bloqueios", map[string]any{"remetente": "ana@cliente.nitrous.test", "motivo": motivo}},
		{"POST", "/modelos", map[string]any{"nome": "Modelo", "assunto": "", "texto": "Olá"}},
		{"POST", "/mensagens/" + m.ID.String() + "/cancelar", nil},
		{"POST", "/conversas/" + id + "/chamado", map[string]any{"mensagem_id": m.ID, "empresa_id": uuid.NewString(), "motivo": motivo}},
		{"PUT", "/enderecos/" + uuid.NewString(), map[string]any{"nome": "Outro", "assinatura": "", "ativo": true}},
		{"DELETE", "/bloqueios/" + uuid.NewString(), nil},
		{"PUT", "/modelos/" + uuid.NewString(), map[string]any{"nome": "Modelo", "assunto": "", "texto": "Olá"}},
		{"DELETE", "/modelos/" + uuid.NewString(), nil},
	} {
		expect(t, outro.do(r.metodo, rotaCorreio+r.caminho, r.corpo), 404)
	}
	if n := len(x.enviadas()); n != 0 {
		t.Fatalf("saíram %d mensagens", n)
	}
}

func TestCorreioConsoleLerAnexoEArquivar(t *testing.T) {
	x := setupTelaCorreio(t, false)
	x.receber(t, "contato@nitrous.test", "maria@cliente.test", comAnexo("ler", "Comprovante de pagamento"), correio.Guardada)
	p := x.lista(t, "contato")
	if p.Total != 1 || p.Items[0].Estado != correio.Nova {
		t.Fatalf("lista: %+v", p)
	}
	id := p.Items[0].ID
	d := x.abrir(t, id)
	m := d.Itens[0]
	if !m.RemetenteConfirmado || m.ResponderPara != "maria@cliente.test" || m.Anexos[0].Nome != "comprovante.pdf" {
		t.Fatalf("mensagem: %+v", m)
	}
	r := x.dono.do("GET", rotaCorreio+"/anexos/"+m.Anexos[0].ID.String(), nil)
	expect(t, r, 200)
	for k, v := range map[string]string{"X-Content-Type-Options": "nosniff", "Content-Security-Policy": "default-src 'none'", "Content-Type": "application/octet-stream"} {
		if got := r.Header.Get(k); got != v {
			t.Fatalf("%s = %q, esperado %q", k, got, v)
		}
	}
	if cd := r.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") {
		t.Fatalf("Content-Disposition %q", cd)
	}
	var lidas int
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'console.ler' AND alvo_nome = 'E-mail da empresa'`).Scan(&lidas); err != nil || lidas != 2 {
		t.Fatalf("leituras na auditoria: %d (%v)", lidas, err)
	}

	expect(t, x.dono.do("POST", rotaCorreio+"/conversas/"+id.String()+"/lida", nil), 204)
	var cfg correio.CorreioConfiguracao
	x.dono.do("GET", rotaCorreio+"/configuracao", nil).JSON(&cfg)
	if !cfg.RecebimentoConfigurado || cfg.EnvioLigado || cfg.NaoLidas["contato"] != 0 || len(cfg.Enderecos) != 3 || cfg.OcupadoBytes == 0 {
		t.Fatalf("configuração: %+v", cfg)
	}
	expect(t, x.dono.do("POST", rotaCorreio+"/conversas/"+id.String()+"/arquivar", map[string]any{}), 204)
	if x.lista(t, "contato").Total != 0 || x.lista(t, "arquivados").Total != 1 {
		t.Fatal("arquivar não tirou da caixa")
	}
	expect(t, x.dono.do("POST", rotaCorreio+"/conversas/"+id.String()+"/arquivar", map[string]any{"desfazer": true}), 204)
	expect(t, x.dono.do("POST", rotaCorreio+"/conversas/"+id.String()+"/descartar", map[string]any{}), 204)
	if x.lista(t, "contato").Total != 0 || x.lista(t, "descartados").Total != 1 {
		t.Fatal("descartar não tirou da caixa")
	}
	// excluir exige motivo e apaga os arquivos
	expect(t, x.dono.do("DELETE", rotaCorreio+"/conversas/"+id.String(), map[string]any{"motivo": "curto"}), 422)
	expect(t, x.dono.do("DELETE", rotaCorreio+"/conversas/"+id.String(), map[string]any{"motivo": "Pedido do titular dos dados"}), 204)
	if n := x.arquivos(t); n != 0 {
		t.Fatalf("sobraram %d arquivos", n)
	}
}

func TestCorreioConsoleEnvioDesligado(t *testing.T) {
	x := setupTelaCorreio(t, false)
	expect(t, x.dono.do("POST", rotaCorreio+"/mensagens", map[string]any{"id": uuid.NewString(), "de": "contato", "para": "ana@cliente.nitrous.test", "assunto": "Oi", "texto": "Olá"}), 409)
	// agendado quando o envio estava ligado: com a chave desligada, espera
	if _, err := x.h.db.Sys.Exec(context.Background(), `WITH c AS (INSERT INTO plataforma_correio_conversas (id, caixa, participante, estado, estado_em, ultima_mensagem_em, criado_em)
		VALUES (gen_random_uuid(), 'contato', 'ana@cliente.nitrous.test', 'aberta', now(), now(), now()) RETURNING id)
		INSERT INTO plataforma_correio_mensagens (id, conversa_id, sentido, message_id, estado_envio, agendada_para, recebida_em, de, para, texto)
		SELECT gen_random_uuid(), id, 'saida', 'espera@nitrous.test', 'agendada', now() - interval '1 minute', now(), 'contato@nitrous.test', 'ana@cliente.nitrous.test', 'x' FROM c`); err != nil {
		t.Fatal(err)
	}
	if err := x.h.app.Correio.EnviarAgendadas(context.Background()); err != nil {
		t.Fatal(err)
	}
	var estado string
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT estado_envio FROM plataforma_correio_mensagens WHERE message_id = 'espera@nitrous.test'`).Scan(&estado); err != nil || estado != "agendada" {
		t.Fatalf("estado %q (%v)", estado, err)
	}
	if len(x.enviadas()) != 0 {
		t.Fatal("enviou com a chave desligada")
	}
}

func TestCorreioConsoleResponderEEscrever(t *testing.T) {
	x := setupTelaCorreio(t, true)
	x.receber(t, "suporte@nitrous.test", "ana@cliente.nitrous.test", mensagemDe(dmarcOK, "From: Ana <ana@cliente.nitrous.test>", "Subject: Dúvida", "Message-ID: <duvida@cliente.nitrous.test>"), correio.Guardada)
	// outra pessoa entra na conversa sabendo o Message-ID, sem passar no DMARC (N8)
	x.receber(t, "suporte@nitrous.test", "golpe@outro.nitrous.test", mensagemDe("From: Ana <golpe@outro.nitrous.test>", "Subject: Re: Dúvida",
		"Message-ID: <intruso@outro.nitrous.test>", "In-Reply-To: <duvida@cliente.nitrous.test>"), correio.Guardada)
	id := x.lista(t, "suporte").Items[0].ID
	d := x.abrir(t, id)
	if len(d.Itens) != 2 || d.Itens[1].RemetenteConfirmado || d.Itens[1].ResponderPara != "" || d.Itens[0].ResponderPara != "ana@cliente.nitrous.test" {
		t.Fatalf("mensagens: %+v", d.Itens)
	}
	rota := rotaCorreio + "/conversas/" + id.String() + "/responder"
	resposta := func(mensagem uuid.UUID, para string, extra map[string]any) map[string]any {
		m := map[string]any{"id": uuid.NewString(), "mensagem_id": mensagem, "para": para, "texto": "Olá, Ana."}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	// sem confirmação não responde a quem não passou no DMARC, nem troca o destinatário da mensagem confirmada
	expect(t, x.dono.do("POST", rota, resposta(d.Itens[1].ID, "golpe@outro.nitrous.test", nil)), 422)
	expect(t, x.dono.do("POST", rota, resposta(d.Itens[0].ID, "golpe@outro.nitrous.test", nil)), 422)
	expect(t, x.dono.do("POST", rota, resposta(d.Itens[0].ID, "ana@cliente.nitrous.test\r\nBcc: x@nitrous.test", nil)), 422)
	expect(t, x.dono.do("POST", rota, resposta(d.Itens[0].ID, "ana@cliente.nitrous.test", map[string]any{"cc": []string{"a@nitrous.test\nBcc: b@nitrous.test"}})), 422)
	if len(x.enviadas()) != 0 {
		t.Fatal("enviou apesar da recusa")
	}
	corpo := resposta(d.Itens[0].ID, "ana@cliente.nitrous.test", map[string]any{"anexos": []map[string]any{{"nome": "guia.txt", "dados": base64.StdEncoding.EncodeToString([]byte("passo a passo"))}}})
	var env correio.CorreioEnviado
	r := x.dono.do("POST", rota, corpo)
	expect(t, r, 200)
	r.JSON(&env)
	// repetir o mesmo pedido não envia de novo
	expect(t, x.dono.do("POST", rota, corpo), 200)
	saiu := x.enviadas()
	if env.Estado != "enviada" || len(saiu) != 1 {
		t.Fatalf("%+v, %d enviadas", env, len(saiu))
	}
	m := saiu[0]
	if m.De != `"Nitrous Suporte" <suporte@nitrous.test>` || m.Para != "ana@cliente.nitrous.test" || m.Assunto != "Re: Dúvida" ||
		m.InReplyTo != "duvida@cliente.nitrous.test" || m.MessageID != env.ID.String()+"@nitrous.test" || len(m.Anexos) != 1 {
		t.Fatalf("mensagem: %+v", m)
	}

	expect(t, x.dono.do("POST", rotaCorreio+"/mensagens", map[string]any{"id": uuid.NewString(), "de": "naoexiste", "para": "a@cliente.nitrous.test", "assunto": "Oi", "texto": "Olá"}), 422)
	expect(t, x.dono.do("POST", rotaCorreio+"/mensagens", map[string]any{"id": uuid.NewString(), "de": "contato", "para": "a@cliente.nitrous.test", "assunto": "Oi\r\nBcc: b@nitrous.test", "texto": "Olá"}), 422)
	// falha do servidor de e-mail fica registrada, sem repetir sozinha
	x.mem.Erro = mail.ErrEnderecoSuprimido
	r = x.dono.do("POST", rotaCorreio+"/mensagens", map[string]any{"id": uuid.NewString(), "de": "contato", "para": "b@cliente.nitrous.test", "assunto": "Oi", "texto": "Olá"})
	expect(t, r, 200)
	if r.M()["estado"] != "recusada" || r.M()["erro_envio"] != "bloqueio_provedor" {
		t.Fatalf("%s", r.Body)
	}
	x.mem.Erro = mail.ErrEnvioIncerto
	r = x.dono.do("POST", rotaCorreio+"/mensagens", map[string]any{"id": uuid.NewString(), "de": "contato", "para": "c@cliente.nitrous.test", "assunto": "Oi", "texto": "Olá"})
	expect(t, r, 200)
	if r.M()["estado"] != "incerta" {
		t.Fatalf("%s", r.Body)
	}
	x.mem.Erro = nil
	if err := x.h.app.Correio.EnviarAgendadas(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(x.enviadas()) != 1 {
		t.Fatal("a rotina repetiu um envio")
	}
	if n := x.lista(t, "enviados").Total; n != 3 {
		t.Fatalf("enviados: %d", n)
	}
}

func TestCorreioConsoleAgendarECancelar(t *testing.T) {
	x := setupTelaCorreio(t, true)
	base := time.Now()
	x.h.app.Correio.Agora(func() time.Time { return base })
	agendar := func(quando time.Time) (uuid.UUID, resp) {
		id := uuid.New()
		return id, x.dono.do("POST", rotaCorreio+"/mensagens", map[string]any{"id": id, "de": "financeiro", "para": "a@cliente.nitrous.test", "assunto": "Cobrança", "texto": "Olá", "agendar_para": quando.Format(time.RFC3339)})
	}
	_, r := agendar(base.Add(-time.Hour))
	expect(t, r, 422)
	sai, r := agendar(base.Add(2 * time.Hour))
	expect(t, r, 200)
	cancela, r := agendar(base.Add(2 * time.Hour))
	expect(t, r, 200)
	expect(t, x.dono.do("POST", rotaCorreio+"/mensagens/"+cancela.String()+"/cancelar", nil), 204)
	expect(t, x.dono.do("POST", rotaCorreio+"/mensagens/"+cancela.String()+"/cancelar", nil), 409)
	rodar := func() {
		if err := x.h.app.Correio.EnviarAgendadas(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	rodar()
	if len(x.enviadas()) != 0 {
		t.Fatal("saiu antes da hora")
	}
	x.h.app.Correio.Agora(func() time.Time { return base.Add(3 * time.Hour) })
	rodar()
	rodar()
	saiu := x.enviadas()
	if len(saiu) != 1 || saiu[0].MessageID != sai.String()+"@nitrous.test" {
		t.Fatalf("enviadas: %+v", saiu)
	}
}

func TestCorreioConsoleChamadoEBloqueio(t *testing.T) {
	x := setupTelaCorreio(t, false)
	cadastroComEmail(t, x.h, "Mercado do Chamado", "dona.chamado@nitrous.test")
	x.receber(t, "suporte@nitrous.test", "dona.chamado@nitrous.test", mensagemDe("From: dona.chamado@nitrous.test", "Subject: Sem confirmação", "Message-ID: <c0@nitrous.test>"), correio.Guardada)
	x.receber(t, "suporte@nitrous.test", "estranho@cliente.nitrous.test", mensagemDe(dmarcOK, "From: estranho@cliente.nitrous.test", "Subject: Quem sou", "Message-ID: <c1@nitrous.test>"), correio.Guardada)
	x.receber(t, "suporte@nitrous.test", "dona.chamado@nitrous.test", mensagemDe(dmarcOK, "From: dona.chamado@nitrous.test", "Subject: Nota não emite", "Message-ID: <c2@nitrous.test>"), correio.Guardada)
	previa := func(assunto string) (uuid.UUID, uuid.UUID, correio.CorreioChamadoPrevia) {
		t.Helper()
		for _, c := range x.lista(t, "suporte").Items {
			if c.Assunto == assunto {
				m := x.abrir(t, c.ID).Itens[0].ID
				var p correio.CorreioChamadoPrevia
				r := x.dono.do("GET", rotaCorreio+"/conversas/"+c.ID.String()+"/chamado?mensagem="+m.String(), nil)
				expect(t, r, 200)
				r.JSON(&p)
				return c.ID, m, p
			}
		}
		t.Fatal("conversa não encontrada: " + assunto)
		return uuid.Nil, uuid.Nil, correio.CorreioChamadoPrevia{}
	}
	for _, a := range []string{"Sem confirmação", "Quem sou"} {
		if _, _, p := previa(a); p.Disponivel || p.Motivo != "Remetente não identificado como usuário." || len(p.Empresas) != 0 {
			t.Fatalf("%s: %+v", a, p)
		}
	}
	conversa, mensagem, p := previa("Nota não emite")
	if !p.Disponivel || len(p.Empresas) != 1 || p.Empresas[0].Nome != "Mercado do Chamado" || p.Texto == "" {
		t.Fatalf("prévia: %+v", p)
	}
	rota := rotaCorreio + "/conversas/" + conversa.String() + "/chamado"
	corpo := map[string]any{"mensagem_id": mensagem, "empresa_id": p.Empresas[0].ID, "motivo": "Pedido de suporte por e-mail"}
	expect(t, x.dono.do("POST", rota, map[string]any{"mensagem_id": mensagem, "empresa_id": uuid.New(), "motivo": "Pedido de suporte por e-mail"}), 409)
	expect(t, x.dono.do("POST", rota, corpo), 200)
	expect(t, x.dono.do("POST", rota, corpo), 409)
	var n, mensagens int
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT count(*), coalesce(sum((SELECT count(*) FROM suporte_mensagens m WHERE m.chamado_id = c.id)), 0)
		FROM suporte_chamados c WHERE tenant_id = $1`, p.Empresas[0].ID).Scan(&n, &mensagens); err != nil || n != 1 || mensagens != 1 {
		t.Fatalf("chamados %d, mensagens %d (%v)", n, mensagens, err)
	}

	motivo := "Envio repetido de propaganda"
	expect(t, x.dono.do("POST", rotaCorreio+"/bloqueios", map[string]any{"remetente": "@cliente.nitrous.test", "motivo": motivo}), 204)
	x.receber(t, "suporte@nitrous.test", "estranho@cliente.nitrous.test", mensagemDe("From: estranho@cliente.nitrous.test", "Message-ID: <c3@nitrous.test>"), correio.Bloqueada)
	var b []correio.CorreioBloqueio
	x.dono.do("GET", rotaCorreio+"/bloqueios", nil).JSON(&b)
	if len(b) != 1 || b[0].Recusadas != 1 {
		t.Fatalf("bloqueios: %+v", b)
	}
	expect(t, x.dono.do("DELETE", rotaCorreio+"/bloqueios/"+b[0].ID.String(), nil), 204)

	r := x.dono.do("POST", rotaCorreio+"/modelos", map[string]any{"nome": "Boas-vindas", "assunto": "Bem-vindo", "texto": "Olá!"})
	expect(t, r, http.StatusCreated)
	expect(t, x.dono.do("POST", rotaCorreio+"/modelos", map[string]any{"nome": "Boas-vindas", "assunto": "", "texto": "x"}), 409)
	expect(t, x.dono.do("DELETE", rotaCorreio+"/modelos/"+r.M()["id"].(string), nil), 204)
}

// estados conta as mensagens de saída da conversa em cada estado de envio.
func (x telaCorreio) estados(t *testing.T, conversa uuid.UUID) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, m := range x.abrir(t, conversa).Itens {
		if m.EstadoEnvio != "" {
			out[m.EstadoEnvio]++
		}
	}
	return out
}

func (x telaCorreio) auditadas(t *testing.T, acao string) int {
	t.Helper()
	var n int
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = $1`, acao).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func novaMensagem(extra map[string]any) map[string]any {
	m := map[string]any{"id": uuid.NewString(), "de": "contato", "para": "a@cliente.nitrous.test", "assunto": "Proposta", "texto": "Olá"}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

// B1: arquivar ou descartar cancela o envio agendado, e a limpeza não apaga mensagem por enviar.
func TestCorreioConsoleGuardarCancelaAgendada(t *testing.T) {
	x := setupTelaCorreio(t, true)
	depois := time.Now().Add(2 * time.Hour).Format(time.RFC3339)
	for _, rota := range []string{"arquivar", "descartar"} {
		var env correio.CorreioEnviado
		r := x.dono.do("POST", rotaCorreio+"/mensagens", novaMensagem(map[string]any{"agendar_para": depois}))
		expect(t, r, 200)
		r.JSON(&env)
		expect(t, x.dono.do("POST", rotaCorreio+"/conversas/"+env.ConversaID.String()+"/"+rota, map[string]any{}), 204)
		if e := x.estados(t, env.ConversaID); e["cancelada"] != 1 || e["agendada"] != 0 {
			t.Fatalf("%s: %v", rota, e)
		}
		if x.auditadas(t, "correio."+rota) != 1 {
			t.Fatalf("%s sem auditoria", rota)
		}
	}
	// conversa vencida que ainda tem envio por sair (gravada direto): a limpeza a deixa
	if _, err := x.h.db.Sys.Exec(context.Background(), `WITH c AS (INSERT INTO plataforma_correio_conversas (id, caixa, participante, estado, estado_em, ultima_mensagem_em, criado_em)
		VALUES (gen_random_uuid(), 'contato', 'b@cliente.nitrous.test', 'descartada', now() - interval '40 days', now(), now()) RETURNING id)
		INSERT INTO plataforma_correio_mensagens (id, conversa_id, sentido, message_id, estado_envio, agendada_para, recebida_em, de, para, texto)
		SELECT gen_random_uuid(), id, 'saida', 'por-sair@nitrous.test', 'agendada', now() + interval '1 day', now(), 'contato@nitrous.test', 'b@cliente.nitrous.test', 'x' FROM c`); err != nil {
		t.Fatal(err)
	}
	if _, err := x.h.app.Correio.Purgar(context.Background()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_correio_mensagens WHERE message_id = 'por-sair@nitrous.test'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("a limpeza apagou o envio agendado: %d (%v)", n, err)
	}
}

// Endereço desativado: a conversa continua respondível, por outro endereço ativo.
func TestCorreioConsoleResponderDeCaixaDesativada(t *testing.T) {
	x := setupTelaCorreio(t, true)
	x.receber(t, "suporte@nitrous.test", "ana@cliente.nitrous.test", mensagemDe(dmarcOK, "From: ana@cliente.nitrous.test", "Subject: Dúvida", "Message-ID: <d1@cliente.nitrous.test>"), correio.Guardada)
	id := x.lista(t, "suporte").Items[0].ID
	m := x.abrir(t, id).Itens[0].ID
	var cfg correio.CorreioConfiguracao
	x.dono.do("GET", rotaCorreio+"/configuracao", nil).JSON(&cfg)
	desativar := func(ativo bool) {
		for _, e := range cfg.Enderecos {
			if e.Local == "suporte" {
				expect(t, x.dono.do("PUT", rotaCorreio+"/enderecos/"+e.ID.String(), map[string]any{"nome": e.Nome, "assinatura": "", "ativo": ativo}), 204)
			}
		}
	}
	desativar(false)
	defer desativar(true)
	rota := rotaCorreio + "/conversas/" + id.String() + "/responder"
	corpo := map[string]any{"id": uuid.NewString(), "mensagem_id": m, "para": "ana@cliente.nitrous.test", "texto": "Olá"}
	expect(t, x.dono.do("POST", rota, corpo), 422)
	corpo["de"] = "contato"
	expect(t, x.dono.do("POST", rota, corpo), 200)
	if s := x.enviadas(); len(s) != 1 || s[0].De != `"Nitrous Contato" <contato@nitrous.test>` {
		t.Fatalf("enviadas: %+v", s)
	}
}

// O mesmo identificador com outro conteúdo é recusado: a alteração não se perde em silêncio.
func TestCorreioConsoleMesmoEnvioComOutroTexto(t *testing.T) {
	x := setupTelaCorreio(t, true)
	corpo := novaMensagem(nil)
	expect(t, x.dono.do("POST", rotaCorreio+"/mensagens", corpo), 200)
	expect(t, x.dono.do("POST", rotaCorreio+"/mensagens", corpo), 200)
	for campo, v := range map[string]any{"texto": "Outro texto", "para": "outra@cliente.nitrous.test", "assunto": "Outro assunto",
		"cc": []string{"copia@nitrous.test"}, "anexos": []map[string]any{{"nome": "a.txt", "dados": base64.StdEncoding.EncodeToString([]byte("a"))}}} {
		outro := map[string]any{}
		for k, val := range corpo {
			outro[k] = val
		}
		outro[campo] = v
		if r := x.dono.do("POST", rotaCorreio+"/mensagens", outro); r.Status != 409 {
			t.Fatalf("%s: %d %s", campo, r.Status, r.Body)
		}
	}
	if n := len(x.enviadas()); n != 1 {
		t.Fatalf("saíram %d", n)
	}
}

// A rotina tira da fila uma mensagem de cada vez: uma falha no meio não deixa as outras como «enviando».
func TestCorreioConsoleAgendadasUmaDeCadaVez(t *testing.T) {
	x := setupTelaCorreio(t, true)
	base := time.Now()
	x.h.app.Correio.Agora(func() time.Time { return base })
	for range 2 {
		expect(t, x.dono.do("POST", rotaCorreio+"/mensagens", novaMensagem(map[string]any{"agendar_para": base.Add(time.Hour).Format(time.RFC3339)})), 200)
	}
	var naFila []int
	x.mem.AoEnviar = func(ctx context.Context, m mail.Msg) {
		if m.MessageID == "" {
			return
		}
		var n int
		if err := x.h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM plataforma_correio_mensagens WHERE estado_envio = 'agendada'`).Scan(&n); err != nil {
			t.Error(err)
		}
		naFila = append(naFila, n)
	}
	defer func() { x.mem.AoEnviar = nil }()
	x.h.app.Correio.Agora(func() time.Time { return base.Add(2 * time.Hour) })
	if err := x.h.app.Correio.EnviarAgendadas(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(naFila) != 2 || naFila[0] != 1 || naFila[1] != 0 {
		t.Fatalf("na fila durante cada envio: %v", naFila)
	}
}

// Auditoria de cada ação, limites do envio e envio interrompido.
func TestCorreioConsoleAuditoriaELimites(t *testing.T) {
	x := setupTelaCorreio(t, true)
	depois := time.Now().Add(2 * time.Hour).Format(time.RFC3339)
	var env correio.CorreioEnviado
	r := x.dono.do("POST", rotaCorreio+"/mensagens", novaMensagem(nil))
	expect(t, r, 200)
	r.JSON(&env)
	conversa := rotaCorreio + "/conversas/" + env.ConversaID.String()
	m := x.abrir(t, env.ConversaID).Itens[0].ID
	expect(t, x.dono.do("POST", conversa+"/responder", map[string]any{"id": uuid.NewString(), "mensagem_id": m, "para": "a@cliente.nitrous.test", "texto": "Olá"}), 200)
	ag := novaMensagem(map[string]any{"agendar_para": depois})
	expect(t, x.dono.do("POST", rotaCorreio+"/mensagens", ag), 200)
	expect(t, x.dono.do("POST", rotaCorreio+"/mensagens/"+ag["id"].(string)+"/cancelar", nil), 204)
	expect(t, x.dono.do("POST", conversa+"/arquivar", map[string]any{}), 204)
	expect(t, x.dono.do("POST", conversa+"/descartar", map[string]any{}), 204)
	expect(t, x.dono.do("POST", rotaCorreio+"/bloqueios", map[string]any{"remetente": "@spam.nitrous.test", "motivo": "Propaganda repetida"}), 204)
	r = x.dono.do("POST", rotaCorreio+"/modelos", map[string]any{"nome": "Auditado", "assunto": "", "texto": "Olá"})
	expect(t, r, http.StatusCreated)
	expect(t, x.dono.do("DELETE", rotaCorreio+"/modelos/"+r.M()["id"].(string), nil), 204)
	for _, a := range []string{"correio.enviar", "correio.responder", "correio.agendar", "correio.cancelar_agendamento", "correio.arquivar", "correio.descartar", "correio.bloquear"} {
		if x.auditadas(t, a) != 1 {
			t.Fatalf("auditoria de %s: %d", a, x.auditadas(t, a))
		}
	}
	var modelos int
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao LIKE 'correio.%modelo%'`).Scan(&modelos); err != nil || modelos != 2 {
		t.Fatalf("auditoria dos modelos: %d (%v)", modelos, err)
	}

	var copias []string
	for i := range 11 {
		copias = append(copias, fmt.Sprintf("c%d@nitrous.test", i))
	}
	expect(t, x.dono.do("POST", rotaCorreio+"/mensagens", novaMensagem(map[string]any{"cc": copias})), 422)
	expect(t, x.dono.do("POST", rotaCorreio+"/mensagens", novaMensagem(map[string]any{"anexos": []map[string]any{
		{"nome": "grande.bin", "dados": base64.StdEncoding.EncodeToString(make([]byte, 4<<20+1))}}})), 422)

	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE plataforma_correio_mensagens SET estado_envio = 'enviando', agendada_para = now() - interval '11 minutes' WHERE id = $1`, env.ID); err != nil {
		t.Fatal(err)
	}
	if err := x.h.app.Correio.EnviarAgendadas(context.Background()); err != nil {
		t.Fatal(err)
	}
	var estado string
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT estado_envio FROM plataforma_correio_mensagens WHERE id = $1`, env.ID).Scan(&estado); err != nil || estado != "incerta" {
		t.Fatalf("envio interrompido: %q (%v)", estado, err)
	}
}
