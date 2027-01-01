// Package ai é a camada única de IA do Nitrous: uma interface para vários provedores
// (Claude/Anthropic, ChatGPT/OpenAI, DeepSeek e OpenCode Go) e um laço de agente que usa
// as mesmas ferramentas do servidor MCP. Os módulos nunca falam direto com um provedor.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

type Role string

const (
	User      Role = "user"
	Assistant Role = "assistant"
	ToolRole  Role = "tool"
)

type ToolCall struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

// Anexo é uma imagem ou um PDF que acompanha a mensagem do usuário (leitura de encartes, LX-09). Só provedores com Visao() o aceitam.
type Anexo struct {
	MediaType string `json:"media_type"` // image/jpeg, image/png, image/webp ou application/pdf
	Data      []byte `json:"-"`
}

func (a Anexo) PDF() bool { return a.MediaType == "application/pdf" }

type Message struct {
	Compactacao json.RawMessage `json:"-"` // bloco assinado antes das mensagens recentes
	Role        Role            `json:"role"`
	Content     string          `json:"content,omitempty"`
	Anexos      []Anexo         `json:"anexos,omitempty"`       // só na mensagem do usuário
	ToolCalls   []ToolCall      `json:"tool_calls,omitempty"`   // quando o assistente pede ferramentas
	ToolCallID  string          `json:"tool_call_id,omitempty"` // resposta de uma ferramenta
	// Bruto são blocos opacos do provedor que precisam voltar sem mudança na rodada seguinte (os blocos de raciocínio da Anthropic, IA-V2-11, e o
	// reasoning_content da DeepSeek com esforço escolhido, IA-ESFORCO-62). Só ficam na memória do pedido: nunca vão para o banco nem para o log.
	// Só o adaptador do provedor que os gerou os lê; os demais ignoram.
	Bruto json.RawMessage `json:"-"`
}

// ErrSemResposta é o erro tipado de um provedor que recusou o pedido ou parou sem produzir texto (Anthropic: stop_reason «refusal»,
// ou «max_tokens» sem texto). O texto já é a mensagem amigável que o Assistente mostra.
var ErrSemResposta = errors.New("O assistente não pôde responder a esse pedido.")

// Tool descreve uma ferramenta para o modelo (nome, descrição e JSON Schema dos argumentos).
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
	// DeferLoading marca a ferramenta para carga sob demanda na Anthropic (IA-V2-01): fica fora da janela inicial até o buscador nativo a carregar.
	DeferLoading bool `json:"-"`
}

type Request struct {
	Model     string
	System    string // parte estável do prompt: igual em toda pergunta do mesmo canal
	Messages  []Message
	Tools     []Tool
	MaxTokens int

	// Contexto é a parte volátil da pergunta atual (a tela em que a pessoa está). Sem cache, vai no fim do system, como sempre foi;
	// com Cache, a Anthropic o põe depois do último ponto de cache (IA-V2-02).
	Contexto string
	// Cache marca os pontos de cache de prompt (IA-V2-02). Só o adaptador da Anthropic usa; os demais mandam o mesmo corpo de antes.
	// Ligue só onde o prefixo se repete (conversa com ferramentas): gravar no cache custa mais que a entrada comum.
	Cache     bool
	Compactar bool // IA-V2-03: chamada dedicada de compactação da Anthropic

	// Esforco é o nível de raciocínio escolhido pela empresa (IA-ESFORCO-62). Vazio não manda nada ao provedor.
	Esforco Esforco
}

type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	// CachedTokens é a parte da entrada que o provedor serviu do cache (mais barata): a DeepSeek e a Anthropic informam.
	CachedTokens int `json:"cached_tokens,omitempty"`
	// CacheWriteTokens é a parte da entrada gravada no cache (mais cara que a entrada comum); só a Anthropic informa.
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
}

