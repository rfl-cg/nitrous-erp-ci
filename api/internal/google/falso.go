package google

// Servidor falso do Google Agenda e do Google Planilhas para testes e E2E (CON-08), com HTTP de verdade. NUNCA chama a rede. Ele
// embrulha o Google falso do e-mail (integracoes/emailoauth): a autorização, o token e o userinfo são os dele; aqui ficam as rotas
// /google/calendar/v3 e /google/v4. Em dev, CI e E2E é montado no mesmo endereço do falso do e-mail (NITROUS_EMAIL_OAUTH_FALSO=1).

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/integracoes/emailoauth"
)

// EventoFalso é um evento do calendário falso, como o Google o recebeu.
type EventoFalso struct {
	ID, Titulo, Descricao, Local string
	Transacao                    string // só no Outlook: o transactionId com que o Nitrous criou o evento
	Inicio, Fim                  string // dateTime (RFC3339) ou date (dia todo)
	DiaTodo                      bool
}

type calendarioFalso struct {
	Nome    string
	Eventos map[string]EventoFalso
}

// PlanilhaFalsa é uma planilha do Google falso.
type PlanilhaFalsa struct {
	Titulo  string
	Valores [][]string
}

// Falso é o Google Agenda e o Google Planilhas de mentira.
type Falso struct {
	Base *emailoauth.ProvedorFalso

	mu          sync.Mutex
	calendarios map[string]*calendarioFalso
	planilhas   map[string]*PlanilhaFalsa
	ocupado     []Faixa
	ocupadoMS   []OcupadoGraph
	selectMS    string // o último $select pedido ao calendarView (o Outlook só devolve o que for pedido)
	contagem    map[string]int
	falhas      map[string][]int // rota -> próximos status de falha
	seq         int
}

// NovoFalso cria o falso em cima do Google do e-mail (a autorização é a mesma).
func NovoFalso(base *emailoauth.ProvedorFalso) *Falso {
	return &Falso{Base: base, calendarios: map[string]*calendarioFalso{}, planilhas: map[string]*PlanilhaFalsa{}, contagem: map[string]int{}, falhas: map[string][]int{}}
}

// Contagem diz quantas vezes a rota foi chamada (chaves: calendario.criar, evento.criar, evento.atualizar, evento.apagar, livre_ocupado,
// planilha.criar, planilha.limpar, planilha.escrever).
func (f *Falso) Contagem(chave string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.contagem[chave]
}

// Falhar faz as próximas chamadas da rota responderem com os status dados, um por chamada (por exemplo 429, 500 ou 401).
func (f *Falso) Falhar(chave string, status ...int) {
	f.mu.Lock()
	f.falhas[chave] = append(f.falhas[chave], status...)
	f.mu.Unlock()
}

// DefinirOcupado troca o que o Google devolve como ocupado no calendário principal da pessoa.
func (f *Falso) DefinirOcupado(faixas ...Faixa) {
	f.mu.Lock()
	f.ocupado = append([]Faixa(nil), faixas...)
	f.mu.Unlock()
}

// Calendarios devolve os ids e nomes dos calendários criados.
func (f *Falso) Calendarios() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for id, c := range f.calendarios {
		out[id] = c.Nome
	}
	return out
}

// Eventos devolve os eventos de um calendário, ordenados pelo início.
func (f *Falso) Eventos(calendario string) []EventoFalso {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []EventoFalso
	if c := f.calendarios[calendario]; c != nil {
		for _, e := range c.Eventos {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Inicio < out[j].Inicio || (out[i].Inicio == out[j].Inicio && out[i].ID < out[j].ID)
	})
	return out
}

// ApagarNoGoogle simula a pessoa apagando um evento (id vazio: o calendário inteiro) direto no Google.
func (f *Falso) ApagarNoGoogle(calendario, evento string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if evento == "" {
		delete(f.calendarios, calendario)
		return
	}
	if c := f.calendarios[calendario]; c != nil {
		delete(c.Eventos, evento)
	}
}

// Planilha devolve uma planilha criada (nil se não existir).
func (f *Falso) Planilha(id string) *PlanilhaFalsa {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p := f.planilhas[id]; p != nil {
		c := *p
		c.Valores = append([][]string(nil), p.Valores...)
		return &c
	}
	return nil
}

