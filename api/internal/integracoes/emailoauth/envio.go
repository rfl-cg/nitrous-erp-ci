package emailoauth

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/rede"
)

// Limites de tamanho de cada provedor.
const (
	// LimiteGmail é o teto da mensagem inteira (cabeçalhos, corpo e anexos em base64) no Gmail: 25 MB.
	LimiteGmail = 25 << 20
	// LimiteGmailSimples é até onde a mensagem vai no JSON do envio simples; acima disso usa o envio por upload (message/rfc822).
	LimiteGmailSimples = 4 << 20
	// LimiteAnexosGraph é o total de anexos aceito no Outlook. O sendMail do Graph é uma única chamada de até ~4 MB (com a base64
	// dos anexos); para anexo maior o Graph pede uma sessão de upload, que exige criar rascunho (Mail.ReadWrite), um escopo de
	// LEITURA que o Nitrous nunca pede. Por isso anexo maior é recusado, com aviso claro.
	LimiteAnexosGraph = 3 << 20
)

// ErroProvedor é a falha da API do Gmail ou do Outlook, já traduzida para uma frase que a pessoa entende (sem token, sem corpo).
type ErroProvedor struct {
	Provedor     string // gmail | outlook
	Status       int
	Codigo       string
	Msg          string
	Quota        bool          // limite de envio atingido (diário ou por minuto)
	Reautorizar  bool          // o provedor recusou o acesso: a pessoa precisa conectar de novo
	Temporario   bool          // indisponibilidade do provedor: vale tentar de novo mais tarde
	Recusa       bool          // a mensagem em si foi recusada (anexo grande, destinatário inválido…)
	EsperarAprox time.Duration // Retry-After, quando veio
}

func (e *ErroProvedor) Error() string { return e.Msg }

// AcessoInvalidado diz que o provedor respondeu 401: o acesso pode ter caído antes da hora e vale renovar uma vez.
func (e *ErroProvedor) AcessoInvalidado() bool {
	return e.Reautorizar && e.Status == http.StatusUnauthorized
}

// NomeProvedor é o nome do provedor como a pessoa o lê («Gmail» ou «Outlook»).
func NomeProvedor(p string) string {
	if p == Outlook {
		return "Outlook"
	}
	return "Gmail"
}

