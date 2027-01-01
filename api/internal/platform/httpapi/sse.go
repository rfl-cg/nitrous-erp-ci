package httpapi

import (
	"encoding/json"
	"net/http"
	"sync"

	"github.com/danielgtaylor/huma/v2"
)

// SSE escreve eventos Server-Sent Events (text/event-stream) numa resposta Huma, esvaziando o buffer a cada evento. É o único escritor de fluxo do
// projeto (IA-V2-05): erros que podem ser recusados antes (permissão, limite) saem do handler como problema HTTP; só depois disso o fluxo começa.
type SSE struct {
	mu sync.Mutex
	w  http.ResponseWriter
	rc *http.ResponseController
}

// IniciarSSE grava o cabeçalho do fluxo e o envia na hora.
func IniciarSSE(c huma.Context) *SSE {
	c.SetHeader("Content-Type", "text/event-stream")
	c.SetHeader("Cache-Control", "no-cache, no-transform")
	c.SetHeader("X-Accel-Buffering", "no")
	c.SetStatus(http.StatusOK)
	s := &SSE{w: c.BodyWriter().(http.ResponseWriter), rc: nil}
	s.rc = http.NewResponseController(s.w)
	_ = s.rc.Flush()
	return s
}

// Enviar escreve um evento com os dados em JSON. Seguro para chamadas de várias goroutines.
func (s *SSE) Enviar(evento string, dados any) error {
	b, err := json.Marshal(dados)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.w.Write([]byte("event: " + evento + "\ndata: " + string(b) + "\n\n")); err != nil {
		return err
	}
	return s.rc.Flush()
}

// Pulso escreve uma linha de comentário do SSE: o navegador ignora, e os proxies veem que o fluxo segue vivo.
func (s *SSE) Pulso() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.w.Write([]byte(": pulso\n\n")); err != nil {
		return err
	}
	return s.rc.Flush()
}
