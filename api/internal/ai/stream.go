package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

// IA-V2-05: resposta em tempo real. Um provedor que sabe falar em fluxo implementa Streamer; o laço do agente (RunVerifiedObs) avisa o Observador
// de cada pedaço de texto e de cada ferramenta. A resposta final é a mesma da chamada inteira: o fluxo só adianta o que a pessoa vê.

// Observador acompanha o laço do agente. Qualquer campo pode ficar nulo.
type Observador struct {
	Texto      func(delta string) // pedaço da resposta, na ordem em que o provedor o produz
	Ferramenta func(nome string)  // uma ferramenta vai rodar
	Limpar     func()             // o texto mostrado até aqui não vale mais (a rodada pediu ferramentas ou a resposta foi corrigida)
}

// Streamer é o provedor que entrega o texto aos poucos. Se o contexto for cancelado no meio, devolve o que já chegou (texto e os tokens conhecidos)
// junto do erro do contexto, para o razão acertar o que o provedor de fato cobrou.
type Streamer interface {
	ChatStream(ctx context.Context, req Request, onTexto func(string)) (Response, error)
}

// clienteFluxo não tem prazo total (o fluxo pode durar mais que uma chamada comum); quem chama limita pelo contexto.
var clienteFluxo = &http.Client{CheckRedirect: rede.SemRedirecionar}

// ErrFluxoCortado marca a queda da conexão ou o fim do prazo depois que o provedor já tinha recebido o pedido: ele cobra o que gerou, então
// quem controla o gasto não devolve a reserva. Recusa (status diferente de 2xx) e falha de conexão não levam a marca.
var ErrFluxoCortado = errors.New("a resposta do provedor de IA foi cortada")

// prazoDoFluxo é o tempo total de um fluxo; o raciocínio longo tem mais.
func prazoDoFluxo(e Esforco) time.Duration {
	if e.Pensa() {
		return prazoFluxoPensando
	}
	return prazoFluxo
}

// prazoFluxoPensando cobre um raciocínio longo (IA-ESFORCO-62); fica abaixo da validade da reserva no razão (10 minutos).
const (
	prazoFluxo         = 3 * time.Minute
	prazoFluxoPensando = 5 * time.Minute
)

// postarFluxo envia o corpo e entrega cada evento SSE («event:» e «data:») a quem chamou, até o fim do fluxo.
func postarFluxo(ctx context.Context, url string, headers map[string]string, body any, esforco Esforco, evento func(nome, dados string) error) error {
	ctx, cancela := context.WithTimeout(ctx, prazoDoFluxo(esforco))
	defer cancela()
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := clienteFluxo.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) { // o pedido saiu e o prazo acabou antes da resposta
			return fmt.Errorf("%w: %w", ErrFluxoCortado, err)
		}
		return fmt.Errorf("provedor de IA indisponível: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		raw, _ := rede.LerCorpo(res.Body, 4096) // corpo maior vem vazio: só serve para a mensagem
		return fmt.Errorf("provedor de IA respondeu %d: %s", res.StatusCode, texto.LimitarBytes(strings.TrimSpace(string(raw)), 300))
	}
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var nome string
	var dados []string
	despachar := func() error {
		if len(dados) == 0 {
			nome = ""
			return nil
		}
		d, n := strings.Join(dados, "\n"), nome
		nome, dados = "", nil
		return evento(n, d)
	}
	for sc.Scan() {
		linha := sc.Text()
		switch {
		case linha == "":
			if err := despachar(); err != nil {
				return err
			}
		case strings.HasPrefix(linha, ":"):
		case strings.HasPrefix(linha, "event:"):
			nome = strings.TrimSpace(strings.TrimPrefix(linha, "event:"))
		case strings.HasPrefix(linha, "data:"):
			dados = append(dados, strings.TrimPrefix(strings.TrimPrefix(linha, "data:"), " "))
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("%w: %w", ErrFluxoCortado, err)
	}
	return despachar()
}

// errFimDoFluxo para a leitura sem erro (o «[DONE]» da OpenAI).
var errFimDoFluxo = fmt.Errorf("fim do fluxo")

// ---------- Compatível com OpenAI ----------

