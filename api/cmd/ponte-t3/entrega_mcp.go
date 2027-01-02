package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/rede"
)

// Cliente MCP do T3. Os formatos de t3_thread_wait e t3_thread_read foram conferidos em 02/01/2027 em chamadas de leitura; o de
// t3_thread_send não foi, e por isso a ponte não depende dele (sem execução na resposta, ela é procurada na conversa).
// Os erros nunca repetem o endereço, que pode conter uma parte secreta.

type comToken struct{ token string }

func (c comToken) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+c.token)
	res, err := http.DefaultTransport.RoundTrip(r)
	if err == nil {
		res.Body = http.MaxBytesReader(nil, res.Body, tetoT3) // o SDK lê a resposta inteira na memória
	}
	return res, err
}

const tetoT3 = 8 << 20

type conversaMCP struct {
	s      *mcp.ClientSession
	thread string
}

var errT3 = errors.New("o T3 não respondeu como esperado")

func conectarT3(ctx context.Context, endereco, token string) (*mcp.ClientSession, error) {
	if _, err := conferirEndereco(endereco); err != nil {
		return nil, err
	}
	hc := rede.ClienteHostFixo(90 * time.Second) // uma espera do T3 leva até 45 s
	hc.Transport = comToken{token}
	hc.CheckRedirect = nil
	c := mcp.NewClient(&mcp.Implementation{Name: "nitrous-ponte", Version: "prova"}, nil)
	s, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endereco, HTTPClient: hc, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		return nil, errors.New("não foi possível conectar ao T3")
	}
	return s, nil
}

// ConectarConversa abre a sessão para a conversa escolhida na configuração local.
func ConectarConversa(endereco, token, thread string) func(context.Context) (Conversa, error) {
	return func(ctx context.Context) (Conversa, error) {
		s, err := conectarT3(ctx, endereco, token)
		if err != nil {
			return nil, err
		}
		return &conversaMCP{s: s, thread: thread}, nil
	}
}

func (c *conversaMCP) Close() error { return c.s.Close() }

// chamar executa uma ferramenta e lê o resultado. dst nil ignora o conteúdo.
func (c *conversaMCP) chamar(ctx context.Context, ferramenta string, args map[string]any, dst any) error {
	res, err := c.s.CallTool(ctx, &mcp.CallToolParams{Name: ferramenta, Arguments: args})
	if err != nil || res.IsError {
		return errT3
	}
	if dst == nil {
		return nil
	}
	return decodificar(res, dst)
}

// decodificar lê o resultado estruturado ou o texto em JSON.
func decodificar(res *mcp.CallToolResult, dst any) error {
	var bruto []byte
	if res.StructuredContent != nil {
		b, err := json.Marshal(res.StructuredContent)
		if err != nil {
			return errT3
		}
		bruto = b
	} else if len(res.Content) > 0 {
		t, ok := res.Content[0].(*mcp.TextContent)
		if !ok {
			return errT3
		}
		bruto = []byte(t.Text)
	}
	if json.Unmarshal(bruto, dst) != nil {
		return errT3
	}
	return nil
}

type item struct {
	ItemID        string `json:"itemId"`
	RunID         string `json:"runId"`
	Type          string `json:"type"`
	Text          string `json:"text"`
	Position      int    `json:"position"`
	TextTruncated bool   `json:"textTruncated"`
}

type pagina struct {
	Items        []item `json:"items"`
	NextPosition *int   `json:"nextPosition"`
	HasMore      bool   `json:"hasMore"`
}

func (c *conversaMCP) ler(ctx context.Context, args map[string]any) (pagina, error) {
	args["threadId"] = c.thread
	var p pagina
	err := c.chamar(ctx, "t3_thread_read", args, &p)
	return p, err
}

// percorrer visita os itens depois da posição, página por página, até «visitar» devolver true.
func (c *conversaMCP) percorrer(ctx context.Context, desde int, visitar func(item) bool) error {
	for range 200 {
		p, err := c.ler(ctx, map[string]any{"afterPosition": desde, "limit": 100, "maxCharsPerItem": 20000})
		if err != nil {
			return err
		}
		if slices.ContainsFunc(p.Items, visitar) || !p.HasMore || p.NextPosition == nil || *p.NextPosition <= desde {
			return nil
		}
		desde = *p.NextPosition
	}
	return errConversaLonga
}

func (c *conversaMCP) Posicao(ctx context.Context) (int, error) {
	p, err := c.ler(ctx, map[string]any{"limit": 1})
	if err != nil {
		return 0, err
	}
	pos := -1
	for _, i := range p.Items {
		pos = max(pos, i.Position)
	}
	return pos, nil
}

func (c *conversaMCP) Enviar(ctx context.Context, mensagem, chave string) (string, error) {
	res, err := c.s.CallTool(ctx, &mcp.CallToolParams{Name: "t3_thread_send", Arguments: map[string]any{
		"threadId": c.thread, "message": mensagem, "mode": "restart", "clientRequestId": "x" + chave}})
	if err != nil || res.IsError {
		return "", errT3
	}
	var out struct {
		RunID string `json:"runId"`
	}
	_ = decodificar(res, &out) // o envio já aconteceu: um resultado em outro formato não é falha de entrega
	return out.RunID, nil
}

func (c *conversaMCP) Achar(ctx context.Context, desde int, marca string) (string, bool, error) {
	run, achou := "", false
	err := c.percorrer(ctx, desde, func(i item) bool {
		// o T3 pode pôr um aviso de origem antes do texto, por isso «contém»
		if i.Type == "user_message" && strings.Contains(i.Text, marca) {
			run, achou = i.RunID, true
		}
		return achou
	})
	return run, achou, err
}

func (c *conversaMCP) Aguardar(ctx context.Context, run string) (string, bool, error) {
	var out struct {
		Status   string `json:"status"`
		TimedOut bool   `json:"timedOut"`
	}
	if err := c.chamar(ctx, "t3_thread_wait", map[string]any{"threadId": c.thread, "runId": run, "timeoutMs": 45000}, &out); err != nil {
		return "", false, err
	}
	// só um estado final conhecido encerra a ordem; qualquer outro continua aguardando
	return out.Status, slices.Contains([]string{"completed", "failed", "cancelled", "interrupted"}, out.Status), nil
}

func (c *conversaMCP) Resposta(ctx context.Context, desde int, run string) (string, error) {
	texto := ""
	err := c.percorrer(ctx, desde, func(i item) bool {
		if i.Type == "assistant_message" && i.RunID == run {
			texto = i.Text
		}
		return false
	})
	return texto, err
}
