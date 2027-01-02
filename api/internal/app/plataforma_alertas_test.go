package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/webpush"
	"nitrous/api/internal/registros"
)

// REG-07 e CD-43: as detecções, cada uma logo abaixo e no limite, e os canais novos, que nascem desligados.

type cenarioAlertas struct {
	h      *harness
	dono   *client
	agora  time.Time // relógio fixo da rotina (Brasília, quarta-feira ao meio-dia)
	tenant uuid.UUID
}

const nomeEmpresaAlertas = "Armarinho Sigiloso"

func novoCenarioAlertas(t *testing.T) *cenarioAlertas {
	t.Helper()
	h := setupConsole(t)
	execSys(t, h, `TRUNCATE plataforma_deteccoes, plataforma_push_aparelhos, plataforma_sino, plataforma_alertas, plataforma_ideias, plataforma_tarefas CASCADE`)
	execSys(t, h, `DELETE FROM plataforma_config WHERE chave = 'resumo_ultimo'`)
	execSys(t, h, `UPDATE plataforma_config SET valor = '{"versao":1}' WHERE chave = 'alertas_canais'`)
	execSys(t, h, `UPDATE plataforma_config SET valor = '{"ativo":false,"hora":8,"alertas":true}' WHERE chave = 'resumo'`)
	dono := donoComDuasEtapas(t, h)
	_, email := h.empresa(nomeEmpresaAlertas)
	return &cenarioAlertas{h: h, dono: dono, agora: time.Date(2031, 3, 12, 12, 0, 0, 0, br.Local()), tenant: tenantDe(t, h, email)}
}

