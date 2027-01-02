package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Fila e T3 falsos, para a prova e os testes. Nada aqui fala com o servidor nem com o T3 de verdade.

// exemplos são as três mensagens do ensaio.
var exemplos = []string{
	"Mensagem de exemplo 1: responda apenas «recebido».",
	"Mensagem de exemplo 2: quanto é 12 + 30? Responda só o número.",
	"Mensagem de exemplo 3: diga em uma frase o que você recebeu.",
}

// FilaFalsa guarda as ordens em memória.
type FilaFalsa struct {
	mu         sync.Mutex
	ordens     []Ordem
	situacoes  map[string][]Situacao
	Aviso      io.Writer  // recebe cada situação publicada (terminal do ensaio)
	Recusa     int        // código HTTP com que toda publicação é respondida (0 = aceita)
	Tentativas []Situacao // publicações recebidas, aceitas ou não
}

func NovaFilaFalsa() *FilaFalsa { return &FilaFalsa{situacoes: map[string][]Situacao{}} }

// Ajustar muda o comportamento com a trava.
func (f *FilaFalsa) Ajustar(m func(*FilaFalsa)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m(f)
}

func (f *FilaFalsa) Incluir(o Ordem) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ordens = append(f.ordens, o)
}

// Situacoes devolve o que foi publicado sobre a ordem, em ordem.
func (f *FilaFalsa) Situacoes(id string) []Situacao {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.situacoes[id])
}

func (f *FilaFalsa) encerrada(id string) bool {
	s := f.situacoes[id]
	return len(s) > 0 && s[len(s)-1].Estado != SituacaoEntregue
}

func (f *FilaFalsa) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /ordens", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		pendentes := []Ordem{}
		for _, o := range f.ordens {
			if !f.encerrada(o.ID) {
				pendentes = append(pendentes, o)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ordens": pendentes})
	})
	m.HandleFunc("POST /ordens/{id}/situacao", func(w http.ResponseWriter, r *http.Request) {
		var s Situacao
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, tetoFila)).Decode(&s) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		id := r.PathValue("id")
		f.Tentativas = append(f.Tentativas, s)
		if f.Recusa != 0 {
			w.WriteHeader(f.Recusa)
			return
		}
		f.situacoes[id] = append(f.situacoes[id], s)
		if f.Aviso != nil {
			fmt.Fprintf(f.Aviso, "\nordem %s: %s %q\n", id, s.Estado, s.Texto)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return m
}

// T3Falso imita t3_thread_send, t3_thread_wait e t3_thread_read de uma ou mais conversas.
type T3Falso struct {
	Token string

	mu       sync.Mutex
	itens    map[string][]item
	chaves   map[string]string // clientRequestId → execução
	Envios   int               // chamadas de envio recebidas
	Ocupado  bool              // a execução não termina
	CaiDepos bool              // registra a mensagem e devolve erro (queda depois de entregar)
	Recusa   bool              // devolve erro sem registrar a mensagem

	SemRun        bool         // o envio confirma sem informar a execução
	Estruturado   bool         // o envio responde só com resultado estruturado
	Oculta        bool         // a mensagem enviada ainda não aparece na leitura
	FalhaLeituras int          // próximas leituras que falham
	Recebidos     []envioFalso // argumentos de cada envio
	AoEnviar      func()       // roda dentro do envio, antes de responder
	Enchimento    int          // itens de outras execuções entre a mensagem e a resposta
	Eco           bool         // um item que não é mensagem de usuário repete o texto antes da mensagem
	Texto         string       // resposta do assistente (vazio = a de exemplo)
}

func NovoT3Falso(token string) *T3Falso {
	return &T3Falso{Token: token, itens: map[string][]item{}, chaves: map[string]string{}}
}

// Itens devolve as mensagens de uma conversa.
func (t *T3Falso) Itens(thread string) []item {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.itens[thread])
}

// Ajustar muda o comportamento com a trava.
func (t *T3Falso) Ajustar(f func(*T3Falso)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f(t)
}

type envioFalso struct {
	ThreadID        string `json:"threadId"`
	Message         string `json:"message"`
	Mode            string `json:"mode"`
	ClientRequestID string `json:"clientRequestId"`
}

