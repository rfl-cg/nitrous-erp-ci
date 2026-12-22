package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/br"
)

// AG-07: recorrência da Agenda. A série é uma linha só; a consulta expande as ocorrências; as exceções valem por ocorrência.

type ocRec struct {
	ID         string `json:"id"`
	Titulo     string `json:"titulo"`
	Dia        string `json:"dia"`
	Inicio     string `json:"inicio"`
	Ocorrencia string `json:"ocorrencia"`
	Repetir    string `json:"repetir"`
	Concluido  bool   `json:"concluido"`
}

func ocorrenciasDe(t *testing.T, c *client, de, ate, extra string) []ocRec {
	t.Helper()
	r := c.do("GET", fmt.Sprintf("/v1/agenda?de=%s&ate=%s&camadas=meus%s", de, ate, extra), nil)
	expect(t, r, 200)
	var v struct{ Itens []ocRec }
	r.JSON(&v)
	return v.Itens
}

// hhmmAg é a hora de Brasília (HH:MM) de um instante RFC 3339.
func hhmmAg(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.In(br.Fuso).Format("15:04")
}

func resumoOc(its []ocRec) string {
	p := make([]string, len(its))
	for i, it := range its {
		p[i] = it.Dia + "@" + hhmmAg(it.Inicio)
		if it.Concluido {
			p[i] += "*"
		}
	}
	return strings.Join(p, " ")
}

// proximaSegunda devolve o dia (AAAA-MM-DD) da próxima segunda-feira, daqui a pelo menos 2 dias.
func proximaSegunda() string {
	d := relogioDia().AddDate(0, 0, 2)
	for d.Weekday() != time.Monday {
		d = d.AddDate(0, 0, 1)
	}
	return d.Format("2006-01-02")
}

func somaDia(dia string, n int) string {
	d, _ := time.ParseInLocation("2006-01-02", dia, br.Fuso)
	return d.AddDate(0, 0, n).Format("2006-01-02")
}

func instanteAg(dia string, h, m int) string {
	d, _ := time.ParseInLocation("2006-01-02", dia, br.Fuso)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, br.Fuso).Format(time.RFC3339)
}