// rodar roda a rotina com o relógio fixo e devolve o relógio ao normal (as rotas usam a hora real).
func (c *cenarioAlertas) rodar(t *testing.T, em time.Time) {
	t.Helper()
	svc := c.h.app.Plataforma
	svc.Now = func() time.Time { return em }
	defer func() { svc.Now = time.Now }()
	svc.ResetarPassoAlertas()
	if err := svc.Avisar(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// episodio diz se a chave existe, se está aberta e quantos avisos no sino levam o título dela.
func (c *cenarioAlertas) episodio(t *testing.T, chave string) (existe, aberto bool, sinos int) {
	t.Helper()
	err := c.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) > 0, coalesce(bool_or(resolvido_em IS NULL), false),
		(SELECT count(*)::int FROM plataforma_sino s WHERE s.titulo IN (SELECT titulo FROM plataforma_deteccoes WHERE chave = $1))
		FROM plataforma_deteccoes WHERE chave = $1`, chave).Scan(&existe, &aberto, &sinos)
	if err != nil {
		t.Fatal(err)
	}
	return
}

func (c *cenarioAlertas) exclusoes(t *testing.T, n int, em time.Time, ator uuid.UUID) {
	t.Helper()
	execSys(t, c.h, `INSERT INTO audit_log (id, tenant_id, entidade, acao, ator_tipo, ator_id, ator_nome, canal, dados, created_at)
		SELECT gen_random_uuid(), $1, 'cliente', 'excluido', 'usuario', $2, 'Fulano 111.444.777-35', 'web', '{"cpf":"111.444.777-35","nome":"Fulano de Tal"}', $3
		FROM generate_series(1, $4)`, c.tenant, ator, em, n)
}

func (c *cenarioAlertas) recusas(t *testing.T, n int, em time.Time, ator uuid.UUID) {
	t.Helper()
	execSys(t, c.h, `INSERT INTO acesso_log (id, tenant_id, seq, criado_em, ator_tipo, ator_id, usuario_id, canal, evento, hash_anterior, hash)
		SELECT gen_random_uuid(), $1, 1000 + g, $3, 'usuario', $2, $2, 'web', 'negado', '\x00', '\x00' FROM generate_series(1, $4) g`, c.tenant, ator, em, n)
}

// errosDoConsole grava n erros na auditoria do console; com acao vazia, cada um tem uma ação diferente.
func (c *cenarioAlertas) errosDoConsole(t *testing.T, n int, acao string, em time.Time) {
	t.Helper()
	execSys(t, c.h, `INSERT INTO plataforma_auditoria (id, ocorrido_em, ator_id, ator_email, acao, alvo_tipo, motivo)
		SELECT gen_random_uuid(), $1, gen_random_uuid(), 'x@nitrous.test', coalesce(nullif($2, ''), 'a' || g || '_' || left(gen_random_uuid()::text, 8) || '.erro'), 'config', 'CPF 111.444.777-35'
		FROM generate_series(1, $3) g`, em, acao, n)
}

func TestAlertasExclusaoNoLimiteSemRepetirEReabre(t *testing.T) {
	c := novoCenarioAlertas(t)
	chave, ator := "exclusao|"+c.tenant.String(), uuid.New()
	c.exclusoes(t, 49, c.agora.Add(-time.Minute), ator)
	c.exclusoes(t, 49, c.agora.Add(-time.Minute), uuid.New()) // outra pessoa não soma
	c.rodar(t, c.agora)
	if existe, _, _ := c.episodio(t, chave); existe {
		t.Fatal("49 exclusões por pessoa não alertam")
	}
	c.exclusoes(t, 1, c.agora.Add(-time.Minute), ator)
	c.rodar(t, c.agora)
	c.rodar(t, c.agora.Add(time.Minute))
	if _, aberto, sinos := c.episodio(t, chave); !aberto || sinos != 1 {
		t.Fatalf("50 exclusões alertam uma vez: aberto=%v sinos=%d", aberto, sinos)
	}
	depois := c.agora.Add(30 * time.Minute)
	c.rodar(t, depois)
	if _, aberto, _ := c.episodio(t, chave); aberto {
		t.Fatal("fora da janela o alerta encerra")
	}
	c.exclusoes(t, 50, depois.Add(-time.Minute), ator)
	c.rodar(t, depois.Add(time.Second))
	if _, aberto, sinos := c.episodio(t, chave); !aberto || sinos != 2 {
		t.Fatalf("voltou: alerta novo: aberto=%v sinos=%d", aberto, sinos)
	}

	// o que a pessoa vê leva ao registro e não carrega dado de cliente
	r := c.dono.do("GET", "/v1/plataforma/alertas", nil)
	expect(t, r, 200)
	corpo := string(r.Body)
	if !strings.Contains(corpo, "empresa="+c.tenant.String()) || !strings.Contains(corpo, "tipo=alteracoes") || !strings.Contains(corpo, nomeEmpresaAlertas+": 50 exclusões") {
		t.Fatalf("alerta recente: %s", corpo)
	}
	var sino string
	if err := c.h.db.Sys.QueryRow(context.Background(), `SELECT string_agg(titulo || ' ' || detalhe, ' ') FROM plataforma_sino`).Scan(&sino); err != nil {
		t.Fatal(err)
	}
	for _, proibido := range []string{"111.444.777-35", "Fulano", ator.String()} {
		if strings.Contains(corpo, proibido) || strings.Contains(sino, proibido) {
			t.Fatalf("%q não pode aparecer no alerta", proibido)
		}
	}
}

func TestAlertasAcessoRecusadoNoLimite(t *testing.T) {
	c := novoCenarioAlertas(t)
	ator := uuid.New()
	c.recusas(t, 9, c.agora.Add(-time.Minute), ator)
	c.rodar(t, c.agora)
	if existe, _, _ := c.episodio(t, "acesso|"+c.tenant.String()); existe {
		t.Fatal("9 recusas não alertam")
	}
	c.recusas(t, 1, c.agora.Add(-time.Minute), ator)
	c.rodar(t, c.agora)
	if _, aberto, sinos := c.episodio(t, "acesso|"+c.tenant.String()); !aberto || sinos != 1 {
		t.Fatalf("10 recusas alertam: aberto=%v sinos=%d", aberto, sinos)
	}
	c.rodar(t, c.agora.Add(30*time.Minute))
	if _, aberto, _ := c.episodio(t, "acesso|"+c.tenant.String()); aberto {
		t.Fatal("fora da janela o alerta encerra")
	}
}

func TestAlertasErrosRepetidosEEmAumento(t *testing.T) {
	c := novoCenarioAlertas(t)
	c.errosDoConsole(t, 9, "teste.erro", c.agora.Add(-time.Minute))
	c.rodar(t, c.agora)
	if existe, _, _ := c.episodio(t, "erros_repetidos|plataforma"); existe {
		t.Fatal("9 erros iguais não alertam")
	}
	c.errosDoConsole(t, 1, "teste.erro", c.agora.Add(-time.Minute))
	c.rodar(t, c.agora)
	if _, aberto, _ := c.episodio(t, "erros_repetidos|plataforma"); !aberto {
		t.Fatal("10 erros iguais em 15 minutos alertam")
	}

	// em aumento: 20 na última hora, sem nenhum antes
	outro := c.agora.AddDate(0, 0, 10)
	c.errosDoConsole(t, 19, "", outro.Add(-30*time.Minute))
	c.rodar(t, outro)
	if existe, _, _ := c.episodio(t, "erros_repetidos|pico"); existe {
		t.Fatal("19 erros na última hora não são aumento")
	}
	c.errosDoConsole(t, 1, "", outro.Add(-30*time.Minute))
	c.rodar(t, outro)
	if _, aberto, _ := c.episodio(t, "erros_repetidos|pico"); !aberto {
		t.Fatal("20 erros na última hora sem histórico são aumento")
	}
	// com média de 8 por hora antes, 24 é só o triplo; 25 passa
	base := c.agora.AddDate(0, 0, 20)
	c.errosDoConsole(t, 192, "", base.Add(-5*time.Hour))
	c.errosDoConsole(t, 24, "", base.Add(-30*time.Minute))
	c.rodar(t, base)
	if _, aberto, _ := c.episodio(t, "erros_repetidos|pico"); aberto {
		t.Fatal("o triplo exato da média não é aumento")
	}
	c.errosDoConsole(t, 1, "", base.Add(-30*time.Minute))
	c.rodar(t, base)
	if _, aberto, _ := c.episodio(t, "erros_repetidos|pico"); !aberto {
		t.Fatal("acima do triplo da média é aumento")
	}
}

func TestAlertasIntegracaoParadaTarefaEIdeia(t *testing.T) {
	c := novoCenarioAlertas(t)
	falha := func(provedor, resultado string, antes time.Duration) {
		execSys(t, c.h, `INSERT INTO integracoes_eventos (tenant_id, provedor, em, tipo, resultado, resumo) VALUES ($1,$2,$3,'sincronizacao',$4,'Fulano de Tal')`,
			c.tenant, provedor, c.agora.Add(-antes), resultado)
	}
	// só falhas há menos de 6 horas
	falha("recente", "falhou", 5*time.Hour)
	falha("recente", "falhou", time.Hour)
	// houve um sucesso depois da primeira falha
	falha("voltou", "falhou", 8*time.Hour)
	falha("voltou", "ok", 2*time.Hour)
	falha("voltou", "falhou", time.Hour)
	// parada
	falha("parada", "falhou", 7*time.Hour)
	falha("parada", "falhou", time.Hour)
	execSys(t, c.h, `INSERT INTO plataforma_metricas (resolucao, coletado_em) VALUES ('min', $1)`, c.agora.Add(-5*time.Minute))
	c.rodar(t, c.agora)
	for provedor, quer := range map[string]bool{"recente": false, "voltou": false, "parada": true} {
		if existe, _, _ := c.episodio(t, "integracao|"+c.tenant.String()+"|"+provedor); existe != quer {
			t.Fatalf("integração %s: existe=%v", provedor, existe)
		}
	}
	const tarefa = "tarefa|Coletor de métricas da VPS"
	if existe, _, _ := c.episodio(t, tarefa); existe {
		t.Fatal("dentro da tolerância de 5 minutos a tarefa não está atrasada")
	}
	c.rodar(t, c.agora.Add(time.Second))
	if _, aberto, _ := c.episodio(t, tarefa); !aberto {
		t.Fatal("passada a tolerância, a tarefa alerta")
	}

	// a ideia semanal nasce desligada
	segunda := c.agora.AddDate(0, 0, -(int(c.agora.Weekday())+6)%7)
	execSys(t, c.h, `INSERT INTO plataforma_ideias (id, titulo, criado_em, atualizado_em) VALUES (gen_random_uuid(), 'Ideia de teste', $1, $1)`, segunda.AddDate(0, 0, -3))
	chave := "ideia|" + segunda.Format("2006-01-02")
	c.rodar(t, c.agora)
	if existe, _, _ := c.episodio(t, chave); existe {
		t.Fatal("o aviso de ideia nasce desligado")
	}
	execSys(t, c.h, `UPDATE plataforma_config SET valor = '{"versao":2,"silencio":true,"itens":{"ideia":{"ativo":true}}}' WHERE chave = 'alertas_canais'`)
	c.rodar(t, c.agora)
	c.rodar(t, c.agora.Add(time.Hour))
	if _, aberto, sinos := c.episodio(t, chave); !aberto || sinos != 1 {
		t.Fatalf("ideia da semana: aberto=%v sinos=%d", aberto, sinos)
	}
}

// ligar registra um aparelho e um celular confirmado do dono.
func (c *cenarioAlertas) aparelhoECelular(t *testing.T) {
	t.Helper()
	chave, _, err := webpush.GerarChaves()
	if err != nil {
		t.Fatal(err)
	}
	corpo := map[string]any{"endpoint": "https://push.exemplo.com/dono", "p256dh": chave, "auth": "AAAAAAAAAAAAAAAAAAAAAA", "motivo": "registrar o telefone do dono"}
	expect(t, c.dono.do("POST", "/v1/plataforma/alertas/aparelhos", corpo), 200)
	expect(t, c.dono.do("POST", "/v1/plataforma/alertas/aparelhos", corpo), 200)
	if n := contar(t, c.h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'alertas.aparelho_registrar'`); n != 1 {
		t.Fatalf("registrar de novo não é uma ação nova: %d", n)
	}
	execSys(t, c.h, `UPDATE users SET email_confirmado = true WHERE email = $1`, emailDono)
	execSys(t, c.h, `INSERT INTO usuario_celular (tenant_id, user_id, numero, verificado_em, alterado_em)
		SELECT tenant_id, id, '+5511900000000', now(), now() - interval '90 days' FROM users WHERE email = $1`, emailDono)
}

