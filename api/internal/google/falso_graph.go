package google

// Calendário do Outlook falso (Microsoft Graph), CRM-G14: as rotas /ms/v1.0/me/calendars e /ms/v1.0/me/calendar/calendarView do mesmo servidor
// falso do Google. Guarda os calendários e eventos nas mesmas estruturas do Google falso, mas com o comportamento do Graph: o id do evento
// é do servidor, a criação repetida com o mesmo transactionId devolve o mesmo evento, a atualização é PATCH e o calendarView só devolve os
// campos pedidos em $select (o título do compromisso da pessoa nunca sai se não for pedido). Nunca chama a rede.

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/platform/br"
)

// OcupadoGraph é um compromisso do calendário principal da pessoa no Outlook falso. Assunto é o que a pessoa escreveu: o Nitrous nunca
// deve recebê-lo (o teste confere que não chega nem ao banco).
type OcupadoGraph struct {
	Faixa
	ShowAs    string // busy, oof, tentative, free, workingElsewhere (vazio: busy)
	Assunto   string
	Cancelado bool
}

// DefinirOcupadoGraph troca o que o calendário principal do Outlook falso tem marcado.
func (f *Falso) DefinirOcupadoGraph(itens ...OcupadoGraph) {
	f.mu.Lock()
	f.ocupadoMS = append([]OcupadoGraph(nil), itens...)
	f.mu.Unlock()
}

// SelectGraph devolve o último $select que o Nitrous mandou ao calendarView.
func (f *Falso) SelectGraph() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.selectMS
}

func erroGraph(w http.ResponseWriter, status int, codigo, msg string) {
	resp(w, status, map[string]any{"error": map[string]any{"code": codigo, "message": msg}})
}

func (f *Falso) graph(w http.ResponseWriter, r *http.Request) {
	if !f.Base.ValidarBearer(w, r, "ms") {
		return
	}
	partes := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/ms/v1.0/me/"), "/"), "/")
	switch {
	case len(partes) == 1 && partes[0] == "calendars" && r.Method == http.MethodPost:
		f.graphCriarCalendario(w, r)
	case len(partes) == 2 && partes[0] == "calendar" && partes[1] == "calendarView" && r.Method == http.MethodGet:
		f.graphOcupado(w, r)
	case len(partes) == 2 && partes[0] == "calendars":
		f.graphCalendario(w, r, partes[1])
	case len(partes) >= 3 && partes[0] == "calendars" && partes[2] == "events":
		ev := ""
		if len(partes) == 4 {
			ev = partes[3]
		}
		f.graphEvento(w, r, partes[1], ev)
	default:
		http.NotFound(w, r)
	}
}