func (o *OpenAICompat) ChatStream(ctx context.Context, req Request, onTexto func(string)) (Response, error) {
	body := o.montar(req)
	body["stream"] = true
	body["stream_options"] = map[string]any{"include_usage": true}
	enviado, _ := o.modeloEnviado(req)
	r := Response{Model: enviado}
	type chamada struct{ id, nome, args string }
	var chamadas []*chamada
	var texto, pensado strings.Builder
	var fim string
	var gerado int // bytes de raciocínio e de argumentos recebidos: o provedor cobra, mesmo que o fluxo não termine
	_, comEsforco := esforcoDeepSeek(o.ID, r.Model, req.Esforco)
	err := postarFluxo(ctx, strings.TrimRight(o.BaseURL, "/")+"/chat/completions", map[string]string{"Authorization": "Bearer " + o.APIKey}, body, req.Esforco, func(_, dados string) error {
		if strings.TrimSpace(dados) == "[DONE]" {
			return errFimDoFluxo
		}
		var c struct {
			Model   string `json:"model"`
			Choices []struct {
				Fim   string `json:"finish_reason"`
				Delta struct {
					Content   string `json:"content"`
					Pensado   string `json:"reasoning_content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				In    int `json:"prompt_tokens"`
				Out   int `json:"completion_tokens"`
				Cache int `json:"prompt_cache_hit_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(dados), &c) != nil {
			return nil
		}
		if c.Model != "" {
			r.Model = c.Model
		}
		if c.Usage != nil {
			r.Usage = Usage{InputTokens: c.Usage.In, OutputTokens: c.Usage.Out, CachedTokens: c.Usage.Cache}
		}
		for _, ch := range c.Choices {
			if ch.Fim != "" {
				fim = ch.Fim
			}
			gerado += len(ch.Delta.Pensado)
			if comEsforco {
				pensado.WriteString(ch.Delta.Pensado) // só volta ao provedor; nunca sai daqui para a tela
			}
			if ch.Delta.Content != "" {
				texto.WriteString(ch.Delta.Content)
				if onTexto != nil {
					onTexto(ch.Delta.Content)
				}
			}
			for _, tc := range ch.Delta.ToolCalls {
				for len(chamadas) <= tc.Index {
					chamadas = append(chamadas, &chamada{})
				}
				x := chamadas[tc.Index]
				if tc.ID != "" {
					x.id = tc.ID
				}
				x.nome += tc.Function.Name
				x.args += tc.Function.Arguments
				gerado += len(tc.Function.Arguments)
			}
		}
		return nil
	})
	r.Text = texto.String()
	for _, c := range chamadas {
		r.ToolCalls = append(r.ToolCalls, ToolCall{ID: c.id, Name: c.nome, Args: json.RawMessage(c.args)})
	}
	r.Bruto = pensadoBruto(pensado.String())
	if err != nil && err != errFimDoFluxo {
		if r.Usage.OutputTokens == 0 {
			r.Usage.OutputTokens = (len(r.Text) + gerado) / 3 // o provedor só informa o uso no fim do fluxo
		}
		return r, err
	}
	if comEsforco && semResposta(fim, r) {
		return r, ErrSemEspaco
	}
	return r, nil
}

// ---------- Anthropic ----------

func (a *Anthropic) ChatStream(ctx context.Context, req Request, onTexto func(string)) (Response, error) {
	body := a.montar(req)
	body["stream"] = true
	r := Response{}
	type bloco struct {
		tipo, id, nome string
		conteudo       strings.Builder // texto, raciocínio ou o JSON parcial dos argumentos
		assinatura     string
		inicio         json.RawMessage // o bloco como veio no início (redacted_thinking chega inteiro)
	}
	blocos := map[int]*bloco{}
	var ordem []int
	var texto strings.Builder
	var parada string
	comEsforco := EsforcoEfetivo(ProvedorAnthropic, or(req.Model, a.Model), req.Esforco) != ""
	err := postarFluxo(ctx, a.url(), a.cabecalhos(req), body, req.Esforco, func(_, dados string) error {
		var e struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message struct {
				Model string `json:"model"`
				Usage struct {
					In           int `json:"input_tokens"`
					Out          int `json:"output_tokens"`
					CacheLeitura int `json:"cache_read_input_tokens"`
					CacheCriacao int `json:"cache_creation_input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			ContentBlock json.RawMessage `json:"content_block"`
			Delta        struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Usage struct {
				Out int `json:"output_tokens"`
			} `json:"usage"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(dados), &e) != nil {
			return nil
		}
		switch e.Type {
		case "message_start":
			u := e.Message.Usage
			r.Model = e.Message.Model
			// A Anthropic não soma o cache em input_tokens; o razão espera a entrada total (veja Chat).
			r.Usage = Usage{InputTokens: u.In + u.CacheLeitura + u.CacheCriacao, OutputTokens: u.Out, CachedTokens: u.CacheLeitura, CacheWriteTokens: u.CacheCriacao}
		case "content_block_start":
			var cb struct{ Type, ID, Name string }
			if err := json.Unmarshal(e.ContentBlock, &cb); err != nil {
				return err
			}
			blocos[e.Index] = &bloco{tipo: cb.Type, id: cb.ID, nome: cb.Name, inicio: e.ContentBlock}
			ordem = append(ordem, e.Index)
			if cb.Type == "text" && texto.Len() > 0 { // a chamada inteira junta os blocos de texto com quebra de linha
				texto.WriteString("\n")
				if onTexto != nil {
					onTexto("\n")
				}
			}
		case "content_block_delta":
			b := blocos[e.Index]
			if b == nil {
				return nil
			}
			switch e.Delta.Type {
			case "text_delta":
				b.conteudo.WriteString(e.Delta.Text)
				if b.tipo == "text" && e.Delta.Text != "" {
					texto.WriteString(e.Delta.Text)
					if onTexto != nil {
						onTexto(e.Delta.Text)
					}
				}
			case "input_json_delta":
				b.conteudo.WriteString(e.Delta.PartialJSON)
			case "thinking_delta":
				b.conteudo.WriteString(e.Delta.Thinking)
			case "signature_delta":
				b.assinatura += e.Delta.Signature
			}
		case "message_delta":
			if e.Delta.StopReason != "" {
				parada = e.Delta.StopReason
			}
			r.Usage.OutputTokens = e.Usage.Out
		case "error":
			return fmt.Errorf("provedor de IA: %s", texto2(e.Error.Message))
		}
		return nil
	})
	r.Text = texto.String()
	var raciocinio []json.RawMessage
	for _, i := range ordem {
		b := blocos[i]
		switch b.tipo {
		case "tool_use":
			args := b.conteudo.String()
			if strings.TrimSpace(args) == "" {
				args = "{}"
			}
			r.ToolCalls = append(r.ToolCalls, ToolCall{ID: b.id, Name: b.nome, Args: json.RawMessage(args)})
		case "thinking":
			raw, _ := json.Marshal(map[string]string{"type": "thinking", "thinking": b.conteudo.String(), "signature": b.assinatura})
			raciocinio = append(raciocinio, raw)
		case "redacted_thinking", "tool_search_tool_result":
			raciocinio = append(raciocinio, b.inicio)
		case "server_tool_use":
			if args := strings.TrimSpace(b.conteudo.String()); args != "" {
				raw, _ := json.Marshal(map[string]any{"type": "server_tool_use", "id": b.id, "name": b.nome, "input": json.RawMessage(args)})
				raciocinio = append(raciocinio, raw)
			} else {
				raciocinio = append(raciocinio, b.inicio)
			}
		}
	}
	if len(raciocinio) > 0 && len(r.ToolCalls) > 0 {
		r.Bruto, _ = json.Marshal(raciocinio)
	}
	if err != nil {
		var gerado int // texto, raciocínio e argumentos recebidos; o «message_start» informa só o primeiro token de saída
		for _, b := range blocos {
			gerado += b.conteudo.Len()
		}
		r.Usage.OutputTokens = max(r.Usage.OutputTokens, gerado/3)
		return r, err
	}
	if comEsforco && parada == "max_tokens" && strings.TrimSpace(r.Text) == "" && len(r.ToolCalls) == 0 {
		return r, ErrSemEspaco
	}
	if parada == "refusal" || (parada == "max_tokens" && strings.TrimSpace(r.Text) == "" && len(r.ToolCalls) == 0) {
		return Response{}, ErrSemResposta
	}
	return r, nil
}

func texto2(s string) string { return texto.LimitarBytes(s, 300) }
