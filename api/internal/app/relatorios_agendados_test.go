package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/mail"
)

// REL-01: relatórios agendados por e-mail. Relógio falso (as horas passam por parâmetro) e e-mails só na memória: nada sai para fora.

// 02/12/2026, quarta-feira, 09:00 em Brasília.
var hojeAgend = time.Date(2026, 12, 2, 9, 0, 0, 0, br.Fuso)

func emailsAgendados(h *harness, assunto string) []mail.Msg {
	var out []mail.Msg
	for _, m := range h.app.Mail.(*mail.Memoria).Todas() {
		if strings.Contains(m.Assunto, assunto) {
			out = append(out, m)
		}
	}
	return out
}

// pessoaAgend devolve o id do usuário pelo e-mail, lendo as opções do formulário.
func pessoaAgend(t *testing.T, c *client, email string) string {
	t.Helper()
	var o struct {
		Usuarios []struct{ ID, Email string }
	}
	c.do("GET", "/v1/relatorios-agendados/opcoes", nil).JSON(&o)
	for _, u := range o.Usuarios {
		if u.Email == email {
			return u.ID
		}
	}
	t.Fatalf("usuário %s não está nas opções: %+v", email, o)
	return ""
}

func emailDe(t *testing.T, h *harness, c *client) string {
	t.Helper()
	var e string
	var m map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&m)
	if u, ok := m["user"].(map[string]any); ok {
		e, _ = u["email"].(string)
	}
	if e == "" {
		e, _ = m["email"].(string)
	}
	if e == "" {
		t.Fatalf("não achei o e-mail em /v1/auth/me: %v", m)
	}
	return e
}

func entradaAgend(nome string, extra map[string]any) map[string]any {
	e := map[string]any{"nome": nome, "origem": "relatorio", "relatorio_id": "vendas", "formato": "xlsx", "frequencia": "diario", "hora": "08:00",
		"destinatarios": []string{}, "enviar_contador": false}
	for k, v := range extra {
		e[k] = v
	}
	return e
}

type agendRes struct {
	ID            string     `json:"id"`
	Ativo         bool       `json:"ativo"`
	PausadoMotivo string     `json:"pausado_motivo"`
	ProximaEm     *time.Time `json:"proxima_em"`
	UltimoStatus  string     `json:"ultimo_status"`
}

func execucoesAgend(t *testing.T, c *client, id string) []map[string]any {
	t.Helper()
	var l struct{ Items []map[string]any }
	expect(t, c.do("GET", "/v1/relatorios-agendados/"+id+"/execucoes", nil), 200)
	c.do("GET", "/v1/relatorios-agendados/"+id+"/execucoes", nil).JSON(&l)
	return l.Items
}