// classificar traduz a resposta de erro da API.
func classificar(provedor string, status int, h http.Header, corpo []byte) *ErroProvedor {
	nome := NomeProvedor(provedor)
	e := &ErroProvedor{Provedor: provedor, Status: status}
	codigo, razao := "", ""
	var g struct {
		Error struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
			Status  string `json:"status"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	if json.Unmarshal(corpo, &g) == nil {
		if s, ok := g.Error.Code.(string); ok { // Graph: code é texto
			codigo = s
		}
		if len(g.Error.Errors) > 0 {
			razao = g.Error.Errors[0].Reason
		}
		if razao == "" {
			razao = g.Error.Status
		}
	}
	e.Codigo = strings.TrimSpace(codigo + " " + razao)
	if s := h.Get("Retry-After"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 && n < 86400 {
			e.EsperarAprox = time.Duration(n) * time.Second
		}
	}
	chave := strings.ToLower(codigo + " " + razao)
	switch {
	case status == http.StatusUnauthorized, strings.Contains(chave, "invalidauthenticationtoken"), strings.Contains(chave, "unauthenticated"), strings.Contains(chave, "insufficientpermissions"), strings.Contains(chave, "insufficient_scope"):
		e.Reautorizar = true
		e.Msg = "O " + nome + " recusou o acesso da conta conectada. Conecte a conta novamente na Central de integrações."
	case status == http.StatusTooManyRequests, strings.Contains(chave, "ratelimit"), strings.Contains(chave, "dailylimit"), strings.Contains(chave, "quota"), strings.Contains(chave, "throttl"), strings.Contains(chave, "toomanyrequests"):
		e.Quota = true
		e.Msg = "O limite de envio da conta do " + nome + " foi atingido. Os envios serão retomados quando o " + nome + " liberar (em geral em até 24 horas); o Nitrous não altera o servidor automaticamente."
		if provedor == "gmail" {
			e.Msg += " Contas pessoais enviam até cerca de 500 e-mails por dia; Google Workspace, até 2.000."
		}
	case status >= 500:
		e.Temporario = true
		e.Msg = "O " + nome + " está indisponível agora (HTTP " + strconv.Itoa(status) + "). Tente novamente em instantes."
	case status == http.StatusRequestEntityTooLarge:
		e.Recusa = true
		e.Msg = "O " + nome + " recusou a mensagem por ser grande demais. Reduza os anexos."
	default:
		e.Recusa = true
		e.Msg = "O " + nome + " recusou o e-mail (HTTP " + strconv.Itoa(status) + ")."
		if chave = strings.TrimSpace(chave); chave != "" && len(chave) < 80 && !strings.ContainsAny(chave, "\r\n") {
			e.Msg = "O " + nome + " recusou o e-mail (" + strings.TrimSpace(e.Codigo) + ")."
		}
	}
	return e
}

func clienteAPI(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return rede.ClienteHostFixo(60 * time.Second)
}

func erroDeRede(provedor string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return &ErroProvedor{Provedor: provedor, Temporario: true, Msg: "O " + NomeProvedor(provedor) + " não respondeu a tempo. Tente novamente em instantes."}
	}
	return &ErroProvedor{Provedor: provedor, Temporario: true, Msg: "Não foi possível comunicar com o " + NomeProvedor(provedor) + ". Tente novamente em instantes."}
}

// EnvioGmail envia pela API do Gmail (users.messages.send) com o escopo gmail.send. Token é o acesso já renovado.
type EnvioGmail struct {
	Token string
	De    string // e-mail da conta conectada
	Nome  string
	// BaseURL só muda nos testes (servidor falso); vazio usa https://gmail.googleapis.com.
	BaseURL string
	HTTP    *http.Client
}

func (g EnvioGmail) Ativo() bool { return g.Token != "" && g.De != "" }

func (g EnvioGmail) Enviar(ctx context.Context, m mail.Msg) error {
	if mail.Invalido(m.Para) {
		slog.DebugContext(ctx, "e-mail para domínio .invalid não enviado")
		return nil
	}
	if !g.Ativo() {
		return errors.New("envio de e-mail pelo Gmail não configurado")
	}
	cab, _, _, err := mail.CabecalhoConta(g.De, g.Nome, m)
	if err != nil {
		return err
	}
	bruto := mail.MontarConta(cab, m)
	if len(bruto)*4/3 > LimiteGmail {
		return &ErroProvedor{Provedor: "gmail", Recusa: true, Codigo: "mensagem_grande", Msg: "A mensagem excede 25 MB, o limite do Gmail. Reduza os anexos."}
	}
	base := strings.TrimRight(g.BaseURL, "/")
	if base == "" {
		base = "https://gmail.googleapis.com"
	}
	var req *http.Request
	if len(bruto) <= LimiteGmailSimples {
		corpo, _ := json.Marshal(map[string]string{"raw": base64.RawURLEncoding.EncodeToString(bruto)})
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, base+"/gmail/v1/users/me/messages/send", bytes.NewReader(corpo))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
		}
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, base+"/upload/gmail/v1/users/me/messages/send?uploadType=media", bytes.NewReader(bruto))
		if err == nil {
			req.Header.Set("Content-Type", "message/rfc822")
		}
	}
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+g.Token)
	return executar(clienteAPI(g.HTTP), req, "gmail")
}

// EnvioGraph envia pelo Microsoft Graph (me/sendMail) com o escopo Mail.Send.
type EnvioGraph struct {
	Token string
	De    string
	Nome  string
	// BaseURL só muda nos testes; vazio usa https://graph.microsoft.com.
	BaseURL string
	HTTP    *http.Client
}

func (g EnvioGraph) Ativo() bool { return g.Token != "" && g.De != "" }

func (g EnvioGraph) Enviar(ctx context.Context, m mail.Msg) error {
	if mail.Invalido(m.Para) {
		slog.DebugContext(ctx, "e-mail para domínio .invalid não enviado")
		return nil
	}
	if !g.Ativo() {
		return errors.New("envio de e-mail pelo Outlook não configurado")
	}
	_, dest, responder, err := mail.CabecalhoConta(g.De, g.Nome, m)
	if err != nil {
		return err
	}
	var total int
	for _, a := range m.Anexos {
		total += len(a.Dados)
	}
	if total > LimiteAnexosGraph {
		return &ErroProvedor{Provedor: "outlook", Recusa: true, Codigo: "anexo_grande",
			Msg: fmt.Sprintf("Os anexos somam %.1f MB e o envio pelo Outlook aceita até 3 MB. Reduza os anexos ou escolha outro servidor de e-mail em Configurações › E-mails.", float64(total)/(1<<20))}
	}
	corpo := map[string]any{"contentType": "Text", "content": strings.ReplaceAll(m.Corpo, "\r\n", "\n")}
	if m.HTML != "" {
		corpo = map[string]any{"contentType": "HTML", "content": m.HTML}
	}
	msg := map[string]any{
		"subject":      m.Assunto,
		"body":         corpo,
		"toRecipients": []map[string]any{{"emailAddress": map[string]string{"address": dest.Address, "name": dest.Name}}},
	}
	if responder != nil {
		msg["replyTo"] = []map[string]any{{"emailAddress": map[string]string{"address": responder.Address, "name": responder.Name}}}
	}
	if len(m.Anexos) > 0 {
		var anexos []map[string]any
		for _, a := range m.Anexos {
			tipo := a.Tipo
			if tipo == "" {
				tipo = "application/octet-stream"
			}
			x := map[string]any{"@odata.type": "#microsoft.graph.fileAttachment", "name": a.Nome, "contentType": tipo,
				"contentBytes": base64.StdEncoding.EncodeToString(a.Dados), "isInline": a.ContentID != ""}
			if a.ContentID != "" {
				x["contentId"] = a.ContentID
			}
			anexos = append(anexos, x)
		}
		msg["attachments"] = anexos
	}
	corpoJSON, _ := json.Marshal(map[string]any{"message": msg, "saveToSentItems": true})
	base := strings.TrimRight(g.BaseURL, "/")
	if base == "" {
		base = "https://graph.microsoft.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1.0/me/sendMail", bytes.NewReader(corpoJSON))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+g.Token)
	return executar(clienteAPI(g.HTTP), req, "outlook")
}

// executar faz a chamada de envio: qualquer 2xx é sucesso (o Gmail responde 200, o Graph 202).
func executar(c *http.Client, req *http.Request, provedor string) error {
	resp, err := c.Do(req)
	if err != nil {
		return erroDeRede(provedor, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	corpo, _ := rede.LerResposta(resp, 16<<10) // corpo ilegível ou grande demais fica vazio: o status classifica
	return classificar(provedor, resp.StatusCode, resp.Header, corpo)
}