func (c *cenarioAlertas) salvar(t *testing.T, versao int, push, whatsapp bool, status int) {
	t.Helper()
	expect(t, c.dono.do("PUT", "/v1/plataforma/alertas", map[string]any{"versao": versao, "push": push, "whatsapp": whatsapp, "silencio": true, "itens": []any{},
		"motivo": "ajustar os canais de alerta"}), status)
}

func (c *cenarioAlertas) pushes() string {
	var b strings.Builder
	for _, e := range c.h.app.PushFalso.Enviados() {
		b.Write(e.Carga)
		b.WriteByte('\n')
	}
	return b.String()
}

func (c *cenarioAlertas) zaps() string {
	var b strings.Builder
	for _, m := range c.h.app.WhatsApp.Enviadas() {
		b.WriteString(m.Texto + "\n")
	}
	return b.String()
}

func TestAlertasCanaisDesligadosNaoEnviamNada(t *testing.T) {
	c := novoCenarioAlertas(t)
	c.aparelhoECelular(t)
	c.h.app.WhatsApp.Limpar()
	var est struct {
		Versao   int
		Push     struct{ Ligado, Disponivel bool }
		WhatsApp struct{ Ligado, Disponivel bool }
		Itens    []struct {
			Codigo string
			Ativo  bool
		}
	}
	r := c.dono.do("GET", "/v1/plataforma/alertas", nil)
	expect(t, r, 200)
	r.JSON(&est)
	if est.Versao != 1 || est.Push.Ligado || est.WhatsApp.Ligado || !est.Push.Disponivel || !est.WhatsApp.Disponivel || len(est.Itens) != 8 {
		t.Fatalf("o envio nasce desligado: %s", r.Body)
	}
	c.exclusoes(t, 50, c.agora.Add(-time.Minute), uuid.New())
	c.rodar(t, c.agora)
	teste := c.dono.do("POST", "/v1/plataforma/alertas/teste", map[string]any{"motivo": "conferir os canais desligados"})
	expect(t, teste, 200)
	if !strings.Contains(string(teste.Body), "Notificação no telefone desligada") || !strings.Contains(string(teste.Body), "WhatsApp desligado") {
		t.Fatalf("o teste diz qual canal está desligado: %s", teste.Body)
	}
	if c.pushes() != "" || c.zaps() != "" {
		t.Fatalf("desligado, nada sai: %q %q", c.pushes(), c.zaps())
	}
	// ligar depois não dispara o que já tinha acontecido
	c.salvar(t, 1, true, true, 200)
	c.rodar(t, c.agora.Add(time.Minute))
	if strings.Contains(c.pushes()+c.zaps(), "Exclusão") {
		t.Fatalf("alerta antigo disparado ao ligar: %s %s", c.pushes(), c.zaps())
	}
}