func TestRelatorioAgendadoDisparaUmaVezNoFusoDeBrasilia(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	h.app.RelAgendados.UsarRelogio(func() time.Time { return hojeAgend })
	c := montarPers(t, h, "REL01 Fuso")
	ctx := tenantCtx(t, h, "REL01 Fuso")
	emailDono := emailDe(t, h, c.dono)
	emailSem := emailDe(t, h, c.semCusto)
	dono := pessoaAgend(t, c.dono, emailDono)
	sem := pessoaAgend(t, c.dono, emailSem)

	for formato, magia := range map[string]string{"xlsx": "PK", "pdf": "%PDF", "csv": "\xEF\xBB\xBF"} {
		nome := "Clientes " + formato
		r := c.dono.do("POST", "/v1/relatorios-agendados", entradaAgend(nome, map[string]any{"formato": formato, "destinatarios": []string{dono, sem}}))
		expect(t, r, 201)
		var ag agendRes
		r.JSON(&ag)
		// 08:00 de Brasília = 11:00 UTC do dia seguinte ao agendamento (09:00 já passou hoje)
		if quer := time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC); ag.ProximaEm == nil || !ag.ProximaEm.Equal(quer) {
			t.Fatalf("próximo envio: %v, queria %s", ag.ProximaEm, quer)
		}

		rodar := func(agora time.Time) {
			t.Helper()
			if err := h.app.RelAgendados.Rodar(ctx, agora); err != nil {
				t.Fatal(err)
			}
		}
		rodar(time.Date(2026, 12, 3, 10, 59, 0, 0, time.UTC)) // 07:59 em Brasília
		if n := len(emailsAgendados(h, nome)); n != 0 {
			t.Fatalf("%s: enviou antes da hora (%d)", formato, n)
		}
		rodar(time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)) // 08:00
		ms := emailsAgendados(h, nome)
		if len(ms) != 2 {
			t.Fatalf("%s: esperava 2 e-mails (um por destinatário), veio %d", formato, len(ms))
		}
		for _, m := range ms {
			if len(m.Anexos) != 1 || !bytes.HasPrefix(m.Anexos[0].Dados, []byte(magia)) || !strings.HasSuffix(m.Anexos[0].Nome, "."+formato) {
				t.Fatalf("%s: anexo errado: %+v", formato, m.Anexos)
			}
			if strings.Contains(strings.ToLower(m.Para), "@nitrous.test") == false {
				t.Fatalf("destinatário fora do domínio de teste: %s", m.Para)
			}
		}
		// não repete: mesma hora, um minuto depois e uma hora depois
		rodar(time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC))
		rodar(time.Date(2026, 12, 3, 11, 1, 0, 0, time.UTC))
		rodar(time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))
		if n := len(emailsAgendados(h, nome)); n != 2 {
			t.Fatalf("%s: repetiu o envio: %d e-mails", formato, n)
		}
		// no dia seguinte, de novo
		rodar(time.Date(2026, 12, 4, 11, 0, 0, 0, time.UTC))
		if n := len(emailsAgendados(h, nome)); n != 4 {
			t.Fatalf("%s: no dia seguinte esperava 4 e-mails no total, veio %d", formato, n)
		}
		ex := execucoesAgend(t, c.dono, ag.ID)
		if len(ex) != 2 || ex[0]["status"] != "ok" || ex[0]["destinatarios"] != 2.0 || ex[0]["enviados"] != 2.0 {
			t.Fatalf("%s: histórico: %v", formato, ex)
		}
		// apaga para o próximo formato não disparar junto
		expect(t, c.dono.do("DELETE", "/v1/relatorios-agendados/"+ag.ID, nil), 204)
		h.app.Mail.(*mail.Memoria).Msgs = nil
	}
}