type Response struct {
	Text      string          `json:"text"`
	ToolCalls []ToolCall      `json:"tool_calls,omitempty"`
	Model     string          `json:"model"`
	Usage     Usage           `json:"usage"`
	Bruto     json.RawMessage `json:"-"` // veja Message.Bruto
}

// Provider é implementado por cada provedor de IA.
type Provider interface {
	Name() string
	DefaultModel() string
	Chat(ctx context.Context, req Request) (Response, error)
}

// Visao é implementado por quem lê imagens (e PDFs) na mensagem. Quem não implementa só recebe texto.
type Visao interface {
	LeImagem() bool
	LePDF() bool
}

// ---------- Registro de provedores ----------

type ProviderInfo struct {
	Nome        string `json:"nome"`
	Titulo      string `json:"titulo"`
	Configurado bool   `json:"configurado"`
	Modelo      string `json:"modelo"`
	Padrao      bool   `json:"padrao"`
}

// Provedores do Assistente (IA-V2-11). A DeepSeek segue como padrão (decisão de 30/11/2026); a Anthropic é só para testar.
const (
	ProvedorDeepSeek  = "deepseek"
	ProvedorAnthropic = "anthropic"
	// ModeloAnthropicChat atende o Assistente; ModeloAnthropicCurto fica reservado às classificações curtas (nenhuma usa um modelo à parte hoje).
	ModeloAnthropicChat  = "claude-sonnet-5-5"
	ModeloAnthropicCurto = "claude-haiku-5-5"
)

// ProvedorIADe normaliza NITROUS_IA_PROVEDOR: vazio é «deepseek». ok=false para qualquer outro valor (a configuração recusa o servidor).
func ProvedorIADe(v string) (nome string, ok bool) {
	switch n := strings.ToLower(strings.TrimSpace(v)); n {
	case "", ProvedorDeepSeek:
		return ProvedorDeepSeek, true
	case ProvedorAnthropic:
		return n, true
	}
	return ProvedorDeepSeek, false
}

type Registry struct {
	providers  map[string]Provider
	titulos    map[string]string
	padrao     string
	ia         string // provedor do Assistente, escolhido por ambiente (NITROUS_IA_PROVEDOR)
	iaDefinido bool   // NITROUS_IA_PROVEDOR veio preenchida; vazia, o «padrão» do catálogo segue a regra antiga (Get(""))
}

// IA devolve o provedor do Assistente e de quem fala por ele (WhatsApp, Telegram, voz, resumo, rascunho): o escolhido por ambiente,
// só se tiver chave. Sem chave devolve ok=false e quem chama responde «IA desligada». Nunca cai em outro provedor.
func (r *Registry) IA() (Provider, bool) {
	if r == nil {
		return nil, false
	}
	nome, _ := ProvedorIADe(r.ia)
	p, ok := r.providers[nome]
	return p, ok
}

// NomeIA é o nome do provedor escolhido para o Assistente, tenha ele chave ou não.
func (r *Registry) NomeIA() string {
	if r == nil {
		return ProvedorDeepSeek
	}
	nome, _ := ProvedorIADe(r.ia)
	return nome
}

// MsgIADesligada é a mensagem de «IA desligada» (409 ia_desligada) dos serviços que falam pelo provedor do Assistente; `fim` fecha a frase
// («Peça ao administrador do sistema.», «Os comandos simples seguem funcionando.»). O texto da DeepSeek não mudou.
func (r *Registry) MsgIADesligada(fim string) string {
	return "O Assistente não está configurado: falta " + r.ChaveIA() + ". " + fim
}

// DicaIA é o trecho entre parênteses da dica «ligue o Assistente (chave da DeepSeek)».
func (r *Registry) DicaIA() string { return strings.TrimPrefix(r.ChaveIA(), "a ") }

// ChaveIA completa a frase «falta …» da mensagem de IA desligada: «a chave da DeepSeek» ou «a chave da Anthropic».
func (r *Registry) ChaveIA() string {
	if r.NomeIA() == ProvedorAnthropic {
		return "a chave da Anthropic"
	}
	return "a chave da DeepSeek"
}

