package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
	"slices"
	"strings"
	"time"
)

// httpClient não segue redirecionamento: x-api-key e Authorization (com a chave do provedor) não vão para outro endereço (SEG-31).
var httpClient = &http.Client{Timeout: 120 * time.Second, CheckRedirect: rede.SemRedirecionar}

// clientePensando espera um raciocínio longo na chamada inteira (IA-ESFORCO-62), com o mesmo prazo do fluxo.
var clientePensando = &http.Client{Timeout: prazoFluxoPensando, CheckRedirect: rede.SemRedirecionar}

func clienteDe(e Esforco) *http.Client {
	if e.Pensa() {
		return clientePensando
	}
	return httpClient
}

func post(ctx context.Context, url string, headers map[string]string, body any, out any) error {
	return postCom(ctx, httpClient, url, headers, body, out)
}

func postCom(ctx context.Context, cliente *http.Client, url string, headers map[string]string, body any, out any) error {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := cliente.Do(req)
	if err != nil {
		return fmt.Errorf("provedor de IA indisponível: %w", err)
	}
	defer res.Body.Close()
	raw, err := rede.LerResposta(res, 8<<20)
	if err != nil {
		return fmt.Errorf("resposta do provedor de IA: %w", err)
	}
	if res.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		msg = texto.LimitarBytes(msg, 300)
		return fmt.Errorf("provedor de IA respondeu %d: %s", res.StatusCode, msg)
	}
	return json.Unmarshal(raw, out)
}

// ================= Anthropic (Claude) — Messages API =================

// block é um bloco de conteúdo da Messages API.
type block map[string]any

// cacheEfemero é o ponto de cache de 5 minutos (o mais barato de gravar; cada leitura renova o prazo).
var cacheEfemero = map[string]any{"type": "ephemeral"}

// marcarCache põe o ponto de cache no último bloco da conversa e, depois dele, o contexto volátil junto da pergunta atual (IA-V2-02).
// A pergunta atual é a última mensagem da pessoa antes da primeira rodada de ferramenta: o contexto fica sempre nela, então as rodadas
// seguintes só acrescentam mensagens (a Anthropic exige o histórico intacto para aceitar de volta o raciocínio).
func marcarCache(msgs []map[string]any, req Request) {
	if n := len(msgs); n > 0 {
		if bs, ok := msgs[n-1]["content"].([]block); ok && len(bs) > 0 {
			bs[len(bs)-1]["cache_control"] = cacheEfemero
		}
	}
	if req.Contexto == "" {
		return
	}
	pergunta := -1
	for i, m := range msgs {
		bs, ok := m["content"].([]block)
		if !ok { // mensagem do assistente
			if temFerramenta(m["content"]) {
				break
			}
			continue
		}
		if m["role"] == "user" && len(bs) > 0 && bs[0]["type"] != "tool_result" {
			pergunta = i
		}
	}
	if pergunta >= 0 {
		bs := msgs[pergunta]["content"].([]block)
		msgs[pergunta]["content"] = append(bs, block{"type": "text", "text": strings.TrimSpace(req.Contexto)})
	}
}

// temFerramenta diz se o conteúdo de uma mensagem do assistente pede ferramenta.
func temFerramenta(conteudo any) bool {
	bs, _ := conteudo.([]any)
	for _, b := range bs {
		if x, ok := b.(block); ok && x["type"] == "tool_use" {
			return true
		}
	}
	return false
}

type Anthropic struct {
	APIKey, Model, BaseURL string
}

func (a *Anthropic) Name() string         { return "anthropic" }
func (a *Anthropic) DefaultModel() string { return a.Model }
func (a *Anthropic) LeImagem() bool       { return true }
func (a *Anthropic) LePDF() bool          { return true }

