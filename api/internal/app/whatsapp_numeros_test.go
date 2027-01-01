package app_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/mensageria"
)

// CD-36: números de WhatsApp das empresas no console do dono e a pausa dos envios. Nada sai para a rede (provedor falso).

const motivoCD36 = "ajuste pedido pelo dono do produto"

func setupCD36(t *testing.T) (*harness, *client) {
	t.Helper()
	h := setupWA03(t)
	limpar := func() {
		if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM plataforma_config WHERE chave = $1`, mensageria.ChavePausaWhatsApp); err != nil {
			t.Error(err)
		}
	}
	limpar()
	t.Cleanup(limpar) // a pausa vale para a plataforma inteira: não pode sobrar para os outros testes
	return h, donoComDuasEtapas(t, h)
}

func pausarCD36(t *testing.T, dono *client, pausado bool, versao int) map[string]any {
	t.Helper()
	r := dono.do("PUT", "/v1/plataforma/whatsapp-pausa", map[string]any{"pausado": pausado, "versao": versao, "motivo": motivoCD36})
	expect(t, r, 200)
	return r.M()
}

func TestCD36PausaRetemERetomaSemPerderNemDuplicar(t *testing.T) {
	h, dono := setupCD36(t)
	x := montarMsg(t, h, "CD36 Pausa", 0)
	for _, d := range []string{"5575900000001", "5575900000002", "5575900000003"} {
		x.consentir(t, d, "concedido")
	}
	if p := pausarCD36(t, dono, true, 0); p["pausado"] != true || p["versao"] != float64(1) {
		t.Fatalf("pausa: %v", p)
	}
	a := x.enfileirar(t, "cd36-a", "5575900000001")
	b := x.enfileirar(t, "cd36-b", "5575900000002")
	vencida := x.enfileirar(t, "cd36-c", "5575900000003")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_outbox SET expira_em = now() - interval '1 minute' WHERE id = $1`, vencida.ID); err != nil {
		t.Fatal(err)
	}
	// em pausa: só o aviso vencido é tratado (encerrado); os outros nem são reservados
	if n := x.rodar(t); n != 1 {
		t.Fatalf("rodada em pausa: %d", n)
	}
	if l := x.linha(t, vencida.ID); l.estado != "bloqueada" || l.erro != mensageria.MotivoPrazo {
		t.Fatalf("o prazo continua valendo em pausa: %+v", l)
	}
	x.rodar(t)
	for _, m := range []mensageria.MensagemFila{a, b} {
		if l := x.linha(t, m.ID); l.estado != "pendente" || l.tentativas != 0 {
			t.Fatalf("retida sem tentativa: %+v", l)
		}
	}
	if n := len(x.fake.Enviadas()); n != 0 {
		t.Fatalf("nada sai em pausa: %d", n)
	}
	// o envio imediato (link de aprovação) é recusado, para quem pediu usar outro canal, e não fica na fila
	err := h.app.Mensageria.EnviarSigiloso(x.ctx, mensageria.Entrada{Canal: "whatsapp", Destino: "5575900000001", Texto: "Aprovação", Chave: "cd36-s"}, "link secreto", time.Minute)
	var recusa mensageria.Recusa
	if !errors.As(err, &recusa) || !strings.Contains(recusa.Error(), "pausados") {
		t.Fatalf("envio imediato em pausa: %v", err)
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE chave_idempotencia = 'cd36-s'`); n != 0 {
		t.Fatalf("o envio imediato recusado não entra na fila: %d", n)
	}
	pausarCD36(t, dono, false, 1)
	if n := x.rodar(t); n != 2 {
		t.Fatalf("retomada: %d", n)
	}
	x.rodar(t)
	if n := len(x.fake.Enviadas()); n != 2 {
		t.Fatalf("cada mensagem sai uma vez: %d", n)
	}
	for _, m := range []mensageria.MensagemFila{a, b} {
		if l := x.linha(t, m.ID); l.estado != "enviada" || l.tentativas != 1 {
			t.Fatalf("enviada com uma tentativa: %+v", l)
		}
	}
}

func TestCD36PausaLigadaDepoisDaReservaSeguraOEnvio(t *testing.T) {
	h, dono := setupCD36(t)
	x := montarMsg(t, h, "CD36 Corrida", 0)
	x.consentir(t, "5575900000001", "concedido")
	x.consentir(t, "5575900000002", "concedido")
	a := x.enfileirar(t, "cd36-a", "5575900000001")
	b := x.enfileirar(t, "cd36-b", "5575900000002")
	// as duas trazem a marca de uma tentativa que caiu no meio do envio: reter não pode perder o «pode ter saído»
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_outbox SET enviando_desde = now() WHERE tenant_id = $1`, x.tenant); err != nil {
		t.Fatal(err)
	}
	// as duas são reservadas juntas; a pausa entra enquanto a primeira está no provedor
	var status int
	x.fake.Gancho = func() {
		x.fake.Gancho = nil
		status = dono.do("PUT", "/v1/plataforma/whatsapp-pausa", map[string]any{"pausado": true, "versao": 0, "motivo": motivoCD36}).Status
	}
	t.Cleanup(func() { x.fake.Gancho = nil })
	if n := x.rodar(t); n != 2 || status != 200 {
		t.Fatalf("rodada: %d, pausa: %d", n, status)
	}
	if n := len(x.fake.Enviadas()); n != 1 {
		t.Fatalf("só a que já estava no provedor sai: %d", n)
	}
	estados := map[string]int{}
	for _, m := range []mensageria.MensagemFila{a, b} {
		l := x.linha(t, m.ID)
		estados[l.estado]++
		if l.estado == "pendente" && l.tentativas != 0 {
			t.Fatalf("retida sem tentativa: %+v", l)
		}
	}
	if estados["enviada"] != 1 || estados["pendente"] != 1 {
		t.Fatalf("estados: %v", estados)
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND estado = 'pendente' AND pode_ter_enviado AND enviando_desde IS NULL`, x.tenant); n != 1 {
		t.Fatalf("a retida guarda que pode ter saído: %d", n)
	}
}

func TestCD36PausaNaoSeguraOsCodigosDaPlataforma(t *testing.T) {
	h, dono := setupCD36(t)
	c, _ := h.empresa("CD36 Codigos")
	pausarCD36(t, dono, true, 0)
	antes := len(h.app.WhatsApp.Enviadas())
	expect(t, definirCel(c, celA), 200)
	if n := len(h.app.WhatsApp.Enviadas()) - antes; n != 1 {
		t.Fatalf("o código de verificação sai mesmo em pausa: %d", n)
	}
}

func TestCD36PausaVersaoMotivoEAuditoria(t *testing.T) {
	h, dono := setupCD36(t)
	outro, _ := h.empresa("CD36 Comum")
	corpo := func(pausado bool, versao int, motivo string) map[string]any {
		return map[string]any{"pausado": pausado, "versao": versao, "motivo": motivo}
	}
	expect(t, outro.do("GET", "/v1/plataforma/whatsapp-numeros", nil), 404)
	expect(t, outro.do("PUT", "/v1/plataforma/whatsapp-pausa", corpo(true, 0, motivoCD36)), 404)
	expect(t, dono.do("PUT", "/v1/plataforma/whatsapp-pausa", corpo(true, 0, "curto")), 422)
	auditorias := func(acao string) int {
		return contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = $1`, acao)
	}
	pausarCD36(t, dono, true, 0)
	// tela antiga: pede a pausa que já vale (não muda nada) e depois tenta retomar com a versão velha
	if p := pausarCD36(t, dono, true, 0); p["versao"] != float64(1) {
		t.Fatalf("repetição: %v", p)
	}
	expect(t, dono.do("PUT", "/v1/plataforma/whatsapp-pausa", corpo(false, 0, motivoCD36)), 409)
	var out struct {
		Pausa struct {
			Pausado bool `json:"pausado"`
			Versao  int  `json:"versao"`
		} `json:"pausa"`
	}
	dono.do("GET", "/v1/plataforma/whatsapp-numeros", nil).JSON(&out)
	if !out.Pausa.Pausado || out.Pausa.Versao != 1 || auditorias("whatsapp.envios.pausar") != 1 || auditorias("whatsapp.envios.retomar") != 0 {
		t.Fatalf("pausa: %+v, auditorias: %d/%d", out.Pausa, auditorias("whatsapp.envios.pausar"), auditorias("whatsapp.envios.retomar"))
	}
}