func TestAgendaRecorrenciaExpandeSemGerarLinhas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Recorre")
	seg := proximaSegunda()
	fimJanela := somaDia(seg, 13)
	// Item sem repetição: sai igual a antes (sem ocorrência, sem regra).
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Avulso", "inicio": instanteAg(seg, 8, 0)}), 201)
	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Reunião de metas", "inicio": instanteAg(seg, 10, 0), "fim": instanteAg(seg, 11, 0),
		"repetir": "freq=weekly;byday=we,mo"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if r.M()["repetir"] != "FREQ=WEEKLY;BYDAY=MO,WE" {
		t.Fatalf("a regra deveria voltar na forma canônica: %v", r.M()["repetir"])
	}
	ctx := context.Background()
	var linhas int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM agenda_itens WHERE titulo = 'Reunião de metas'`).Scan(&linhas)
	if linhas != 1 {
		t.Fatalf("a série é uma linha só, não %d", linhas)
	}
	its := ocorrenciasDe(t, c, seg, fimJanela, "")
	quer := fmt.Sprintf("%s@08:00 %s@10:00 %s@10:00 %s@10:00 %s@10:00", seg, seg, somaDia(seg, 2), somaDia(seg, 7), somaDia(seg, 9))
	if resumoOc(its) != quer {
		t.Fatalf("\n got: %s\nwant: %s", resumoOc(its), quer)
	}
	if its[0].Ocorrencia != "" || its[0].Repetir != "" || its[1].Ocorrencia != seg || its[2].Ocorrencia != somaDia(seg, 2) || its[1].ID != id {
		t.Fatalf("campos de recorrência: %+v", its)
	}
	// Regra inválida: 422 com o campo.
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Ruim", "inicio": instanteAg(seg, 8, 0), "repetir": "FREQ=HOURLY"}), 422)

	// Só esta: cancelar a quarta.
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+id+"?escopo=so_esta&ocorrencia="+somaDia(seg, 2), nil), 204)
	if got := resumoOc(ocorrenciasDe(t, c, seg, fimJanela, "")); strings.Contains(got, somaDia(seg, 2)) {
		t.Fatalf("a ocorrência cancelada ainda aparece: %s", got)
	}
	// Cancelar de novo é 404; dia que não é ocorrência é 422.
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+id+"?escopo=so_esta&ocorrencia="+somaDia(seg, 2), nil), 404)
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+id+"?escopo=so_esta&ocorrencia="+somaDia(seg, 1), nil), 422)
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+id+"?escopo=so_esta", nil), 422)

	// Só esta: mudar o título e a hora da segunda seguinte. As outras ficam como estavam.
	r = c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"escopo": "so_esta", "ocorrencia": somaDia(seg, 7), "titulo": "Reunião especial", "inicio": instanteAg(somaDia(seg, 7), 15, 0)})
	expect(t, r, 200)
	if r.M()["ocorrencia"] != somaDia(seg, 7) || r.M()["titulo"] != "Reunião especial" {
		t.Fatalf("o PATCH só esta devolve a ocorrência: %v", r.M())
	}
	its = ocorrenciasDe(t, c, seg, fimJanela, "")
	var titulos []string
	for _, it := range its {
		titulos = append(titulos, it.Titulo)
	}
	if resumoOc(its) != fmt.Sprintf("%s@08:00 %s@10:00 %s@15:00 %s@10:00", seg, seg, somaDia(seg, 7), somaDia(seg, 9)) || strings.Join(titulos, "|") != "Avulso|Reunião de metas|Reunião especial|Reunião de metas" {
		t.Fatalf("depois do só esta: %s (%v)", resumoOc(its), titulos)
	}
	// «Só esta» não muda o resto (local, repetição…): pede outro escopo.
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"escopo": "so_esta", "ocorrencia": seg, "local": "Sala 2"}), 422)

	// Esta e as próximas: divide a série na quarta da semana seguinte (seg+9). A mãe ganha UNTIL; nasce outra, com o novo título e as exceções dali em diante.
	r = c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"escopo": "esta_e_proximas", "ocorrencia": somaDia(seg, 9), "titulo": "Reunião nova", "inicio": instanteAg(somaDia(seg, 9), 14, 0)})
	expect(t, r, 200)
	novo := r.M()["id"].(string)
	if novo == id || r.M()["repetir"] != "FREQ=WEEKLY;BYDAY=MO,WE" {
		t.Fatalf("a série nova: %v", r.M())
	}
	var mae string
	h.db.Sys.QueryRow(ctx, `SELECT rrule FROM agenda_itens WHERE id = $1`, id).Scan(&mae)
	if want := "FREQ=WEEKLY;BYDAY=MO,WE;UNTIL=" + strings.ReplaceAll(somaDia(seg, 8), "-", ""); mae != want {
		t.Fatalf("a mãe deveria acabar na véspera: %s (queria %s)", mae, want)
	}
	// A exceção «só esta» de seg+7 ficou na mãe; a janela mostra: segunda 10h, especial, e a série nova a partir da quarta 14h.
	its = ocorrenciasDe(t, c, seg, somaDia(seg, 16), "")
	var ate []string
	for _, it := range its {
		ate = append(ate, it.Dia+"@"+hhmmAg(it.Inicio)+"/"+it.Titulo)
	}
	got := strings.Join(ate, " ")
	if !strings.Contains(got, somaDia(seg, 7)+"@15:00/Reunião especial") || !strings.Contains(got, somaDia(seg, 9)+"@14:00/Reunião nova") || !strings.Contains(got, somaDia(seg, 14)+"@14:00/Reunião nova") ||
		strings.Contains(got, somaDia(seg, 9)+"@10:00") || strings.Contains(got, somaDia(seg, 9)+"@14:00/Reunião de metas") {
		t.Fatalf("depois de dividir: %s", got)
	}
	// Excluir esta e as próximas na série nova: a série nova acaba na véspera.
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+novo+"?escopo=esta_e_proximas&ocorrencia="+somaDia(seg, 14), nil), 204)
	got = resumoOc(ocorrenciasDe(t, c, somaDia(seg, 10), somaDia(seg, 30), ""))
	if got != "" {
		t.Fatalf("depois de excluir as próximas não sobra nada na série: %s", got)
	}
	// Todas: mudar o título e o horário da série pela ocorrência; as ocorrências andam juntas (a mãe só tem as de antes).
	r = c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"escopo": "todas", "ocorrencia": seg, "inicio": instanteAg(seg, 9, 30), "titulo": "Reunião das 9h30"})
	expect(t, r, 200)
	if got := resumoOc(ocorrenciasDe(t, c, seg, somaDia(seg, 6), "&tipos=compromisso")); !strings.HasPrefix(got, seg+"@08:00 "+seg+"@09:30") {
		t.Fatalf("todas: %s", got)
	}
	// Excluir todas: some a série inteira.
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+id, nil), 204)
	for _, it := range ocorrenciasDe(t, c, seg, fimJanela, "") {
		if it.ID == id {
			t.Fatal("a série excluída ainda aparece")
		}
	}
}

func TestAgendaRecorrenciaTarefaConcluiSoAOcorrencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Recorre Tarefa")
	d0 := diaRelogio(1)
	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Conferir o caixa", "inicio": instanteAg(d0, 18, 0), "repetir": "FREQ=DAILY;COUNT=3"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/agenda/itens/"+id+"/concluir", map[string]any{}), 422) // a série não conclui: diga a ocorrência
	r = c.do("POST", "/v1/agenda/itens/"+id+"/concluir", map[string]any{"ocorrencia": d0, "resultado": "tudo certo"})
	expect(t, r, 200)
	if r.M()["concluido"] != true || r.M()["ocorrencia"] != d0 {
		t.Fatalf("a ocorrência concluída: %v", r.M())
	}
	its := ocorrenciasDe(t, c, d0, somaDia(d0, 5), "")
	if resumoOc(its) != fmt.Sprintf("%s@18:00* %s@18:00 %s@18:00", d0, somaDia(d0, 1), somaDia(d0, 2)) {
		t.Fatalf("COUNT=3 e só a primeira concluída: %s", resumoOc(its))
	}
	// Em aberto: só as que faltam.
	ab := ocorrenciasDe(t, c, d0, somaDia(d0, 5), "&abertos=true")
	if len(ab) != 3-1 || ab[0].Dia != somaDia(d0, 1) {
		t.Fatalf("abertos: %s", resumoOc(ab))
	}
	// Reabrir só a ocorrência.
	expect(t, c.do("POST", "/v1/agenda/itens/"+id+"/reabrir?ocorrencia="+d0, nil), 200)
	if resumoOc(ocorrenciasDe(t, c, d0, somaDia(d0, 5), "")) != fmt.Sprintf("%s@18:00 %s@18:00 %s@18:00", d0, somaDia(d0, 1), somaDia(d0, 2)) {
		t.Fatal("reabrir deveria desfazer a conclusão da ocorrência")
	}
	var exc int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM agenda_excecoes WHERE item_id = $1`, id).Scan(&exc)
	if exc != 0 {
		t.Fatalf("a exceção vazia deveria sumir ao reabrir: %d", exc)
	}
}

