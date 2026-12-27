package app_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/app"
	"nitrous/api/internal/google"
	"nitrous/api/internal/integracoes/emailoauth"
	"nitrous/api/internal/platform/config"
)

// CON-08: Google Agenda e Planilhas. O Google é o falso do pacote internal/google (HTTP de verdade); nada aqui chama a rede.

type statusGoogle struct {
	Disponivel    bool   `json:"disponivel"`
	Conectado     bool   `json:"conectado"`
	Estado        string `json:"estado"`
	Conta         string `json:"conta"`
	EnviarAgenda  bool   `json:"enviar_agenda"`
	TrazerOcupado bool   `json:"trazer_ocupado"`
	UltimoErro    string `json:"ultimo_erro"`
	Eventos       int    `json:"eventos"`
	Ocupados      int    `json:"ocupados"`
}

type syncGoogle struct {
	Criados     int          `json:"criados"`
	Atualizados int          `json:"atualizados"`
	Apagados    int          `json:"apagados"`
	Ocupados    int          `json:"ocupados"`
	Status      statusGoogle `json:"status"`
}

// setupGoogle sobe a API com o aplicativo do Google configurado e o Google falso (e-mail, Agenda e Planilhas) num servidor de verdade.
func setupGoogle(t *testing.T) (*harness, *google.Falso) {
	t.Helper()
	h := setup(t)
	f := google.NovoFalso(emailoauth.NovoFalso("g-client", "g-secret"))
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	cfg := config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, MapasFake: true, LimiteIPPorMin: 100000,
		MCPModoPadrao: "liberar", RotasTeste: true, PublicURL: "https://api.nitrous.test", AppURL: "https://app.nitrous.test",
		GoogleOAuthClientID: "g-client", GoogleOAuthClientSecret: "g-secret", EmailOAuthURL: srv.URL}
	a := app.New(cfg, h.api)
	s := httptest.NewServer(a.Router)
	t.Cleanup(s.Close)
	h.srv, h.app = s, a
	return h, f
}

func conectarGoogle(t *testing.T, h *harness, c *client) {
	t.Helper()
	conectarOAuth(t, h, c, "google_agenda", "google-agenda")
}

func statusDoGoogle(t *testing.T, c *client) statusGoogle {
	t.Helper()
	var s statusGoogle
	r := c.do("GET", "/v1/google", nil)
	expect(t, r, 200)
	r.JSON(&s)
	return s
}

func sincronizarGoogle(t *testing.T, c *client) syncGoogle {
	t.Helper()
	var s syncGoogle
	r := c.do("POST", "/v1/google/sincronizar", nil)
	expect(t, r, 200)
	r.JSON(&s)
	return s
}

// calendarioDoFalso devolve o id do único calendário «Nitrous» criado no Google falso.
func calendarioDoFalso(t *testing.T, f *google.Falso) string {
	t.Helper()
	cals := f.Calendarios()
	if len(cals) != 1 {
		t.Fatalf("esperava 1 calendário no Google, veio %v", cals)
	}
	for id, nome := range cals {
		if nome != "Nitrous" {
			t.Fatalf("o calendário deveria se chamar «Nitrous»: %s", nome)
		}
		return id
	}
	return ""
}

