package mlfake

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/falsos"
)

// Perguntas e mensagens pós-venda do Mercado Livre falso (CV-09). Fica num arquivo à parte: o estado tem a trava própria, para não
// mexer no resto do servidor.

type msgFake struct {
	ID, De, Para, Texto string
	Em                  time.Time
}

type perguntasFake struct {
	mu        sync.Mutex
	perg      map[string]conector.Pergunta
	ordem     []string
	msgs      map[string][]msgFake // pacote -> mensagens
	msgPacote map[string]string    // id da mensagem -> pacote
	seq       int
	porPag    int
	chamadas  map[string]int
	// recusa: a próxima resposta que o canal recusa (400); gasta uma vez só
	recusa falsos.Falhas
}

func novasPerguntas() *perguntasFake {
	return &perguntasFake{perg: map[string]conector.Pergunta{}, msgs: map[string][]msgFake{}, msgPacote: map[string]string{}, porPag: 2, chamadas: map[string]int{}}
}

func (s *Servidor) registrarPerguntas(mux *http.ServeMux) {
	mux.HandleFunc("/questions/search", s.perguntasBusca)
	mux.HandleFunc("/questions/", s.perguntaPorID)
	mux.HandleFunc("/answers", s.responder)
	mux.HandleFunc("/messages/packs/", s.pacoteMensagens)
	mux.HandleFunc("/messages/", s.mensagemPorID)
}

// ChamadasPerguntas conta as chamadas por rota («question», «questions-search», «answer», «message», «pack-messages», «pack-send»).
func (s *Servidor) ChamadasPerguntas(rota string) int {
	s.perg.mu.Lock()
	defer s.perg.mu.Unlock()
	return s.perg.chamadas[rota]
}

// AdicionarPergunta põe (ou troca) uma pergunta no canal. Sem id, gera um; sem estado, fica «sem resposta».
func (s *Servidor) AdicionarPergunta(p conector.Pergunta) conector.Pergunta {
	s.perg.mu.Lock()
	defer s.perg.mu.Unlock()
	if p.ExtID == "" {
		s.perg.seq++
		p.ExtID = strconv.Itoa(13000000000 + s.perg.seq)
	}
	if p.Estado == "" {
		p.Estado = conector.PerguntaSemResposta
	}
	if p.CriadaEm.IsZero() {
		p.CriadaEm = time.Now()
	}
	if p.CompradorExtID == "" {
		p.CompradorExtID = "5550001"
	}
	if _, ok := s.perg.perg[p.ExtID]; !ok {
		s.perg.ordem = append(s.perg.ordem, p.ExtID)
	}
	s.perg.perg[p.ExtID] = p
	return p
}

// Pergunta devolve a pergunta como o canal a tem agora (a resposta que o Nitrous publicou aparece aqui).
func (s *Servidor) Pergunta(id string) (conector.Pergunta, bool) {
	s.perg.mu.Lock()
	defer s.perg.mu.Unlock()
	p, ok := s.perg.perg[id]
	return p, ok
}

// RecusarRespostas faz as próximas respostas voltarem com este motivo (400).
func (s *Servidor) RecusarRespostas(motivo string) {
	s.perg.recusa.RecusarProxima(motivo)
}

// AdicionarMensagem põe uma mensagem no pacote. de é o id de quem manda (o comprador, ou o vendedor para uma enviada).
func (s *Servidor) AdicionarMensagem(pacote, id, de, para, texto string) string {
	s.perg.mu.Lock()
	defer s.perg.mu.Unlock()
	if id == "" {
		s.perg.seq++
		id = "msg" + strconv.Itoa(s.perg.seq)
	}
	s.perg.msgs[pacote] = append(s.perg.msgs[pacote], msgFake{ID: id, De: de, Para: para, Texto: texto, Em: time.Now()})
	s.perg.msgPacote[id] = pacote
	return id
}

