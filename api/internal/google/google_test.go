package google

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/emailoauth"
)

// Testes sem banco: o conector, o cliente da API e as regras puras da sincronização, contra o Google falso (HTTP de verdade, sem rede).

func novoFalsoServidor(t *testing.T) (*Falso, *httptest.Server) {
	t.Helper()
	f := NovoFalso(emailoauth.NovoFalso("cid", "csec"))
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func cfgOAuth(srv *httptest.Server) emailoauth.Config {
	return emailoauth.Config{ClientID: "cid", ClientSecret: "csec", AuthURL: srv.URL + "/google", TokenURL: srv.URL + "/google", UserinfoURL: srv.URL + "/google"}
}

var semRedirecao = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// autorizar percorre o OAuth do falso e devolve as credenciais.
func autorizar(t *testing.T, srv *httptest.Server) (integracoes.Credenciais, *emailoauth.Conector) {
	t.Helper()
	c := NovoConector(cfgOAuth(srv))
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

func TestEscoposSaoMinimos(t *testing.T) {
	permitidos := map[string]bool{EscopoCalendario: true, EscopoLivreOcup: true, EscopoPlanilhas: true, "openid": true, "email": true}
	for _, e := range NovoConector(emailoauth.Config{}).Escopos() {
		if !permitidos[e] {
			t.Errorf("escopo fora da lista mínima: %s (nada de ler agenda, e-mail, arquivos ou contatos)", e)
		}
	}
	for _, proibido := range []string{"calendar", "calendar.readonly", "calendar.events", "spreadsheets", "drive", "gmail"} {
		for _, e := range escopos {
			if strings.HasSuffix(e, "/auth/"+proibido) {
				t.Errorf("escopo largo demais: %s", e)
			}
		}
	}
}

func TestConectorExigeTodasAsPermissoes(t *testing.T) {
	_, srv := novoFalsoServidor(t)
	cred, c := autorizar(t, srv)
	if cred["access_token"] == "" || cred["refresh_token"] == "" {
		t.Fatalf("credenciais: %v", cred)
	}
	te, err := c.Testar(context.Background(), cred, "producao")
	if err != nil || te.ExtContaID != "loja@nitrous.test" || len(te.Escopos) != 3 {
		t.Fatalf("testar: %+v %v", te, err)
	}
	// a pessoa desmarcou a permissão do calendário na tela do Google
	f2, srv2 := novoFalsoServidor(t)
	f2.Base.Escopo = "openid email " + EscopoLivreOcup + " " + EscopoPlanilhas
	c2 := NovoConector(cfgOAuth(srv2))
	res, _ := semRedirecao.Get(c2.URLAutorizacao("estado", "https://app.nitrous.test/retorno", "producao"))
	res.Body.Close()
	loc, _ := url.Parse(res.Header.Get("Location"))
	if _, _, err := c2.TrocarCodigo(context.Background(), loc.Query().Get("code"), "https://app.nitrous.test/retorno", "producao"); err == nil || !strings.Contains(err.Error(), "permissões") {
		t.Fatalf("faltando uma permissão, a conexão deveria ser recusada: %v", err)
	}
}

func TestClienteCalendarioEventosSemDuplicar(t *testing.T) {
	f, srv := novoFalsoServidor(t)
	cred, _ := autorizar(t, srv)
	a, ctx := cred["access_token"], context.Background()
	cli := NovoCliente(Config{URLTeste: srv.URL + "/google"})

	cal, err := cli.CriarCalendario(ctx, a, "Nitrous")
	if err != nil || cal == "" {
		t.Fatalf("criar calendário: %q %v", cal, err)
	}
	if ok, err := cli.ExisteCalendario(ctx, a, cal); !ok || err != nil {
		t.Fatalf("existe: %v %v", ok, err)
	}
	ev := Evento{ID: "abc123", Titulo: "Reunião", Descricao: "d", Local: "l", Inicio: time.Date(2026, 12, 3, 13, 0, 0, 0, time.UTC), Fim: time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)}
	if _, err := cli.InserirEvento(ctx, a, cal, ev); err != nil {
		t.Fatal(err)
	}
	// o mesmo id de novo: o Google diz «já existe» e o Nitrous troca o conteúdo, sem criar outro
	_, err = cli.InserirEvento(ctx, a, cal, ev)
	var e *ErroAPI
	if !errors.As(err, &e) || !e.JaExiste() {
		t.Fatalf("esperava 409: %v", err)
	}
	ev.Titulo = "Reunião remarcada"
	if err := cli.AtualizarEvento(ctx, a, cal, ev.ID, ev); err != nil {
		t.Fatal(err)
	}
	if evs := f.Eventos(cal); len(evs) != 1 || evs[0].Titulo != "Reunião remarcada" {
		t.Fatalf("eventos: %+v", evs)
	}
	// dia todo: o fim é o dia seguinte (exclusivo)
	dt := Evento{ID: "dia1", Titulo: "Feriado", DiaTodo: true, Dia: "2026-12-25"}
	if _, err := cli.InserirEvento(ctx, a, cal, dt); err != nil {
		t.Fatal(err)
	}
	for _, x := range f.Eventos(cal) {
		if x.ID == "dia1" && (!x.DiaTodo || x.Inicio != "2026-12-25" || x.Fim != "2026-12-26") {
			t.Fatalf("dia todo: %+v", x)
		}
	}
	// apagar o que já não existe conta como apagado
	if err := cli.ApagarEvento(ctx, a, cal, ev.ID); err != nil {
		t.Fatal(err)
	}
	if err := cli.ApagarEvento(ctx, a, cal, ev.ID); err != nil {
		t.Fatalf("apagar de novo deveria ser idempotente: %v", err)
	}
	// calendário apagado no Google
	f.ApagarNoGoogle(cal, "")
	if ok, err := cli.ExisteCalendario(ctx, a, cal); ok || err != nil {
		t.Fatalf("calendário apagado: %v %v", ok, err)
	}
}

func TestClienteErrosDoGoogle(t *testing.T) {
	f, srv := novoFalsoServidor(t)
	cred, _ := autorizar(t, srv)
	cli := NovoCliente(Config{URLTeste: srv.URL + "/google"})
	ctx := context.Background()
	var e *ErroAPI
	if _, err := cli.CriarCalendario(ctx, "acesso-invalido", "Nitrous"); !errors.As(err, &e) || !e.NaoAutorizado() {
		t.Fatalf("token inválido deveria dar 401: %v", err)
	}
	f.Falhar("calendario.criar", 429, 503)
	for _, quer := range []int{429, 503} {
		if _, err := cli.CriarCalendario(ctx, cred["access_token"], "Nitrous"); !errors.As(err, &e) || e.Status != quer || !e.Temporario() {
			t.Fatalf("falha %d deveria ser temporária: %v", quer, err)
		}
	}
	if strings.Contains(e.Error(), cred["access_token"]) {
		t.Fatal("o erro não pode carregar o token")
	}
}

// O limite de uso do Google Agenda vem como 403 (rateLimitExceeded), não só 429: é temporário, não uma falha que se repete a cada 5 minutos.
func TestLimiteDeUsoDoGoogleEhTemporario(t *testing.T) {
	for razao, quer := range map[string]bool{"rateLimitExceeded": true, "userRateLimitExceeded": true, "quotaExceeded": true, "forbidden": false, "insufficientPermissions": false, "": false} {
		if got := (&ErroAPI{Status: http.StatusForbidden, Razao: razao}).Temporario(); got != quer {
			t.Errorf("403 %q: temporário = %v, esperava %v", razao, got, quer)
		}
	}
	if (&ErroAPI{Status: http.StatusUnauthorized}).Temporario() || (&ErroAPI{Status: http.StatusBadRequest}).Temporario() {
		t.Error("401 e 400 não são temporários")
	}
}

func TestClienteOcupadoDevolveSoIntervalos(t *testing.T) {
	f, srv := novoFalsoServidor(t)
	cred, _ := autorizar(t, srv)
	cli := NovoCliente(Config{URLTeste: srv.URL + "/google"})
	ini := time.Date(2026, 12, 3, 13, 0, 0, 0, time.UTC)
	f.DefinirOcupado(Faixa{ini, ini.Add(time.Hour)})
	fs, err := cli.Ocupado(context.Background(), cred["access_token"], ini.Add(-24*time.Hour), ini.Add(24*time.Hour))
	if err != nil || len(fs) != 1 || !fs[0].Inicio.Equal(ini) || !fs[0].Fim.Equal(ini.Add(time.Hour)) {
		t.Fatalf("ocupado: %+v %v", fs, err)
	}
	if f.Contagem("livre_ocupado") != 1 {
		t.Fatal("deveria ter usado só a consulta de livre/ocupado")
	}
}

func TestClientePlanilhaGravaTextoEEmLotes(t *testing.T) {
	f, srv := novoFalsoServidor(t)
	cred, _ := autorizar(t, srv)
	a, ctx := cred["access_token"], context.Background()
	cli := NovoCliente(Config{URLTeste: srv.URL + "/google"})
	id, endereco, err := cli.CriarPlanilha(ctx, a, "Nitrous · Vendas")
	if err != nil || id == "" || !strings.Contains(endereco, id) {
		t.Fatalf("criar: %q %q %v", id, endereco, err)
	}
	linhas := [][]string{{"Cliente", "Total"}}
	for i := 0; i < 3200; i++ {
		linhas = append(linhas, []string{"=HYPERLINK(\"http://x\")", strconv.Itoa(i)})
	}
	if err := cli.EscreverPlanilha(ctx, a, id, linhas); err != nil {
		t.Fatal(err)
	}
	p := f.Planilha(id)
	if len(p.Valores) != len(linhas) || p.Valores[1][0] != "=HYPERLINK(\"http://x\")" || f.Contagem("planilha.escrever") != 3 {
		t.Fatalf("3201 linhas deveriam ir em 3 lotes, como texto: %d linhas, %d chamadas", len(p.Valores), f.Contagem("planilha.escrever"))
	}
	// escrever de novo troca tudo (limpa antes)
	if err := cli.EscreverPlanilha(ctx, a, id, linhas[:2]); err != nil {
		t.Fatal(err)
	}
	if p = f.Planilha(id); len(p.Valores) != 2 {
		t.Fatalf("a planilha deveria ter só as linhas novas: %d", len(p.Valores))
	}
	f.ApagarPlanilhaNoGoogle(id)
	var e *ErroAPI
	if err := cli.EscreverPlanilha(ctx, a, id, linhas[:1]); !errors.As(err, &e) || !e.Sumiu() {
		t.Fatalf("planilha apagada deveria dar «sumiu»: %v", err)
	}
}

func TestParaEventos(t *testing.T) {
	ini := time.Date(2026, 12, 3, 13, 0, 0, 0, time.UTC)
	fim := ini.Add(time.Hour)
	id1, id2, id3 := "0198a5f0-0000-7000-8000-000000000001", "0198a5f0-0000-7000-8000-000000000002", "0198a5f0-0000-7000-8000-000000000003"
	itens := []agenda.AgendaItem{
		{ID: id1, Camada: agenda.CamadaMeus, Tipo: "compromisso", Titulo: "A", Inicio: ini, Fim: &fim},
		{ID: id2, Camada: agenda.CamadaMeus, Tipo: "tarefa", Titulo: "B", Inicio: ini, Concluido: true, Ocorrencia: "2026-12-03"},
		{ID: id3, Camada: agenda.CamadaMeus, Tipo: "lembrete", Titulo: "Dia", DiaTodo: true, Dia: "2026-12-03", Inicio: ini},
		{ID: "vendas:x", Camada: agenda.CamadaVendas, Titulo: "do sistema"},
		{ID: id1, Camada: agenda.CamadaMeus, Titulo: "privado de outra pessoa", Ocupado: true},
		{ID: "nao-e-uuid", Camada: agenda.CamadaMeus, Titulo: "x"},
	}
	ev := paraEventos(itens, "https://app.nitrous.test/")
	if len(ev) != 3 {
		t.Fatalf("só os 3 itens próprios válidos viram evento: %d", len(ev))
	}
	var comum, serie desejado
	for k, d := range ev {
		switch d.ev.Titulo {
		case "A":
			comum = d
			if !k.oc.Equal(epoca) {
				t.Fatalf("item sem repetição usa a chave fixa (o horário pode mudar sem criar outro evento): %v", k.oc)
			}
		case "✓ B":
			serie = d
			if k.oc.Format(time.DateOnly) != "2026-12-03" {
				t.Fatalf("ocorrência da série: %v", k.oc)
			}
		}
	}
	if comum.hash == "" || serie.hash == "" || comum.hash == serie.hash {
		t.Fatal("hashes")
	}
	if !strings.Contains(comum.ev.Descricao, "https://app.nitrous.test/agenda") {
		t.Fatalf("descrição: %q", comum.ev.Descricao)
	}
	// o mesmo conteúdo dá o mesmo hash; mudar o título muda
	itens[0].Titulo = "A2"
	for _, d := range paraEventos(itens, "https://app.nitrous.test/") {
		if d.ev.Titulo == "A2" && d.hash == comum.hash {
			t.Fatal("mudou o título e o hash ficou igual")
		}
	}
}

func TestJuntarFaixas(t *testing.T) {
	t0 := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	fs := juntar([]Faixa{{t0.Add(3 * time.Hour), t0.Add(4 * time.Hour)}, {t0, t0.Add(time.Hour)}, {t0.Add(time.Hour), t0.Add(2 * time.Hour)}, {t0.Add(30 * time.Minute), t0.Add(90 * time.Minute)}})
	if len(fs) != 2 || !fs[0].Fim.Equal(t0.Add(2*time.Hour)) || !fs[1].Inicio.Equal(t0.Add(3*time.Hour)) {
		t.Fatalf("faixas: %+v", fs)
	}
}

func TestMensagemDoErroSemSegredo(t *testing.T) {
	m := mensagemDe(errors.New("falhou para pessoa@empresa.com.br: " + strings.Repeat("x", 500)))
	if strings.Contains(m, "pessoa@empresa.com.br") || len([]rune(m)) > 300 {
		t.Fatalf("mensagem: %q", m)
	}
	if mensagemDe(integracoes.ErrReconectar) == "" {
		t.Fatal("reconectar precisa de mensagem")
	}
}