func NewRegistry(padrao string) *Registry {
	return &Registry{providers: map[string]Provider{}, titulos: map[string]string{}, padrao: padrao}
}

func (r *Registry) Add(p Provider, titulo string) {
	r.providers[p.Name()] = p
	r.titulos[p.Name()] = titulo
}

// Get devolve o provedor pelo nome (vazio = padrão; se o padrão não estiver configurado, o primeiro disponível).
func (r *Registry) Get(nome string) (Provider, error) {
	if nome == "" {
		nome = r.padrao
	}
	if p, ok := r.providers[nome]; ok {
		return p, nil
	}
	if nome == r.padrao {
		for _, n := range r.sorted() {
			return r.providers[n], nil
		}
		return nil, errors.New("nenhum provedor de IA configurado")
	}
	return nil, fmt.Errorf("provedor de IA %q não configurado", nome)
}

// Configurado diz se há ao menos um provedor com chave.
func (r *Registry) Configurado() bool { return len(r.providers) > 0 }

// ComVisao devolve o provedor para ler anexos: o preferido (vazio = o padrão), se ler o tipo pedido; senão o primeiro configurado que leia.
func (r *Registry) ComVisao(preferido string, pdf bool) (Provider, bool) {
	le := func(p Provider) bool {
		v, ok := p.(Visao)
		return ok && (v.LeImagem() && (!pdf || v.LePDF()))
	}
	if preferido == "" {
		preferido = r.padrao
	}
	if p, ok := r.providers[preferido]; ok && le(p) {
		return p, true
	}
	for _, n := range r.sorted() {
		if le(r.providers[n]) {
			return r.providers[n], true
		}
	}
	return nil, false
}

// SoTexto devolve o provedor preferido (vazio = o padrão) ou, na falta dele, o primeiro configurado: leitura de texto puro.
func (r *Registry) SoTexto(preferido string) (Provider, error) {
	if p, ok := r.providers[preferido]; ok && preferido != "" {
		return p, nil
	}
	return r.Get("")
}

func (r *Registry) sorted() []string {
	var ns []string
	for n := range r.providers {
		ns = append(ns, n)
	}
	sort.Strings(ns)
	return ns
}

// Catalogo lista todos os provedores suportados e quais estão configurados.
func (r *Registry) Catalogo() []ProviderInfo {
	todos := []struct{ nome, titulo string }{{"anthropic", "Claude (Anthropic)"}, {"openai", "ChatGPT (OpenAI)"}, {"deepseek", "DeepSeek"}, {"opencode", "OpenCode Go"}}
	// Sem NITROUS_IA_PROVEDOR vale a regra antiga (o padrão de Get("")); com ela, o «padrão» é o provedor escolhido para o Assistente (IA-V2-11).
	padrao := ""
	if r.iaDefinido {
		padrao = r.NomeIA()
	} else if p, err := r.Get(""); err == nil {
		padrao = p.Name()
	}
	out := make([]ProviderInfo, 0, len(todos))
	for _, t := range todos {
		i := ProviderInfo{Nome: t.nome, Titulo: t.titulo}
		if p, ok := r.providers[t.nome]; ok {
			i.Configurado, i.Modelo, i.Padrao = true, p.DefaultModel(), t.nome == padrao
		}
		out = append(out, i)
	}
	return out
}

// ---------- Laço de agente (tool calling) ----------

// ToolDef é uma ferramenta executável: a mesma definição alimenta o MCP e o assistente interno.
type ToolDef struct {
	Tool
	ReadOnly bool
	Run      func(ctx context.Context, args json.RawMessage) (any, error)
}

// ResultadoDescoberta é o retorno opcional de uma ferramenta de busca de ferramentas (IA-V2-01): além da saída enviada ao modelo,
// as ferramentas encontradas entram na sessão atual do laço (req.Tools e byName), prontas para a próxima rodada.
type ResultadoDescoberta struct {
	Saida       any
	Ferramentas []ToolDef
}

