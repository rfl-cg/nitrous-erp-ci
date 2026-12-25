package app_test

import (
	"context"
	"strings"
	"testing"
)

// O envio agendado (e o «Enviar agora») gera o arquivo de cada destinatário com o acesso de hoje dele: camadas, campos ocultos e lojas.
// Coluna salva que o perfil não mostra sai do arquivo, com aviso; o mesmo dado num filtro, ordenação ou fórmula não deixa enviar.

var permsAcessoAgend = []string{"relatorios.vendas.ver", "vendas.vendas.ver", "relatorios.personalizados.editar", "relatorios.custos.ver",
	"relatorios.cadastros.ver", "cadastros.clientes.ver", "financeiro.receber.ver"}

const avisoColunas = "Algumas colunas não aparecem para o seu perfil de acesso"

func (c cenarioAgendLoja) pessoaAcesso(t *testing.T, grupo string, lojas ...string) (*client, string, string) {
	t.Helper()
	cl := usuarioComLojas(t, c.h, c.x.admin, grupo, permsAcessoAgend, lojas)
	email := emailDe(t, c.h, cl)
	return cl, pessoaAgend(t, cl, email), email
}

type envioAcesso struct {
	status, erro string
	ativo        bool
	corpo, anexo map[string]string // por destinatário
}