func TestAlertasCanaisLigadosSilencioEGrave(t *testing.T) {
	c := novoCenarioAlertas(t)
	c.aparelhoECelular(t)
	c.salvar(t, 1, true, true, 200)
	c.salvar(t, 1, false, false, 409) // outra janela
	c.salvar(t, 2, true, true, 200)   // sem mudança
	if n := contar(t, c.h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'config.alertas'`); n != 1 {
		t.Fatalf("salvar sem mudança não audita: %d", n)
	}
	c.h.app.WhatsApp.Limpar()
	noite := c.agora.Add(11 * time.Hour) // 23h
	c.exclusoes(t, 50, noite.Add(-time.Minute), uuid.New())
	c.recusas(t, 10, noite.Add(-time.Minute), uuid.New())
	c.falhaDeIntegracao(t, "parada", "falhou", noite.Add(-7*time.Hour))
	c.falhaDeIntegracao(t, "parada", "falhou", noite.Add(-time.Hour))
	c.rodar(t, noite)
	if p := c.pushes(); !strings.Contains(p, "Exclusão em grande quantidade") || strings.Contains(p, "Acesso fora do padrão") || strings.Contains(p, nomeEmpresaAlertas) {
		t.Fatalf("no silêncio só o grave sai, sem nome de empresa: %s", p)
	}
	if z := c.zaps(); !strings.Contains(z, "Exclusão em grande quantidade") || strings.Contains(z, "Acesso") || strings.Contains(z, nomeEmpresaAlertas) || strings.Contains(z, "111.444") {
		t.Fatalf("WhatsApp do grave: %s", z)
	}
	c.rodar(t, c.agora.Add(14*time.Hour)) // 2h: depois da meia-noite continua em silêncio
	if strings.Contains(c.pushes(), "Acesso fora do padrão") {
		t.Fatal("o silêncio atravessa a meia-noite")
	}
	c.rodar(t, c.agora.Add(19*time.Hour)) // 7h
	c.rodar(t, c.agora.Add(19*time.Hour+time.Minute))
	p := c.pushes()
	if n := strings.Count(p, "Integração parada"); n != 1 {
		t.Fatalf("o que segue aberto sai uma vez às 7h: %d em %s", n, p)
	}
	// o que já acabou não sai como se fosse atual: vai num resumo só
	if strings.Contains(p, "Acesso fora do padrão") {
		t.Fatalf("alerta encerrado enviado como atual: %s", p)
	}
	if n := strings.Count(p, "1 alerta ocorreu durante o horário de silêncio e já foi encerrado."); n != 1 {
		t.Fatalf("resumo dos encerrados: %d em %s", n, p)
	}
	if z := c.zaps(); strings.Contains(z, "Acesso") || strings.Contains(z, "Integração") || strings.Contains(z, "silêncio") {
		t.Fatalf("o WhatsApp é só para os graves: %s", z)
	}
}

func TestAlertasEmailContinuaComoEraEAparelhoConferido(t *testing.T) {
	c := novoCenarioAlertas(t)
	c.exclusoes(t, 50, c.agora.Add(-time.Minute), uuid.New())
	memoria := c.h.app.Mail.(*mail.Memoria)
	antes := len(memoria.Todas())
	c.rodar(t, c.agora)
	for _, m := range memoria.Todas()[antes:] {
		if strings.Contains(m.Assunto+m.Corpo, "Exclusão em grande quantidade") {
			t.Fatalf("detecção nova não vai por e-mail: %s", m.Assunto)
		}
	}
	// em produção o enviador só aceita os serviços de push dos navegadores
	pub, priv, err := webpush.GerarChaves()
	if err != nil {
		t.Fatal(err)
	}
	real, err := webpush.Novo(pub, priv, "mailto:teste@nitrous.test")
	if err != nil {
		t.Fatal(err)
	}
	c.h.app.Plataforma.ComAlertas(real.ComHosts(webpush.HostsConhecidos), c.h.app.IAM)
	expect(t, c.dono.do("POST", "/v1/plataforma/alertas/aparelhos", map[string]any{"endpoint": "https://push.exemplo.com/x", "p256dh": pub,
		"auth": "AAAAAAAAAAAAAAAAAAAAAA", "motivo": "endereço fora dos serviços conhecidos"}), 422)
	if n := contar(t, c.h, `SELECT count(*) FROM plataforma_push_aparelhos`); n != 0 {
		t.Fatalf("aparelho recusado não é gravado: %d", n)
	}
}

func TestAlertasSoParaODono(t *testing.T) {
	c := novoCenarioAlertas(t)
	outro, _ := c.h.empresa("Empresa Comum Alertas")
	expect(t, c.h.anon().do("GET", "/v1/plataforma/alertas", nil), 401)
	expect(t, outro.do("GET", "/v1/plataforma/alertas", nil), 404)
	expect(t, outro.do("PUT", "/v1/plataforma/alertas", map[string]any{"versao": 1, "push": true, "whatsapp": true, "silencio": true, "itens": []any{}, "motivo": "tentando sem ser o dono"}), 404)
	expect(t, outro.do("POST", "/v1/plataforma/alertas/aparelhos", map[string]any{"endpoint": "https://push.exemplo.com/x", "p256dh": "x", "auth": "x", "motivo": "tentando sem ser o dono"}), 404)
	expect(t, outro.do("POST", "/v1/plataforma/alertas/teste", map[string]any{"motivo": "tentando sem ser o dono"}), 404)
	expect(t, outro.do("POST", "/v1/plataforma/alertas/aparelhos/"+uuid.NewString()+"/remover", map[string]any{"motivo": "tentando sem ser o dono"}), 404)
}

func (c *cenarioAlertas) falhaDeIntegracao(t *testing.T, provedor, resultado string, em time.Time) {
	t.Helper()
	execSys(t, c.h, `INSERT INTO integracoes_eventos (tenant_id, provedor, em, tipo, resultado, resumo) VALUES ($1,$2,$3,'sincronizacao',$4,'teste')`,
		c.tenant, provedor, em, resultado)
}

// cada alerta do resumo por e-mail leva à tela que mostra o caso; origem desconhecida não ganha botão
func TestAlertasDestinoDeCadaOrigem(t *testing.T) {
	c := novoCenarioAlertas(t)
	casos := map[string]string{
		"empresas|Informe os custos mensais":                                    "#custos",
		"empresas|O plano Básico dá prejuízo neste mês":                         "#custos",
		"empresas|# integração(ões) com problema":                               "#integracoes",
		"empresas|# item(ns) com erro na fila «Mensagens»":                      "#filas",
		"empresas|# entrada(s) bloqueada(s) por senhas erradas nas últimas # h": "#seguranca",
		"empresas|Muitos avisos de senha errada em # h":                         "#seguranca",
		"empresas|Muitos códigos de duas etapas errados em # h":                 "#seguranca",
		"empresas|Há segredos cifrados com uma chave que não está no ambiente":  "#seguranca",
		"empresas|# segredo(s) ainda na chave anterior do cofre":                "#seguranca",
		"empresas|Origem sem tela":                                              "",
		"vps|Servidor quase cheio":                                              "#vps",
		"banco|Backup do banco atrasado":                                        "#banco",
		"fiscal|# nota(s) em contingência":                                      "#fiscal",
		"ia|# empresa(s) no teto de IA hoje":                                    "#ia",
	}
	for chave := range casos {
		area, _, _ := strings.Cut(chave, "|")
		execSys(t, c.h, `INSERT INTO plataforma_alertas (chave, nivel, area, titulo, primeiro_em, ultimo_envio) VALUES ($1,'atencao',$2,$1,$3,$3)`, chave, area, c.agora)
	}
	destinos := c.destinos(t)
	for chave, quer := range casos {
		if tem, ok := destinos[chave]; !ok || tem != quer {
			t.Errorf("%s: destino %q, esperado %q", chave, tem, quer)
		}
	}
}

// destinos são os alertas recentes: título e endereço do botão.
func (c *cenarioAlertas) destinos(t *testing.T) map[string]string {
	t.Helper()
	var est struct {
		Recentes []struct{ Titulo, Destino string }
	}
	r := c.dono.do("GET", "/v1/plataforma/alertas", nil)
	expect(t, r, 200)
	r.JSON(&est)
	out := map[string]string{}
	for _, a := range est.Recentes {
		out[a.Titulo] = a.Destino
	}
	return out
}

// o e-mail encerrado de um caso antigo não esconde a detecção nova da mesma condição
func TestAlertasCasoNovoNaoFicaEscondidoPeloAntigo(t *testing.T) {
	c := novoCenarioAlertas(t)
	execSys(t, c.h, `INSERT INTO plataforma_alertas (chave, nivel, area, titulo, primeiro_em, ultimo_envio, resolvido_em) VALUES ('banco|Backup','atencao','banco','Caso antigo',$1,$1,$2)`,
		c.agora.AddDate(0, 0, -10), c.agora.AddDate(0, 0, -9))
	execSys(t, c.h, `INSERT INTO plataforma_deteccoes (chave, item, nivel, titulo, primeiro_em) VALUES ('espelho:banco|Backup','backup','atencao','Caso atual',$1)`, c.agora)
	d := c.destinos(t)
	for _, titulo := range []string{"Caso antigo", "Caso atual"} {
		if _, ok := d[titulo]; !ok {
			t.Errorf("%s não apareceu: %v", titulo, d)
		}
	}
}

// uma conexão que só falha não pode custar o quadrado do número de falhas a cada rodada
func TestAlertasIntegracaoParadaNaoCresceAoQuadrado(t *testing.T) {
	c := novoCenarioAlertas(t)
	execSys(t, c.h, `INSERT INTO integracoes_eventos (tenant_id, provedor, em, tipo, resultado, resumo)
		SELECT $1, 'volume', $2::timestamptz - g * interval '20 seconds', 'sincronizacao', 'falhou', 'teste' FROM generate_series(1, 25000) g`, c.tenant, c.agora)
	execSys(t, c.h, `ANALYZE integracoes_eventos`)
	areas, err := json.Marshal(registros.AreasDasEntidades())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tx, err := c.h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = '10s'`); err != nil {
		t.Fatal(err)
	}
	var n int64
	err = tx.QueryRow(ctx, `SELECT coalesce(max(total), 0) FROM app_console_alertas_padroes($1,
		'{"erro_qtd":10,"erro_min":15,"pico_qtd":20,"pico_vezes":3,"exclusao_qtd":50,"exclusao_min":10,"acesso_qtd":10,"acesso_min":10,"integracao_horas":6}', $2)
		WHERE tipo = 'integracao' AND empresa = $3`, c.agora, string(areas), c.tenant).Scan(&n)
	if err != nil {
		t.Fatalf("a consulta passou de 10 segundos ou falhou: %v", err)
	}
	if n != 25000 {
		t.Fatalf("falhas contadas: %d", n)
	}
}

