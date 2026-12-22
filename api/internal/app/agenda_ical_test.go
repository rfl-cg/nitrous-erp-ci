package app_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
)

// AGE-01: feed iCal da Agenda por link secreto. Aqui: o conteúdo (só os itens do dono, janela, escapes, dia inteiro), o ciclo do token
// (gerar mostra uma vez, gerar de novo revoga o anterior, revogar corta na hora), o 404 igual e o limite de consultas por link.

// setupIcal sobe a API com o endereço público configurado, como em produção: o link e o webcal:// são absolutos.
func setupIcal(t *testing.T) *harness {
	return setupCfg(t, func(c *config.Config) { c.PublicURL = "https://api.nitrous.test" })
}

// icalGet baixa o feed pelo endereço devolvido pela API, sem sessão.
func icalGet(h *harness, link, sufixo string) resp {
	h.t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		h.t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", h.srv.URL+strings.TrimSuffix(u.Path, ".ics")+sufixo, nil)
	return h.anon().send(req)
}

func icalLink(t *testing.T, c *client) string {
	t.Helper()
	r := c.do("POST", "/v1/agenda/ical", nil)
	expect(t, r, 201)
	link, _ := r.M()["url"].(string)
	if !strings.Contains(link, "/v1/agenda/ical/") || !strings.HasSuffix(link, ".ics") {
		t.Fatalf("link: %v", r.M())
	}
	if w, _ := r.M()["url_webcal"].(string); !strings.HasPrefix(w, "webcal://") {
		t.Fatalf("url_webcal: %q", w)
	}
	return link
}