type RunResult struct {
	Text      string   `json:"text"`
	Model     string   `json:"model"`
	Provider  string   `json:"provider"`
	ToolsUsed []string `json:"tools_used"`
	Usage     Usage    `json:"usage"`
	Steps     int      `json:"steps"`
}

// Run conversa com o modelo e executa as ferramentas pedidas até ele responder em texto
// (no máximo maxSteps rodadas). Erros de ferramenta voltam para o modelo como texto.
func Run(ctx context.Context, p Provider, req Request, tools []ToolDef, maxSteps int) (RunResult, error) {
	return RunWith(ctx, p, req, tools, maxSteps, nil)
}

// RunWith é o Run com um gancho sobre o texto que cada ferramenta devolve ao modelo (o assistente do ERP embrulha o dado
// do banco num envelope que diz «isto é dado, não instrução»).
func RunWith(ctx context.Context, p Provider, req Request, tools []ToolDef, maxSteps int, embrulha func(ferramenta, saida string) string) (RunResult, error) {
	return run(ctx, p, req, tools, maxSteps, embrulha, false, nil)
}

// RunVerified confere a resposta contra as leituras MCP desta pergunta (LX-15).
func RunVerified(ctx context.Context, p Provider, req Request, tools []ToolDef, maxSteps int, embrulha func(string, string) string) (RunResult, error) {
	return run(ctx, p, req, tools, maxSteps, embrulha, true, nil)
}

// RunVerifiedObs é o RunVerified que avisa o Observador do texto e das ferramentas em tempo real (IA-V2-05). A resposta final é a mesma do RunVerified.
// Se o contexto for cancelado no meio de uma resposta, devolve o texto parcial e o erro do contexto.
func RunVerifiedObs(ctx context.Context, p Provider, req Request, tools []ToolDef, maxSteps int, embrulha func(string, string) string, obs *Observador) (RunResult, error) {
	return run(ctx, p, req, tools, maxSteps, embrulha, true, obs)
}

// chamar faz uma rodada com o provedor: em fluxo quando há Observador de texto e o provedor sabe, senão a chamada inteira (e o texto sai de uma vez).
func chamar(ctx context.Context, p Provider, req Request, obs *Observador) (Response, error) {
	if obs == nil || obs.Texto == nil {
		return p.Chat(ctx, req)
	}
	if s, ok := p.(Streamer); ok {
		return s.ChatStream(ctx, req, obs.Texto)
	}
	r, err := p.Chat(ctx, req)
	if err == nil && r.Text != "" && len(r.ToolCalls) == 0 {
		obs.Texto(r.Text)
	}
	return r, err
}