func TestGoogleAgendaCriaMudaApagaSemDuplicar(t *testing.T) {
	h, f := setupGoogle(t)
	c, _ := h.empresa("Google Agenda Fluxo")

	if card := cartaoInteg(t, c, "google_agenda"); card["conector_pronto"] != true || card["aguardando_credenciais"] == true {
		t.Fatalf("cartão do Google Agenda: %v", card)
	}
	if s := statusDoGoogle(t, c); !s.Disponivel || s.Conectado || s.Estado != "desconectado" {
		t.Fatalf("antes de conectar: %+v", s)
	}
	conectarGoogle(t, h, c)
	if s := statusDoGoogle(t, c); !s.Conectado || s.Estado != "ativo" || s.Conta != "loja@nitrous.test" || !s.EnviarAgenda || !s.TrazerOcupado {
		t.Fatalf("depois de conectar: %+v", s)
	}

	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Reunião com fornecedor", "descricao": "Levar a tabela", "local": "Escritório",
		"inicio": horaAg(1, 10, 0), "fim": horaAg(1, 11, 0)})
	expect(t, r, 201)
	id := r.M()["id"].(string)

	// criar: um evento só, no calendário «Nitrous»
	if s := sincronizarGoogle(t, c); s.Criados != 1 || s.Atualizados != 0 || s.Apagados != 0 || s.Status.Eventos != 1 {
		t.Fatalf("primeira sincronização: %+v", s)
	}
	cal := calendarioDoFalso(t, f)
	evs := f.Eventos(cal)
	if len(evs) != 1 || evs[0].Titulo != "Reunião com fornecedor" || evs[0].Local != "Escritório" || !strings.Contains(evs[0].Descricao, "Levar a tabela") {
		t.Fatalf("eventos no Google: %+v", evs)
	}
	// sem duplicar: sincronizar de novo não chama o Google para criar nem para mudar
	if s := sincronizarGoogle(t, c); s.Criados != 0 || s.Atualizados != 0 || s.Apagados != 0 {
		t.Fatalf("segunda sincronização repetiu trabalho: %+v", s)
	}
	if n := f.Contagem("evento.criar"); n != 1 || len(f.Eventos(cal)) != 1 {
		t.Fatalf("evento duplicado: %d criações, %d eventos", n, len(f.Eventos(cal)))
	}

	// mudar: o mesmo evento (mesmo id), com o título novo
	idAntigo := evs[0].ID
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"titulo": "Reunião remarcada"}), 200)
	if s := sincronizarGoogle(t, c); s.Criados != 0 || s.Atualizados != 1 {
		t.Fatalf("depois de mudar: %+v", s)
	}
	if evs = f.Eventos(cal); len(evs) != 1 || evs[0].Titulo != "Reunião remarcada" || evs[0].ID != idAntigo {
		t.Fatalf("o evento deveria ser atualizado no lugar: %+v", evs)
	}

	// a pessoa apagou o evento direto no Google: o Nitrous recria (outro id) em vez de ficar sem ele
	f.ApagarNoGoogle(cal, idAntigo)
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"titulo": "Reunião remarcada 2"}), 200)
	if s := sincronizarGoogle(t, c); s.Atualizados != 1 || len(f.Eventos(cal)) != 1 {
		t.Fatalf("evento apagado no Google deveria ser recriado: %+v / %+v", s, f.Eventos(cal))
	}

	// apagar: o evento sai do Google
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+id, nil), 204)
	if s := sincronizarGoogle(t, c); s.Apagados != 1 || s.Status.Eventos != 0 {
		t.Fatalf("depois de apagar: %+v", s)
	}
	if evs = f.Eventos(cal); len(evs) != 0 {
		t.Fatalf("o evento deveria ter saído do Google: %+v", evs)
	}

	// a pessoa apagou o calendário inteiro: um novo é criado e o que existe é reenviado
	r = c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Ligar para o contador", "inicio": horaAg(2, 9, 0)})
	expect(t, r, 201)
	sincronizarGoogle(t, c)
	f.ApagarNoGoogle(cal, "")
	if s := sincronizarGoogle(t, c); s.Criados != 1 {
		t.Fatalf("calendário apagado no Google: %+v", s)
	}
	if novo := calendarioDoFalso(t, f); novo == cal || len(f.Eventos(novo)) != 1 {
		t.Fatalf("calendário novo esperado com 1 evento: %s %v", novo, f.Eventos(novo))
	}
}

