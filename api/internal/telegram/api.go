// Package telegram é a integração com o Telegram pela Bot API OFICIAL (CON-11): o bot da plataforma (token no ambiente) ou o bot
// próprio da empresa (token no cofre, em msg_canais), o webhook com conferência do secret_token, a vinculação por link de uso
// único, o espelho do sino com botões de aprovação, o Assistente e a conversa que vende (os mesmos services do atendente do
// WhatsApp) e o aviso opcional ao cliente, com consentimento. Plano e decisões: docs/modulos/integracoes.md (seção «Telegram»).
//
// Documentação consultada em 02/12/2026: https://core.telegram.org/bots/api (sendMessage, setWebhook com secret_token, callback_query,
// getFile) e https://core.telegram.org/bots/faq#my-bot-is-hitting-limits-how-do-i-avoid-this (30 mensagens por segundo no total,
// 1 por segundo no mesmo chat).
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/rede"
	pt "nitrous/api/internal/platform/texto"
)

// URLOficial é o endereço da Bot API. Só os testes e o ambiente de desenvolvimento trocam (veja Config.APIURL).
const URLOficial = "https://api.telegram.org"

const (
	maxTextoTelegram = 4096
	maxArquivo       = 5 << 20 // áudio de voz curto; maior que isto a gente nem baixa
	esperaMaxLimite  = 30 * time.Second
)

// Erro é a falha devolvida pela Bot API. Nunca carrega o token (o endereço da chamada o contém, então os erros de rede são reescritos).
type Erro struct {
	Metodo     string
	HTTP       int // 0 = falha de rede
	Codigo     int // error_code do Telegram
	Descricao  string
	RetryAfter int // segundos, quando o Telegram pediu para esperar (429)
}

func (e *Erro) Error() string {
	if e.HTTP == 0 {
		return "telegram: falha de rede em " + e.Metodo
	}
	return fmt.Sprintf("telegram: %s recusado (%d): %s", e.Metodo, e.Codigo, e.Descricao)
}

// Definitivo diz que repetir não adianta: token inválido, bot bloqueado pela pessoa, chat inexistente.
func (e *Erro) Definitivo() bool {
	switch {
	case e.HTTP == http.StatusUnauthorized || e.HTTP == http.StatusForbidden || e.HTTP == http.StatusNotFound:
		return true
	case e.HTTP == http.StatusBadRequest:
		d := strings.ToLower(e.Descricao)
		return strings.Contains(d, "chat not found") || strings.Contains(d, "user not found") || strings.Contains(d, "have no rights")
	}
	return false
}

// Codigo curto e frase segura para a coluna erro da fila (sem token, sem texto do provedor).
func (e *Erro) Seguro() (string, string) {
	switch {
	case e.HTTP == http.StatusUnauthorized:
		return "token_invalido", "o token do bot do Telegram foi recusado"
	case e.HTTP == http.StatusForbidden:
		return "chat_bloqueado", "o chat bloqueou o bot ou removeu o bot"
	case e.Definitivo():
		return "chat_inexistente", "o Telegram não encontrou o chat"
	case e.HTTP == http.StatusTooManyRequests:
		return "limite_telegram", "o Telegram solicitou uma pausa nos envios"
	}
	return "falha_telegram", "o Telegram não confirmou o envio"
}

// Cliente fala com a Bot API. Seguro para uso concorrente.
type Cliente struct {
	URL  string
	HTTP *http.Client
	lim  *limitador
}

// NovoCliente cria o cliente. url vazio = o endereço oficial.
func NovoCliente(url string) *Cliente {
	if url == "" {
		url = URLOficial
	}
	return &Cliente{URL: strings.TrimRight(url, "/"), HTTP: rede.ClienteHostFixo(30 * time.Second), lim: novoLimitador()}
}

// limitador respeita as regras do Telegram: 30 mensagens por segundo no total por bot e 1 por segundo no mesmo chat.
type limitador struct {
	mu     sync.Mutex
	Global time.Duration // intervalo mínimo entre mensagens do mesmo bot
	Chat   time.Duration // intervalo mínimo entre mensagens do mesmo chat
	global map[string]time.Time
	chat   map[string]time.Time
	n      int
}

func novoLimitador() *limitador {
	return &limitador{Global: time.Second / 30, Chat: time.Second, global: map[string]time.Time{}, chat: map[string]time.Time{}}
}