func TestAgendaRecorrenciaLembretePorOcorrencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Recorre Lembrete")
	// Começa daqui a 1 h; o aviso é 2 h antes (já passou: sai no próximo minuto). Depois do aviso, a série agenda o da ocorrência seguinte.
	ini := time.Now().In(br.Fuso).Add(time.Hour).Truncate(time.Minute)
	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Ronda diária", "inicio": ini.Format(time.RFC3339), "repetir": "FREQ=DAILY",
		"lembretes": []map[string]any{{"antes_min": 120, "canal": "sino"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if err := h.app.Agenda.Rodar(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var n struct{ Total int }
	c.do("GET", "/v1/notificacoes?categoria=agenda", nil).JSON(&n)
	if n.Total != 1 {
		t.Fatalf("o sino deveria ter exatamente 1 aviso (um por ocorrência): %d", n.Total)
	}
	var proximos, avisados int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM agenda_lembretes WHERE item_id = $1 AND disparado_em IS NULL AND ocorrencia = $2`, id, ini.AddDate(0, 0, 1)).Scan(&proximos)
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM agenda_lembretes WHERE item_id = $1 AND disparado_em IS NOT NULL`, id).Scan(&avisados)
	if proximos != 1 || avisados != 1 {
		t.Fatalf("depois do aviso deveria haver 1 lembrete pendente para amanhã e 1 já avisado: %d / %d", proximos, avisados)
	}
	// Cancelar a ocorrência de amanhã (só esta) passa o aviso para a seguinte.
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+id+"?escopo=so_esta&ocorrencia="+ini.AddDate(0, 0, 1).Format("2006-01-02"), nil), 204)
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM agenda_lembretes WHERE item_id = $1 AND disparado_em IS NULL AND ocorrencia = $2`, id, ini.AddDate(0, 0, 2)).Scan(&proximos)
	if proximos != 1 {
		t.Fatalf("o aviso deveria ir para o dia seguinte ao cancelado: %d", proximos)
	}
}

func TestAgendaRecorrenciaMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Recorre MCP")
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	seg := proximaSegunda()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_compromisso", Arguments: map[string]any{"titulo": "Padaria toda segunda", "inicio": instanteAg(seg, 7, 0), "repetir": "FREQ=WEEKLY"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"repetir":"FREQ=WEEKLY"`) {
		t.Fatalf("criar_compromisso com repetir: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_tarefa", Arguments: map[string]any{"titulo": "Fechar o caixa", "prazo": seg, "repetir": "FREQ=DAILY;COUNT=2"}})
	if res.IsError {
		t.Fatalf("criar_tarefa com repetir: %s", textoMCP(res))
	}
	id := strings.Split(strings.Split(textoMCP(res), `"id":"`)[1], `"`)[0]
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_agenda", Arguments: map[string]any{"de": seg, "ate": somaDia(seg, 8), "camadas": "meus"}})
	if res.IsError || strings.Count(textoMCP(res), "Padaria toda segunda") < 2 || strings.Count(textoMCP(res), "Fechar o caixa") != 2 || !strings.Contains(textoMCP(res), `"ocorrencia":"`+somaDia(seg, 7)+`"`) {
		t.Fatalf("listar_agenda devolve as ocorrências: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "concluir_item_agenda", Arguments: map[string]any{"id": id}})
	if !res.IsError {
		t.Fatalf("concluir a série sem ocorrência deveria falhar: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "concluir_item_agenda", Arguments: map[string]any{"id": id, "ocorrencia": seg}})
	if res.IsError || !strings.Contains(textoMCP(res), `"concluido":true`) {
		t.Fatalf("concluir a ocorrência: %s", textoMCP(res))
	}
}

func TestIsolamentoAgendaExcecoes(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Agenda Excecao A")
	b, _ := h.empresa("Agenda Excecao B")
	seg := proximaSegunda()
	r := a.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Série da A", "inicio": instanteAg(seg, 9, 0), "repetir": "FREQ=DAILY"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, a.do("DELETE", "/v1/agenda/itens/"+id+"?escopo=so_esta&ocorrencia="+somaDia(seg, 1), nil), 204)
	// B não mexe na série da A, em nenhum escopo.
	expect(t, b.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"escopo": "so_esta", "ocorrencia": seg, "titulo": "X"}), 404)
	expect(t, b.do("DELETE", "/v1/agenda/itens/"+id+"?escopo=esta_e_proximas&ocorrencia="+somaDia(seg, 2), nil), 404)
	expect(t, b.do("POST", "/v1/agenda/itens/"+id+"/concluir", map[string]any{"ocorrencia": seg}), 404)
	for _, it := range ocorrenciasDe(t, b, seg, somaDia(seg, 5), "&escopo=equipe") {
		if it.ID == id {
			t.Fatal("B viu a série da A")
		}
	}
	ctx := context.Background()
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Agenda Excecao B'`).Scan(&tenantB)
	// FK composta: uma exceção da B não aponta para o item da A.
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO agenda_excecoes (tenant_id, item_id, ocorrencia, acao) VALUES ($1, $2, $3::date, 'cancelada')`, tenantB, id, seg)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta da exceção deveria barrar: %v", err)
	}
	// RLS: sem empresa na sessão, o papel do app não enxerga nenhuma linha.
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM agenda_excecoes`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("RLS falhou em agenda_excecoes: %d linhas sem tenant", n)
	}
}

