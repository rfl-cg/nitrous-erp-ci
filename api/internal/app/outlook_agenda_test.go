package app_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/google"
	"nitrous/api/internal/integracoes/emailoauth"
	"nitrous/api/internal/platform/config"
)

// CRM-G14: Outlook (Microsoft Graph) no MESMO motor de sincronia do Google Agenda (CON-08). O Outlook é o falso do pacote internal/google
// (HTTP de verdade, montado ao lado do falso do Google); nada aqui chama a rede. Reaproveita os auxiliares de google_test.go.

type statusOutlook struct {
	statusGoogle
	Provedor            string `json:"provedor"`
	DisponivelMicrosoft bool   `json:"disponivel_microsoft"`
}

// setupOutlook sobe a API com os aplicativos do Google e da Microsoft e o falso dos dois.
func setupOutlook(t *testing.T) (*harness, *google.Falso) {
	t.Helper()
	f := google.NovoFalso(emailoauth.NovoFalso("g-client", "g-secret"))
	f.Base.ClientIDMS, f.Base.ClientSecretMS = "m-client", "m-secret"
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	h := setupCfg(t, func(c *config.Config) {
		c.PublicURL, c.AppURL = "https://api.nitrous.test", "https://app.nitrous.test"
		c.GoogleOAuthClientID, c.GoogleOAuthClientSecret = "g-client", "g-secret"
		c.MSOAuthClientID, c.MSOAuthClientSecret = "m-client", "m-secret"
		c.EmailOAuthURL = srv.URL
	})
	return h, f
}

func conectarOutlook(t *testing.T, h *harness, c *client) {
	t.Helper()
	conectarOAuth(t, h, c, "outlook_agenda", "outlook-agenda")
}

func statusDoOutlook(t *testing.T, c *client) statusOutlook {
	t.Helper()
	var s statusOutlook
	r := c.do("GET", "/v1/google", nil)
	expect(t, r, 200)
	r.JSON(&s)
	return s
}

func TestOutlookAgendaCriaMudaApagaSemDuplicar(t *testing.T) {
	h, f := setupOutlook(t)
	c, _ := h.empresa("Outlook Agenda Fluxo")

	if card := cartaoInteg(t, c, "outlook_agenda"); card["conector_pronto"] != true || card["aguardando_credenciais"] == true {
		t.Fatalf("cartão do Outlook Agenda: %v", card)
	}
	if s := statusDoOutlook(t, c); !s.DisponivelMicrosoft || s.Conectado || s.Provedor != "" {
		t.Fatalf("antes de conectar: %+v", s)
	}
	conectarOutlook(t, h, c)
	if s := statusDoOutlook(t, c); !s.Conectado || s.Provedor != "microsoft" || s.Estado != "ativo" || s.Conta != "loja@nitrous.test" || !s.EnviarAgenda || !s.TrazerOcupado {
		t.Fatalf("depois de conectar: %+v", s)
	}

	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Reunião com fornecedor", "descricao": "Levar a tabela", "local": "Escritório",
		"inicio": horaAg(1, 10, 0), "fim": horaAg(1, 11, 0)})
	expect(t, r, 201)
	id := r.M()["id"].(string)

	// criar: um evento só, no calendário «Nitrous», com a chave do Nitrous como transactionId
	if s := sincronizarGoogle(t, c); s.Criados != 1 || s.Atualizados != 0 || s.Apagados != 0 || s.Status.Eventos != 1 {
		t.Fatalf("primeira sincronização: %+v", s)
	}
	cal := calendarioDoFalso(t, f)
	evs := f.Eventos(cal)
	if len(evs) != 1 || evs[0].Titulo != "Reunião com fornecedor" || evs[0].Local != "Escritório" || !strings.Contains(evs[0].Descricao, "Levar a tabela") || evs[0].Transacao == "" {
		t.Fatalf("eventos no Outlook: %+v", evs)
	}
	// sem duplicar: sincronizar de novo não chama o Outlook para criar nem para mudar
	if s := sincronizarGoogle(t, c); s.Criados != 0 || s.Atualizados != 0 || s.Apagados != 0 {
		t.Fatalf("segunda sincronização repetiu trabalho: %+v", s)
	}
	if n := f.Contagem("ms.evento.criar"); n != 1 || len(f.Eventos(cal)) != 1 {
		t.Fatalf("evento duplicado: %d criações, %d eventos", n, len(f.Eventos(cal)))
	}
	if f.Contagem("evento.criar") != 0 || f.Contagem("calendario.criar") != 0 {
		t.Fatal("o Google não pode ser chamado por quem ligou o Outlook")
	}

	// mudar: o mesmo evento (o id que o servidor deu), com o título novo
	idAntigo := evs[0].ID
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"titulo": "Reunião remarcada"}), 200)
	if s := sincronizarGoogle(t, c); s.Criados != 0 || s.Atualizados != 1 {
		t.Fatalf("depois de mudar: %+v", s)
	}
	if evs = f.Eventos(cal); len(evs) != 1 || evs[0].Titulo != "Reunião remarcada" || evs[0].ID != idAntigo || f.Contagem("ms.evento.atualizar") != 1 {
		t.Fatalf("o evento deveria ser atualizado no lugar: %+v", evs)
	}

	// a pessoa apagou o evento direto no Outlook: o Nitrous recria em vez de ficar sem ele
	f.ApagarNoGoogle(cal, idAntigo)
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"titulo": "Reunião remarcada 2"}), 200)
	if s := sincronizarGoogle(t, c); s.Atualizados != 1 || len(f.Eventos(cal)) != 1 {
		t.Fatalf("evento apagado no Outlook deveria ser recriado: %+v / %+v", s, f.Eventos(cal))
	}

	// apagar: o evento sai do Outlook
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+id, nil), 204)
	if s := sincronizarGoogle(t, c); s.Apagados != 1 || s.Status.Eventos != 0 {
		t.Fatalf("depois de apagar: %+v", s)
	}
	if evs = f.Eventos(cal); len(evs) != 0 {
		t.Fatalf("o evento deveria ter saído do Outlook: %+v", evs)
	}

	// a pessoa apagou o calendário inteiro: um novo é criado e o que existe é reenviado
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Ligar para o contador", "inicio": horaAg(2, 9, 0)}), 201)
	sincronizarGoogle(t, c)
	f.ApagarNoGoogle(cal, "")
	if s := sincronizarGoogle(t, c); s.Criados != 1 {
		t.Fatalf("calendário apagado no Outlook: %+v", s)
	}
	if novo := calendarioDoFalso(t, f); novo == cal || len(f.Eventos(novo)) != 1 {
		t.Fatalf("calendário novo esperado com 1 evento: %s %v", novo, f.Eventos(novo))
	}
}