func TestCD36NumerosContamPorEmpresaSemTelefoneNemInstancia(t *testing.T) {
	h, dono := setupCD36(t)
	ctx := context.Background()
	agora := relogioFixo(t) // meio-dia de hoje em Brasília, o dia que o console chama de «hoje»
	hoje := time.Date(agora.Year(), agora.Month(), agora.Day(), 0, 1, 0, 0, br.Local())
	ontem := hoje.Add(-time.Hour)
	sql := func(q string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	empresa := func(nome, instancia, estado string) cenarioMsg {
		x := montarMsg(t, h, nome, 0)
		if instancia != "" {
			sql(`UPDATE msg_canais SET instancia = $2 WHERE tenant_id = $1 AND tipo = 'whatsapp'`, x.tenant, instancia)
			sql(`INSERT INTO plataforma_whatsapp_estado (instancia, estado) VALUES ($1, $2)`, instancia, estado)
		}
		return x
	}
	linha := func(x cenarioMsg, chave, estado string, quando time.Time) {
		x.consentir(t, "5575988887777", "concedido")
		m := x.enfileirar(t, chave, "5575988887777")
		sql(`UPDATE msg_outbox SET estado = $2, enviado_em = CASE WHEN $2 IN ('enviada', 'entregue', 'lida') THEN $3::timestamptz END, atualizado_em = $3 WHERE id = $1`, m.ID, estado, quando)
	}
	a := empresa("CD36 Alfa", "inst-alfa-31", "open")
	b := empresa("CD36 Beta", "inst-beta-42", "close")
	empresa("CD36 Gama", "", "")
	linha(a, "a1", "entregue", hoje)
	linha(a, "a2", "enviada", hoje)
	linha(a, "a3", "morta", hoje)
	linha(a, "a4", "pendente", hoje)
	linha(a, "a5", "bloqueada", hoje) // encerrada sem envio também é «sem sucesso»
	linha(b, "b1", "lida", hoje)
	linha(b, "b2", "enviada", ontem)
	linha(b, "b3", "morta", ontem)
	sql(`INSERT INTO plataforma_whatsapp_transicoes (id, instancia, de, para, em) VALUES (gen_random_uuid(), 'inst-beta-42', 'open', 'close', now())`)

	r := dono.do("GET", "/v1/plataforma/whatsapp-numeros", nil)
	expect(t, r, 200)
	var out struct {
		Empresas []struct {
			Empresa      string     `json:"empresa"`
			Situacao     string     `json:"situacao"`
			Desde        *time.Time `json:"desde"`
			EnviadasHoje int        `json:"enviadas_hoje"`
			FalhasHoje   int        `json:"falhas_hoje"`
		} `json:"empresas"`
		EnviadasHoje int `json:"enviadas_hoje"`
		FalhasHoje   int `json:"falhas_hoje"`
		NaFila       int `json:"na_fila"`
		Dias         []struct {
			Dia            string `json:"dia"`
			Entregues      int    `json:"entregues"`
			SemConfirmacao int    `json:"sem_confirmacao"`
			Falhas         int    `json:"falhas"`
		} `json:"dias"`
		EnvioReal bool `json:"envio_real"`
		Limites   struct {
			PorMinuto int `json:"por_minuto"`
			Teto      int `json:"teto_numeros"`
		} `json:"limites"`
	}
	r.JSON(&out)
	var linhas []string
	for _, e := range out.Empresas {
		linhas = append(linhas, strings.Join([]string{e.Empresa, e.Situacao, num36(e.EnviadasHoje), num36(e.FalhasHoje), map[bool]string{true: "com data", false: "sem data"}[e.Desde != nil]}, "|"))
	}
	if got, quer := strings.Join(linhas, "; "), "CD36 Beta|desconectado|1|0|com data; CD36 Gama|sem_informacao|0|0|sem data; CD36 Alfa|conectado|2|2|com data"; got != quer {
		t.Fatalf("empresas:\n%s\nquer:\n%s", got, quer)
	}
	if out.EnviadasHoje != 3 || out.FalhasHoje != 2 || out.NaFila != 1 || out.EnvioReal || out.Limites.PorMinuto != 20 || out.Limites.Teto != mensageria.MaxInstanciasPadrao {
		t.Fatalf("totais: %s", r.Body)
	}
	if len(out.Dias) != 14 {
		t.Fatalf("dias: %d", len(out.Dias))
	}
	h14, h13 := out.Dias[13], out.Dias[12]
	if h14.Dia != hoje.Format("2006-01-02") || h14.Entregues != 2 || h14.SemConfirmacao != 1 || h14.Falhas != 2 || h13.Entregues != 0 || h13.SemConfirmacao != 1 || h13.Falhas != 1 {
		t.Fatalf("por dia: hoje %+v, ontem %+v", h14, h13)
	}

	op := dono.do("GET", "/v1/plataforma/whatsapp-operacao", nil)
	expect(t, op, 200)
	if !strings.Contains(string(op.Body), `"nome":"CD36 Beta"`) {
		t.Fatalf("a alteração de estado mostra a empresa: %s", op.Body)
	}
	for _, corpo := range []string{string(r.Body), string(op.Body)} {
		for _, proibido := range []string{"5575988887777", "988887777", "5575900000000", "inst-alfa", "inst-beta", a.tenant.String(), b.tenant.String()} {
			if strings.Contains(corpo, proibido) {
				t.Fatalf("a resposta expõe %q: %s", proibido, corpo)
			}
		}
	}
}

func num36(n int) string { return strconv.Itoa(n) }

// O Telegram não é pausado; a resposta da caixa de conversas retida além das 24 h é encerrada na retomada, sem chegar ao provedor.
func TestCD36PausaTelegramSegueERespostaForaDoPrazoNaoSai(t *testing.T) {
	h, dono := setupCD36(t)
	x := montarMsg(t, h, "CD36 Conversas", 0)
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/telegram", map[string]any{"provedor": "fake", "ativo": true}), 200)
	pausarCD36(t, dono, true, 0)
	// o contato acabou de escrever: a resposta entra na fila dentro das 24 h
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO msg_conversas (id, tenant_id, canal_id, contato, ultima_entrada_em)
		SELECT gen_random_uuid(), tenant_id, id, '5575900000036', now() FROM msg_canais WHERE tenant_id = $1 AND tipo = 'whatsapp'`, x.tenant); err != nil {
		t.Fatal(err)
	}
	enfileirar := func(e mensageria.Entrada) mensageria.MensagemFila {
		t.Helper()
		m, err := h.app.Mensageria.Enfileirar(x.ctx, e)
		if err != nil {
			t.Fatalf("enfileirar: %v", err)
		}
		return m
	}
	tg := enfileirar(mensageria.Entrada{Canal: "telegram", Finalidade: mensageria.FinalidadeEquipe, Destino: "880000036", Texto: "Aviso", Chave: "cd36-tg", Origem: "teste"})
	resposta := enfileirar(mensageria.Entrada{Canal: "whatsapp", Finalidade: mensageria.FinalidadeResposta, Destino: "5575900000036", Texto: "Resposta", Chave: "cd36-r", Origem: "teste"})
	x.rodar(t)
	if l := x.linha(t, tg.ID); l.estado != "enviada" || len(x.fake.Enviadas()) != 1 {
		t.Fatalf("o Telegram segue durante a pausa: %+v", l)
	}
	if l := x.linha(t, resposta.ID); l.estado != "pendente" {
		t.Fatalf("a resposta fica retida: %+v", l)
	}
	// a pausa durou mais que o prazo: quando acaba, a última mensagem do contato tem 25 h
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_conversas SET ultima_entrada_em = now() - interval '25 hours' WHERE tenant_id = $1`, x.tenant); err != nil {
		t.Fatal(err)
	}
	pausarCD36(t, dono, false, 1)
	x.rodar(t)
	if l := x.linha(t, resposta.ID); l.estado != "bloqueada" || l.erro != mensageria.MotivoSemJanela {
		t.Fatalf("fora do prazo, a resposta é encerrada: %+v", l)
	}
	if n := len(x.fake.Enviadas()); n != 1 {
		t.Fatalf("a resposta encerrada não chega ao provedor: %d", n)
	}
}