// a integração que segue falhando não «encerra» só porque a próxima tentativa demora; encerra no sucesso ou com a conexão removida
func TestAlertasIntegracaoParadaSoEncerraQuandoResolve(t *testing.T) {
	c := novoCenarioAlertas(t)
	chave := "integracao|" + c.tenant.String() + "|diaria"
	aberto := func(quando string, em time.Time) {
		t.Helper()
		c.rodar(t, em)
		if _, a, sinos := c.episodio(t, chave); !a || sinos != 1 {
			t.Fatalf("%s: aberto=%v sinos=%d", quando, a, sinos)
		}
	}
	c.falhaDeIntegracao(t, "diaria", "falhou", c.agora.Add(-25*time.Hour))
	c.falhaDeIntegracao(t, "diaria", "falhou", c.agora.Add(-time.Hour))
	aberto("abre", c.agora)
	for dia := 1; dia <= 2; dia++ {
		aberto("12 h sem tentativa", c.agora.Add(time.Duration(dia)*24*time.Hour-12*time.Hour))
		c.falhaDeIntegracao(t, "diaria", "falhou", c.agora.Add(time.Duration(dia)*24*time.Hour-time.Hour))
		aberto("falhou de novo", c.agora.Add(time.Duration(dia)*24*time.Hour))
	}
	aberto("mais de sete dias parada", c.agora.AddDate(0, 0, 12))
	c.falhaDeIntegracao(t, "diaria", "ok", c.agora.AddDate(0, 0, 12))
	c.rodar(t, c.agora.AddDate(0, 0, 12).Add(time.Minute))
	if _, a, _ := c.episodio(t, chave); a {
		t.Fatal("o sucesso encerra")
	}

	outra := "integracao|" + c.tenant.String() + "|removida"
	base := c.agora.AddDate(0, 0, 20)
	c.falhaDeIntegracao(t, "removida", "falhou", base.Add(-7*time.Hour))
	c.falhaDeIntegracao(t, "removida", "falhou", base.Add(-time.Hour))
	c.rodar(t, base)
	execSys(t, c.h, `DELETE FROM integracoes_eventos WHERE tenant_id = $1 AND provedor = 'removida'`, c.tenant) // o que a remoção da conexão faz em cascata
	c.rodar(t, base.Add(time.Minute))
	if existe, a, _ := c.episodio(t, outra); !existe || a {
		t.Fatalf("conexão removida encerra: existe=%v aberto=%v", existe, a)
	}
}