// reservar devolve quanto esperar para enviar agora (e já ocupa o lugar).
func (l *limitador) reservar(bot, chat string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	agora := time.Now()
	if l.n++; l.n%500 == 0 {
		for k, t := range l.global {
			if t.Before(agora) {
				delete(l.global, k)
			}
		}
		for k, t := range l.chat {
			if t.Before(agora) {
				delete(l.chat, k)
			}
		}
	}
	k := bot + "|" + chat
	t := agora
	if g := l.global[bot]; g.After(t) {
		t = g
	}
	if c := l.chat[k]; chat != "" && c.After(t) {
		t = c
	}
	l.global[bot] = t.Add(l.Global)
	if chat != "" {
		l.chat[k] = t.Add(l.Chat)
	}
	return t.Sub(agora)
}

// SemEspera desliga as esperas (testes).
func (c *Cliente) SemEspera() { c.lim.Global, c.lim.Chat = 0, 0 }

func (c *Cliente) esperar(ctx context.Context, token, chat string) error {
	// a chave do bot é um hash curto: o token não fica em mapa de erro
	d := c.lim.reservar(chaveBot(token), chat)
	if d <= 0 {
		return nil
	}
	if d > esperaMaxLimite {
		return &Erro{Metodo: "limite", HTTP: http.StatusTooManyRequests, Codigo: 429, Descricao: "fila de envio do chat cheia", RetryAfter: int(d.Seconds())}
	}
	return espera.Dormir(ctx, d)
}

func chaveBot(token string) string {
	if i := strings.IndexByte(token, ':'); i > 0 {
		return token[:i]
	}
	return "?"
}

type resposta struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

// chamar faz uma chamada JSON. Em 429 espera o que o Telegram pediu (até 5 s) e tenta mais uma vez.
func (c *Cliente) chamar(ctx context.Context, token, metodo string, req, out any) error {
	for tentativa := 0; ; tentativa++ {
		err := c.uma(ctx, token, metodo, req, out)
		var e *Erro
		if tentativa == 0 && errors.As(err, &e) && e.HTTP == http.StatusTooManyRequests && e.RetryAfter > 0 && e.RetryAfter <= 5 {
			if err := espera.Dormir(ctx, time.Duration(e.RetryAfter)*time.Second); err != nil {
				return err
			}
			continue
		}
		return err
	}
}

func (c *Cliente) uma(ctx context.Context, token, metodo string, req, out any) error {
	if token == "" {
		return &Erro{Metodo: metodo, HTTP: http.StatusUnauthorized, Codigo: 401, Descricao: "sem token"}
	}
	corpo, _ := json.Marshal(req)
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/bot"+token+"/"+metodo, bytes.NewReader(corpo))
	if err != nil {
		return &Erro{Metodo: metodo}
	}
	r.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(r)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // o url.Error leva o endereço, que leva o token
		}
		return &Erro{Metodo: metodo, Descricao: strings.ReplaceAll(err.Error(), token, "***")}
	}
	defer res.Body.Close()
	bruto, err := rede.LerResposta(res, 1<<20)
	if err != nil {
		return &Erro{Metodo: metodo, HTTP: res.StatusCode, Descricao: "resposta ilegível do Telegram"}
	}
	var rp resposta
	_ = json.Unmarshal(bruto, &rp) //json:ok resposta do Telegram; sem «ok» verdadeiro o status HTTP decide
	if !rp.OK {
		e := &Erro{Metodo: metodo, HTTP: res.StatusCode, Codigo: rp.ErrorCode, Descricao: Mascarar(rp.Description), RetryAfter: rp.Parameters.RetryAfter}
		if e.Codigo == 0 {
			e.Codigo = res.StatusCode
		}
		if res.StatusCode == http.StatusTooManyRequests && e.RetryAfter == 0 {
			if n := res.Header.Get("Retry-After"); n != "" {
				fmt.Sscanf(n, "%d", &e.RetryAfter)
			}
		}
		return e
	}
	if out != nil {
		return json.Unmarshal(rp.Result, out)
	}
	return nil
}

// Mascarar tira de um texto de log o que parece token de bot e números longos.
func Mascarar(s string) string {
	return reToken.ReplaceAllString(s, "***")
}

// ---------- métodos da Bot API ----------

// Usuario é o bot (getMe) ou quem escreveu.
type Usuario struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

// BotaoInline é um botão embutido (inline keyboard).
type BotaoInline struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data,omitempty"`
	URL          string `json:"url,omitempty"`
}

type markup struct {
	InlineKeyboard [][]BotaoInline `json:"inline_keyboard"`
}