// montar monta o corpo da Messages API (igual para a resposta inteira e para a em tempo real).
func (a *Anthropic) montar(req Request) map[string]any {
	model := req.Model
	if model == "" {
		model = a.Model
	}
	maxTok := req.MaxTokens
	if maxTok == 0 {
		maxTok = 2048
	}
	var msgs []map[string]any
	for _, m := range req.Messages {
		switch m.Role {
		case User:
			var bs []block
			for _, an := range m.Anexos {
				tipo := "image"
				if an.PDF() {
					tipo = "document"
				}
				bs = append(bs, block{"type": tipo, "source": map[string]any{"type": "base64", "media_type": an.MediaType, "data": base64.StdEncoding.EncodeToString(an.Data)}})
			}
			bs = append(bs, block{"type": "text", "text": m.Content})
			msgs = append(msgs, map[string]any{"role": "user", "content": bs})
		case Assistant:
			var bs []any
			if len(m.Compactacao) > 0 {
				bs = append(bs, m.Compactacao)
			}
			// Blocos de raciocínio voltam intactos e antes de tudo: a Anthropic recusa a rodada de ferramenta sem eles (IA-V2-11).
			if len(m.Bruto) > 0 {
				var brutos []json.RawMessage
				if json.Unmarshal(m.Bruto, &brutos) == nil {
					for _, b := range brutos {
						bs = append(bs, b)
					}
				}
			}
			if m.Content != "" {
				bs = append(bs, block{"type": "text", "text": m.Content})
			}
			for _, c := range m.ToolCalls {
				var input any = map[string]any{}
				if len(c.Args) > 0 {
					_ = json.Unmarshal(c.Args, &input)
				}
				bs = append(bs, block{"type": "tool_use", "id": c.ID, "name": c.Name, "input": input})
			}
			if len(bs) == 0 {
				continue // a Anthropic recusa «content: []»: mensagem do assistente sem texto nem ferramenta não vai
			}
			msgs = append(msgs, map[string]any{"role": "assistant", "content": bs})
		case ToolRole:
			b := block{"type": "tool_result", "tool_use_id": m.ToolCallID, "content": m.Content}
			// resultados consecutivos de ferramentas vão na mesma mensagem de usuário
			if n := len(msgs); n > 0 && msgs[n-1]["role"] == "user" {
				if bs, ok := msgs[n-1]["content"].([]block); ok && len(bs) > 0 && bs[0]["type"] == "tool_result" {
					msgs[n-1]["content"] = append(bs, b)
					continue
				}
			}
			msgs = append(msgs, map[string]any{"role": "user", "content": []block{b}})
		}
	}
	body := map[string]any{"model": model, "max_tokens": maxTok, "messages": msgs}
	if req.Compactar {
		body["compaction"] = block{"type": "summarize"}
	}
	ferramentas := req.Tools
	if req.Cache {
		// A ordem das ferramentas faz parte do prefixo do cache: por nome, não muda com a ordem em que o servidor as registrou.
		ferramentas = slices.Clone(req.Tools)
		slices.SortStableFunc(ferramentas, func(a, b Tool) int { return strings.Compare(a.Name, b.Name) })
		// Ponto de cache no fim do system: cobre as ferramentas (que vêm antes) e o texto fixo.
		if req.System != "" {
			body["system"] = []block{{"type": "text", "text": req.System, "cache_control": cacheEfemero}}
		}
		marcarCache(msgs, req)
	} else if s := req.System + req.Contexto; s != "" {
		body["system"] = s
	}
	if len(ferramentas) > 0 {
		adiada := temFerramentaAdiada(ferramentas)
		ts := make([]map[string]any, 0, len(ferramentas)+1)
		if adiada {
			// IA-V2-01: buscador nativo da Anthropic sobre as ferramentas com defer_loading.
			ts = append(ts, map[string]any{"type": "tool_search_tool_bm25_20251119", "name": "tool_search_tool_bm25"})
		}
		for _, t := range ferramentas {
			m := map[string]any{"name": t.Name, "description": t.Description, "input_schema": t.Schema}
			if t.DeferLoading {
				m["defer_loading"] = true
			}
			ts = append(ts, m)
		}
		body["tools"] = ts
	}
	aplicarEsforcoAnthropic(body, model, req.Esforco)
	return body
}

func temFerramentaAdiada(tools []Tool) bool {
	for _, t := range tools {
		if t.DeferLoading {
			return true
		}
	}
	return false
}

func (a *Anthropic) url() string {
	base := a.BaseURL
	if base == "" {
		base = "https://api.anthropic.com"
	}
	return strings.TrimRight(base, "/") + "/v1/messages"
}

func (a *Anthropic) cabecalhos(req Request) map[string]string {
	h := map[string]string{"x-api-key": a.APIKey, "anthropic-version": "2023-06-01"}
	var betas []string
	if req.Compactar || (len(req.Messages) > 0 && len(req.Messages[0].Compactacao) > 0) {
		betas = append(betas, "compact-2026-09-04")
	}
	if temFerramentaAdiada(req.Tools) {
		betas = append(betas, "advanced-tool-use-2025-11-20")
	}
	if len(betas) > 0 {
		h["anthropic-beta"] = strings.Join(betas, ",")
	}
	return h
}

