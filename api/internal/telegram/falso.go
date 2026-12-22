package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/platform/rede"
)

// ServidorFalso é um Telegram de mentira (Bot API mínima: getMe, setWebhook, deleteWebhook, getWebhookInfo, sendMessage, answerCallbackQuery,
// editMessageReplyMarkup, getFile e o download). Serve aos testes de contrato, ao E2E e ao desenvolvimento sem rede; nunca é montado
// em produção. Guarda o que recebeu e entrega «updates» ao webhook registrado, com o secret_token no cabeçalho, como o Telegram faz.
type ServidorFalso struct {
	mu       sync.Mutex
	bots     map[string]Usuario
	webhooks map[string]webhookFalso
	enviadas []EnviadaFalsa
	callback []string
	arquivos map[string][]byte
	seq      int64
	falhas   map[string]falhaFalsa // chat → falha a devolver (até acabar)
	// Cliente HTTP que entrega os updates (padrão: rede.ClienteHostFixo).
	HTTP *http.Client
	// Aberto aceita QUALQUER token no formato «id:segredo» (E2E e desenvolvimento): o bot ganha o usuário «bot_<id>».
	Aberto bool
}

type webhookFalso struct{ URL, Secret string }

type falhaFalsa struct {
	HTTP, Codigo int
	Descricao    string
	RetryAfter   int
	Restam       int // 0 = sempre
}

// EnviadaFalsa é uma mensagem que o bot mandou.
type EnviadaFalsa struct {
	Token     string
	Chat      string
	Texto     string
	Botoes    [][]BotaoInline
	MessageID int64
}

// NovoFalso cria o Telegram falso com os bots (token → usuário do bot).
func NovoFalso(bots map[string]Usuario) *ServidorFalso {
	f := &ServidorFalso{bots: map[string]Usuario{}, webhooks: map[string]webhookFalso{}, arquivos: map[string][]byte{}, falhas: map[string]falhaFalsa{}}
	for t, u := range bots {
		u.IsBot = true
		f.bots[t] = u
	}
	return f
}

// AdicionarBot registra mais um bot.
func (f *ServidorFalso) AdicionarBot(token string, u Usuario) {
	f.mu.Lock()
	u.IsBot = true
	f.bots[token] = u
	f.mu.Unlock()
}

// Falhar faz o sendMessage para o chat falhar com o erro dado, n vezes (0 = sempre) até Limpar.
func (f *ServidorFalso) Falhar(chat string, http_, codigo int, descricao string, retryAfter, n int) {
	f.mu.Lock()
	f.falhas[chat] = falhaFalsa{HTTP: http_, Codigo: codigo, Descricao: descricao, RetryAfter: retryAfter, Restam: n}
	f.mu.Unlock()
}

// Arquivo deixa um arquivo disponível para getFile.
func (f *ServidorFalso) Arquivo(fileID string, dados []byte) {
	f.mu.Lock()
	f.arquivos[fileID] = dados
	f.mu.Unlock()
}

// Limpar esquece o que foi enviado e as falhas simuladas.
func (f *ServidorFalso) Limpar() {
	f.mu.Lock()
	f.enviadas, f.callback, f.falhas = nil, nil, map[string]falhaFalsa{}
	f.mu.Unlock()
}

// Enviadas devolve uma cópia das mensagens enviadas (de um chat, ou todas se chat for vazio).
func (f *ServidorFalso) Enviadas(chat string) []EnviadaFalsa {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []EnviadaFalsa
	for _, e := range f.enviadas {
		if chat == "" || e.Chat == chat {
			out = append(out, e)
		}
	}
	return out
}

// Respondidos devolve os ids de callback respondidos.
func (f *ServidorFalso) Respondidos() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.callback...)
}

// Webhook devolve o endereço e o segredo registrados para o bot.
func (f *ServidorFalso) Webhook(token string) (string, string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w, ok := f.webhooks[token]
	return w.URL, w.Secret, ok
}

// Entregar manda um update ao webhook do bot, com o cabeçalho do segredo (ou o segredo dado em vez dele, para provar a recusa).
func (f *ServidorFalso) Entregar(ctx context.Context, token string, update map[string]any, segredo *string) (int, error) {
	f.mu.Lock()
	w, ok := f.webhooks[token]
	f.mu.Unlock()
	if !ok {
		return 0, fmt.Errorf("o bot não tem webhook")
	}
	corpo, _ := json.Marshal(update)
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(corpo))
	if err != nil {
		return 0, err
	}
	r.Header.Set("Content-Type", "application/json")
	if segredo != nil {
		r.Header.Set("X-Telegram-Bot-Api-Secret-Token", *segredo)
	} else if w.Secret != "" {
		r.Header.Set("X-Telegram-Bot-Api-Secret-Token", w.Secret)
	}
	cli := f.HTTP
	if cli == nil {
		cli = rede.ClienteHostFixo(10 * time.Second)
	}
	res, err := cli.Do(r)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode, nil
}

// UpdateTexto monta um update de mensagem de texto.
func UpdateTexto(updateID, chat, usuario int64, nome, texto string) map[string]any {
	return map[string]any{"update_id": updateID, "message": map[string]any{
		"message_id": updateID, "date": 1, "text": texto,
		"chat": map[string]any{"id": chat, "type": "private"},
		"from": map[string]any{"id": usuario, "is_bot": false, "first_name": "Fulano", "username": nome}}}
}