func TestOutlookAgendaOcupadoVoltaSemDetalhes(t *testing.T) {
	h, f := setupOutlook(t)
	c, _ := h.empresa("Outlook Agenda Ocupado")
	var v visaoAg
	c.do("GET", "/v1/agenda?de="+diaRelogio(0)+"&ate="+diaRelogio(3), nil).JSON(&v)
	for _, cam := range v.Camadas {
		if cam.Chave == "outlook" || cam.Chave == "google" {
			t.Fatalf("a camada do Outlook apareceu para quem não a usa: %+v", v.Camadas)
		}
	}
	conectarOutlook(t, h, c)

	ini := relogioDia().AddDate(0, 0, 1).Truncate(time.Hour)
	f.DefinirOcupadoGraph(
		google.OcupadoGraph{Faixa: google.Faixa{Inicio: ini, Fim: ini.Add(90 * time.Minute)}, Assunto: "Consulta médica da Maria"},
		google.OcupadoGraph{Faixa: google.Faixa{Inicio: ini.Add(60 * time.Minute), Fim: ini.Add(3 * time.Hour)}, ShowAs: "tentative"},
		google.OcupadoGraph{Faixa: google.Faixa{Inicio: ini.Add(5 * time.Hour), Fim: ini.Add(6 * time.Hour)}, ShowAs: "free", Assunto: "Livre"},
	)
	if s := sincronizarGoogle(t, c); s.Ocupados != 1 || s.Status.Ocupados != 1 { // as duas faixas ocupadas se encostam: viram uma; a «livre» não conta
		t.Fatalf("ocupado: %+v", s)
	}
	c.do("GET", "/v1/agenda?de="+diaRelogio(0)+"&ate="+diaRelogio(3), nil).JSON(&v)
	achou := 0
	for _, it := range v.Itens {
		if it.Camada == "google" {
			t.Fatalf("o bloco do Outlook não pode aparecer na camada do Google: %+v", it)
		}
		if it.Camada != "outlook" {
			continue
		}
		achou++
		if !it.Ocupado || it.Titulo != "Ocupado" || it.Subtitulo != "No Outlook" || !it.SomenteLeitura || it.Link != "" || strings.Contains(it.Subtitulo+it.Titulo, "Consulta") {
			t.Fatalf("o bloco do Outlook deveria vir só como «Ocupado»: %+v", it)
		}
	}
	if achou != 1 || v.estado("outlook") != "ok" {
		t.Fatalf("esperava 1 bloco no Outlook: %d, estado %s", achou, v.estado("outlook"))
	}
	// o Nitrous só pediu horário e livre/ocupado; nada do compromisso da pessoa chegou ao banco
	if sel := f.SelectGraph(); strings.Contains(sel, "subject") || strings.Contains(sel, "body") || strings.Contains(sel, "attendees") || strings.Contains(sel, "location") {
		t.Fatalf("o Outlook foi consultado além do horário: %q", sel)
	}
	var achouAssunto int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM google_agenda_eventos WHERE google_evento_id ILIKE '%consulta%' OR hash ILIKE '%consulta%'`).Scan(&achouAssunto); err != nil || achouAssunto != 0 {
		t.Fatalf("o assunto do compromisso vazou para o banco: %d (%v)", achouAssunto, err)
	}
	// a pessoa desliga «trazer ocupado»: os blocos somem da agenda
	expect(t, c.do("PUT", "/v1/google/preferencias", map[string]any{"enviar_agenda": true, "trazer_ocupado": false}), 200)
	c.do("GET", "/v1/agenda?de="+diaRelogio(0)+"&ate="+diaRelogio(3), nil).JSON(&v)
	for _, it := range v.Itens {
		if it.Camada == "outlook" {
			t.Fatalf("o bloco do Outlook deveria sumir: %+v", it)
		}
	}
}

func TestOutlookAgendaTokenRevogadoPedeReconexao(t *testing.T) {
	h, f := setupOutlook(t)
	c, _ := h.empresa("Outlook Agenda Revogado")
	conectarOutlook(t, h, c)
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Qualquer", "inicio": horaAg(1, 9, 0)}), 201)
	sincronizarGoogle(t, c)

	f.Base.Revogar() // a pessoa tirou a permissão na conta Microsoft
	expect(t, c.do("POST", "/v1/google/sincronizar", nil), 409)
	s := statusDoOutlook(t, c)
	if s.Estado != "reconectar" || !strings.Contains(s.UltimoErro, "Outlook") || strings.Contains(strings.ToLower(s.UltimoErro), "refresh") {
		t.Fatalf("o token revogado deveria pedir reconexão do Outlook, sem vazar token: %+v", s)
	}
	if card := cartaoInteg(t, c, "outlook_agenda"); card["estado"] != "erro" {
		t.Fatalf("o cartão da Central deveria mostrar o erro: %v", card)
	}
	expect(t, c.do("POST", "/v1/google/sincronizar", nil), 409) // sem retentar às cegas
}

func TestOutlookAgendaFalhaTemporariaTentaDeNovoSemDuplicar(t *testing.T) {
	h, f := setupOutlook(t)
	c, _ := h.empresa("Outlook Agenda Falha")
	conectarOutlook(t, h, c)
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Uma só", "inicio": horaAg(1, 9, 0)}), 201)
	f.Falhar("ms.evento.criar", 429) // limite de uso do Graph
	expect(t, c.do("POST", "/v1/google/sincronizar", nil), 409)
	if s := statusDoOutlook(t, c); s.Estado != "ativo" || s.UltimoErro == "" {
		t.Fatalf("falha temporária mantém a conta ativa e mostra o motivo: %+v", s)
	}
	if s := sincronizarGoogle(t, c); s.Criados != 1 || s.Status.UltimoErro != "" {
		t.Fatalf("a nova tentativa deveria concluir: %+v", s)
	}
	if evs := f.Eventos(calendarioDoFalso(t, f)); len(evs) != 1 {
		t.Fatalf("evento duplicado depois da falha: %+v", evs)
	}
	// o Graph recusa o acesso uma vez (401) no meio da sincronização: o Nitrous renova e segue
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Outra", "inicio": horaAg(1, 10, 0)}), 201)
	f.Falhar("ms.evento.criar", 401)
	if s := sincronizarGoogle(t, c); s.Criados != 1 {
		t.Fatalf("acesso recusado uma vez deveria renovar e seguir: %+v", s)
	}
}

func TestOutlookAgendaRotinaEDesligar(t *testing.T) {
	h, f := setupOutlook(t)
	c, _ := h.empresa("Outlook Agenda Rotina")
	conectarOutlook(t, h, c)
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "lembrete", "titulo": "Pela rotina", "inicio": horaAg(1, 8, 0)}), 201)
	// a mesma rotina de fundo do Google leva a pessoa do Outlook na hora dela
	if err := h.app.Google.Rodar(context.Background(), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if s := statusDoOutlook(t, c); s.Eventos != 1 {
		t.Fatalf("a rotina deveria ter sincronizado: %+v", s)
	}
	cal := calendarioDoFalso(t, f)
	// desligar apaga o calendário «Nitrous» no Outlook, o vínculo e a conexão
	expect(t, c.do("DELETE", "/v1/google", nil), 204)
	if len(f.Calendarios()) != 0 || len(f.Eventos(cal)) != 0 || f.Contagem("ms.calendario.apagar") != 1 {
		t.Fatalf("o calendário deveria ter sido apagado no Outlook: %v", f.Calendarios())
	}
	if s := statusDoOutlook(t, c); s.Conectado || s.Provedor != "" {
		t.Fatalf("depois de desligar: %+v", s)
	}
	if card := cartaoInteg(t, c, "outlook_agenda"); card["estado"] == "conectada" {
		t.Fatalf("a conexão deveria ter sido desconectada: %v", card)
	}
}

// Uma pessoa liga UM calendário por vez: com o Google ligado, a conexão do Outlook é recusada (e vice-versa); nada é apagado sozinho.
func TestOutlookAgendaUmProvedorPorPessoa(t *testing.T) {
	h, f := setupOutlook(t)
	c, _ := h.empresa("Outlook Agenda Um Provedor")
	conectarGoogle(t, h, c)
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "No Google", "inicio": horaAg(1, 9, 0)}), 201)
	sincronizarGoogle(t, c)

	if loc := percorrerOAuth(t, h, c, "outlook_agenda", "outlook-agenda"); strings.Contains(loc, "conexao=ok") {
		t.Fatalf("com o Google ligado, o Outlook deveria ser recusado: %s", loc)
	}
	if s := statusDoOutlook(t, c); s.Provedor != "google" || s.Estado != "ativo" || s.Eventos != 1 || len(f.Calendarios()) != 1 {
		t.Fatalf("o Google ligado não pode ser tocado pela tentativa do Outlook: %+v", s)
	}
	// a planilha é só do Google: com o Outlook ligado ela não está disponível (409)
	expect(t, c.do("DELETE", "/v1/google", nil), 204)
	conectarOutlook(t, h, c)
	if loc := percorrerOAuth(t, h, c, "google_agenda", "google-agenda"); strings.Contains(loc, "conexao=ok") {
		t.Fatalf("com o Outlook ligado, o Google deveria ser recusado: %s", loc)
	}
	var ag agendRes
	dono := pessoaAgend(t, c, emailDe(t, h, c))
	r := c.do("POST", "/v1/relatorios-agendados", entradaAgend("Clientes no Outlook", map[string]any{"destinatarios": []string{dono}}))
	expect(t, r, 201)
	r.JSON(&ag)
	expect(t, c.do("PUT", "/v1/relatorios-agendados/"+ag.ID+"/planilha-google", map[string]any{"ativo": true}), 409)
	if p := c.do("GET", "/v1/relatorios-agendados/"+ag.ID+"/planilha-google", nil); p.Status != 200 || p.M()["pode_usar"] != false {
		t.Fatalf("planilha com o Outlook ligado: %d %s", p.Status, p.Body)
	}
}

func TestOutlookAgendaSemCredenciaisFicaDesligado(t *testing.T) {
	h := setup(t) // sem client id/secret da Microsoft
	c, _ := h.empresa("Outlook Agenda Sem Chave")
	card := cartaoInteg(t, c, "outlook_agenda")
	if card["aguardando_credenciais"] != true || card["conector_pronto"] != true {
		t.Fatalf("sem chave o cartão deveria dizer «aguardando credenciais»: %v", card)
	}
	if s := statusDoOutlook(t, c); s.DisponivelMicrosoft || s.Conectado {
		t.Fatalf("sem chave o Outlook não está disponível: %+v", s)
	}
	expect(t, c.do("POST", "/v1/integracoes/provedores/outlook_agenda/conexoes/iniciar", map[string]any{}), 409)
}

// Isolamento (CRM-G14): não há tabela nova (as do Google valem para os dois provedores; TestIsolamentoGoogle cobre RLS e FK composta);
// aqui, a empresa B não enxerga o vínculo do Outlook da A nem o provedor dele.
func TestIsolamentoOutlook(t *testing.T) {
	h, _ := setupOutlook(t)
	a, _ := h.empresa("Outlook Iso A")
	b, _ := h.empresa("Outlook Iso B")
	conectarOutlook(t, h, a)
	expect(t, a.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Da A", "inicio": horaAg(1, 9, 0)}), 201)
	sincronizarGoogle(t, a)
	if s := statusDoOutlook(t, b); s.Conectado || s.Provedor != "" || s.Eventos != 0 {
		t.Fatalf("a B enxergou a ligação da A: %+v", s)
	}
	expect(t, b.do("POST", "/v1/google/sincronizar", nil), 409)
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM google_vinculos`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou em google_vinculos: %d linhas sem tenant (%v)", n, err)
	}
}