func (a *Anthropic) Chat(ctx context.Context, req Request) (Response, error) {
	body := a.montar(req)
	type usoAnthropic struct {
		In           int            `json:"input_tokens"`
		Out          int            `json:"output_tokens"`
		CacheLeitura int            `json:"cache_read_input_tokens"`
		CacheCriacao int            `json:"cache_creation_input_tokens"`
		Iteracoes    []usoAnthropic `json:"iterations"`
	}
	var out struct {
		Model      string `json:"model"`
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type       string          `json:"type"`
			Resumo     json.RawMessage `json:"content"`
			Assinatura string          `json:"signature"`
			Text       string          `json:"text"`
			ID         string          `json:"id"`
			Name       string          `json:"name"`
			Input      json.RawMessage `json:"input"`
		} `json:"content"`
		Usage usoAnthropic `json:"usage"`
	}
	var cru struct {
		Content []json.RawMessage `json:"content"`
	}
	var resposta json.RawMessage
	if err := postCom(ctx, clienteDe(req.Esforco), a.url(), a.cabecalhos(req), body, &resposta); err != nil {
		return Response{}, err
	}
	if err := json.Unmarshal(resposta, &out); err != nil {
		return Response{}, err
	}
	if err := json.Unmarshal(resposta, &cru); err != nil {
		return Response{}, err
	}
	// A Anthropic não soma o cache em input_tokens; o razão espera a entrada total e, dentro dela, a parte lida do cache (mais barata)
	// e a parte gravada nele (mais cara, IA-V2-02).
	r := Response{Model: out.Model, Usage: Usage{InputTokens: out.Usage.In + out.Usage.CacheLeitura + out.Usage.CacheCriacao, OutputTokens: out.Usage.Out, CachedTokens: out.Usage.CacheLeitura, CacheWriteTokens: out.Usage.CacheCriacao}}
	if req.Compactar {
		// A compactação cobra a iteração, sem uma resposta comum no nível superior.
		for _, u := range out.Usage.Iteracoes {
			r.Usage.InputTokens += u.In + u.CacheLeitura + u.CacheCriacao
			r.Usage.OutputTokens += u.Out
			r.Usage.CachedTokens += u.CacheLeitura
			r.Usage.CacheWriteTokens += u.CacheCriacao
		}
		if out.StopReason == "compaction" && len(out.Content) == 1 && out.Content[0].Type == "compaction" && out.Content[0].Assinatura != "" {
			var resumo string
			if err := json.Unmarshal(out.Content[0].Resumo, &resumo); err == nil {
				r.Text = resumo
			}
			r.Bruto = cru.Content[0]
		}
		return r, nil
	}
	var txt []string
	var raciocinio []json.RawMessage
	for i, c := range out.Content {
		switch c.Type {
		case "text":
			txt = append(txt, c.Text)
		case "tool_use":
			r.ToolCalls = append(r.ToolCalls, ToolCall{ID: c.ID, Name: c.Name, Args: c.Input})
		case "thinking", "redacted_thinking", "server_tool_use", "tool_search_tool_result":
			if i < len(cru.Content) {
				raciocinio = append(raciocinio, cru.Content[i]) // volta sem mudança na próxima rodada do laço
			}
		}
	}
	r.Text = strings.Join(txt, "\n")
	if len(raciocinio) > 0 && len(r.ToolCalls) > 0 {
		r.Bruto, _ = json.Marshal(raciocinio)
	}
	// Com esforço escolhido, o corte sem texto é o raciocínio que ocupou o limite: a chamada foi cobrada (ErrSemEspaco leva o uso).
	if out.StopReason == "max_tokens" && strings.TrimSpace(r.Text) == "" && len(r.ToolCalls) == 0 && EsforcoEfetivo(ProvedorAnthropic, or(req.Model, a.Model), req.Esforco) != "" {
		return r, ErrSemEspaco
	}
	// Recusa, ou corte por max_tokens sem nenhum texto: não há o que mostrar. O erro libera a reserva do razão (provedorComTeto cancela).
	if out.StopReason == "refusal" || (out.StopReason == "max_tokens" && strings.TrimSpace(r.Text) == "" && len(r.ToolCalls) == 0) {
		return Response{}, ErrSemResposta
	}
	return r, nil
}

// ================= Compatível com OpenAI (ChatGPT, DeepSeek, OpenCode Go) =================