func TestAgendaIcalFeed(t *testing.T) {
	h := setupIcal(t)
	c, _ := h.empresa("Agenda Ical")
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	loja := lojas[0]["id"].(string)
	cli := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Mercadinho, Azul; Ltda", "telefone": "11999998888"})
	expect(t, cli, 201)
	novo := func(cl *client, corpo map[string]any) {
		t.Helper()
		expect(t, cl.do("POST", "/v1/agenda/itens", corpo), 201)
	}
	novo(c, map[string]any{"tipo": "compromisso", "titulo": "Reunião, café; ação", "descricao": "Levar a tabela\nnova", "local": "Sala 2, térreo", "inicio": horaAg(1, 14, 0), "fim": horaAg(1, 15, 0)})
	novo(c, map[string]any{"tipo": "tarefa", "titulo": "Conferir o caixa", "inicio": horaAg(2, 0, 0), "dia_todo": true})
	novo(c, map[string]any{"tipo": "retorno", "titulo": "Ligar para o cliente", "inicio": horaAg(3, 10, 0), "pessoa_id": cli.M()["id"]})
	novo(c, map[string]any{"tipo": "compromisso", "titulo": "Passado recente", "inicio": horaAg(-3, 9, 0)})
	novo(c, map[string]any{"tipo": "compromisso", "titulo": "Faixa final", "inicio": horaAg(85, 9, 0)})
	novo(c, map[string]any{"tipo": "compromisso", "titulo": "Passado distante", "inicio": horaAg(-10, 9, 0)})
	novo(c, map[string]any{"tipo": "compromisso", "titulo": "Futuro distante", "inicio": horaAg(95, 9, 0)})

	// Outra pessoa da mesma empresa, com a própria agenda.
	bia := usuarioComLojas(t, h, c, "Bia Ical", []string{"agenda.ver", "agenda.editar"}, []string{loja})
	novo(bia, map[string]any{"tipo": "compromisso", "titulo": "Compromisso da Bia", "inicio": horaAg(1, 11, 0)})

	// Antes de gerar: sem link, e a rota não abre sem token válido.
	if r := c.do("GET", "/v1/agenda/ical", nil); r.M()["ativo"] != false {
		t.Fatalf("estado inicial: %s", r.Body)
	}
	link := icalLink(t, c)
	if r := c.do("GET", "/v1/agenda/ical", nil); r.M()["ativo"] != true || strings.Contains(string(r.Body), link[strings.LastIndex(link, "/")+1:len(link)-4]) {
		t.Fatalf("estado depois de gerar (o token não pode voltar): %s", r.Body)
	}

	r := icalGet(h, link, ".ics")
	expect(t, r, 200)
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/calendar") {
		t.Fatalf("Content-Type: %q", ct)
	}
	if cc := r.Header.Get("Cache-Control"); cc != "private, max-age=300" {
		t.Fatalf("Cache-Control: %q", cc)
	}
	if r.Header.Get("Referrer-Policy") != "no-referrer" || r.Header.Get("X-Robots-Tag") != "noindex" {
		t.Fatalf("cabeçalhos do feed: %v", r.Header)
	}
	feed := string(r.Body)
	for _, esperado := range []string{
		"BEGIN:VCALENDAR\r\n", "TZID:America/Sao_Paulo\r\n",
		`SUMMARY:Reunião\, café\; ação`, `LOCATION:Sala 2\, térreo`, `DESCRIPTION:Levar a tabela\nnova`,
		"SUMMARY:Tarefa: Conferir o caixa", "DTSTART;VALUE=DATE:" + strings.ReplaceAll(diaRelogio(2), "-", ""),
		"SUMMARY:Retorno: Ligar para o cliente", `Cliente: Mercadinho\, Azul\; Ltda`,
		"SUMMARY:Passado recente", "SUMMARY:Faixa final", "DTSTART;TZID=America/Sao_Paulo:" + strings.ReplaceAll(diaRelogio(1), "-", "") + "T140000",
	} {
		if !strings.Contains(feed, esperado) {
			t.Fatalf("o feed não tem %q:\n%s", esperado, feed)
		}
	}
	for _, proibido := range []string{"Compromisso da Bia", "Passado distante", "Futuro distante", "11999998888"} {
		if strings.Contains(feed, proibido) {
			t.Fatalf("o feed não deveria ter %q:\n%s", proibido, feed)
		}
	}
	if n := strings.Count(feed, "BEGIN:VEVENT"); n != 5 {
		t.Fatalf("eventos: %d\n%s", n, feed)
	}
	// O UID de cada item é o mesmo em duas leituras (o calendário não duplica).
	uids := func(s string) string {
		var u []string
		for _, l := range strings.Split(s, "\r\n") {
			if strings.HasPrefix(l, "UID:") {
				u = append(u, l)
			}
		}
		return strings.Join(u, "|")
	}
	r2 := icalGet(h, link, ".ics")
	expect(t, r2, 200)
	if uids(feed) == "" || uids(feed) != uids(string(r2.Body)) {
		t.Fatalf("UIDs mudaram:\n%s\n%s", uids(feed), uids(string(r2.Body)))
	}

	// A Bia tem o feed dela, só com os itens dela.
	biaFeed := icalGet(h, icalLink(t, bia), ".ics")
	expect(t, biaFeed, 200)
	if !strings.Contains(string(biaFeed.Body), "Compromisso da Bia") || strings.Contains(string(biaFeed.Body), "Reunião") {
		t.Fatalf("feed da Bia:\n%s", biaFeed.Body)
	}
	// O link do administrador continua valendo (o da Bia é outro).
	expect(t, icalGet(h, link, ".ics"), 200)

	// Sem «.ics», token curto ou inventado: 404 (e o do token que existiu e foi revogado é igual a estes).
	token := link[strings.LastIndex(link, "/")+1 : len(link)-4]
	expect(t, icalGet(h, strings.Replace(link, token, token[:40], 1), ".ics"), 404)
	semExt := icalGet(h, link, "")
	expect(t, semExt, 404)
	falso := icalGet(h, strings.Replace(link, token, strings.Repeat("a", 64), 1), ".ics")
	expect(t, falso, 404)

	// Gerar de novo revoga o anterior; o token novo funciona.
	novoLink := icalLink(t, c)
	if novoLink == link {
		t.Fatal("o link novo é igual ao antigo")
	}
	antigo := icalGet(h, link, ".ics")
	expect(t, antigo, 404)
	if string(antigo.Body) != string(falso.Body) {
		t.Fatalf("404 do revogado diferente do 404 do inexistente:\n%s\n%s", antigo.Body, falso.Body)
	}
	expect(t, icalGet(h, novoLink, ".ics"), 200)

	// Revogar corta na hora, sem apagar nada da agenda.
	expect(t, c.do("DELETE", "/v1/agenda/ical", nil), 204)
	expect(t, icalGet(h, novoLink, ".ics"), 404)
	if r := c.do("GET", "/v1/agenda/ical", nil); r.M()["ativo"] != false {
		t.Fatalf("estado depois de revogar: %s", r.Body)
	}
	if n, _, _ := agendaDe(t, c, "de="+diaRelogio(0)+"&ate="+diaRelogio(3)).tipo("compromisso"); n != 1 {
		t.Fatalf("a agenda perdeu itens: %d", n)
	}
	expect(t, c.do("DELETE", "/v1/agenda/ical", nil), 204) // revogar de novo não dá erro
}