// M2: «esta e as próximas» numa ocorrência que foi movida nasce no dia ORIGINAL; mudar o dia de início ou a regra descarta as exceções seguintes.
func TestAgendaRecorrenciaDivideNoDiaOriginal(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Recorre Divide")
	d0 := somaDia(diaRelogio(1), 0)
	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Estoque diário", "inicio": instanteAg(d0, 9, 0), "repetir": "FREQ=DAILY"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	// A ocorrência do dia 2 foi movida para as 17h; a do dia 4 foi cancelada.
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"escopo": "so_esta", "ocorrencia": somaDia(d0, 2), "inicio": instanteAg(somaDia(d0, 2), 17, 0)}), 200)
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+id+"?escopo=so_esta&ocorrencia="+somaDia(d0, 4), nil), 204)
	// Só o título, na ocorrência movida: a série nova começa no dia 2 às 9h (a hora da regra, não a da exceção) e leva a exceção do dia 4.
	r = c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"escopo": "esta_e_proximas", "ocorrencia": somaDia(d0, 2), "titulo": "Estoque novo"})
	expect(t, r, 200)
	novo := r.M()["id"].(string)
	var inicio time.Time
	h.db.Sys.QueryRow(context.Background(), `SELECT inicio FROM agenda_itens WHERE id = $1`, novo).Scan(&inicio)
	if inicio.In(br.Fuso).Format("2006-01-02 15:04") != somaDia(d0, 2)+" 09:00" {
		t.Fatalf("a série nova deveria nascer no dia original, às 9h: %s", inicio.In(br.Fuso))
	}
	var exc int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM agenda_excecoes WHERE item_id = $1`, novo).Scan(&exc)
	if exc != 1 {
		t.Fatalf("a exceção do dia 4 deveria passar para a série nova: %d", exc)
	}
	// Segunda divisão, agora mudando o dia de início (dia 5 → dia 6): as exceções seguintes não valem mais.
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+novo+"?escopo=so_esta&ocorrencia="+somaDia(d0, 7), nil), 204)
	r = c.do("PATCH", "/v1/agenda/itens/"+novo, map[string]any{"escopo": "esta_e_proximas", "ocorrencia": somaDia(d0, 5), "inicio": instanteAg(somaDia(d0, 6), 9, 0)})
	expect(t, r, 200)
	terceiro := r.M()["id"].(string)
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM agenda_excecoes WHERE item_id = $1`, terceiro).Scan(&exc)
	if exc != 0 {
		t.Fatalf("mudou o dia de início: as exceções seguintes deveriam ser descartadas: %d", exc)
	}
	// Mudando a regra, idem.
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+terceiro+"?escopo=so_esta&ocorrencia="+somaDia(d0, 9), nil), 204)
	r = c.do("PATCH", "/v1/agenda/itens/"+terceiro, map[string]any{"escopo": "esta_e_proximas", "ocorrencia": somaDia(d0, 8), "repetir": "FREQ=DAILY;INTERVAL=2"})
	expect(t, r, 200)
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM agenda_excecoes WHERE item_id = $1`, r.M()["id"].(string)).Scan(&exc)
	if exc != 0 {
		t.Fatalf("mudou a regra: as exceções seguintes deveriam ser descartadas: %d", exc)
	}
}

// M3: mudar a série entre dois avisos da mesma ocorrência não perde o pendente nem repete o que já saiu; aviso atrasado sai uma vez.
func TestAgendaRecorrenciaEditarEntreAvisos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Recorre Entre Avisos")
	ini := time.Now().In(br.Fuso).Add(time.Hour).Truncate(time.Minute)
	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Conferência", "inicio": ini.Format(time.RFC3339), "repetir": "FREQ=DAILY",
		"lembretes": []map[string]any{{"antes_min": 120, "canal": "sino"}, {"antes_min": 30, "canal": "sino"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	ctx := context.Background()
	if err := h.app.Agenda.Rodar(ctx); err != nil { // sai o de 120 min (já vencido); o de 30 min ainda não
		t.Fatal(err)
	}
	var n struct{ Total int }
	c.do("GET", "/v1/notificacoes?categoria=agenda", nil).JSON(&n)
	if n.Total != 1 {
		t.Fatalf("só o aviso de 120 min deveria ter saído: %d", n.Total)
	}
	// Edita a série (só o título) antes do segundo aviso.
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"escopo": "todas", "ocorrencia": ini.Format("2006-01-02"), "titulo": "Conferência de caixa"}), 200)
	var pendente, enviados int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM agenda_lembretes WHERE item_id = $1 AND disparado_em IS NULL AND antes_min = 30 AND ocorrencia = $2`, id, ini).Scan(&pendente)
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM agenda_lembretes WHERE item_id = $1 AND disparado_em IS NOT NULL AND antes_min = 120 AND ocorrencia = $2`, id, ini).Scan(&enviados)
	if pendente != 1 || enviados != 1 {
		t.Fatalf("o aviso de 30 min da mesma ocorrência deveria continuar pendente (%d) e o de 120 min registrado como enviado (%d)", pendente, enviados)
	}
	// O de 120 min não é repetido, e o de 30 min sai (atrasado) uma vez só quando a hora dele chega.
	h.db.Sys.Exec(ctx, `UPDATE agenda_lembretes SET disparar_em = now() - interval '1 minute' WHERE item_id = $1 AND disparado_em IS NULL AND antes_min = 30`, id)
	for i := 0; i < 3; i++ {
		if err := h.app.Agenda.Rodar(ctx); err != nil {
			t.Fatal(err)
		}
	}
	c.do("GET", "/v1/notificacoes?categoria=agenda", nil).JSON(&n)
	if n.Total != 2 {
		t.Fatalf("deveriam ter saído exatamente os dois avisos da ocorrência: %d", n.Total)
	}
	// Cancelar a ocorrência de amanhã passa o aviso para a seguinte, com os dois avisos configurados.
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+id+"?escopo=so_esta&ocorrencia="+ini.AddDate(0, 0, 1).Format("2006-01-02"), nil), 204)
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM agenda_lembretes WHERE item_id = $1 AND disparado_em IS NULL AND ocorrencia = $2`, id, ini.AddDate(0, 0, 2)).Scan(&pendente)
	if pendente != 2 {
		t.Fatalf("a ocorrência seguinte deveria ter os dois avisos pendentes: %d", pendente)
	}
}