func TestAlertasEncerradosAntigosSaemNaRetencao(t *testing.T) {
	c := novoCenarioAlertas(t)
	execSys(t, c.h, `INSERT INTO plataforma_deteccoes (chave, item, nivel, titulo, primeiro_em, resolvido_em, entregue_em) VALUES
		('tarefa|antiga','tarefa','atencao','antiga', now() - interval '100 days', now() - interval '91 days', now()),
		('tarefa|recente','tarefa','atencao','recente', now() - interval '100 days', now() - interval '89 days', now()),
		('tarefa|aberta','tarefa','atencao','aberta', now() - interval '100 days', NULL, now())`)
	if _, _, err := c.h.app.Plataforma.PurgarCodigos(context.Background(), 30); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, c.h, `SELECT count(*) FROM plataforma_deteccoes WHERE chave IN ('tarefa|recente','tarefa|aberta')`); n != 2 {
		t.Fatalf("o recente e o aberto ficam: %d", n)
	}
	if n := contar(t, c.h, `SELECT count(*) FROM plataforma_deteccoes WHERE chave = 'tarefa|antiga'`); n != 0 {
		t.Fatalf("o encerrado há mais de 90 dias sai: %d", n)
	}
}

// ALE-71B: a falha no envio pelo WhatsApp não derruba a rotina, não impede a notificação e não vira reenvio a cada rodada.
func TestAlertasFalhaNoEnvioPeloWhatsApp(t *testing.T) {
	c := novoCenarioAlertas(t)
	c.aparelhoECelular(t)
	c.salvar(t, 1, true, true, 200)
	c.h.app.WhatsApp.Limpar()
	c.h.app.WhatsApp.Falhar = errors.New("provedor fora do ar")
	defer func() { c.h.app.WhatsApp.Falhar = nil }()
	c.exclusoes(t, 50, c.agora.Add(-time.Minute), uuid.New())
	c.rodar(t, c.agora)
	if !strings.Contains(c.pushes(), "Exclusão em grande quantidade") {
		t.Fatalf("a notificação sai mesmo com o WhatsApp em falha: %s", c.pushes())
	}
	teste := c.dono.do("POST", "/v1/plataforma/alertas/teste", map[string]any{"motivo": "conferir o envio com falha"})
	expect(t, teste, 200)
	if !strings.Contains(string(teste.Body), "O WhatsApp não foi enviado") {
		t.Fatalf("o teste diz que o WhatsApp falhou: %s", teste.Body)
	}
	c.h.app.WhatsApp.Falhar = nil
	c.rodar(t, c.agora.Add(time.Minute))
	if z := c.zaps(); strings.Contains(z, "Exclusão") {
		t.Fatalf("a falha não vira reenvio: %s", z)
	}
}

