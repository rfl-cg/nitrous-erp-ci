package main

import (
	"encoding/json"
	"net/http"

	"nitrous/api/internal/canais/conector"
)

// Endpoints de cenário das perguntas e mensagens pós-venda (CV-09), para o E2E. Ficam neste arquivo para não mexer no main.go de quem
// cuida de outras telas dos canais.
//
//	POST /__fake/perguntas           lista de perguntas (formato de conector.Pergunta; sem ExtID, gera); devolve as gravadas
//	GET  /__fake/pergunta?id=ID      a pergunta como o canal a tem agora (confere a resposta publicada)
//	POST /__fake/mensagens           {"pacote","id","de","para","texto"}: mensagem num pacote
//	GET  /__fake/mensagens?pacote=P  textos do pacote, na ordem
func registrarPerguntas(mux *http.ServeMux, m *mundo) {
	mux.HandleFunc("/__fake/perguntas", func(w http.ResponseWriter, r *http.Request) {
		var ps []conector.Pergunta
		if json.NewDecoder(r.Body).Decode(&ps) != nil {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		out := make([]conector.Pergunta, 0, len(ps))
		for _, p := range ps {
			out = append(out, m.atual().AdicionarPergunta(p))
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/__fake/pergunta", func(w http.ResponseWriter, r *http.Request) {
		p, ok := m.atual().Pergunta(r.URL.Query().Get("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(p)
	})
	mux.HandleFunc("/__fake/mensagens", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(m.atual().MensagensDoPacote(r.URL.Query().Get("pacote")))
			return
		}
		var in struct{ Pacote, ID, De, Para, Texto string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Pacote == "" || in.De == "" {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		id := m.atual().AdicionarMensagem(in.Pacote, in.ID, in.De, in.Para, in.Texto)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": id})
	})
}