// MensagensDoPacote devolve as mensagens do pacote como o canal as tem (textos).
func (s *Servidor) MensagensDoPacote(pacote string) []string {
	s.perg.mu.Lock()
	defer s.perg.mu.Unlock()
	var out []string
	for _, m := range s.perg.msgs[pacote] {
		out = append(out, m.De+": "+m.Texto)
	}
	return out
}

func perguntaJSON(p conector.Pergunta, vendedor string) map[string]any {
	status := map[string]string{conector.PerguntaSemResposta: "UNANSWERED", conector.PerguntaRespondida: "ANSWERED", conector.PerguntaEncerrada: "CLOSED_UNANSWERED"}[p.Estado]
	o := map[string]any{
		"id": conector.IDJSON(p.ExtID), "seller_id": conector.IDJSON(vendedor), "item_id": p.AnuncioExtID, "status": status, "text": p.Texto,
		"date_created": p.CriadaEm.Format("2006-01-02T15:04:05.000-07:00"), "from": map[string]any{"id": conector.IDJSON(p.CompradorExtID), "answered_questions": 0}, "answer": nil,
	}
	if p.Resposta != "" {
		o["answer"] = map[string]any{"text": p.Resposta, "status": "ACTIVE", "date_created": p.RespondidaEm.Format("2006-01-02T15:04:05.000-07:00")}
	}
	return o
}

func (s *Servidor) contarPerg(rota string) {
	s.perg.mu.Lock()
	s.perg.chamadas[rota]++
	s.perg.mu.Unlock()
}

func (s *Servidor) perguntaPorID(w http.ResponseWriter, r *http.Request) {
	s.contarPerg("question")
	if !s.autoriza(w, r, "question") {
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/questions/")
	s.mu.Lock()
	vendedor := s.vendedor
	s.mu.Unlock()
	p, ok := s.Pergunta(id)
	if !ok {
		erroML(w, http.StatusNotFound, "not_found", "Question "+id+" not found")
		return
	}
	falsos.JSON(w, http.StatusOK, perguntaJSON(p, vendedor))
}

func (s *Servidor) perguntasBusca(w http.ResponseWriter, r *http.Request) {
	s.contarPerg("questions-search")
	if !s.autoriza(w, r, "questions-search") {
		return
	}
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	s.mu.Lock()
	vendedor := s.vendedor
	s.mu.Unlock()
	s.perg.mu.Lock()
	var todas []map[string]any
	for _, id := range s.perg.ordem {
		p := s.perg.perg[id]
		if q.Get("status") != "" && q.Get("status") != map[string]string{conector.PerguntaSemResposta: "UNANSWERED", conector.PerguntaRespondida: "ANSWERED", conector.PerguntaEncerrada: "CLOSED_UNANSWERED"}[p.Estado] {
			continue
		}
		todas = append(todas, perguntaJSON(p, vendedor))
	}
	porPag := s.perg.porPag
	s.perg.mu.Unlock()
	fim := min(offset+porPag, len(todas))
	if offset > len(todas) {
		offset = len(todas)
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"total": len(todas), "limit": porPag, "questions": append([]map[string]any{}, todas[offset:fim]...)})
}