// O lembrete de cobrança retido não cobra conta que foi paga, cancelada, renegociada ou recebida em parte enquanto esperava.
func TestCD36LembreteDeCobrancaRetidoNaoCobraContaQueMudou(t *testing.T) {
	h, dono := setupCD36(t)
	x := novaCobranca(t, h, "CD36 Cobranca")
	preparaTempo(t, h)
	x.politica(t, "2", "1", 0, true, true, "")
	x.passos(t, passoT(7, "Atrasada", "Oi {cliente}, valor {total}"))
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET celular = '(75) 99999-0036' WHERE id = $1`, x.cliente); err != nil {
		t.Fatal(err)
	}
	expect(t, x.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "cobranca_ativa": true}), 200)
	expect(t, x.c.do("POST", "/v1/canais-mensagem/consentimentos", map[string]any{"canal": "whatsapp", "contato": "75999990036", "situacao": "concedido", "origem": "formulario"}), 201)
	h.app.MensageriaFake.Reiniciar()
	pausarCD36(t, dono, true, 0)
	conta := func() string { return x.receberVencida(t, h, x.cliente, "200,00", -8) }
	paga, cancelada, renegociada, parcial, intacta := conta(), conta(), conta(), conta(), conta()
	rodaTempo(t, h, time.Now())
	rodadas(t, h, 6)
	if n := contar(t, h, `SELECT count(*) FROM msg_outbox WHERE tenant_id = $1 AND origem = 'cobranca' AND estado = 'pendente'`, x.tenant); n != 5 {
		t.Fatalf("lembretes na fila: %d", n)
	}
	api := "/v1/financeiro/contas-a-receber/"
	expect(t, x.c.do("POST", api+paga+"/baixas", map[string]any{}), 200)
	expect(t, x.c.do("POST", api+cancelada+"/cancelar", nil), 200)
	expect(t, x.c.do("PUT", api+renegociada, x.fin.receber(map[string]any{"pessoa_id": x.cliente, "valor": "180,00", "vencimento": diaApos(x.agora, 30)})), 200)
	expect(t, x.c.do("POST", api+parcial+"/baixas", map[string]any{"valor": "50,00"}), 200)
	pausarCD36(t, dono, false, 1)
	for range 2 {
		if _, err := h.app.Mensageria.Rodada(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	linha := func(id string) string {
		t.Helper()
		var s string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT estado || '|' || erro FROM msg_outbox WHERE tenant_id = $1 AND origem_id = $2`, x.tenant, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	for id, quer := range map[string]string{
		paga:        "bloqueada|a conta já foi paga",
		cancelada:   "bloqueada|a conta foi cancelada depois que o lembrete entrou na fila",
		renegociada: "bloqueada|a conta foi alterada depois que o lembrete entrou na fila",
		parcial:     "bloqueada|a conta foi alterada depois que o lembrete entrou na fila",
		intacta:     "enviada|",
	} {
		if got := linha(id); got != quer {
			t.Errorf("lembrete: %q, quer %q", got, quer)
		}
	}
	if n := len(h.app.MensageriaFake.Enviadas()); n != 1 {
		t.Fatalf("só a conta que não mudou é cobrada: %d", n)
	}
}