// Planilhas devolve os ids das planilhas criadas.
func (f *Falso) Planilhas() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for id := range f.planilhas {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// ApagarPlanilhaNoGoogle simula a pessoa apagando a planilha.
func (f *Falso) ApagarPlanilhaNoGoogle(id string) {
	f.mu.Lock()
	delete(f.planilhas, id)
	f.mu.Unlock()
}

func (f *Falso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/ms/v1.0/me/calendar") { // Outlook (CRM-G14): falso_graph.go
		f.graph(w, r)
		return
	}
	resto := strings.TrimPrefix(r.URL.Path, "/google/")
	if !strings.HasPrefix(r.URL.Path, "/google/") || !(strings.HasPrefix(resto, "calendar/v3/") || strings.HasPrefix(resto, "v4/spreadsheets")) {
		f.Base.ServeHTTP(w, r) // autorização, token, userinfo e o resto do falso do e-mail
		return
	}
	if !f.Base.ValidarBearer(w, r, "google") {
		return
	}
	partes := strings.Split(strings.Trim(strings.TrimPrefix(resto, "calendar/v3/"), "/"), "/")
	switch {
	case strings.HasPrefix(resto, "v4/spreadsheets"):
		f.planilha(w, r, strings.Split(strings.Trim(strings.TrimPrefix(resto, "v4/spreadsheets"), "/"), "/"))
	case len(partes) == 1 && partes[0] == "calendars" && r.Method == http.MethodPost:
		f.criarCalendario(w, r)
	case len(partes) == 1 && partes[0] == "freeBusy" && r.Method == http.MethodPost:
		f.livreOcupado(w, r)
	case len(partes) == 2 && partes[0] == "calendars":
		f.calendario(w, r, partes[1])
	case len(partes) >= 3 && partes[0] == "calendars" && partes[2] == "events":
		ev := ""
		if len(partes) == 4 {
			ev = partes[3]
		}
		f.evento(w, r, partes[1], ev)
	default:
		http.NotFound(w, r)
	}
}