// ALE-71B: quem deixou de ser dono não recebe mais, nem por notificação nem por WhatsApp.
func TestAlertasDonoRemovidoNaoRecebe(t *testing.T) {
	c := novoCenarioAlertas(t)
	c.aparelhoECelular(t)
	c.salvar(t, 1, true, true, 200)
	c.h.app.WhatsApp.Limpar()
	execSys(t, c.h, `UPDATE users SET email = 'saiu-da-lista@nitrous.test' WHERE email = $1`, emailDono)
	c.exclusoes(t, 50, c.agora.Add(-time.Minute), uuid.New())
	c.rodar(t, c.agora)
	if c.pushes() != "" || c.zaps() != "" {
		t.Fatalf("dono removido não recebe: %q %q", c.pushes(), c.zaps())
	}
	if n := contar(t, c.h, `SELECT count(*) FROM plataforma_push_aparelhos`); n != 1 {
		t.Fatalf("o aparelho fica guardado: %d", n)
	}
}

// programar e executar repetem, com o relógio fixo, o que o laço das rotinas anota.
func (c *cenarioAlertas) programar(em time.Time, r jobs.Rotina) {
	svc := c.h.app.Plataforma
	svc.Now = func() time.Time { return em }
	defer func() { svc.Now = time.Now }()
	svc.Programada(context.Background(), r)
}