func TestRelatorioAgendadoServidorForaDoArPulaOAtrasado(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	h.app.RelAgendados.UsarRelogio(func() time.Time { return hojeAgend })
	c := montarPers(t, h, "REL01 Atraso")
	ctx := tenantCtx(t, h, "REL01 Atraso")
	dono := pessoaAgend(t, c.dono, emailDe(t, h, c.dono))
	var ag agendRes
	c.dono.do("POST", "/v1/relatorios-agendados", entradaAgend("Clientes atrasado", map[string]any{"destinatarios": []string{dono}})).JSON(&ag)
	// o servidor volta 10 horas depois da hora marcada: não manda o e-mail velho; registra e marca a próxima data
	if err := h.app.RelAgendados.Rodar(ctx, time.Date(2026, 12, 3, 21, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if n := len(emailsAgendados(h, "Clientes atrasado")); n != 0 {
		t.Fatalf("mandou o relatório atrasado: %d", n)
	}
	ex := execucoesAgend(t, c.dono, ag.ID)
	if len(ex) != 1 || ex[0]["status"] != "perdido" {
		t.Fatalf("histórico: %v", ex)
	}
	var depois agendRes
	c.dono.do("GET", "/v1/relatorios-agendados/"+ag.ID, nil).JSON(&depois)
	if quer := time.Date(2026, 12, 4, 11, 0, 0, 0, time.UTC); depois.ProximaEm == nil || !depois.ProximaEm.Equal(quer) {
		t.Fatalf("próximo envio: %v, queria %s", depois.ProximaEm, quer)
	}
}

func TestRelatorioAgendadoPausaQuandoPerdeAPermissao(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	h.app.RelAgendados.UsarRelogio(func() time.Time { return hojeAgend })
	c := montarPers(t, h, "REL01 Perm")
	ctx := tenantCtx(t, h, "REL01 Perm")
	dono := pessoaAgend(t, c.dono, emailDe(t, h, c.dono))
	var ag agendRes
	r := c.semCusto.do("POST", "/v1/relatorios-agendados", entradaAgend("Vendas do dia", map[string]any{"relatorio_id": "vendas", "destinatarios": []string{dono}}))
	expect(t, r, 201)
	r.JSON(&ag)
	// quem não enxerga o relatório não consegue agendá-lo
	expect(t, c.semFonte.do("POST", "/v1/relatorios-agendados", entradaAgend("X", map[string]any{"relatorio_id": "vendas", "destinatarios": []string{dono}})), 422)
	// a pessoa perde a permissão do relatório depois de agendar
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE grupos_acesso SET permissoes = ARRAY['vendas.vendas.ver'] WHERE id = $1`, c.grupoSemCusto); err != nil {
		t.Fatal(err)
	}
	if err := h.app.RelAgendados.Rodar(ctx, time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if n := len(emailsAgendados(h, "Vendas do dia")); n != 0 {
		t.Fatalf("enviou com as permissões de antes: %d", n)
	}
	var depois agendRes
	c.semCusto.do("GET", "/v1/relatorios-agendados/"+ag.ID, nil).JSON(&depois)
	if depois.Ativo || depois.ProximaEm != nil || depois.UltimoStatus != "pausado" || !strings.Contains(depois.PausadoMotivo, "perdeu o acesso") {
		t.Fatalf("devia estar pausado: %+v", depois)
	}
	ex := execucoesAgend(t, c.semCusto, ag.ID)
	if len(ex) != 1 || ex[0]["status"] != "pausado" {
		t.Fatalf("histórico: %v", ex)
	}
	// o aviso chega no sino: a permissão voltou a ser lida pelo catálogo, então devolvemos o acesso para ver o aviso
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE grupos_acesso SET permissoes = ARRAY['vendas.vendas.ver','relatorios.vendas.ver'] WHERE id = $1`, c.grupoSemCusto); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notificacoes WHERE aviso = 'relatorio_agendado' AND titulo LIKE '%Vendas do dia%'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("aviso no sino: %d %v", n, err)
	}
	// ao salvar de novo (com a permissão de volta), o envio é retomado
	e := entradaAgend("Vendas do dia", map[string]any{"relatorio_id": "vendas", "destinatarios": []string{dono}})
	expect(t, c.semCusto.do("PUT", "/v1/relatorios-agendados/"+ag.ID, e), 200)
	c.semCusto.do("GET", "/v1/relatorios-agendados/"+ag.ID, nil).JSON(&depois)
	if !depois.Ativo || depois.ProximaEm == nil {
		t.Fatalf("devia ter voltado: %+v", depois)
	}
}