// UX-74: a série criada sem o dia (API ou agente) volta com ele, e «este e os próximos» leva as vezes que sobram.
func TestAgendaRecorrenciaDiaGravadoEVezesQueSobram(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Dia Longo")
	criar := func(titulo, dia, regra string) string {
		t.Helper()
		r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": titulo, "inicio": instanteAg(dia, 10, 0), "repetir": regra})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	regraDe := func(id string) string {
		t.Helper()
		r := c.do("GET", "/v1/agenda/itens/"+id, nil)
		expect(t, r, 200)
		s, _ := r.M()["repetir"].(string)
		return s
	}
	mensal := criar("Aluguel", "2030-01-31", "FREQ=MONTHLY;COUNT=10")
	if got := regraDe(mensal); got != "FREQ=MONTHLY;BYMONTHDAY=31;COUNT=10" {
		t.Fatalf("mensal gravada: %s", got)
	}
	anual := criar("Bissexto", "2028-02-29", "FREQ=YEARLY")
	if got := regraDe(anual); got != "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29" {
		t.Fatalf("anual gravada: %s", got)
	}
	// Já gravada sem o dia: sai com ele na leitura, sem migration.
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE agenda_itens SET rrule = 'FREQ=MONTHLY;COUNT=10' WHERE id = $1`, mensal); err != nil {
		t.Fatal(err)
	}
	if got := regraDe(mensal); got != "FREQ=MONTHLY;BYMONTHDAY=31;COUNT=10" {
		t.Fatalf("mensal antiga na leitura: %s", got)
	}
	// «Todos» mudando só o início: a série vai para o dia novo, em vez de seguir no 31.
	movida := criar("Mudou de dia", "2030-01-31", "FREQ=MONTHLY")
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+movida, map[string]any{"inicio": instanteAg("2030-01-15", 10, 0)}), 200)
	if got := regraDe(movida); got != "FREQ=MONTHLY" {
		t.Fatalf("mensal movida para o dia 15: %s", got)
	}
	// Da quarta ocorrência (30/04) em diante, com a regra que a tela remonta: sobram 7 e o dia 31 continua.
	r := c.do("PATCH", "/v1/agenda/itens/"+mensal, map[string]any{"escopo": "esta_e_proximas", "ocorrencia": "2030-04-30",
		"inicio": instanteAg("2030-04-30", 10, 0), "repetir": "FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=31;COUNT=10"})
	expect(t, r, 200)
	if got := r.M()["repetir"]; got != "FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=31;COUNT=7" {
		t.Fatalf("série nova: %v", got)
	}
}

// ROB-149: mudar só a data (sem mandar a repetição) leva a série para o dia novo, em «todas» e em «esta e as próximas».
func TestAgendaRecorrenciaMudarSoADataLevaADiaDaRegra(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Muda So A Data")
	criar := func(titulo, dia, regra string) string {
		t.Helper()
		r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": titulo, "inicio": instanteAg(dia, 10, 0), "repetir": regra})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	dias := func(titulo string, its []ocRec) string { // os dias originais das ocorrências do título
		p := []string{}
		for _, it := range its {
			if it.Titulo == titulo {
				p = append(p, it.Dia)
			}
		}
		return strings.Join(p, " ")
	}
	// Todos, mensal no dia 10 (explícito, como a tela manda): o início vai para o dia 12 e maio não some.
	mensal := criar("Mensal dia 10", "2030-05-10", "FREQ=MONTHLY;BYMONTHDAY=10;COUNT=3")
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+mensal, map[string]any{"escopo": "todas", "inicio": instanteAg("2030-05-12", 10, 0)}), 200)
	if got := dias("Mensal dia 10", ocorrenciasDe(t, c, "2030-05-01", "2030-07-31", "")); got != "2030-05-12 2030-06-12 2030-07-12" { // a consulta da agenda vai até 93 dias
		t.Fatalf("mensal movida para o dia 12: %s", got)
	}
	// Todos, semanal só na segunda: a data nova é uma quarta e a série passa a cair na quarta, com COUNT preservado.
	semanal := criar("Semanal segunda", "2030-05-06", "FREQ=WEEKLY;BYDAY=MO;COUNT=3")
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+semanal, map[string]any{"escopo": "todas", "inicio": instanteAg("2030-05-08", 10, 0)}), 200)
	if got := dias("Semanal segunda", ocorrenciasDe(t, c, "2030-05-01", "2030-06-30", "")); got != "2030-05-08 2030-05-15 2030-05-22" {
		t.Fatalf("semanal movida para a quarta: %s", got)
	}
	// Esta e as próximas, mensal no dia 10: a ocorrência de julho vai para o dia 12; a série nova segue no dia 12, a mãe acaba no dia 10 de junho.
	serie := criar("Série dividida", "2030-05-10", "FREQ=MONTHLY;BYMONTHDAY=10")
	r := c.do("PATCH", "/v1/agenda/itens/"+serie, map[string]any{"escopo": "esta_e_proximas", "ocorrencia": "2030-07-10", "inicio": instanteAg("2030-07-12", 10, 0)})
	expect(t, r, 200)
	// (a consulta da agenda vai até 93 dias: duas faixas)
	if got := dias("Série dividida", append(ocorrenciasDe(t, c, "2030-05-01", "2030-07-31", ""), ocorrenciasDe(t, c, "2030-08-01", "2030-09-30", "")...)); got != "2030-05-10 2030-06-10 2030-07-12 2030-08-12 2030-09-12" {
		t.Fatalf("série dividida: %s", got)
	}
	// Só a hora (a data não muda): a série nova segue no dia 12 e a regra não é tocada.
	r = c.do("PATCH", "/v1/agenda/itens/"+r.M()["id"].(string), map[string]any{"escopo": "esta_e_proximas", "ocorrencia": "2030-09-12", "inicio": instanteAg("2030-09-12", 15, 0)})
	expect(t, r, 200)
	if got := r.M()["repetir"]; got != "FREQ=MONTHLY;BYMONTHDAY=12" {
		t.Fatalf("regra depois de mudar só a hora: %v", got)
	}
}

// ROB-149 (acréscimo): ocorrência movida para antes do início da série aparece ao consultar só aquele dia.
func TestAgendaRecorrenciaOcorrenciaMovidaParaAntesDoInicio(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Move Antes Do Inicio")
	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Revisão mensal", "inicio": instanteAg("2030-05-10", 10, 0), "repetir": "FREQ=MONTHLY;BYMONTHDAY=10"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"escopo": "so_esta", "ocorrencia": "2030-06-10", "inicio": instanteAg("2030-05-03", 10, 0)}), 200)
	its := ocorrenciasDe(t, c, "2030-05-03", "2030-05-03", "")
	// «dia» é o dia em que a ocorrência cai (o novo); «ocorrencia» é o dia original da regra, que identifica a ocorrência
	if len(its) != 1 || its[0].Dia != "2030-05-03" || its[0].Ocorrencia != "2030-06-10" || !strings.HasPrefix(its[0].Inicio, "2030-05-03") {
		t.Fatalf("a ocorrência movida para 03/05 deveria aparecer sozinha: %+v", its)
	}
	if outros := ocorrenciasDe(t, c, "2030-05-04", "2030-05-09", ""); len(outros) != 0 {
		t.Fatalf("nada a mostrar entre 04 e 09/05: %+v", outros)
	}
}