type esperaFalsa struct {
	ThreadID  string `json:"threadId"`
	RunID     string `json:"runId"`
	TimeoutMs int    `json:"timeoutMs"`
}

type leituraFalsa struct {
	ThreadID        string `json:"threadId"`
	AfterPosition   *int   `json:"afterPosition,omitempty"`
	Limit           int    `json:"limit,omitempty"`
	MaxCharsPerItem int    `json:"maxCharsPerItem,omitempty"`
}

func json1(v any) (*mcp.CallToolResult, any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
}

func (t *T3Falso) enviar(_ context.Context, _ *mcp.CallToolRequest, in envioFalso) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Envios++
	t.Recebidos = append(t.Recebidos, in)
	if t.AoEnviar != nil {
		t.AoEnviar()
	}
	if t.Recusa {
		return nil, nil, fmt.Errorf("falha simulada")
	}
	run, repetido := t.chaves[in.ClientRequestID]
	if !repetido {
		run = fmt.Sprintf("run:%d", len(t.chaves)+1)
		t.chaves[in.ClientRequestID] = run
		l := t.itens[in.ThreadID]
		if t.Eco {
			l = append(l, item{RunID: "run:eco", Type: "tool_call", Text: in.Message, Position: len(l)})
		}
		l = append(l, item{RunID: run, Type: "user_message", Text: in.Message, Position: len(l)})
		for range t.Enchimento {
			l = append(l, item{RunID: "outra", Type: "assistant_message", Text: "outro assunto", Position: len(l)})
		}
		texto := t.Texto
		if texto == "" {
			texto = "resposta de exemplo de " + run
		}
		t.itens[in.ThreadID] = append(l, item{RunID: run, Type: "assistant_message", Text: texto, Position: len(l)})
	}
	if t.CaiDepos {
		return nil, nil, fmt.Errorf("falha simulada")
	}
	if t.SemRun {
		return json1(map[string]any{})
	}
	if t.Estruturado {
		return &mcp.CallToolResult{StructuredContent: map[string]any{"runId": run}, Content: []mcp.Content{}}, nil, nil
	}
	return json1(map[string]any{"runId": run})
}

func (t *T3Falso) aguardar(_ context.Context, _ *mcp.CallToolRequest, in esperaFalsa) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Ocupado {
		return json1(map[string]any{"threadId": in.ThreadID, "runId": in.RunID, "status": "running", "timedOut": true})
	}
	return json1(map[string]any{"threadId": in.ThreadID, "runId": in.RunID, "status": "completed", "timedOut": false})
}

func (t *T3Falso) ler(_ context.Context, _ *mcp.CallToolRequest, in leituraFalsa) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.FalhaLeituras > 0 {
		t.FalhaLeituras--
		return nil, nil, fmt.Errorf("falha simulada")
	}
	l := t.itens[in.ThreadID]
	if t.Oculta {
		l = nil
	}
	if in.AfterPosition == nil {
		if in.Limit > 0 && len(l) > in.Limit {
			l = l[len(l)-in.Limit:]
		}
	} else {
		l = l[min(max(*in.AfterPosition+1, 0), len(l)):]
	}
	mais := false
	if in.AfterPosition != nil && in.Limit > 0 && len(l) > in.Limit {
		l, mais = l[:in.Limit], true
	}
	out := map[string]any{"items": l, "hasMore": mais}
	if len(l) > 0 {
		out["nextPosition"] = l[len(l)-1].Position
	}
	return json1(out)
}

// Handler é o endereço MCP falso; sem o token certo responde 401.
func (t *T3Falso) Handler() http.Handler {
	srv := mcp.NewServer(&mcp.Implementation{Name: "t3-falso", Version: "prova"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "t3_thread_send", Description: "falso"}, t.enviar)
	mcp.AddTool(srv, &mcp.Tool{Name: "t3_thread_wait", Description: "falso"}, t.aguardar)
	mcp.AddTool(srv, &mcp.Tool{Name: "t3_thread_read", Description: "falso"}, t.ler)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+t.Token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func novaOrdem(n int, texto, codigo string, agora time.Time) Ordem {
	return Ordem{ID: fmt.Sprintf("exemplo-%d-%d", agora.Unix(), n), Texto: texto, Codigo: codigo, CriadaEm: agora}
}