func TestRelatorioAgendadoEscondeCustoDeQuemNaoPodeVer(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	h.app.RelAgendados.UsarRelogio(func() time.Time { return hojeAgend })
	c := montarPers(t, h, "REL01 Custo")
	ctx := tenantCtx(t, h, "REL01 Custo")
	dono := pessoaAgend(t, c.dono, emailDe(t, h, c.dono))
	semCusto := pessoaAgend(t, c.dono, emailDe(t, h, c.semCusto))
	// o dono (vê custos) salva um personalizado com a coluna custo e o compartilha; os dois o agendam em CSV
	r := c.dono.do("POST", "/v1/relatorios-personalizados", entradaPers("Vendas com custo", "todos", defVendas(nil)))
	expect(t, r, 201)
	pid := r.M()["id"].(string)
	extra := func(para string) map[string]any {
		return map[string]any{"origem": "personalizado", "relatorio_id": "", "personalizado_id": pid, "formato": "csv", "destinatarios": []string{para}}
	}
	expect(t, c.dono.do("POST", "/v1/relatorios-agendados", entradaAgend("Com custo", extra(dono))), 201)
	expect(t, c.semCusto.do("POST", "/v1/relatorios-agendados", entradaAgend("Sem custo", extra(semCusto))), 201)
	if err := h.app.RelAgendados.Rodar(ctx, time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	com, sem := emailsAgendados(h, "Com custo"), emailsAgendados(h, "Sem custo")
	if len(com) != 1 || len(sem) != 1 {
		t.Fatalf("e-mails: %d e %d", len(com), len(sem))
	}
	if cab := string(com[0].Anexos[0].Dados); !strings.Contains(strings.ToLower(cab), "custo") || !strings.Contains(cab, "60") {
		t.Errorf("quem vê custos devia receber a coluna: %s", cab)
	}
	if cab := string(sem[0].Anexos[0].Dados); strings.Contains(strings.ToLower(cab), "custo") {
		t.Errorf("custo vazou no anexo de quem não pode vê-lo: %s", cab)
	}
}

func TestRelatorioAgendadoFalhaFicaVisivelETentaDeNovo(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	h.app.RelAgendados.UsarRelogio(func() time.Time { return hojeAgend })
	c := montarPers(t, h, "REL01 Falha")
	ctx := tenantCtx(t, h, "REL01 Falha")
	dono := pessoaAgend(t, c.dono, emailDe(t, h, c.dono))
	var ag agendRes
	c.dono.do("POST", "/v1/relatorios-agendados", entradaAgend("Clientes falha", map[string]any{"destinatarios": []string{dono}})).JSON(&ag)
	// o único destinatário é desativado antes da hora: o envio falha, a falha aparece e uma nova tentativa fica para 15 minutos depois
	semCusto := pessoaAgend(t, c.dono, emailDe(t, h, c.semCusto))
	expect(t, c.dono.do("PUT", "/v1/relatorios-agendados/"+ag.ID, entradaAgend("Clientes falha", map[string]any{"destinatarios": []string{semCusto}})), 200)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE users SET ativo = false WHERE id = $1`, semCusto); err != nil {
		t.Fatal(err)
	}
	hora := time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)
	if err := h.app.RelAgendados.Rodar(ctx, hora); err != nil {
		t.Fatal(err)
	}
	ex := execucoesAgend(t, c.dono, ag.ID)
	if len(ex) != 1 || ex[0]["status"] != "falha" || !strings.Contains(ex[0]["erro"].(string), "destinatário") {
		t.Fatalf("falha invisível: %v", ex)
	}
	var depois agendRes
	c.dono.do("GET", "/v1/relatorios-agendados/"+ag.ID, nil).JSON(&depois)
	if quer := hora.Add(15 * time.Minute); depois.ProximaEm == nil || !depois.ProximaEm.Equal(quer) || depois.UltimoStatus != "falha" || !depois.Ativo {
		t.Fatalf("nova tentativa: %+v, queria %s", depois, quer)
	}
}

func TestRelatorioAgendadoParaOContadorEPainel(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	h.app.RelAgendados.UsarRelogio(func() time.Time { return hojeAgend })
	c := montarPers(t, h, "REL01 Contador")
	ctx := tenantCtx(t, h, "REL01 Contador")
	// sem e-mail do contador cadastrado, a opção é recusada
	expect(t, c.x.admin.do("POST", "/v1/relatorios-agendados", entradaAgend("Para o contador", map[string]any{"enviar_contador": true})), 422)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pacote_contador_config (tenant_id, email) SELECT id, 'contador@escritorio.nitrous.test' FROM tenants WHERE nome = 'REL01 Contador'`); err != nil {
		t.Fatal(err)
	}
	expect(t, c.x.admin.do("POST", "/v1/relatorios-agendados", entradaAgend("Para o contador", map[string]any{"enviar_contador": true, "formato": "pdf", "frequencia": "semanal", "dia_semana": 1})), 201)
	painel := entradaAgend("Painel semanal", map[string]any{"origem": "painel", "relatorio_id": "", "enviar_contador": true, "formato": "csv", "periodo": "mes_atual"})
	expect(t, c.x.admin.do("POST", "/v1/relatorios-agendados", painel), 422) // sem layout salvo não há o que enviar
	expect(t, c.x.admin.do("POST", "/v1/painel/layouts", map[string]any{"nome": "Meu painel", "padrao": true, "itens": []map[string]any{{"uid": "a1", "tipo": "kpi_faturamento", "tamanho": "S", "opcoes": map[string]string{}}}}), 201)
	expect(t, c.x.admin.do("POST", "/v1/relatorios-agendados", painel), 201)
	// semanal (segunda) e diário: na quinta-feira 03/12 só o painel diário dispara; na segunda 07/12 os dois
	rodar := func(dia int) {
		if err := h.app.RelAgendados.Rodar(ctx, time.Date(2026, 12, dia, 11, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
	rodar(3)
	if n := len(emailsAgendados(h, "Para o contador")); n != 0 {
		t.Fatalf("o semanal de segunda disparou na quinta: %d", n)
	}
	ms := emailsAgendados(h, "Painel semanal")
	if len(ms) != 1 || ms[0].Para != "contador@escritorio.nitrous.test" || !strings.HasSuffix(ms[0].Anexos[0].Nome, ".csv") || !strings.Contains(string(ms[0].Anexos[0].Dados), "Faturamento") {
		t.Fatalf("painel: %+v", ms)
	}
	rodar(7)
	ms = emailsAgendados(h, "Para o contador")
	if len(ms) != 1 || !bytes.HasPrefix(ms[0].Anexos[0].Dados, []byte("%PDF")) {
		t.Fatalf("semanal de segunda: %+v", ms)
	}
}

func TestRelatorioAgendadoValidacoesEEnviarAgora(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	h.app.RelAgendados.UsarRelogio(func() time.Time { return hojeAgend })
	c := montarPers(t, h, "REL01 Valida")
	dono := pessoaAgend(t, c.dono, emailDe(t, h, c.dono))
	base := map[string]any{"destinatarios": []string{dono}}
	for nome, extra := range map[string]map[string]any{
		"sem destinatário":  {"destinatarios": []string{}},
		"hora inválida":     {"hora": "25:00"},
		"semanal sem dia":   {"frequencia": "semanal"},
		"mensal sem dia":    {"frequencia": "mensal"},
		"relatório falso":   {"relatorio_id": "nao-existe"},
		"filtro inventado":  {"filtros": map[string]string{"nao_existe": "x"}},
		"coluna inventada":  {"colunas": []string{"nao_existe"}},
		"usuário de fora":   {"destinatarios": []string{"00000000-0000-4000-8000-000000000001"}},
		"formato inválido":  {"formato": "doc"},
		"personalizado sem": {"origem": "personalizado", "relatorio_id": ""},
	} {
		e := entradaAgend(nome, base)
		for k, v := range extra {
			e[k] = v
		}
		if r := c.dono.do("POST", "/v1/relatorios-agendados", e); r.Status != 422 {
			t.Errorf("%s: esperava 422, veio %d %s", nome, r.Status, r.Body)
		}
	}
	var ag agendRes
	r := c.dono.do("POST", "/v1/relatorios-agendados", entradaAgend("Enviar agora", base))
	expect(t, r, 201)
	r.JSON(&ag)
	// só quem agendou mexe no agendamento
	expect(t, c.semCusto.do("GET", "/v1/relatorios-agendados/"+ag.ID, nil), 404)
	expect(t, c.semCusto.do("POST", "/v1/relatorios-agendados/"+ag.ID+"/enviar-agora", nil), 404)
	r = c.dono.do("POST", "/v1/relatorios-agendados/"+ag.ID+"/enviar-agora", nil)
	expect(t, r, 200)
	if n := len(emailsAgendados(h, "Enviar agora")); n != 1 {
		t.Fatalf("enviar agora: %d e-mails", n)
	}
	// «enviar agora» não mexe no calendário
	var depois agendRes
	c.dono.do("GET", "/v1/relatorios-agendados/"+ag.ID, nil).JSON(&depois)
	if depois.ProximaEm == nil || !depois.ProximaEm.Equal(*ag.ProximaEm) {
		t.Errorf("o calendário mudou: %v → %v", ag.ProximaEm, depois.ProximaEm)
	}
	// pausar e retomar
	r = c.dono.do("POST", "/v1/relatorios-agendados/"+ag.ID+"/pausar", nil)
	expect(t, r, 200)
	c.dono.do("GET", "/v1/relatorios-agendados/"+ag.ID, nil).JSON(&depois)
	if depois.Ativo || depois.ProximaEm != nil {
		t.Errorf("pausado: %+v", depois)
	}
	expect(t, c.dono.do("POST", "/v1/relatorios-agendados/"+ag.ID+"/retomar", nil), 200)
}

func TestMCPListarAgendamentosRelatorio(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	c := montarPers(t, h, "REL01 MCP")
	dono := pessoaAgend(t, c.x.admin, emailDe(t, h, c.dono))
	expect(t, c.x.admin.do("POST", "/v1/relatorios-agendados", entradaAgend("Lista por MCP", map[string]any{"destinatarios": []string{dono}})), 201)
	regrasMCP(t, c.x.admin, true, map[string]string{"sistema": "liberar"})
	ag, _ := novoAgente(t, h, c.x.admin, "Agente REL01", "mcp:read")
	res := ag.chama("listar_agendamentos_relatorio", nil)
	if res.IsError || !strings.Contains(textoMCP(res), "Lista por MCP") {
		t.Fatalf("listar: %s", textoMCP(res))
	}
	var out struct{ Items []map[string]any }
	if err := json.Unmarshal([]byte(textoMCP(res)), &out); err != nil || len(out.Items) != 1 || out.Items[0]["frequencia"] != "diario" {
		t.Fatalf("saída: %s", textoMCP(res))
	}
}

func TestIsolamentoRelatoriosAgendados(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	a, emailA := h.empresa("REL01 Iso A")
	b, _ := h.empresa("REL01 Iso B")
	idA := pessoaAgend(t, a, emailA)
	r := a.do("POST", "/v1/relatorios-agendados", entradaAgend("Do A", map[string]any{"destinatarios": []string{idA}}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, a.do("POST", "/v1/relatorios-agendados/"+id+"/enviar-agora", nil), 200)
	expect(t, b.do("GET", "/v1/relatorios-agendados/"+id, nil), 404)
	expect(t, b.do("PUT", "/v1/relatorios-agendados/"+id, entradaAgend("Do A", map[string]any{"destinatarios": []string{idA}})), 404)
	expect(t, b.do("DELETE", "/v1/relatorios-agendados/"+id, nil), 404)
	expect(t, b.do("GET", "/v1/relatorios-agendados/"+id+"/execucoes", nil), 404)
	// o usuário da A não pode ser destinatário da B
	expect(t, b.do("POST", "/v1/relatorios-agendados", entradaAgend("B com gente da A", map[string]any{"destinatarios": []string{idA}})), 422)
	var l struct{ Items []any }
	b.do("GET", "/v1/relatorios-agendados", nil).JSON(&l)
	if len(l.Items) != 0 {
		t.Errorf("B vê os agendamentos de A: %v", l.Items)
	}
	for _, tb := range []string{"relatorio_agendamentos", "relatorio_execucoes"} {
		var n int
		if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM `+tb).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s sem empresa: %d %v", tb, n, err)
		}
	}
	// a FK composta recusa uma execução de outra empresa apontando para o agendamento de A
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO relatorio_execucoes (id, tenant_id, agendamento_id, status)
		SELECT gen_random_uuid(), (SELECT id FROM tenants WHERE nome = 'REL01 Iso B'), $1, 'ok'`, id)
	if err == nil {
		t.Error("a FK composta tem de recusar a execução de outra empresa")
	}
}

func TestRelatorioAgendadoCadaDestinatarioComASuaPermissao(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	h.app.RelAgendados.UsarRelogio(func() time.Time { return hojeAgend })
	c := montarPers(t, h, "REL01 Dest")
	ctx := tenantCtx(t, h, "REL01 Dest")
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pacote_contador_config (tenant_id, email) SELECT id, 'contador@dest.nitrous.test' FROM tenants WHERE nome = 'REL01 Dest'`); err != nil {
		t.Fatal(err)
	}
	dono := pessoaAgend(t, c.dono, emailDe(t, h, c.dono))
	semCusto := pessoaAgend(t, c.dono, emailDe(t, h, c.semCusto))
	semFonte := pessoaAgend(t, c.dono, emailDe(t, h, c.semFonte))
	r := c.dono.do("POST", "/v1/relatorios-personalizados", entradaPers("Vendas para todos", "todos", defVendas(nil)))
	expect(t, r, 201)
	pid := r.M()["id"].(string)
	expect(t, c.dono.do("POST", "/v1/relatorios-agendados", entradaAgend("Para todos", map[string]any{"origem": "personalizado", "relatorio_id": "", "personalizado_id": pid,
		"formato": "csv", "enviar_contador": true, "destinatarios": []string{dono, semCusto, semFonte}})), 201)
	var ag agendRes
	var l struct{ Items []agendRes }
	c.dono.do("GET", "/v1/relatorios-agendados", nil).JSON(&l)
	ag = l.Items[0]
	if err := h.app.RelAgendados.Rodar(ctx, time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	por := map[string]string{}
	for _, m := range emailsAgendados(h, "Para todos") {
		por[m.Para] = string(m.Anexos[0].Dados)
	}
	if len(por) != 3 {
		t.Fatalf("esperava dono, sem custo e contador (o sem permissão não recebe): %v", por)
	}
	if !strings.Contains(strings.ToLower(por[emailDe(t, h, c.dono)]), "custo") {
		t.Error("quem vê custos devia receber a coluna")
	}
	if strings.Contains(strings.ToLower(por[emailDe(t, h, c.semCusto)]), "custo") || strings.Contains(strings.ToLower(por["contador@dest.nitrous.test"]), "custo") {
		t.Error("custo vazou para quem não pode vê-lo (usuário sem custo ou contador)")
	}
	ex := execucoesAgend(t, c.dono, ag.ID)
	if len(ex) != 1 || ex[0]["status"] != "parcial" || !strings.Contains(ex[0]["erro"].(string), "SemFonte") {
		t.Fatalf("o histórico devia avisar quem ficou sem receber: %v", ex)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade = 'relatorio_agendamento' AND acao = 'executar'`).Scan(&n); err != nil || n < 1 {
		t.Errorf("a execução devia ir para a auditoria: %d %v", n, err)
	}
}

func TestRelatorioAgendadoContadorMudouPausaESoSessaoAgenda(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	h.app.RelAgendados.UsarRelogio(func() time.Time { return hojeAgend })
	c := montarPers(t, h, "REL01 Contador2")
	ctx := tenantCtx(t, h, "REL01 Contador2")
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pacote_contador_config (tenant_id, email) SELECT id, 'a@escritorio.nitrous.test' FROM tenants WHERE nome = 'REL01 Contador2'`); err != nil {
		t.Fatal(err)
	}
	var ag agendRes
	r := c.x.admin.do("POST", "/v1/relatorios-agendados", entradaAgend("Contador muda", map[string]any{"enviar_contador": true}))
	expect(t, r, 201)
	r.JSON(&ag)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pacote_contador_config SET email = 'outro@escritorio.nitrous.test'`); err != nil {
		t.Fatal(err)
	}
	if err := h.app.RelAgendados.Rodar(ctx, time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if n := len(emailsAgendados(h, "Contador muda")); n != 0 {
		t.Fatalf("mandou para um e-mail de contador que ninguém confirmou: %d", n)
	}
	var depois agendRes
	c.x.admin.do("GET", "/v1/relatorios-agendados/"+ag.ID, nil).JSON(&depois)
	if depois.Ativo || !strings.Contains(depois.PausadoMotivo, "contador") {
		t.Fatalf("devia pausar: %+v", depois)
	}
	// só sessão agenda: chave de API recusa
	kr := c.x.admin.do("POST", "/v1/chaves-api", map[string]any{"nome": "Chave REL01", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, kr, 201)
	chave := &client{h: h, token: kr.M()["chave"].(string)}
	if r := chave.do("POST", "/v1/relatorios-agendados", entradaAgend("Pela chave", map[string]any{"enviar_contador": true})); r.Status != 403 && r.Status != 401 {
		t.Fatalf("chave de API não pode agendar: veio %d %s", r.Status, r.Body)
	}
	var lista struct{ Items []agendRes }
	c.x.admin.do("GET", "/v1/relatorios-agendados", nil).JSON(&lista)
	if len(lista.Items) != 1 {
		t.Fatalf("a chave criou um agendamento: %d", len(lista.Items))
	}
	// «enviar agora» respeita a concessão
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE relatorio_agendamentos SET lease_ate = now() + interval '5 minutes' WHERE id = $1`, ag.ID); err != nil {
		t.Fatal(err)
	}
	expect(t, c.x.admin.do("POST", "/v1/relatorios-agendados/"+ag.ID+"/enviar-agora", nil), 409)
}

func TestRelatorioAgendadoFiltrosInvalidosNaoBloqueiamFila(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	h.app.RelAgendados.UsarRelogio(func() time.Time { return hojeAgend })
	c := montarPers(t, h, "REL Filtros")
	ctx := tenantCtx(t, h, "REL Filtros")
	dono := pessoaAgend(t, c.dono, emailDe(t, h, c.dono))
	criar := func(nome string) string {
		r := c.dono.do("POST", "/v1/relatorios-agendados", entradaAgend(nome, map[string]any{"destinatarios": []string{dono}}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	id := criar("Filtro quebrado")
	criar("Envio seguinte")
	if _, err := h.db.Sys.Exec(ctx, `UPDATE relatorio_agendamentos SET filtros='{"uf":42}', proxima_em=proxima_em-interval '1 minute' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err := h.app.RelAgendados.Rodar(ctx, time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var ag agendRes
	r := c.dono.do("GET", "/v1/relatorios-agendados/"+id, nil)
	expect(t, r, 200)
	r.JSON(&ag)
	if ag.Ativo || ag.ProximaEm != nil || ag.UltimoStatus != "pausado" || !strings.Contains(ag.PausadoMotivo, "filtros") {
		t.Fatalf("pausa: %+v", ag)
	}
	if len(emailsAgendados(h, "Filtro quebrado")) != 0 || len(emailsAgendados(h, "Envio seguinte")) != 1 {
		t.Fatal("o envio inválido deve ser pulado sem bloquear o próximo")
	}
}