func (c *cenarioAlertas) executar(em time.Time, r jobs.Rotina) {
	svc := c.h.app.Plataforma
	svc.Now = func() time.Time { return em }
	defer func() { svc.Now = time.Now }()
	svc.Executada(context.Background(), r)
}

// ALE-71A: a tarefa que nunca executou alerta depois do prazo, qualquer que seja ela, e o alerta encerra quando executa.
func TestAlertasTarefaQueNuncaExecutou(t *testing.T) {
	c := novoCenarioAlertas(t)
	rotina := jobs.Rotina{Rotulo: "crm: cadências", AtrasoInicial: time.Minute, Intervalo: time.Hour}
	const chave = "tarefa|Cadências do CRM"
	c.programar(c.agora, rotina)
	c.rodar(t, c.agora.Add(2*time.Hour))
	if existe, _, _ := c.episodio(t, chave); existe {
		t.Fatal("dentro do prazo (dois intervalos) não há alerta")
	}
	c.rodar(t, c.agora.Add(2*time.Hour+time.Second))
	if _, aberto, sinos := c.episodio(t, chave); !aberto || sinos != 1 {
		t.Fatalf("nunca executou: aberto=%v sinos=%d", aberto, sinos)
	}
	// o reinício do servidor não zera o prazo de quem nunca executou
	c.programar(c.agora.Add(5*time.Hour), rotina)
	c.rodar(t, c.agora.Add(5*time.Hour+time.Minute)) // na carência da subida o alerta aberto não encerra
	if _, aberto, sinos := c.episodio(t, chave); !aberto || sinos != 1 {
		t.Fatalf("na carência depois do reinício: aberto=%v sinos=%d", aberto, sinos)
	}
	c.rodar(t, c.agora.Add(5*time.Hour+30*time.Minute))
	if _, aberto, sinos := c.episodio(t, chave); !aberto || sinos != 1 {
		t.Fatalf("depois do reinício: aberto=%v sinos=%d", aberto, sinos)
	}
	c.executar(c.agora.Add(6*time.Hour), rotina)
	c.rodar(t, c.agora.Add(6*time.Hour+time.Minute))
	if _, aberto, _ := c.episodio(t, chave); aberto {
		t.Fatal("executou: o alerta encerra")
	}
	c.rodar(t, c.agora.Add(9*time.Hour))
	if _, aberto, sinos := c.episodio(t, chave); !aberto || sinos != 2 {
		t.Fatalf("parou de executar: aberto=%v sinos=%d", aberto, sinos)
	}
	// a tela de filas usa o relógio real: a rotina registrada há três horas e sem execução aparece
	c.programar(time.Now().Add(-3*time.Hour), jobs.Rotina{Rotulo: "acessolog: gravação da fila", AtrasoInicial: time.Minute, Intervalo: time.Hour})
	r := c.dono.do("GET", "/v1/plataforma/filas", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "Gravação da trilha de acesso") {
		t.Fatalf("a tela de filas mostra a tarefa sem execução: %s", r.Body)
	}
}

// a coleta do servidor que nunca gravou uma amostra também alerta
func TestAlertasColetorQueNuncaColetou(t *testing.T) {
	c := novoCenarioAlertas(t)
	execSys(t, c.h, `DELETE FROM plataforma_metricas`)
	coleta := jobs.Rotina{Rotulo: "console: coleta", AtrasoInicial: time.Minute, Intervalo: time.Minute}
	const chave = "tarefa|Coletor de métricas da VPS"
	c.programar(c.agora, coleta)
	c.executar(c.agora.Add(time.Minute), coleta) // a rodada roda, mas nada é gravado
	c.rodar(t, c.agora.Add(5*time.Minute))
	if existe, _, _ := c.episodio(t, chave); existe {
		t.Fatal("dentro da tolerância não há alerta")
	}
	c.rodar(t, c.agora.Add(7*time.Minute))
	if _, aberto, _ := c.episodio(t, chave); !aberto {
		t.Fatal("coleta sem nenhuma amostra alerta")
	}
	c.programar(c.agora.Add(time.Hour), coleta)
	c.rodar(t, c.agora.Add(time.Hour+time.Minute))
	if _, aberto, sinos := c.episodio(t, chave); !aberto || sinos != 1 {
		t.Fatalf("na carência da coleta depois do reinício: aberto=%v sinos=%d", aberto, sinos)
	}
}