// OpenAICompat fala o formato Chat Completions, usado pela OpenAI e por provedores compatíveis.
type OpenAICompat struct {
	ID, APIKey, Model, BaseURL string
	Imagens                    bool // o modelo configurado lê imagens (image_url); PDF nunca
}

func (o *OpenAICompat) Name() string         { return o.ID }
func (o *OpenAICompat) DefaultModel() string { return o.Model }
func (o *OpenAICompat) LeImagem() bool       { return o.Imagens }
func (o *OpenAICompat) LePDF() bool          { return false }

// montar monta o corpo do Chat Completions (igual para a resposta inteira e para a em tempo real).
func (o *OpenAICompat) montar(req Request) map[string]any {
	model := req.Model
	if model == "" {
		model = o.Model
	}
	var msgs []map[string]any
	if s := req.System + req.Contexto; s != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": s})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case User:
			if len(m.Anexos) > 0 && o.Imagens {
				partes := []map[string]any{}
				for _, an := range m.Anexos {
					if an.PDF() {
						continue
					}
					partes = append(partes, map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:" + an.MediaType + ";base64," + base64.StdEncoding.EncodeToString(an.Data)}})
				}
				partes = append(partes, map[string]any{"type": "text", "text": m.Content})
				msgs = append(msgs, map[string]any{"role": "user", "content": partes})
				continue
			}
			msgs = append(msgs, map[string]any{"role": "user", "content": m.Content})
		case Assistant:
			x := map[string]any{"role": "assistant", "content": m.Content}
			// IA-ESFORCO-62: com ferramentas no modo de raciocínio, a DeepSeek exige o reasoning_content em todas as respostas anteriores, até
			// nas do histórico (que não o guardam: vai vazio). https://api-docs.deepseek.com/guides/thinking_mode
			if _, ok := esforcoDeepSeek(o.ID, model, req.Esforco); ok && req.Esforco.Pensa() {
				var pensado string
				if len(m.Bruto) > 0 {
					_ = json.Unmarshal(m.Bruto, &pensado) // o Bruto de outro provedor não é texto: fica vazio
				}
				x["reasoning_content"] = pensado
			}
			if len(m.ToolCalls) > 0 {
				var tcs []map[string]any
				for _, c := range m.ToolCalls {
					args := string(c.Args)
					if args == "" {
						args = "{}"
					}
					tcs = append(tcs, map[string]any{"id": c.ID, "type": "function", "function": map[string]any{"name": c.Name, "arguments": args}})
				}
				x["tool_calls"] = tcs
			}
			msgs = append(msgs, x)
		case ToolRole:
			msgs = append(msgs, map[string]any{"role": "tool", "tool_call_id": m.ToolCallID, "content": m.Content})
		}
	}
	body := map[string]any{"model": model, "messages": msgs}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	if len(req.Tools) > 0 {
		var ts []map[string]any
		for _, t := range req.Tools {
			ts = append(ts, map[string]any{"type": "function", "function": map[string]any{"name": t.Name, "description": t.Description, "parameters": t.Schema}})
		}
		body["tools"] = ts
	}
	if v, ok := esforcoDeepSeek(o.ID, model, req.Esforco); ok {
		body["reasoning_effort"] = v
	}
	return body
}

// pensadoBruto guarda o raciocínio para a próxima rodada do laço (Message.Bruto).
func pensadoBruto(pensado string) json.RawMessage {
	if pensado == "" {
		return nil
	}
	b, _ := json.Marshal(pensado)
	return b
}

// semResposta é o corte por tamanho sem texto nem ferramenta.
func semResposta(fim string, r Response) bool {
	return fim == "length" && strings.TrimSpace(r.Text) == "" && len(r.ToolCalls) == 0
}