// UpdateVoz monta um update de mensagem de voz.
func UpdateVoz(updateID, chat, usuario int64, fileID string, segundos int) map[string]any {
	return map[string]any{"update_id": updateID, "message": map[string]any{
		"message_id": updateID, "date": 1,
		"chat":  map[string]any{"id": chat, "type": "private"},
		"from":  map[string]any{"id": usuario, "is_bot": false, "first_name": "Fulano"},
		"voice": map[string]any{"file_id": fileID, "duration": segundos, "mime_type": "audio/ogg", "file_size": 1000}}}
}

// UpdateCallback monta o toque num botão.
func UpdateCallback(updateID, chat, usuario int64, idCallback, dados string, mensagem int64) map[string]any {
	return map[string]any{"update_id": updateID, "callback_query": map[string]any{
		"id": idCallback, "data": dados, "from": map[string]any{"id": usuario, "is_bot": false, "first_name": "Fulano"},
		"message": map[string]any{"message_id": mensagem, "chat": map[string]any{"id": chat, "type": "private"}}}}
}

func (f *ServidorFalso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	caminho := strings.TrimPrefix(r.URL.Path, "/")
	// ajudas dos testes de ponta a ponta (E2E): o webhook registrado (endereço e segredo) e o que o bot enviou a um chat
	switch caminho {
	case "_webhook":
		url, sec, ok := f.Webhook(r.URL.Query().Get("token"))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": ok, "url": url, "secret": sec})
		return
	case "_enviadas":
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(f.Enviadas(r.URL.Query().Get("chat")))
		return
	}
	if rest, ok := strings.CutPrefix(caminho, "file/bot"); ok {
		tok, fid, _ := strings.Cut(rest, "/")
		f.mu.Lock()
		_, bot := f.bots[tok]
		dados, tem := f.arquivos[strings.TrimPrefix(fid, "voz/")]
		f.mu.Unlock()
		if !bot || !tem {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(dados)
		return
	}
	rest, ok := strings.CutPrefix(caminho, "bot")
	if !ok {
		http.NotFound(w, r)
		return
	}
	tok, metodo, _ := strings.Cut(rest, "/")
	f.mu.Lock()
	bot, valido := f.bots[tok]
	if !valido && f.Aberto {
		if id, _, ok := strings.Cut(tok, ":"); ok && id != "" && !strings.ContainsAny(tok, " /") {
			n, _ := strconv.ParseInt(id, 10, 64)
			bot, valido = Usuario{ID: n, IsBot: true, FirstName: "Bot " + id, Username: "bot_" + id}, true
			f.bots[tok] = bot
		}
	}
	f.mu.Unlock()
	if !valido {
		erro(w, http.StatusUnauthorized, 401, "Unauthorized", 0)
		return
	}
	var req map[string]any
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
	ok_ := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": v})
	}
	switch metodo {
	case "getMe":
		ok_(bot)
	case "setWebhook":
		url, _ := req["url"].(string)
		sec, _ := req["secret_token"].(string)
		f.mu.Lock()
		f.webhooks[tok] = webhookFalso{URL: url, Secret: sec}
		f.mu.Unlock()
		ok_(true)
	case "deleteWebhook":
		f.mu.Lock()
		delete(f.webhooks, tok)
		f.mu.Unlock()
		ok_(true)
	case "getWebhookInfo":
		f.mu.Lock()
		wb := f.webhooks[tok]
		f.mu.Unlock()
		ok_(map[string]any{"url": wb.URL, "pending_update_count": 0})
	case "sendMessage":
		chat := fmt.Sprint(req["chat_id"])
		if v, ok := req["chat_id"].(float64); ok {
			chat = strconv.FormatInt(int64(v), 10)
		}
		f.mu.Lock()
		if fl, tem := f.falhas[chat]; tem {
			if fl.Restam > 0 {
				fl.Restam--
				if fl.Restam == 0 {
					delete(f.falhas, chat)
				} else {
					f.falhas[chat] = fl
				}
			}
			f.mu.Unlock()
			erro(w, fl.HTTP, fl.Codigo, fl.Descricao, fl.RetryAfter)
			return
		}
		f.seq++
		id := f.seq
		e := EnviadaFalsa{Token: tok, Chat: chat, MessageID: id}
		e.Texto, _ = req["text"].(string)
		if rm, ok := req["reply_markup"].(map[string]any); ok {
			b, _ := json.Marshal(rm["inline_keyboard"])
			_ = json.Unmarshal(b, &e.Botoes)
		}
		f.enviadas = append(f.enviadas, e)
		f.mu.Unlock()
		ok_(map[string]any{"message_id": id, "chat": map[string]any{"id": chat}})
	case "answerCallbackQuery":
		id, _ := req["callback_query_id"].(string)
		f.mu.Lock()
		f.callback = append(f.callback, id)
		f.mu.Unlock()
		ok_(true)
	case "editMessageReplyMarkup":
		ok_(true)
	case "getFile":
		fid, _ := req["file_id"].(string)
		f.mu.Lock()
		d, tem := f.arquivos[fid]
		f.mu.Unlock()
		if !tem {
			erro(w, http.StatusBadRequest, 400, "Bad Request: file not found", 0)
			return
		}
		ok_(map[string]any{"file_id": fid, "file_path": "voz/" + fid, "file_size": len(d)})
	default:
		erro(w, http.StatusNotFound, 404, "Not Found", 0)
	}
}

func erro(w http.ResponseWriter, status, codigo int, desc string, retry int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	r := map[string]any{"ok": false, "error_code": codigo, "description": desc}
	if retry > 0 {
		r["parameters"] = map[string]any{"retry_after": retry}
	}
	_ = json.NewEncoder(w).Encode(r)
}