// rodar envia (pelo «Enviar agora» de quem, ou pelo agendador quando quem é nil) e devolve o resultado e os e-mails desta rodada.
func (c cenarioAgendLoja) rodar(t *testing.T, quem *client, id, nome string) envioAcesso {
	t.Helper()
	ctx := context.Background()
	antes := len(emailsAgendados(c.h, nome))
	out := envioAcesso{corpo: map[string]string{}, anexo: map[string]string{}}
	if _, err := c.h.db.Sys.Exec(ctx, `UPDATE relatorio_agendamentos SET ativo = true, pausado_motivo = '', proxima_em = $2, lease_ate = NULL, tentativas = 0 WHERE id = $1`, id, c.rodada); err != nil {
		t.Fatal(err)
	}
	if quem != nil {
		r := quem.do("POST", "/v1/relatorios-agendados/"+id+"/enviar-agora", nil)
		expect(t, r, 200)
		out.status, out.erro = r.M()["status"].(string), ""
		if e, ok := r.M()["erro"].(string); ok {
			out.erro = e
		}
		if err := c.h.db.Sys.QueryRow(ctx, `SELECT ativo FROM relatorio_agendamentos WHERE id = $1`, id).Scan(&out.ativo); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := c.h.app.RelAgendados.Rodar(c.ctx, c.rodada); err != nil {
			t.Fatal(err)
		}
		if err := c.h.db.Sys.QueryRow(ctx, `SELECT e.status, e.erro, a.ativo FROM relatorio_execucoes e JOIN relatorio_agendamentos a ON a.id = e.agendamento_id
			WHERE a.id = $1 ORDER BY e.iniciado_em DESC, e.id DESC LIMIT 1`, id).Scan(&out.status, &out.erro, &out.ativo); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range emailsAgendados(c.h, nome)[antes:] {
		out.corpo[m.Para], out.anexo[m.Para] = m.Corpo, string(m.Anexos[0].Dados)
	}
	return out
}

func cabecalhoTemCusto(csv string) bool {
	linha, _, _ := strings.Cut(csv, "\n")
	return strings.Contains(strings.ToLower(linha), "custo")
}

// conferirCusto confere quem recebeu e quem recebeu a coluna de custo (ou o aviso de que ela ficou de fora).
func conferirCusto(t *testing.T, onde string, e envioAcesso, quer map[string]bool) {
	t.Helper()
	if e.status != "ok" || len(e.anexo) != len(quer) {
		t.Errorf("%s: %s «%s», %d e-mails", onde, e.status, e.erro, len(e.anexo))
		return
	}
	for para, custo := range quer {
		csv, veio := e.anexo[para]
		if !veio || !strings.Contains(csv, "Cliente da") {
			t.Errorf("%s: %s não recebeu as linhas:\n%s", onde, para, csv)
			continue
		}
		if cabecalhoTemCusto(csv) != custo || strings.Contains(e.corpo[para], avisoColunas) == custo {
			t.Errorf("%s: %s (custo esperado: %v)\n%s\n%s", onde, para, custo, csv, e.corpo[para])
		}
	}
}

// conferirRecusa: nada sai, o envio pausa com o motivo.
func conferirRecusa(t *testing.T, onde string, e envioAcesso, motivo string) {
	t.Helper()
	if len(e.anexo) != 0 || e.ativo || !strings.Contains(e.erro, motivo) {
		t.Errorf("%s: %s «%s», ativo %v, %d e-mails %v", onde, e.status, e.erro, e.ativo, len(e.anexo), e.anexo)
	}
}

func TestRelatorioAgendadoAcessoDeHojeDeCadaUm(t *testing.T) {
	c := montarAgendLoja(t, "REL59 Acesso")
	dono, id, email := c.pessoaAcesso(t, "R59 Ac Dono", c.x.lojaA, c.x.lojaB)
	_, outro, emailOutro := c.pessoaAcesso(t, "R59 Ac Outro", c.x.lojaA, c.x.lojaB)
	corpo := vendasAgend("Com custo", id, map[string]string{"loja_id": "todas"})
	corpo["colunas"] = []string{"cliente", "valor", "custo"}
	corpo["destinatarios"] = []string{id, outro}
	ag := criarAgend(t, dono, corpo)
	ordenado := vendasAgend("Ordenado por custo", id, map[string]string{"loja_id": "todas"})
	ordenado["colunas"], ordenado["sort"] = []string{"cliente", "valor"}, "custo"
	porCusto := criarAgend(t, dono, ordenado)
	camadasAtivas(t, c.h, id)
	campos := func(quem string, modos map[string]string) {
		expect(t, campos17(c.x.admin, "usuario", quem, modos), 200)
	}
	nos := []struct {
		nome string
		quem *client
	}{{"agendado", nil}, {"enviar agora", dono}}

	for _, m := range nos {
		conferirCusto(t, "sem restrição, "+m.nome, c.rodar(t, m.quem, ag.ID, "Com custo"), map[string]bool{email: true, emailOutro: true})
	}
	campos(id, map[string]string{"custo": "ocultar"})
	for _, m := range nos {
		conferirCusto(t, "dono sem custo, "+m.nome, c.rodar(t, m.quem, ag.ID, "Com custo"), map[string]bool{email: false, emailOutro: true})
		conferirRecusa(t, "ordenado pelo oculto, "+m.nome, c.rodar(t, m.quem, porCusto.ID, "Ordenado por custo"), "Valor custo")
	}
	campos(id, map[string]string{})
	campos(outro, map[string]string{"custo": "ocultar"})
	for _, m := range nos {
		conferirCusto(t, "destinatário sem custo, "+m.nome, c.rodar(t, m.quem, ag.ID, "Com custo"), map[string]bool{email: true, emailOutro: false})
	}
	campos(outro, map[string]string{})
	negar(t, c.h, id, "relatorios.custos.ver")
	for _, m := range nos {
		conferirCusto(t, "ver custos desligado no dono, "+m.nome, c.rodar(t, m.quem, ag.ID, "Com custo"), map[string]bool{email: false, emailOutro: true})
	}
	negar(t, c.h, id, "relatorios.vendas.ver")
	for _, m := range nos {
		conferirRecusa(t, "relatório desligado no dono, "+m.nome, c.rodar(t, m.quem, ag.ID, "Com custo"), "perdeu o acesso")
	}
}

func TestRelatorioAgendadoPersonalizadoComDadoOculto(t *testing.T) {
	c := montarAgendLoja(t, "REL59 Oculto")
	dono, id, email := c.pessoaAcesso(t, "R59 Oc Dono", c.x.lojaA, c.x.lojaB)
	agendar := func(nome string, extra map[string]any) string {
		extra["filtros"] = map[string]string{"loja_id": "todas", "de": "2026-01-01", "ate": "2026-12-31"}
		if extra["colunas"] == nil {
			extra["colunas"] = []string{"cliente", "valor"}
		}
		r := dono.do("POST", "/v1/relatorios-personalizados", entradaPers(nome, "eu", defVendas(extra)))
		expect(t, r, 201)
		return criarAgend(t, dono, entradaAgend(nome, map[string]any{"origem": "personalizado", "relatorio_id": "", "personalizado_id": r.M()["id"], "formato": "csv", "destinatarios": []string{id}})).ID
	}
	coluna := agendar("Pers coluna", map[string]any{"colunas": []string{"cliente", "valor", "custo"}})
	formula := agendar("Pers formula", map[string]any{"formulas": []map[string]any{{"id": "f1", "titulo": "Sobra", "expressao": "[valor]-[custo]"}}})
	ordem := agendar("Pers ordem", map[string]any{"colunas": []string{"cliente", "custo"}, "ordenar_por": "custo"})
	grupo := agendar("Pers grupo", map[string]any{"agrupar": []string{"custo"}})
	soOculta := agendar("Pers so oculta", map[string]any{"colunas": []string{"custo"}})
	camadasAtivas(t, c.h, id)
	expect(t, campos17(c.x.admin, "usuario", id, map[string]string{"custo": "ocultar"}), 200)

	conferirCusto(t, "coluna oculta", c.rodar(t, nil, coluna, "Pers coluna"), map[string]bool{email: false})
	conferirCusto(t, "coluna oculta, enviar agora", c.rodar(t, dono, coluna, "Pers coluna"), map[string]bool{email: false})
	for nome, agID := range map[string]string{"Pers formula": formula, "Pers ordem": ordem, "Pers grupo": grupo, "Pers so oculta": soOculta} {
		motivo := "perfil de acesso"
		conferirRecusa(t, nome, c.rodar(t, nil, agID, nome), motivo)
		conferirRecusa(t, nome+", enviar agora", c.rodar(t, dono, agID, nome), motivo)
	}
	var avisos int
	if err := c.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notificacoes WHERE user_id = $1 AND aviso = 'relatorio_agendado'`, id).Scan(&avisos); err != nil || avisos == 0 {
		t.Errorf("sem aviso no sino: %d %v", avisos, err)
	}
}

func TestRelatorioAgendadoPainelComAcessoDeHoje(t *testing.T) {
	c := montarAgendLoja(t, "REL59 Painel")
	dono, id, email := c.pessoaAcesso(t, "R59 Pn Dono", c.x.lojaA)
	expect(t, dono.do("POST", "/v1/painel/layouts", map[string]any{"nome": "Meu", "padrao": true, "itens": []map[string]any{
		{"uid": "a1", "tipo": "kpi_faturamento", "tamanho": "S", "opcoes": map[string]string{}},
		{"uid": "a2", "tipo": "kpi_receber", "tamanho": "S", "opcoes": map[string]string{}}}}), 201)
	ag := criarAgend(t, dono, entradaAgend("Meu painel", map[string]any{"origem": "painel", "relatorio_id": "", "formato": "csv", "periodo": "mes_atual", "destinatarios": []string{id}}))
	antes := c.rodar(t, nil, ag.ID, "Meu painel")
	if !strings.Contains(antes.anexo[email], "A receber") {
		t.Fatalf("o painel deveria trazer «A receber»: %s «%s»\n%s", antes.status, antes.erro, antes.anexo[email])
	}
	negar(t, c.h, id, "financeiro.receber.ver")
	for onde, quem := range map[string]*client{"agendado": nil, "enviar agora": dono} {
		e := c.rodar(t, quem, ag.ID, "Meu painel")
		if e.status != "ok" || e.anexo[email] == "" || strings.Contains(e.anexo[email], "A receber") {
			t.Errorf("%s: %s «%s»\n%s", onde, e.status, e.erro, e.anexo[email])
		}
	}
}

// Sem nenhuma loja ativa, a pessoa restrita não recebe arquivo vazio: o dono pausa; o destinatário fica de fora com o motivo.
func TestRelatorioAgendadoTodasSemLojaAtiva(t *testing.T) {
	c := montarAgendLoja(t, "REL59 Todas")
	ctx := context.Background()
	dono, id, email := c.pessoaAcesso(t, "R59 Td Dono", c.x.lojaA, c.x.lojaB)
	_, sem, _ := c.pessoaAcesso(t, "R59 Td Sem", c.x.lojaA)
	corpo := vendasAgend("Todas com destinatario", id, map[string]string{"loja_id": "todas"})
	corpo["destinatarios"] = []string{id, sem}
	ag := criarAgend(t, dono, corpo)
	so := criarAgend(t, dono, vendasAgend("Todas do dono", id, map[string]string{"loja_id": "todas"}))
	if _, err := c.h.db.Sys.Exec(ctx, `DELETE FROM user_lojas WHERE user_id = $1`, sem); err != nil {
		t.Fatal(err)
	}
	e := c.rodar(t, nil, ag.ID, "Todas com destinatario")
	if e.status != "parcial" || len(e.anexo) != 1 || e.anexo[email] == "" || !strings.Contains(e.erro, "nenhuma loja ativa") {
		t.Errorf("destinatário sem loja: %s «%s» %v", e.status, e.erro, e.anexo)
	}
	if _, err := c.h.db.Sys.Exec(ctx, `DELETE FROM user_lojas WHERE user_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	for onde, quem := range map[string]*client{"agendado": nil, "enviar agora": dono} {
		e := c.rodar(t, quem, so.ID, "Todas do dono")
		if e.status != "falha" {
			t.Errorf("%s: %s", onde, e.status)
		}
		conferirRecusa(t, "dono sem loja, "+onde, e, "nenhuma loja ativa")
	}
}

// Relatório personalizado cuja fonte não filtra loja (ou mudou para uma que não filtra): a loja guardada não entra e sai ao salvar.
func TestRelatorioAgendadoFonteSemFiltroDeLoja(t *testing.T) {
	c := montarAgendLoja(t, "REL59 Fonte")
	dono, id, email := c.pessoaAcesso(t, "R59 Ft Dono", c.x.lojaA, c.x.lojaB)
	def := defVendas(map[string]any{"colunas": []string{"cliente", "valor"}, "filtros": map[string]string{"de": "2026-01-01", "ate": "2026-12-31"}})
	r := dono.do("POST", "/v1/relatorios-personalizados", entradaPers("Fonte", "eu", def))
	expect(t, r, 201)
	pid := r.M()["id"].(string)
	entrada := func(nome string, filtros map[string]string) map[string]any {
		return entradaAgend(nome, map[string]any{"origem": "personalizado", "relatorio_id": "", "personalizado_id": pid, "formato": "csv", "destinatarios": []string{id}, "filtros": filtros})
	}
	ag := criarAgend(t, dono, entrada("Fonte trocada", nil))
	if ag.Filtros["loja_id"] == "" {
		t.Fatalf("a loja atual não foi gravada: %v", ag.Filtros)
	}
	cli := map[string]any{"fonte": "clientes", "colunas": []string{"nome_razao"}, "filtros": map[string]string{}}
	expect(t, dono.do("PUT", "/v1/relatorios-personalizados/"+pid, entradaPers("Fonte", "eu", cli)), 200)
	e := c.rodar(t, nil, ag.ID, "Fonte trocada")
	if e.status != "ok" || !strings.Contains(e.anexo[email], "Cliente da") {
		t.Errorf("fonte trocada: %s «%s»\n%s", e.status, e.erro, e.anexo[email])
	}
	p := dono.do("PUT", "/v1/relatorios-agendados/"+ag.ID, entrada("Fonte trocada", nil))
	expect(t, p, 200)
	var salvo agendLojaRes
	p.JSON(&salvo)
	if _, tem := salvo.Filtros["loja_id"]; tem {
		t.Errorf("salvar manteve a loja: %v", salvo.Filtros)
	}
	novo := criarAgend(t, dono, entrada("Fonte pela API", map[string]string{"loja_id": c.x.lojaA}))
	if _, tem := novo.Filtros["loja_id"]; tem {
		t.Errorf("fonte sem loja guardou a loja: %v", novo.Filtros)
	}
	if e := c.rodar(t, nil, novo.ID, "Fonte pela API"); e.status != "ok" {
		t.Errorf("fonte sem loja: %s «%s»", e.status, e.erro)
	}
}