func (s *Servidor) responder(w http.ResponseWriter, r *http.Request) {
	s.contarPerg("answer")
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	if !s.autoriza(w, r, "answer") {
		return
	}
	var in struct {
		QuestionID json.Number `json:"question_id"`
		Text       string      `json:"text"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || in.QuestionID == "" || strings.TrimSpace(in.Text) == "" {
		erroML(w, http.StatusBadRequest, "bad_request", "question_id and text are required")
		return
	}
	s.perg.mu.Lock()
	defer s.perg.mu.Unlock()
	if motivo := s.perg.recusa.Recusada(); motivo != "" {
		erroML(w, http.StatusBadRequest, "bad_request", motivo)
		return
	}
	p, ok := s.perg.perg[in.QuestionID.String()]
	if !ok {
		erroML(w, http.StatusNotFound, "not_found", "Question not found")
		return
	}
	if p.Estado != conector.PerguntaSemResposta {
		erroML(w, http.StatusBadRequest, "bad_request", "Question already answered or closed")
		return
	}
	p.Estado, p.Resposta, p.RespondidaEm = conector.PerguntaRespondida, in.Text, time.Now()
	s.perg.perg[p.ExtID] = p
	falsos.JSON(w, http.StatusOK, map[string]any{"status": "ACTIVE", "text": in.Text})
}

func mensagemJSON(m msgFake, pacote, vendedor string) map[string]any {
	return map[string]any{
		"id": m.ID, "from": map[string]any{"user_id": m.De}, "to": map[string]any{"user_id": m.Para}, "text": map[string]any{"plain": m.Texto},
		"message_date":      map[string]any{"created": m.Em.Format("2006-01-02T15:04:05.000-07:00"), "received": m.Em.Format("2006-01-02T15:04:05.000-07:00")},
		"message_resources": []any{map[string]any{"name": "packs", "id": conector.IDJSON(pacote)}, map[string]any{"name": "sellers", "id": conector.IDJSON(vendedor)}},
	}
}

func (s *Servidor) mensagemPorID(w http.ResponseWriter, r *http.Request) {
	s.contarPerg("message")
	if !s.autoriza(w, r, "message") {
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/messages/")
	s.mu.Lock()
	vendedor := s.vendedor
	s.mu.Unlock()
	s.perg.mu.Lock()
	defer s.perg.mu.Unlock()
	pacote, ok := s.perg.msgPacote[id]
	if !ok {
		erroML(w, http.StatusNotFound, "not_found", "Message not found")
		return
	}
	for _, m := range s.perg.msgs[pacote] {
		if m.ID == id {
			falsos.JSON(w, http.StatusOK, map[string]any{"messages": []any{mensagemJSON(m, pacote, vendedor)}})
			return
		}
	}
	erroML(w, http.StatusNotFound, "not_found", "Message not found")
}

func (s *Servidor) pacoteMensagens(w http.ResponseWriter, r *http.Request) {
	partes := strings.Split(strings.TrimPrefix(r.URL.Path, "/messages/packs/"), "/")
	if len(partes) != 3 || partes[1] != "sellers" {
		http.NotFound(w, r)
		return
	}
	pacote, _ := url.PathUnescape(partes[0])
	rota := "pack-messages"
	if r.Method == http.MethodPost {
		rota = "pack-send"
	}
	s.contarPerg(rota)
	if !s.autoriza(w, r, rota) {
		return
	}
	s.mu.Lock()
	vendedor := s.vendedor
	s.mu.Unlock()
	if partes[2] != vendedor {
		erroML(w, http.StatusForbidden, "forbidden", "seller mismatch")
		return
	}
	if r.Method == http.MethodPost {
		var in struct {
			De struct {
				UserID json.Number `json:"user_id"`
			} `json:"from"`
			Para struct {
				UserID json.Number `json:"user_id"`
			} `json:"to"`
			Text string `json:"text"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || strings.TrimSpace(in.Text) == "" || in.De.UserID.String() != vendedor || in.Para.UserID.String() == "" {
			erroML(w, http.StatusBadRequest, "bad_request", "from, to and text are required")
			return
		}
		if len([]rune(in.Text)) > 350 {
			erroML(w, http.StatusBadRequest, "bad_request", "text exceeds 350 characters")
			return
		}
		id := s.AdicionarMensagem(pacote, "", vendedor, in.Para.UserID.String(), in.Text)
		falsos.JSON(w, http.StatusCreated, map[string]any{"id": id})
		return
	}
	s.perg.mu.Lock()
	defer s.perg.mu.Unlock()
	msgs := []any{}
	for _, m := range s.perg.msgs[pacote] {
		msgs = append(msgs, mensagemJSON(m, pacote, vendedor))
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"paging": map[string]any{"total": len(msgs)}, "messages": msgs})
}