func (c *Cliente) GetMe(ctx context.Context, token string) (Usuario, error) {
	var u Usuario
	return u, c.chamar(ctx, token, "getMe", map[string]any{}, &u)
}

// SetWebhook aponta o bot para o nosso endereço. secret chega em X-Telegram-Bot-Api-Secret-Token a cada chamada.
func (c *Cliente) SetWebhook(ctx context.Context, token, endereco, secret string) error {
	return c.chamar(ctx, token, "setWebhook", map[string]any{"url": endereco, "secret_token": secret, "allowed_updates": []string{"message", "callback_query"}, "drop_pending_updates": true, "max_connections": 20}, nil)
}

func (c *Cliente) DeleteWebhook(ctx context.Context, token string) error {
	return c.chamar(ctx, token, "deleteWebhook", map[string]any{}, nil)
}

// InfoWebhook é o que o getWebhookInfo devolve de útil para a saúde da conexão.
type InfoWebhook struct {
	URL                string `json:"url"`
	PendingUpdateCount int    `json:"pending_update_count"`
	LastErrorDate      int64  `json:"last_error_date"`
	LastErrorMessage   string `json:"last_error_message"`
}

func (c *Cliente) GetWebhookInfo(ctx context.Context, token string) (InfoWebhook, error) {
	var i InfoWebhook
	err := c.chamar(ctx, token, "getWebhookInfo", map[string]any{}, &i)
	i.LastErrorMessage = Mascarar(i.LastErrorMessage)
	return i, err
}

type mensagemEnviada struct {
	MessageID int64 `json:"message_id"`
}

// Enviar manda um texto simples (sem parse_mode: nada do que vem de cadastro vira formatação) com botões opcionais. Respeita os
// limites do Telegram e devolve o id da mensagem.
func (c *Cliente) Enviar(ctx context.Context, token, chat, texto string, botoes [][]BotaoInline) (int64, error) {
	texto = pt.Reticencias(texto, maxTextoTelegram)
	if err := c.esperar(ctx, token, chat); err != nil {
		return 0, err
	}
	req := map[string]any{"chat_id": chat, "text": texto, "disable_web_page_preview": true}
	if len(botoes) > 0 {
		req["reply_markup"] = markup{InlineKeyboard: botoes}
	}
	var m mensagemEnviada
	err := c.chamar(ctx, token, "sendMessage", req, &m)
	return m.MessageID, err
}

// ResponderCallback encerra o «carregando» do botão; texto aparece como aviso curto.
func (c *Cliente) ResponderCallback(ctx context.Context, token, id, texto string) error {
	return c.chamar(ctx, token, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": texto}, nil)
}

// TirarBotoes remove os botões de uma mensagem (depois de decidir, para não clicar de novo).
func (c *Cliente) TirarBotoes(ctx context.Context, token, chat string, msg int64) error {
	return c.chamar(ctx, token, "editMessageReplyMarkup", map[string]any{"chat_id": chat, "message_id": msg, "reply_markup": markup{InlineKeyboard: [][]BotaoInline{}}}, nil)
}

type arquivoInfo struct {
	FilePath string `json:"file_path"`
	FileSize int64  `json:"file_size"`
}

// Baixar devolve os bytes de um arquivo enviado ao bot (voz). Recusa o que passar de 5 MB.
func (c *Cliente) Baixar(ctx context.Context, token, fileID string) ([]byte, error) {
	var a arquivoInfo
	if err := c.chamar(ctx, token, "getFile", map[string]any{"file_id": fileID}, &a); err != nil {
		return nil, err
	}
	if a.FilePath == "" || a.FileSize > maxArquivo {
		return nil, &Erro{Metodo: "getFile", HTTP: http.StatusBadRequest, Codigo: 400, Descricao: "arquivo grande demais ou ausente"}
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"/file/bot"+token+"/"+a.FilePath, nil)
	if err != nil {
		return nil, &Erro{Metodo: "baixar"}
	}
	res, err := c.HTTP.Do(r)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, &Erro{Metodo: "baixar", Descricao: strings.ReplaceAll(err.Error(), token, "***")}
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, &Erro{Metodo: "baixar", HTTP: res.StatusCode, Codigo: res.StatusCode, Descricao: "download recusado"}
	}
	b, err := rede.LerCorpo(res.Body, maxArquivo)
	if err != nil {
		return nil, &Erro{Metodo: "baixar", HTTP: http.StatusBadRequest, Codigo: 400, Descricao: "arquivo grande demais"}
	}
	return b, nil
}