func TestGoogleAgendaOcupadoVoltaSemDetalhes(t *testing.T) {
	h, f := setupGoogle(t)
	c, _ := h.empresa("Google Agenda Ocupado")
	// antes de ligar o Google a camada nem aparece na agenda (nada muda na tela de quem não usa)
	var v visaoAg
	c.do("GET", "/v1/agenda?de="+diaRelogio(0)+"&ate="+diaRelogio(3), nil).JSON(&v)
	for _, cam := range v.Camadas {
		if cam.Chave == "google" {
			t.Fatalf("a camada do Google apareceu para quem não a usa: %+v", v.Camadas)
		}
	}
	conectarGoogle(t, h, c)

	ini := relogioDia().AddDate(0, 0, 1).Truncate(time.Hour)
	f.DefinirOcupado(google.Faixa{Inicio: ini, Fim: ini.Add(90 * time.Minute)}, google.Faixa{Inicio: ini.Add(60 * time.Minute), Fim: ini.Add(3 * time.Hour)})
	if s := sincronizarGoogle(t, c); s.Ocupados != 1 || s.Status.Ocupados != 1 { // as duas faixas se encostam: viram uma
		t.Fatalf("ocupado: %+v", s)
	}
	c.do("GET", "/v1/agenda?de="+diaRelogio(0)+"&ate="+diaRelogio(3), nil).JSON(&v)
	achou := 0
	for _, it := range v.Itens {
		if it.Camada != "google" {
			continue
		}
		achou++
		if !it.Ocupado || it.Titulo != "Ocupado" || !it.SomenteLeitura || it.Link != "" {
			t.Fatalf("o bloco do Google deveria vir só como «Ocupado»: %+v", it)
		}
	}
	if achou != 1 || v.estado("google") != "ok" {
		t.Fatalf("esperava 1 bloco no Google: %d, estado %s", achou, v.estado("google"))
	}
	// o que o Nitrous guarda do Google é só o horário: a tabela nem tem coluna de título, descrição ou convidados
	var colunas int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.columns WHERE table_name = 'google_agenda_eventos'
		AND column_name ~ '(titulo|descricao|summary|description|attendee|convidad|local|organizer)'`).Scan(&colunas); err != nil || colunas != 0 {
		t.Fatalf("o mapa de eventos guarda detalhes do Google: %d colunas (%v)", colunas, err)
	}
	// a pessoa desliga «trazer ocupado»: os blocos somem da agenda
	r := c.do("PUT", "/v1/google/preferencias", map[string]any{"enviar_agenda": true, "trazer_ocupado": false})
	expect(t, r, 200)
	c.do("GET", "/v1/agenda?de="+diaRelogio(0)+"&ate="+diaRelogio(3), nil).JSON(&v)
	for _, it := range v.Itens {
		if it.Camada == "google" {
			t.Fatalf("o bloco do Google deveria sumir: %+v", it)
		}
	}
}

func TestGoogleAgendaTokenRevogadoPedeReconexao(t *testing.T) {
	h, f := setupGoogle(t)
	c, _ := h.empresa("Google Agenda Revogado")
	conectarGoogle(t, h, c)
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Qualquer", "inicio": horaAg(1, 9, 0)}), 201)
	sincronizarGoogle(t, c)

	f.Base.Revogar() // a pessoa tirou a permissão na conta Google
	r := c.do("POST", "/v1/google/sincronizar", nil)
	expect(t, r, 409)
	if s := statusDoGoogle(t, c); s.Estado != "reconectar" || s.UltimoErro == "" || strings.Contains(strings.ToLower(s.UltimoErro), "refresh") {
		t.Fatalf("o token revogado deveria pedir reconexão, sem vazar token: %+v", s)
	}
	if card := cartaoInteg(t, c, "google_agenda"); card["estado"] != "erro" {
		t.Fatalf("o cartão da Central deveria mostrar o erro: %v", card)
	}
	// sem retentar às cegas: o próximo «sincronizar» também recusa com a mesma orientação
	expect(t, c.do("POST", "/v1/google/sincronizar", nil), 409)
}

func TestGoogleAgendaFalhaTemporariaTentaDeNovoSemDuplicar(t *testing.T) {
	h, f := setupGoogle(t)
	c, _ := h.empresa("Google Agenda Falha")
	conectarGoogle(t, h, c)
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Uma só", "inicio": horaAg(1, 9, 0)}), 201)
	f.Falhar("evento.criar", 429) // limite de uso do Google
	expect(t, c.do("POST", "/v1/google/sincronizar", nil), 409)
	if s := statusDoGoogle(t, c); s.Estado != "ativo" || s.UltimoErro == "" {
		t.Fatalf("falha temporária mantém a conta ativa e mostra o motivo: %+v", s)
	}
	if s := sincronizarGoogle(t, c); s.Criados != 1 || s.Status.UltimoErro != "" {
		t.Fatalf("a nova tentativa deveria concluir: %+v", s)
	}
	if evs := f.Eventos(calendarioDoFalso(t, f)); len(evs) != 1 {
		t.Fatalf("evento duplicado depois da falha: %+v", evs)
	}
	// o Google recusa o acesso uma vez (401) no meio da sincronização: o Nitrous renova e segue
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Outra", "inicio": horaAg(1, 10, 0)}), 201)
	f.Falhar("evento.criar", 401)
	if s := sincronizarGoogle(t, c); s.Criados != 1 {
		t.Fatalf("acesso recusado uma vez deveria renovar e seguir: %+v", s)
	}
}

func TestGoogleAgendaRotinaEDesligar(t *testing.T) {
	h, f := setupGoogle(t)
	c, _ := h.empresa("Google Agenda Rotina")
	conectarGoogle(t, h, c)
	expect(t, c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "lembrete", "titulo": "Pela rotina", "inicio": horaAg(1, 8, 0)}), 201)
	// a rotina de fundo (papel nitrous_sys só descobre as empresas) leva a pessoa na hora dela
	if err := h.app.Google.Rodar(context.Background(), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if s := statusDoGoogle(t, c); s.Eventos != 1 {
		t.Fatalf("a rotina deveria ter sincronizado: %+v", s)
	}
	cal := calendarioDoFalso(t, f)
	// desligar apaga o calendário «Nitrous», o vínculo e a conexão
	expect(t, c.do("DELETE", "/v1/google", nil), 204)
	if len(f.Calendarios()) != 0 || len(f.Eventos(cal)) != 0 {
		t.Fatalf("o calendário deveria ter sido apagado no Google: %v", f.Calendarios())
	}
	if s := statusDoGoogle(t, c); s.Conectado {
		t.Fatalf("depois de desligar: %+v", s)
	}
	expect(t, c.do("DELETE", "/v1/google", nil), 204) // idempotente
	if card := cartaoInteg(t, c, "google_agenda"); card["estado"] == "conectada" {
		t.Fatalf("a conexão deveria ter sido desconectada: %v", card)
	}
}

func TestGooglePlanilhaDoRelatorioAgendado(t *testing.T) {
	h, f := setupGoogle(t)
	c, _ := h.empresa("Google Planilha")
	dono := pessoaAgend(t, c, emailDe(t, h, c))
	var ag agendRes
	r := c.do("POST", "/v1/relatorios-agendados", entradaAgend("Clientes na planilha", map[string]any{"destinatarios": []string{dono}}))
	expect(t, r, 201)
	r.JSON(&ag)
	// sem conta Google ligada, não dá para ligar a planilha
	expect(t, c.do("PUT", "/v1/relatorios-agendados/"+ag.ID+"/planilha-google", map[string]any{"ativo": true}), 409)
	conectarGoogle(t, h, c)
	r = c.do("PUT", "/v1/relatorios-agendados/"+ag.ID+"/planilha-google", map[string]any{"ativo": true})
	expect(t, r, 200)
	if r.M()["ativo"] != true || r.M()["pode_usar"] != true {
		t.Fatalf("planilha ligada: %s", r.Body)
	}
	// «Enviar agora»: o e-mail sai e a planilha é criada na conta de quem agendou, com o cabeçalho do relatório
	expect(t, c.do("POST", "/v1/relatorios-agendados/"+ag.ID+"/enviar-agora", nil), 200)
	ids := f.Planilhas()
	if len(ids) != 1 {
		t.Fatalf("esperava 1 planilha, veio %v", ids)
	}
	p := f.Planilha(ids[0])
	if !strings.HasPrefix(p.Titulo, "Nitrous · Clientes na planilha") || len(p.Valores) == 0 || len(p.Valores[0]) == 0 {
		t.Fatalf("planilha: %+v", p)
	}
	// a segunda entrega atualiza a MESMA planilha (não cria outra) e troca o conteúdo
	expect(t, c.do("POST", "/v1/relatorios-agendados/"+ag.ID+"/enviar-agora", nil), 200)
	if ids2 := f.Planilhas(); len(ids2) != 1 || f.Contagem("planilha.criar") != 1 || f.Contagem("planilha.limpar") != 2 {
		t.Fatalf("planilhas: %v, criações %d, limpezas %d", ids2, f.Contagem("planilha.criar"), f.Contagem("planilha.limpar"))
	}
	// a pessoa apagou a planilha no Google: a próxima entrega cria outra
	f.ApagarPlanilhaNoGoogle(ids[0])
	expect(t, c.do("POST", "/v1/relatorios-agendados/"+ag.ID+"/enviar-agora", nil), 200)
	if ids3 := f.Planilhas(); len(ids3) != 1 || ids3[0] == ids[0] {
		t.Fatalf("planilha apagada deveria ser recriada: %v", ids3)
	}
	// desligar não apaga nada no Google; o histórico do envio segue «ok»
	expect(t, c.do("PUT", "/v1/relatorios-agendados/"+ag.ID+"/planilha-google", map[string]any{"ativo": false}), 200)
	if ex := execucoesAgend(t, c, ag.ID); len(ex) == 0 || ex[0]["status"] != "ok" {
		t.Fatalf("histórico: %v", ex)
	}
}

// Isolamento (CON-08): uma empresa não vê o vínculo, os eventos nem as planilhas da outra, e a FK composta barra o cruzamento.
func TestIsolamentoGoogle(t *testing.T) {
	h, _ := setupGoogle(t)
	a, _ := h.empresa("Google Iso A")
	b, _ := h.empresa("Google Iso B")
	conectarGoogle(t, h, a)
	expect(t, a.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "tarefa", "titulo": "Da A", "inicio": horaAg(1, 9, 0)}), 201)
	sincronizarGoogle(t, a)
	if s := statusDoGoogle(t, b); s.Conectado || s.Eventos != 0 {
		t.Fatalf("a B enxergou a ligação da A: %+v", s)
	}
	expect(t, b.do("POST", "/v1/google/sincronizar", nil), 409)
	ctx := context.Background()
	var tenantA, tenantB, userB, vinculoA string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Google Iso A'`).Scan(&tenantA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Google Iso B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM users WHERE tenant_id = $1`, tenantB).Scan(&userB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM google_vinculos WHERE tenant_id = $1`, tenantA).Scan(&vinculoA)
	if vinculoA == "" {
		t.Fatal("a A deveria ter um vínculo")
	}
	// FK composta: nenhum vínculo da B aponta para pessoa ou conexão da A, e nenhum evento da B para o vínculo da A
	var conexaoA string
	h.db.Sys.QueryRow(ctx, `SELECT conexao_id::text FROM google_vinculos WHERE id = $1`, vinculoA).Scan(&conexaoA)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO google_vinculos (tenant_id, user_id, conexao_id) VALUES ($1, $2, $3)`, tenantB, userB, conexaoA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta da conexão deveria barrar: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO google_agenda_eventos (tenant_id, vinculo_id, sentido, inicio, fim) VALUES ($1, $2, 'ocupado', now(), now())`, tenantB, vinculoA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do vínculo deveria barrar: %v", err)
	}
	for _, tabela := range []string{"google_vinculos", "google_agenda_eventos", "google_planilhas"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestGoogleSemCredenciaisFicaDesligado(t *testing.T) {
	h := setup(t) // sem client id/secret do Google
	c, _ := h.empresa("Google Sem Chave")
	card := cartaoInteg(t, c, "google_agenda")
	if card["aguardando_credenciais"] != true || card["conector_pronto"] != true {
		t.Fatalf("sem chave o cartão deveria dizer «aguardando credenciais»: %v", card)
	}
	if s := statusDoGoogle(t, c); s.Disponivel || s.Conectado {
		t.Fatalf("sem chave nada está disponível: %+v", s)
	}
	expect(t, c.do("POST", "/v1/integracoes/provedores/google_agenda/conexoes/iniciar", map[string]any{}), 409)
}

// A conexão com o Google é de uma pessoa: na mesma empresa, outra pessoa não a usa, não a desconecta, não liga a mesma conta e quem só
// consulta a Central não vê o e-mail Google dos colegas.
func TestGoogleConexaoEhDaPessoa(t *testing.T) {
	h, _ := setupGoogle(t)
	x := novoCenarioLojas(t, h, "Google Pessoal")
	agenda := []string{"agenda.ver", "agenda.editar"}
	ana := usuarioComLojas(t, h, x.admin, "Ana Google", agenda, []string{x.lojaA})
	beto := usuarioComLojas(t, h, x.admin, "Beto Google", agenda, []string{x.lojaA})
	leitor := usuarioComLojas(t, h, x.admin, "Leitor Integ", []string{"integracoes.ver", "agenda.ver"}, []string{x.lojaA})

	conectarGoogle(t, h, ana)
	r := ana.do("GET", "/v1/google", nil)
	expect(t, r, 200)
	conexao, _ := r.M()["conexao_id"].(string)
	if conexao == "" || !statusDoGoogle(t, ana).Conectado {
		t.Fatalf("a Ana deveria estar conectada: %s", r.Body)
	}

	// o Beto não tem ligação, não sincroniza a da Ana e não a desconecta pela Central
	if s := statusDoGoogle(t, beto); s.Conectado || s.Eventos != 0 {
		t.Fatalf("o Beto enxergou a ligação da Ana: %+v", s)
	}
	expect(t, beto.do("POST", "/v1/google/sincronizar", nil), 409)
	expect(t, beto.do("POST", "/v1/integracoes/conexoes/"+conexao+"/desconectar", nil), 404)
	expect(t, beto.do("POST", "/v1/integracoes/conexoes/"+conexao+"/testar", nil), 404)

	// a mesma conta Google não liga a segunda pessoa (dividiria tokens e calendário)
	if loc := percorrerOAuth(t, h, beto, "google_agenda", "google-agenda"); !strings.Contains(loc, "conexao=erro") || !strings.Contains(loc, "outra+pessoa") {
		t.Fatalf("a mesma conta Google não deveria ligar duas pessoas: %s", loc)
	}
	if statusDoGoogle(t, beto).Conectado || !statusDoGoogle(t, ana).Conectado {
		t.Fatal("a ligação da Ana deveria seguir intacta e o Beto, sem ligação")
	}

	// quem só consulta a Central não lista as contas Google das pessoas; quem administra integrações lista
	var d struct {
		Conexoes []map[string]any `json:"conexoes_lista"`
	}
	r = leitor.do("GET", "/v1/integracoes/provedores/google_agenda", nil)
	expect(t, r, 200)
	r.JSON(&d)
	if len(d.Conexoes) != 0 || strings.Contains(string(r.Body), "nitrous.test") {
		t.Fatalf("o leitor da Central não deveria ver a conta Google da Ana: %s", r.Body)
	}
	r = x.admin.do("GET", "/v1/integracoes/provedores/google_agenda", nil)
	expect(t, r, 200)
	r.JSON(&d)
	if len(d.Conexoes) != 1 {
		t.Fatalf("quem administra integrações deveria ver a conexão: %s", r.Body)
	}

}
