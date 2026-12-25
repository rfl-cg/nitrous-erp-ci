package google

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/emailoauth"
)

// CRM-G14: testes sem banco do Outlook (Microsoft Graph): o conector, o cliente e o calendário falso (HTTP de verdade, sem rede).

func cfgOAuthMS(srv *httptest.Server) emailoauth.Config {
	return emailoauth.Config{ClientID: "cid", ClientSecret: "csec", AuthURL: srv.URL + "/ms", TokenURL: srv.URL + "/ms", UserinfoURL: srv.URL + "/ms"}
}

func autorizarMS(t *testing.T, srv *httptest.Server) (integracoes.Credenciais, *emailoauth.Conector) {
	t.Helper()
	c := NovoConectorMicrosoft(cfgOAuthMS(srv))
	res, err := semRedirecao.Get(c.URLAutorizacao("estado", "https://app.nitrous.test/retorno", "producao"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	loc, err := url.Parse(res.Header.Get("Location"))
	if err != nil || loc.Query().Get("code") == "" {
		t.Fatalf("o falso deveria devolver um código: %v %v", loc, err)
	}
	cred, _, err := c.TrocarCodigo(context.Background(), loc.Query().Get("code"), "https://app.nitrous.test/retorno", "producao")
	if err != nil {
		t.Fatal(err)
	}
	return cred, c
}

func TestEscoposMicrosoftSaoMinimos(t *testing.T) {
	permitidos := map[string]bool{EscopoGraphCalendario: true, "offline_access": true, "openid": true, "email": true}
	esc := NovoConectorMicrosoft(emailoauth.Config{}).Escopos()
	if len(esc) != len(permitidos) {
		t.Fatalf("escopos: %v", esc)
	}
	for _, e := range esc {
		if !permitidos[e] {
			t.Errorf("escopo fora da lista mínima: %s (nada de e-mail, arquivos ou contatos)", e)
		}
	}
	for _, e := range esc {
		for _, proibido := range []string{"Mail", "Files", "Contacts", "Calendars.ReadWrite.Shared", "User.Read", "Directory"} {
			if strings.Contains(e, proibido) {
				t.Errorf("escopo largo demais: %s", e)
			}
		}
	}
	// o cartão e o redirecionamento são próprios do calendário; o aplicativo do Azure é o mesmo do e-mail
	c := NovoConectorMicrosoft(emailoauth.Config{ClientID: "a", ClientSecret: "b"})
	if c.ID() != ProvedorMicrosoft || c.RotaRetorno() != "outlook-agenda" || !c.OAuthDisponivel() {
		t.Fatalf("conector: %s %s", c.ID(), c.RotaRetorno())
	}
	if NovoConectorMicrosoft(emailoauth.Config{}).OAuthDisponivel() {
		t.Fatal("sem client id e secret o Outlook fica desligado («aguardando credenciais»)")
	}
	if got := c.URLAutorizacao("e", "https://x/retorno", "producao"); !strings.HasPrefix(got, "https://login.microsoftonline.com/common/oauth2/v2.0/authorize?") || !strings.Contains(got, "Calendars.ReadWrite") || strings.Contains(got, "access_type") {
		t.Fatalf("autorização da Microsoft: %s", got)
	}
}

func TestConectorMicrosoftExigeCalendario(t *testing.T) {
	_, srv := novoFalsoServidor(t)
	cred, c := autorizarMS(t, srv)
	if cred["access_token"] == "" || cred["refresh_token"] == "" {
		t.Fatalf("credenciais: %v", cred)
	}
	te, err := c.Testar(context.Background(), cred, "producao")
	if err != nil || te.ExtContaID != "loja@nitrous.test" || len(te.Escopos) != 1 || te.Escopos[0] != EscopoGraphCalendario {
		t.Fatalf("testar: %+v %v", te, err)
	}
	// a pessoa desmarcou a permissão do calendário na tela da Microsoft
	f2, srv2 := novoFalsoServidor(t)
	f2.Base.Escopo = "openid email https://graph.microsoft.com/User.Read"
	c2 := NovoConectorMicrosoft(cfgOAuthMS(srv2))
	res, _ := semRedirecao.Get(c2.URLAutorizacao("estado", "https://app.nitrous.test/retorno", "producao"))
	res.Body.Close()
	loc, _ := url.Parse(res.Header.Get("Location"))
	if _, _, err := c2.TrocarCodigo(context.Background(), loc.Query().Get("code"), "https://app.nitrous.test/retorno", "producao"); err == nil || !strings.Contains(err.Error(), "calendário do Outlook") {
		t.Fatalf("sem a permissão do calendário a conexão deveria ser recusada: %v", err)
	}
}

func TestClienteGraphCalendarioEventosSemDuplicar(t *testing.T) {
	f, srv := novoFalsoServidor(t)
	cred, _ := autorizarMS(t, srv)
	a, ctx := cred["access_token"], context.Background()
	cli := NovoClienteGraph(Config{URLTeste: srv.URL + "/ms"})

	cal, err := cli.CriarCalendario(ctx, a, "Nitrous")
	if err != nil || cal == "" {
		t.Fatalf("criar calendário: %q %v", cal, err)
	}
	if ok, err := cli.ExisteCalendario(ctx, a, cal); !ok || err != nil {
		t.Fatalf("existe: %v %v", ok, err)
	}
	ev := Evento{ID: "0123456789abcdef0123456789abcdef", Titulo: "Reunião", Descricao: "d", Local: "l", Inicio: time.Date(2026, 12, 3, 13, 0, 0, 0, time.UTC), Fim: time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)}
	id1, err := cli.InserirEvento(ctx, a, cal, ev)
	if err != nil || id1 == "" || id1 == ev.ID {
		t.Fatalf("o id do evento é do servidor, não a chave do Nitrous: %q %v", id1, err)
	}
	// a chave do Nitrous vai como transactionId: criar de novo (a queda entre a chamada e a gravação) devolve o MESMO evento
	id2, err := cli.InserirEvento(ctx, a, cal, ev)
	if err != nil || id2 != id1 || len(f.Eventos(cal)) != 1 {
		t.Fatalf("criação repetida duplicou: %q %q %v (%d eventos)", id1, id2, err, len(f.Eventos(cal)))
	}
	if evs := f.Eventos(cal); evs[0].Transacao != "01234567-89ab-cdef-0123-456789abcdef" || evs[0].Inicio != "2026-12-03T13:00:00Z" {
		t.Fatalf("transactionId e horário: %+v", evs[0])
	}
	ev.Titulo = "Reunião remarcada"
	if err := cli.AtualizarEvento(ctx, a, cal, id1, ev); err != nil {
		t.Fatal(err)
	}
	if evs := f.Eventos(cal); len(evs) != 1 || evs[0].Titulo != "Reunião remarcada" || evs[0].ID != id1 || evs[0].Transacao == "" {
		t.Fatalf("eventos: %+v", evs)
	}
	// dia inteiro: o fim é o dia seguinte (exclusivo)
	if _, err := cli.InserirEvento(ctx, a, cal, Evento{ID: "dia1", Titulo: "Feriado", DiaTodo: true, Dia: "2026-12-25"}); err != nil {
		t.Fatal(err)
	}
	var achou bool
	for _, x := range f.Eventos(cal) {
		if x.Titulo == "Feriado" {
			achou = true
			if !x.DiaTodo || x.Inicio != "2026-12-25" || x.Fim != "2026-12-26" {
				t.Fatalf("dia inteiro: %+v", x)
			}
		}
	}
	if !achou {
		t.Fatal("faltou o evento de dia inteiro")
	}
	// atualizar o que a pessoa apagou no Outlook: «sumiu»; apagar o que já não existe conta como apagado
	f.ApagarNoGoogle(cal, id1)
	var e *ErroAPI
	if err := cli.AtualizarEvento(ctx, a, cal, id1, ev); !errors.As(err, &e) || !e.Sumiu() {
		t.Fatalf("evento apagado no Outlook deveria dar «sumiu»: %v", err)
	}
	if err := cli.ApagarEvento(ctx, a, cal, id1); err != nil {
		t.Fatalf("apagar de novo deveria ser idempotente: %v", err)
	}
	// calendário apagado no Outlook
	f.ApagarNoGoogle(cal, "")
	if ok, err := cli.ExisteCalendario(ctx, a, cal); ok || err != nil {
		t.Fatalf("calendário apagado: %v %v", ok, err)
	}
	if err := cli.ApagarCalendario(ctx, a, cal); err != nil {
		t.Fatalf("apagar calendário que já não existe: %v", err)
	}
}

func TestClienteGraphErros(t *testing.T) {
	f, srv := novoFalsoServidor(t)
	cred, _ := autorizarMS(t, srv)
	cli := NovoClienteGraph(Config{URLTeste: srv.URL + "/ms"})
	ctx := context.Background()
	var e *ErroAPI
	if _, err := cli.CriarCalendario(ctx, "acesso-invalido", "Nitrous"); !errors.As(err, &e) || !e.NaoAutorizado() {
		t.Fatalf("token inválido deveria dar 401: %v", err)
	}
	f.Falhar("ms.calendario.criar", 429, 503)
	for _, quer := range []int{429, 503} {
		if _, err := cli.CriarCalendario(ctx, cred["access_token"], "Nitrous"); !errors.As(err, &e) || e.Status != quer || !e.Temporario() {
			t.Fatalf("falha %d deveria ser temporária: %v", quer, err)
		}
	}
	if strings.Contains(e.Error(), cred["access_token"]) || !strings.HasPrefix(e.Error(), "o Outlook respondeu") {
		t.Fatalf("o erro não pode carregar o token e deve dizer Outlook: %q", e.Error())
	}
}

func TestClienteGraphOcupadoSoHorarioSemDetalhes(t *testing.T) {
	f, srv := novoFalsoServidor(t)
	cred, _ := autorizarMS(t, srv)
	cli := NovoClienteGraph(Config{URLTeste: srv.URL + "/ms"})
	ini := time.Date(2026, 12, 3, 13, 0, 0, 0, time.UTC)
	f.DefinirOcupadoGraph(
		OcupadoGraph{Faixa: Faixa{ini, ini.Add(time.Hour)}, Assunto: "Consulta médica da Maria"},
		OcupadoGraph{Faixa: Faixa{ini.Add(2 * time.Hour), ini.Add(3 * time.Hour)}, ShowAs: "free", Assunto: "Lembrete"},
		OcupadoGraph{Faixa: Faixa{ini.Add(3 * time.Hour), ini.Add(4 * time.Hour)}, ShowAs: "workingElsewhere"},
		OcupadoGraph{Faixa: Faixa{ini.Add(4 * time.Hour), ini.Add(5 * time.Hour)}, ShowAs: "oof"},
		OcupadoGraph{Faixa: Faixa{ini.Add(5 * time.Hour), ini.Add(6 * time.Hour)}, ShowAs: "tentative"},
		OcupadoGraph{Faixa: Faixa{ini.Add(6 * time.Hour), ini.Add(7 * time.Hour)}, Cancelado: true},
	)
	fs, err := cli.Ocupado(context.Background(), cred["access_token"], ini.Add(-24*time.Hour), ini.Add(24*time.Hour))
	if err != nil || len(fs) != 3 || !fs[0].Inicio.Equal(ini) || !fs[0].Fim.Equal(ini.Add(time.Hour)) || !fs[1].Inicio.Equal(ini.Add(4*time.Hour)) || !fs[2].Inicio.Equal(ini.Add(5*time.Hour)) {
		t.Fatalf("ocupado (busy, oof e tentative; sem free, workingElsewhere e cancelado): %+v %v", fs, err)
	}
	if sel := f.SelectGraph(); sel != selectOcupado || strings.Contains(sel, "subject") || strings.Contains(sel, "body") || strings.Contains(sel, "attendees") || strings.Contains(sel, "location") {
		t.Fatalf("só horário e livre/ocupado podem ser pedidos ao Outlook: %q", sel)
	}
}

func TestClienteGraphOcupadoPagina(t *testing.T) {
	f, srv := novoFalsoServidor(t)
	cred, _ := autorizarMS(t, srv)
	cli := NovoClienteGraph(Config{URLTeste: srv.URL + "/ms"})
	ini := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	var itens []OcupadoGraph
	for i := 0; i < 600; i++ { // mais de duas páginas de 250
		itens = append(itens, OcupadoGraph{Faixa: Faixa{ini.Add(time.Duration(i) * time.Hour), ini.Add(time.Duration(i)*time.Hour + 30*time.Minute)}})
	}
	f.DefinirOcupadoGraph(itens...)
	fs, err := cli.Ocupado(context.Background(), cred["access_token"], ini, ini.Add(1000*time.Hour))
	if err != nil || len(fs) != 600 {
		t.Fatalf("paginação: %d faixas, %v", len(fs), err)
	}
	if f.Contagem("ms.livre_ocupado") != 3 {
		t.Fatalf("esperava 3 páginas, veio %d", f.Contagem("ms.livre_ocupado"))
	}
}

// O link de continuação do Graph nunca leva o acesso a outro servidor.
func TestClienteGraphOcupadoRecusaContinuacaoDeOutroServidor(t *testing.T) {
	var visitado bool
	mal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { visitado = true }))
	defer mal.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"value":[],"@odata.nextLink":"` + mal.URL + `/v1.0/me/calendar/calendarView?x=1"}`))
	}))
	defer srv.Close()
	cli := NovoClienteGraph(Config{URLTeste: srv.URL + "/ms"})
	if _, err := cli.Ocupado(context.Background(), "acesso", time.Now(), time.Now().Add(time.Hour)); err == nil || visitado {
		t.Fatalf("a continuação de outro servidor deveria ser recusada (visitado=%v): %v", visitado, err)
	}
}

func TestHoraGraph(t *testing.T) {
	for _, s := range []string{"2026-12-03T13:00:00.0000000", "2026-12-03T13:00:00", "2026-12-03T13:00:00Z"} {
		if got, ok := horaGraph(s); !ok || !got.Equal(time.Date(2026, 12, 3, 13, 0, 0, 0, time.UTC)) {
			t.Errorf("horaGraph(%q) = %v %v", s, got, ok)
		}
	}
	if _, ok := horaGraph("ontem"); ok {
		t.Error("hora inválida deveria ser recusada")
	}
}

func TestProvedorDaConexao(t *testing.T) {
	if provedorDaConexao(ProvedorMicrosoft) != ProvMicrosoft || provedorDaConexao(Provedor) != ProvGoogle {
		t.Fatal("cada cartão da Central tem o seu provedor")
	}
	if nomeProvedor(ProvMicrosoft) != "Outlook" || nomeProvedor(ProvGoogle) != "Google" {
		t.Fatal("nomes dos provedores")
	}
	if m := mensagemDoProvedor(integracoes.ErrReconectar, ProvMicrosoft); !strings.Contains(m, "Outlook") {
		t.Fatalf("mensagem de reconexão do Outlook: %q", m)
	}
}