func (o *OpenAICompat) Chat(ctx context.Context, req Request) (Response, error) {
	body := o.montar(req)
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Fim     string `json:"finish_reason"`
			Message struct {
				Content   string `json:"content"`
				Pensado   string `json:"reasoning_content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			In    int `json:"prompt_tokens"`
			Out   int `json:"completion_tokens"`
			Cache int `json:"prompt_cache_hit_tokens"` // DeepSeek: a parte da entrada que veio do cache
		} `json:"usage"`
	}
	if err := postCom(ctx, clienteDe(req.Esforco), strings.TrimRight(o.BaseURL, "/")+"/chat/completions", map[string]string{"Authorization": "Bearer " + o.APIKey}, body, &out); err != nil {
		return Response{}, err
	}
	if len(out.Choices) == 0 {
		return Response{}, fmt.Errorf("provedor %s não devolveu resposta", o.ID)
	}
	m := out.Choices[0].Message
	r := Response{Text: m.Content, Model: out.Model, Usage: Usage{InputTokens: out.Usage.In, OutputTokens: out.Usage.Out, CachedTokens: out.Usage.Cache}}
	for _, c := range m.ToolCalls {
		r.ToolCalls = append(r.ToolCalls, ToolCall{ID: c.ID, Name: c.Function.Name, Args: json.RawMessage(c.Function.Arguments)})
	}
	if _, ok := esforcoDeepSeek(o.ID, or(req.Model, o.Model), req.Esforco); ok {
		r.Bruto = pensadoBruto(m.Pensado)
		if semResposta(out.Choices[0].Fim, r) {
			return r, ErrSemEspaco
		}
	}
	return r, nil
}

// ================= Montagem a partir da configuração =================

type Config struct {
	Default string

	AnthropicKey, AnthropicModel, AnthropicBaseURL string
	OpenAIKey, OpenAIModel, OpenAIBaseURL          string
	DeepSeekKey, DeepSeekModel, DeepSeekBaseURL    string
	OpenCodeKey, OpenCodeModel, OpenCodeBaseURL    string

	// Provedor escolhe, por ambiente, o provedor do Assistente e dos canais que falam por ele (WhatsApp, Telegram, voz, resumo):
	// «deepseek» (padrão; vazio vale o mesmo) ou «anthropic» (IA-V2-11, só para testar). A chave da Anthropic vem só do ambiente.
	Provedor string

	// Fake troca a DeepSeek (ou, com Provedor «anthropic», a Anthropic) por um provedor de regras fixas (testes E2E; a configuração recusa em produção).
	Fake bool
	// Leitura de imagem (LX-09): o chat do DeepSeek e o do OpenCode Go só leem texto até o Rafael apontar um modelo de visão.
	// Ligue com NITROUS_AI_DEEPSEEK_VISAO=1 (e o modelo de visão em NITROUS_AI_DEEPSEEK_MODEL) ou NITROUS_AI_OPENCODE_VISAO=1.
	DeepSeekVisao, OpenCodeVisao bool
	// Provedor do monitor de preços (vazio = deepseek, se configurado, senão o padrão).
	MonitorProvedor string
	// MonitorFalso troca a IA do monitor de preços por um leitor falso (E2E; nunca em produção).
	MonitorFalso bool
}

func or(v, def string) string {
	if v != "" {
		return v
	}
	return def
}

// FromConfig registra só os provedores que têm chave configurada.
func FromConfig(c Config) *Registry {
	r := NewRegistry(or(c.Default, "anthropic"))
	r.ia, _ = ProvedorIADe(c.Provedor)
	r.iaDefinido = strings.TrimSpace(c.Provedor) != ""
	if c.Fake && r.ia == ProvedorAnthropic {
		r.Add(Fake{ID: ProvedorAnthropic}, "Claude (teste)")
	} else if c.AnthropicKey != "" {
		r.Add(&Anthropic{APIKey: c.AnthropicKey, Model: or(c.AnthropicModel, ModeloAnthropicChat), BaseURL: c.AnthropicBaseURL}, "Claude (Anthropic)")
	}
	if c.OpenAIKey != "" {
		r.Add(&OpenAICompat{ID: "openai", Imagens: true, APIKey: c.OpenAIKey, Model: or(c.OpenAIModel, "gpt-5-mini"), BaseURL: or(c.OpenAIBaseURL, "https://api.openai.com/v1")}, "ChatGPT (OpenAI)")
	}
	if c.Fake && r.ia != ProvedorAnthropic {
		r.Add(Fake{}, "DeepSeek (teste)")
	} else if c.DeepSeekKey != "" {
		r.Add(&OpenAICompat{ID: "deepseek", Imagens: c.DeepSeekVisao, APIKey: c.DeepSeekKey, Model: or(c.DeepSeekModel, "deepseek-chat"), BaseURL: or(c.DeepSeekBaseURL, "https://api.deepseek.com/v1")}, "DeepSeek")
	}
	if c.OpenCodeKey != "" && c.OpenCodeBaseURL != "" {
		r.Add(&OpenAICompat{ID: "opencode", Imagens: c.OpenCodeVisao, APIKey: c.OpenCodeKey, Model: c.OpenCodeModel, BaseURL: c.OpenCodeBaseURL}, "OpenCode Go")
	}
	return r
}