func resp(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func erroGoogle(w http.ResponseWriter, status int, msg string) {
	resp(w, status, map[string]any{"error": map[string]any{"code": status, "message": msg}})
}

// falha consome a próxima falha programada da rota (true: já respondeu).
func (f *Falso) falha(w http.ResponseWriter, chave string) bool {
	f.mu.Lock()
	f.contagem[chave]++
	var st int
	if l := f.falhas[chave]; len(l) > 0 {
		st, f.falhas[chave] = l[0], l[1:]
	}
	f.mu.Unlock()
	if st != 0 {
		erroGoogle(w, st, "falha programada do falso")
		return true
	}
	return false
}

func corpo(r *http.Request, dst any) bool {
	return json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(dst) == nil
}

func (f *Falso) criarCalendario(w http.ResponseWriter, r *http.Request) {
	if f.falha(w, "calendario.criar") {
		return
	}
	var in struct {
		Summary string `json:"summary"`
	}
	if !corpo(r, &in) || in.Summary == "" {
		erroGoogle(w, http.StatusBadRequest, "summary obrigatório")
		return
	}
	f.mu.Lock()
	f.seq++
	id := fmt.Sprintf("cal-%d@group.calendar.google.com", f.seq)
	f.calendarios[id] = &calendarioFalso{Nome: in.Summary, Eventos: map[string]EventoFalso{}}
	f.mu.Unlock()
	resp(w, http.StatusOK, map[string]string{"id": id, "summary": in.Summary})
}

func (f *Falso) calendario(w http.ResponseWriter, r *http.Request, id string) {
	f.mu.Lock()
	c := f.calendarios[id]
	f.mu.Unlock()
	if c == nil {
		erroGoogle(w, http.StatusNotFound, "Not Found")
		return
	}
	switch r.Method {
	case http.MethodGet:
		resp(w, http.StatusOK, map[string]string{"id": id, "summary": c.Nome})
	case http.MethodDelete:
		f.mu.Lock()
		delete(f.calendarios, id)
		f.contagem["calendario.apagar"]++
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

type dataGoogle struct {
	DateTime string `json:"dateTime"`
	Date     string `json:"date"`
}

func (f *Falso) evento(w http.ResponseWriter, r *http.Request, calendario, id string) {
	chave := map[string]string{http.MethodPost: "evento.criar", http.MethodPut: "evento.atualizar", http.MethodDelete: "evento.apagar"}[r.Method]
	if chave == "" {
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
		erroGoogle(w, http.StatusNotFound, "Not Found")
		return
	}
	if r.Method == http.MethodDelete {
		f.mu.Lock()
		_, ok := cal.Eventos[id]
		delete(cal.Eventos, id)
		f.mu.Unlock()
		if !ok {
			erroGoogle(w, http.StatusGone, "Resource has been deleted")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var in struct {
		ID          string     `json:"id"`
		Summary     string     `json:"summary"`
		Description string     `json:"description"`
		Location    string     `json:"location"`
		Start       dataGoogle `json:"start"`
		End         dataGoogle `json:"end"`
	}
	if !corpo(r, &in) || (in.Start.DateTime == "" && in.Start.Date == "") {
		erroGoogle(w, http.StatusBadRequest, "evento inválido")
		return
	}
	ev := EventoFalso{ID: in.ID, Titulo: in.Summary, Descricao: in.Description, Local: in.Location, Inicio: in.Start.DateTime, Fim: in.End.DateTime, DiaTodo: in.Start.Date != ""}
	if ev.DiaTodo {
		ev.Inicio, ev.Fim = in.Start.Date, in.End.Date
	}
	if _, err := time.Parse(time.RFC3339, ev.Inicio); err != nil && !ev.DiaTodo {
		erroGoogle(w, http.StatusBadRequest, "data inválida")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method == http.MethodPost {
		if ev.ID == "" {
			f.seq++
			ev.ID = fmt.Sprintf("ev%d", f.seq)
		}
		if _, existe := cal.Eventos[ev.ID]; existe {
			erroGoogle(w, http.StatusConflict, "The requested identifier already exists.")
			return
		}
	} else {
		ev.ID = id
		if _, existe := cal.Eventos[id]; !existe {
			erroGoogle(w, http.StatusNotFound, "Not Found")
			return
		}
	}
	cal.Eventos[ev.ID] = ev
	resp(w, http.StatusOK, map[string]string{"id": ev.ID})
}

func (f *Falso) livreOcupado(w http.ResponseWriter, r *http.Request) {
	if f.falha(w, "livre_ocupado") {
		return
	}
	var in struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if !corpo(r, &in) || len(in.Items) == 0 {
		erroGoogle(w, http.StatusBadRequest, "items obrigatório")
		return
	}
	f.mu.Lock()
	var busy []map[string]string
	for _, b := range f.ocupado { // só os intervalos: o Google nem devolve título, convidados ou descrição neste método
		busy = append(busy, map[string]string{"start": b.Inicio.UTC().Format(time.RFC3339), "end": b.Fim.UTC().Format(time.RFC3339)})
	}
	f.mu.Unlock()
	cals := map[string]any{}
	for _, it := range in.Items {
		cals[it.ID] = map[string]any{"busy": busy}
	}
	resp(w, http.StatusOK, map[string]any{"kind": "calendar#freeBusy", "calendars": cals})
}

func (f *Falso) planilha(w http.ResponseWriter, r *http.Request, partes []string) {
	if len(partes) == 1 && partes[0] == "" && r.Method == http.MethodPost {
		if f.falha(w, "planilha.criar") {
			return
		}
		var in struct {
			Properties struct {
				Title string `json:"title"`
			} `json:"properties"`
		}
		if !corpo(r, &in) {
			erroGoogle(w, http.StatusBadRequest, "corpo inválido")
			return
		}
		f.mu.Lock()
		f.seq++
		id := fmt.Sprintf("planilha-%d", f.seq)
		f.planilhas[id] = &PlanilhaFalsa{Titulo: in.Properties.Title}
		f.mu.Unlock()
		resp(w, http.StatusOK, map[string]string{"spreadsheetId": id, "spreadsheetUrl": "https://docs.google.com/spreadsheets/d/" + id + "/edit"})
		return
	}
	if len(partes) != 3 || partes[1] != "values" {
		http.NotFound(w, r)
		return
	}
	f.mu.Lock()
	p := f.planilhas[partes[0]]
	f.mu.Unlock()
	if p == nil {
		erroGoogle(w, http.StatusNotFound, "Requested entity was not found.")
		return
	}
	faixa := partes[2]
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(faixa, ":clear"):
		if f.falha(w, "planilha.limpar") {
			return
		}
		f.mu.Lock()
		p.Valores = nil
		f.mu.Unlock()
		resp(w, http.StatusOK, map[string]string{"spreadsheetId": partes[0]})
	case r.Method == http.MethodPut:
		if f.falha(w, "planilha.escrever") {
			return
		}
		var in struct {
			Values [][]string `json:"values"`
		}
		if !corpo(r, &in) || r.URL.Query().Get("valueInputOption") != "RAW" {
			erroGoogle(w, http.StatusBadRequest, "valueInputOption RAW obrigatório")
			return
		}
		f.mu.Lock()
		p.Valores = append(p.Valores, in.Values...)
		f.mu.Unlock()
		resp(w, http.StatusOK, map[string]any{"updatedRows": len(in.Values)})
	default:
		http.NotFound(w, r)
	}
}