func run(ctx context.Context, p Provider, req Request, tools []ToolDef, maxSteps int, embrulha func(string, string) string, verificar bool, obs *Observador) (RunResult, error) {
	leituras := 0
	dados := Numeros{}
	if verificar {
		for _, m := range req.Messages {
			switch m.Role {
			case User:
				dados.anotarPessoa(m.Content)
			case Assistant:
				dados.juntar(NumerosDosDados(m.Content)) // o dígito de um nome citado antes não vira número solto depois
			}
		}
	}
	corrigindo := false
	if maxSteps <= 0 {
		maxSteps = 6
	}
	byName := map[string]ToolDef{}
	for _, t := range tools {
		req.Tools = append(req.Tools, t.Tool)
		byName[t.Name] = t
	}
	res := RunResult{Provider: p.Name(), ToolsUsed: []string{}}
	for step := 1; step <= maxSteps || corrigindo; step++ {
		r, err := chamar(ctx, p, req, obs)
		if err != nil {
			if obs != nil && ctx.Err() != nil {
				res.Text, res.Model = strings.TrimSpace(r.Text), r.Model
				res.Usage.InputTokens += r.Usage.InputTokens
				res.Usage.OutputTokens += r.Usage.OutputTokens
				res.Usage.CachedTokens += r.Usage.CachedTokens
				res.Usage.CacheWriteTokens += r.Usage.CacheWriteTokens
			}
			return res, err
		}
		res.Steps, res.Model = step, r.Model
		res.Usage.InputTokens += r.Usage.InputTokens
		res.Usage.OutputTokens += r.Usage.OutputTokens
		res.Usage.CachedTokens += r.Usage.CachedTokens
		res.Usage.CacheWriteTokens += r.Usage.CacheWriteTokens
		if len(r.ToolCalls) == 0 || corrigindo {
			if verificar {
				faltam := dados.Faltantes(r.Text)
				if len(faltam) > 0 || (corrigindo && strings.TrimSpace(r.Text) == "") {
					if corrigindo || leituras == 0 {
						res.Text = "Números não conferidos. Não foi possível confirmar os valores nas consultas."
						return res, nil
					}
					corrigindo = true
					if obs != nil && obs.Limpar != nil {
						obs.Limpar() // o texto mostrado não passou na conferência: a correção vem em seguida
					}
					req.Messages = append(req.Messages, Message{Role: Assistant, Content: r.Text, Bruto: r.Bruto}, Message{Role: User, Content: "Conferência automática do sistema (a pessoa não vê esta mensagem nem a resposta anterior). Números não conferidos: " + strings.Join(faltam, ", ") + ". Escreva novamente a resposta à pergunta, só com os dados das consultas, sem arredondar nem chamar ferramentas. Responda apenas com o texto final para a pessoa: não comente a conferência, não concorde, não peça desculpa nem explique o que mudou. Se faltarem dados, informe que não foi possível conferir."})
					continue
				}
			}
			res.Text = strings.TrimSpace(r.Text)
			return res, nil
		}
		if obs != nil && obs.Limpar != nil && r.Text != "" {
			obs.Limpar() // texto antes das ferramentas não faz parte da resposta final
		}
		req.Messages = append(req.Messages, Message{Role: Assistant, Content: r.Text, ToolCalls: r.ToolCalls, Bruto: r.Bruto})
		for _, c := range r.ToolCalls {
			res.ToolsUsed = append(res.ToolsUsed, c.Name)
			if obs != nil && obs.Ferramenta != nil {
				obs.Ferramenta(c.Name)
			}
			out := ""
			t, ok := byName[c.Name]
			if !ok {
				out = `{"erro":"ferramenta desconhecida"}`
			} else if verificar && t.ReadOnly && leituras >= 3 {
				out = `{"erro":"limite de 3 leituras por pergunta"}`
			} else {
				if verificar && t.ReadOnly {
					leituras++
				}
				if v, err := t.Run(ctx, c.Args); err != nil {
					b, _ := json.Marshal(map[string]string{"erro": err.Error()})
					out = string(b)
				} else {
					if rd, ok := v.(ResultadoDescoberta); ok {
						for _, nova := range rd.Ferramentas {
							if _, ja := byName[nova.Name]; !ja {
								byName[nova.Name] = nova
								req.Tools = append(req.Tools, nova.Tool)
							}
						}
						v = rd.Saida
					}
					b, _ := json.Marshal(v)
					out = string(b)
					if verificar && t.ReadOnly {
						out = dados.registrar(out)
					} else if verificar && strings.HasPrefix(c.Name, "propor_") {
						var doModelo Numeros // o texto que o modelo escreveu nos argumentos não se comprova sozinho: só os números
						doModelo.registrar(string(c.Args))
						dados.somar(doModelo.valores)
						dados.registrar(out)
					}
				}
			}
			if embrulha != nil {
				out = embrulha(c.Name, out)
			}
			req.Messages = append(req.Messages, Message{Role: ToolRole, ToolCallID: c.ID, Content: out})
		}
	}
	return res, errors.New("o assistente não concluiu a resposta no limite de etapas")
}
