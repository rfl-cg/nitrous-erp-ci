package app_test

import (
	"context"
	"maps"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/mail"
)

// AG-10: «Sua agenda de hoje» por e-mail. O relógio do serviço é fixado na hora de Brasília de hoje; nenhum e-mail real sai (mail.Memoria).

func relogioAgenda(h *harness, hora, min int) {
	d := relogioDia()
	h.app.Agenda.ComRelogio(func() time.Time { return time.Date(d.Year(), d.Month(), d.Day(), hora, min, 0, 0, br.Fuso) })
}

func resumosPara(m *mail.Memoria, email string) []mail.Msg {
	var out []mail.Msg
	for _, x := range m.Todas() {
		if x.Para == email && strings.Contains(x.Assunto, "Sua agenda de hoje") {
			out = append(out, x)
		}
	}
	return out
}

func TestAgendaResumoDiarioPorEmail(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	memoria := h.app.Mail.(*mail.Memoria)
	admin, adminEmail := h.empresa("Agenda Resumo")
	var lojas []map[string]any
	admin.do("GET", "/v1/lojas", nil).JSON(&lojas)
	dono := usuarioComLojas(t, h, admin, "Agenda Dono", []string{"agenda.ver", "agenda.editar"}, []string{lojas[0]["id"].(string)})
	var donoEmail string
	h.db.Sys.QueryRow(ctx, `SELECT u.email FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE g.nome = 'Agenda Dono'`).Scan(&donoEmail)

	// Desligado por padrão: o padrão da preferência é sem resumo e às 8 h.
	var p struct {
		ResumoEmail bool `json:"resumo_email"`
		ResumoHora  int  `json:"resumo_hora"`
	}
	dono.do("GET", "/v1/agenda/preferencias", nil).JSON(&p)
	if p.ResumoEmail || p.ResumoHora != 8 {
		t.Fatalf("padrão do resumo: %+v", p)
	}
	expect(t, dono.do("PUT", "/v1/agenda/preferencias", prefsAgenda(map[string]any{"resumo_email": true, "resumo_hora": 24})), 422)
	relogioAgenda(h, 6, 0) // ligar antes da hora: o primeiro envio é hoje
	expect(t, dono.do("PUT", "/v1/agenda/preferencias", prefsAgenda(map[string]any{"resumo_email": true, "resumo_hora": 8})), 200)

	// Dia vazio: nada a enviar, e o dia fica tratado (um item criado depois não gera e-mail fora de hora).
	relogioAgenda(h, 8, 0)
	if err := h.app.Agenda.Rodar(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(resumosPara(memoria, donoEmail)); n != 0 {
		t.Fatalf("dia vazio não envia: %d", n)
	}
	h.db.Sys.Exec(ctx, `UPDATE agenda_preferencias SET resumo_ultimo_dia = NULL`)

	expect(t, dono.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Reunião com fornecedor", "inicio": horaAg(0, 15, 0)}), 201)
	expect(t, dono.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Conferir o caixa", "inicio": horaAg(0, 17, 0)}), 201)
	// Item privado de OUTRA pessoa (o administrador) não entra no resumo do dono.
	expect(t, admin.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Consulta médica sigilosa", "inicio": horaAg(0, 16, 0), "visibilidade": "privado"}), 201)

	// Antes da hora local (07:59 em Brasília): não sai.
	relogioAgenda(h, 7, 59)
	h.app.Agenda.Rodar(ctx)
	if n := len(resumosPara(memoria, donoEmail)); n != 0 {
		t.Fatalf("antes das 8 h não envia: %d", n)
	}
	// 08:00: sai, uma vez só, mesmo rodando várias vezes.
	relogioAgenda(h, 8, 0)
	for i := 0; i < 3; i++ {
		if err := h.app.Agenda.Rodar(ctx); err != nil {
			t.Fatal(err)
		}
	}
	msgs := resumosPara(memoria, donoEmail)
	if len(msgs) != 1 {
		t.Fatalf("o resumo sai uma única vez por dia: %d", len(msgs))
	}
	corpo := msgs[0].Corpo
	if !strings.Contains(corpo, "Reunião com fornecedor") || !strings.Contains(corpo, "Conferir o caixa") || !strings.Contains(corpo, "15:00") {
		t.Fatalf("corpo sem os itens do dia:\n%s", corpo)
	}
	if strings.Contains(corpo, "sigilosa") {
		t.Fatalf("item privado de outra pessoa vazou:\n%s", corpo)
	}
	// O administrador não ligou o resumo: não recebe nada.
	if n := len(resumosPara(memoria, adminEmail)); n != 0 {
		t.Fatalf("quem não ligou não recebe: %d", n)
	}
	// Desligar para de enviar nos dias seguintes.
	expect(t, dono.do("PUT", "/v1/agenda/preferencias", prefsAgenda(map[string]any{"resumo_email": false})), 200)
	h.db.Sys.Exec(ctx, `UPDATE agenda_preferencias SET resumo_ultimo_dia = NULL`)
	h.app.Agenda.Rodar(ctx)
	if n := len(resumosPara(memoria, donoEmail)); n != 1 {
		t.Fatalf("desligado não envia: %d", n)
	}
}

func TestIsolamentoAgendaResumo(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.empresa("Resumo Isola A")
	b, _ := h.empresa("Resumo Isola B")
	expect(t, a.do("PUT", "/v1/agenda/preferencias", prefsAgenda(map[string]any{"resumo_email": true, "resumo_hora": 7})), 200)
	var n int
	// Sem empresa, o papel do aplicativo não lê preferência nenhuma; B não vê a de A.
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM agenda_preferencias`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS: %d %v", n, err)
	}
	var pb struct {
		ResumoEmail bool `json:"resumo_email"`
	}
	b.do("GET", "/v1/agenda/preferencias", nil).JSON(&pb)
	if pb.ResumoEmail {
		t.Fatal("B herdou a preferência da A")
	}
}

// «Anotar rápido»: o texto vira rascunho (nada é salvo) e o cliente é achado pelo nome; nome repetido vira lista.
func TestAgendaAnotarRapido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agenda Anotar")
	expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Maria Souza"}), 201)
	expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Joana Lima"}), 201)
	expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Joana Prado"}), 201)
	var antes, depois visaoAg
	q := "/v1/agenda?de=" + diaRelogio(0) + "&ate=" + diaRelogio(14)
	c.do("GET", q, nil).JSON(&antes)

	var r struct {
		Entendido    bool   `json:"entendido"`
		Tipo         string `json:"tipo"`
		Titulo       string `json:"titulo"`
		Inicio       string `json:"inicio"`
		DiaTodo      bool   `json:"dia_todo"`
		TermoCliente string `json:"termo_cliente"`
		Cliente      *struct {
			ID   string `json:"id"`
			Nome string `json:"nome"`
		} `json:"cliente"`
		Candidatos []struct{ Nome string } `json:"candidatos"`
	}
	resp := c.do("POST", "/v1/agenda/anotar-rapido", map[string]any{"texto": "reunião sexta 15h com Maria"})
	expect(t, resp, 200)
	resp.JSON(&r)
	if !r.Entendido || r.Tipo != "compromisso" || r.Titulo != "Reunião com Maria" || !strings.Contains(r.Inicio, "T15:00") || r.Cliente == nil || r.Cliente.Nome != "Maria Souza" {
		t.Fatalf("rascunho: %s", resp.Body)
	}
	r.Cliente, r.Candidatos = nil, nil
	resp = c.do("POST", "/v1/agenda/anotar-rapido", map[string]any{"texto": "retorno com Joana amanhã 9h"})
	expect(t, resp, 200)
	resp.JSON(&r)
	if r.Tipo != "retorno" || r.Cliente != nil || len(r.Candidatos) != 2 {
		t.Fatalf("nome ambíguo deveria virar lista: %s", resp.Body)
	}
	resp = c.do("POST", "/v1/agenda/anotar-rapido", map[string]any{"texto": "amanhã 9h"})
	expect(t, resp, 200)
	resp.JSON(&r)
	if r.Entendido {
		t.Fatalf("sem o que anotar: %s", resp.Body)
	}
	// Nada foi salvo.
	c.do("GET", q, nil).JSON(&depois)
	if len(depois.Itens) != len(antes.Itens) {
		t.Fatalf("o rascunho não grava: %d -> %d", len(antes.Itens), len(depois.Itens))
	}
	// Sem agenda.ver, recusa.
	sem := usuarioComLojas(t, h, c, "Sem Agenda Anotar", []string{"vendas.orcamentos.ver"}, lojasDe(t, c))
	expect(t, sem.do("POST", "/v1/agenda/anotar-rapido", map[string]any{"texto": "reunião amanhã 9h"}), 403)
}

func lojasDe(t *testing.T, c *client) []string {
	t.Helper()
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	return []string{lojas[0]["id"].(string)}
}

// prefsAgenda monta o corpo do PUT das preferências: ele troca o objeto inteiro, como a tela manda, então vão também as
// camadas e o lembrete padrão; extra sobrepõe os campos do resumo.
func prefsAgenda(extra map[string]any) map[string]any {
	corpo := map[string]any{"camadas_ocultas": []string{}, "visao_padrao": "semana", "lembrete_min": nil, "lembrete_email": false}
	maps.Copy(corpo, extra)
	return corpo
}