func TestAgendaIcalIsolamentoELimite(t *testing.T) {
	h := setupIcal(t)
	a, _ := h.empresa("Agenda Ical Iso A")
	b, _ := h.empresa("Agenda Ical Iso B")
	expect(t, a.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Só da empresa A", "inicio": horaAg(1, 9, 0)}), 201)
	expect(t, b.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Só da empresa B", "inicio": horaAg(1, 9, 0)}), 201)
	linkA, linkB := icalLink(t, a), icalLink(t, b)
	fa, fb := icalGet(h, linkA, ".ics"), icalGet(h, linkB, ".ics")
	expect(t, fa, 200)
	expect(t, fb, 200)
	if !strings.Contains(string(fa.Body), "Só da empresa A") || strings.Contains(string(fa.Body), "empresa B") ||
		!strings.Contains(string(fb.Body), "Só da empresa B") || strings.Contains(string(fb.Body), "empresa A") {
		t.Fatalf("vazamento entre empresas:\nA:\n%s\nB:\n%s", fa.Body, fb.Body)
	}
	// Revogar na B não mexe no link da A.
	expect(t, b.do("DELETE", "/v1/agenda/ical", nil), 204)
	expect(t, icalGet(h, linkA, ".ics"), 200)
	expect(t, icalGet(h, linkB, ".ics"), 404)
	// Chave de API não gera link (o link é da pessoa): a chave nem entra nas rotas /v1 (401), como em alcada_test.
	k := a.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente ical", "escopos": []string{"mcp:read"}})
	chave := &client{h: h, token: k.M()["chave"].(string)}
	expect(t, chave.do("POST", "/v1/agenda/ical", nil), 401)

	// Limite por link: depois de N consultas, 429 com Retry-After; outro link não é afetado.
	h.app.Agenda.LimitarIcal(3, time.Minute)
	for i := 0; i < 3; i++ {
		expect(t, icalGet(h, linkA, ".ics"), 200)
	}
	r := icalGet(h, linkA, ".ics")
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Fatal("429 sem Retry-After")
	}
	linkB2 := icalLink(t, b)
	expect(t, icalGet(h, linkB2, ".ics"), 200)
}

// ROB-150: a série semanal vai inteira para o calendário (um evento por semana, nas duas faixas da consulta), a ocorrência movida
// mantém o UID do dia original e a excluída sai do feed.
func TestAgendaIcalSerieUmEventoPorOcorrencia(t *testing.T) {
	h := setupIcal(t)
	c, _ := h.empresa("Agenda Ical Serie")
	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "Reunião semanal", "inicio": horaAg(1, 8, 0), "repetir": "FREQ=WEEKLY"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	link := icalLink(t, c)
	// inicios devolve o DTSTART de cada UID do feed.
	inicios := func() map[string]string {
		t.Helper()
		f := icalGet(h, link, ".ics")
		expect(t, f, 200)
		out := map[string]string{}
		for _, ev := range strings.Split(string(f.Body), "BEGIN:VEVENT\r\n")[1:] {
			var uid, ini string
			for _, l := range strings.Split(ev, "\r\n") {
				if v, ok := strings.CutPrefix(l, "UID:"); ok {
					uid = v
				}
				if v, ok := strings.CutPrefix(l, "DTSTART;TZID=America/Sao_Paulo:"); ok {
					ini = v
				}
			}
			if _, rep := out[uid]; rep {
				t.Fatalf("UID repetido: %s", uid)
			}
			out[uid] = ini
		}
		return out
	}
	uid := func(n int) string { return id + "-" + strings.ReplaceAll(diaRelogio(n), "-", "") + "@agenda.nitrous" }
	quando := func(n int, hora string) string { return strings.ReplaceAll(diaRelogio(n), "-", "") + "T" + hora }
	feed := inicios()
	// Dias 1, 8, …, 85: a janela do feed vai até 90, e o 85 só aparece na segunda faixa.
	if len(feed) != 13 {
		t.Fatalf("eventos: %d %v", len(feed), feed)
	}
	for n := 1; n <= 85; n += 7 {
		if feed[uid(n)] != quando(n, "080000") {
			t.Fatalf("ocorrência do dia +%d: %q em %v", n, feed[uid(n)], feed)
		}
	}
	expect(t, c.do("PATCH", "/v1/agenda/itens/"+id, map[string]any{"escopo": "so_esta", "ocorrencia": diaRelogio(8), "inicio": horaAg(10, 14, 0)}), 200)
	feed = inicios()
	if len(feed) != 13 || feed[uid(8)] != quando(10, "140000") {
		t.Fatalf("ocorrência movida: %d %q %v", len(feed), feed[uid(8)], feed)
	}
	expect(t, c.do("DELETE", "/v1/agenda/itens/"+id+"?escopo=so_esta&ocorrencia="+diaRelogio(15), nil), 204)
	feed = inicios()
	if _, tem := feed[uid(15)]; tem || len(feed) != 12 {
		t.Fatalf("ocorrência excluída: %d %v", len(feed), feed)
	}
}