func (f *Falso) graphCriarCalendario(w http.ResponseWriter, r *http.Request) {
	if f.falha(w, "ms.calendario.criar") {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !corpo(r, &in) || in.Name == "" {
		erroGraph(w, http.StatusBadRequest, "ErrorInvalidRequest", "name obrigatório")
		return
	}
	f.mu.Lock()
	f.seq++
	id := fmt.Sprintf("AAMkCal%d=", f.seq)
	f.calendarios[id] = &calendarioFalso{Nome: in.Name, Eventos: map[string]EventoFalso{}}
	f.mu.Unlock()
	resp(w, http.StatusCreated, map[string]string{"id": id, "name": in.Name})
}

func (f *Falso) graphCalendario(w http.ResponseWriter, r *http.Request, id string) {
	f.mu.Lock()
	c := f.calendarios[id]
	f.mu.Unlock()
	if c == nil {
		erroGraph(w, http.StatusNotFound, "ErrorItemNotFound", "The specified object was not found in the store.")
		return
	}
	switch r.Method {
	case http.MethodGet:
		resp(w, http.StatusOK, map[string]string{"id": id, "name": c.Nome})
	case http.MethodDelete:
		f.mu.Lock()
		delete(f.calendarios, id)
		f.contagem["ms.calendario.apagar"]++
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

type dataGraph struct {
	DateTime string `json:"dateTime"`
	TimeZone string `json:"timeZone"`
}

func (f *Falso) graphEvento(w http.ResponseWriter, r *http.Request, calendario, id string) {
	chave := map[string]string{http.MethodPost: "ms.evento.criar", http.MethodPatch: "ms.evento.atualizar", http.MethodDelete: "ms.evento.apagar"}[r.Method]
	if chave == "" || (r.Method == http.MethodPost) != (id == "") {
		http.NotFound(w, r)
		return
	}
	if f.falha(w, chave) {
		return
	}
	f.mu.Lock()
	cal := f.calendarios[calendario]
	f.mu.Unlock()
	if cal == nil {
		erroGraph(w, http.StatusNotFound, "ErrorItemNotFound", "The specified object was not found in the store.")
		return
	}
	if r.Method == http.MethodDelete {
		f.mu.Lock()
		_, ok := cal.Eventos[id]
		delete(cal.Eventos, id)
		f.mu.Unlock()
		if !ok {
			erroGraph(w, http.StatusNotFound, "ErrorItemNotFound", "The specified object was not found in the store.")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var in struct {
		Subject string `json:"subject"`
		Body    struct {
			Content string `json:"content"`
		} `json:"body"`
		Location struct {
			DisplayName string `json:"displayName"`
		} `json:"location"`
		IsAllDay      bool      `json:"isAllDay"`
		Start         dataGraph `json:"start"`
		End           dataGraph `json:"end"`
		TransactionID string    `json:"transactionId"`
	}
	if !corpo(r, &in) || in.Start.DateTime == "" || in.Start.TimeZone == "" {
		erroGraph(w, http.StatusBadRequest, "ErrorInvalidRequest", "evento inválido")
		return
	}
	ev := EventoFalso{Titulo: in.Subject, Descricao: in.Body.Content, Local: in.Location.DisplayName, DiaTodo: in.IsAllDay, Transacao: in.TransactionID}
	if in.IsAllDay {
		ev.Inicio, ev.Fim = strings.SplitN(in.Start.DateTime, "T", 2)[0], strings.SplitN(in.End.DateTime, "T", 2)[0]
	} else {
		ini, e1 := time.ParseInLocation("2006-01-02T15:04:05", strings.SplitN(in.Start.DateTime, ".", 2)[0], time.UTC)
		fim, e2 := time.ParseInLocation("2006-01-02T15:04:05", strings.SplitN(in.End.DateTime, ".", 2)[0], time.UTC)
		if e1 != nil || e2 != nil || in.Start.TimeZone != "UTC" {
			erroGraph(w, http.StatusBadRequest, "ErrorInvalidRequest", "data inválida")
			return
		}
		ev.Inicio, ev.Fim = ini.Format(time.RFC3339), fim.Format(time.RFC3339)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method == http.MethodPost {
		if in.TransactionID != "" { // criação repetida: o Graph devolve o evento que já existe, sem duplicar
			for _, e := range cal.Eventos {
				if e.Transacao == in.TransactionID {
					resp(w, http.StatusCreated, map[string]string{"id": e.ID})
					return
				}
			}
		}
		f.seq++
		ev.ID = fmt.Sprintf("AAMkEv%d=", f.seq)
		cal.Eventos[ev.ID] = ev
		resp(w, http.StatusCreated, map[string]string{"id": ev.ID})
		return
	}
	atual, ok := cal.Eventos[id]
	if !ok {
		erroGraph(w, http.StatusNotFound, "ErrorItemNotFound", "The specified object was not found in the store.")
		return
	}
	ev.ID, ev.Transacao = id, atual.Transacao // o transactionId não muda depois de criado
	cal.Eventos[id] = ev
	resp(w, http.StatusOK, map[string]string{"id": id})
}

func (f *Falso) graphOcupado(w http.ResponseWriter, r *http.Request) {
	if f.falha(w, "ms.livre_ocupado") {
		return
	}
	q := r.URL.Query()
	if r.Header.Get("Prefer") != `outlook.timezone="UTC"` || q.Get("startDateTime") == "" || q.Get("endDateTime") == "" {
		erroGraph(w, http.StatusBadRequest, "ErrorInvalidRequest", "startDateTime, endDateTime e Prefer UTC obrigatórios")
		return
	}
	sel := q.Get("$select")
	campos := map[string]bool{}
	for _, c := range strings.Split(sel, ",") {
		campos[strings.TrimSpace(c)] = true
	}
	top, _ := strconv.Atoi(q.Get("$top"))
	if top <= 0 || top > 1000 {
		top = 10 // padrão do Graph
	}
	skip, _ := strconv.Atoi(q.Get("$skip"))
	f.mu.Lock()
	f.selectMS = sel
	todos := append([]OcupadoGraph(nil), f.ocupadoMS...)
	f.mu.Unlock()
	const layout = br.LayoutData + "T15:04:05.0000000"
	var lista []map[string]any
	for i := skip; i < len(todos) && len(lista) < top; i++ {
		o := todos[i]
		m := map[string]any{"@odata.etag": "W/\"x\"", "id": fmt.Sprintf("AAMkOc%d=", i)} // como o Graph: só o que foi pedido, mais o id
		if campos["start"] {
			m["start"] = map[string]string{"dateTime": o.Inicio.UTC().Format(layout), "timeZone": "UTC"}
		}
		if campos["end"] {
			m["end"] = map[string]string{"dateTime": o.Fim.UTC().Format(layout), "timeZone": "UTC"}
		}
		if campos["showAs"] {
			m["showAs"] = "busy"
			if o.ShowAs != "" {
				m["showAs"] = o.ShowAs
			}
		}
		if campos["isCancelled"] {
			m["isCancelled"] = o.Cancelado
		}
		if campos["subject"] {
			m["subject"] = o.Assunto
		}
		lista = append(lista, m)
	}
	saida := map[string]any{"value": lista}
	if proximo := skip + len(lista); proximo < len(todos) {
		v := url.Values{"startDateTime": {q.Get("startDateTime")}, "endDateTime": {q.Get("endDateTime")}, "$top": {strconv.Itoa(top)}, "$skip": {strconv.Itoa(proximo)}}
		montagem := "" // por onde o falso está montado no servidor (o StripPrefix já tirou da URL; o RequestURI guarda o original)
		if i := strings.Index(r.RequestURI, "/ms/v1.0/"); i > 0 {
			montagem = r.RequestURI[:i]
		}
		saida["@odata.nextLink"] = "http://" + r.Host + montagem + "/ms/v1.0/me/calendar/calendarView?" + v.Encode() + "&$select=" + sel
	}
	resp(w, http.StatusOK, saida)
}
