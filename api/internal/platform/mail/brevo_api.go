package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	netmail "net/mail"
	"strings"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/rede"
)

type Promocao struct {
	Msg
	ID, CampanhaID             uuid.UUID
	RemetenteNome, Descadastro string
	// Marca substitui «nitrous_envio:ID» no X-Mailin-custom (envio que não é linha de mk_envios).
	Marca string
}

type SenderPromocao interface {
	EnviarPromocao(context.Context, Promocao) (string, error)
	Ativo() bool
}

type BrevoAPI struct {
	Chave, De string
	cliente   *http.Client
}

func (b BrevoAPI) Ativo() bool { return b.Chave != "" && b.De != "" }

type ErroBrevo struct{ Status int }

func (e ErroBrevo) Error() string { return fmt.Sprintf("Brevo respondeu HTTP %d.", e.Status) }

func (b BrevoAPI) EnviarPromocao(ctx context.Context, m Promocao) (string, error) {
	if Invalido(m.Para) {
		slog.DebugContext(ctx, "promoção para domínio .invalid não enviada")
		return m.ID.String(), nil
	}
	if !b.Ativo() {
		return "", fmt.Errorf("envio de promoções não configurado")
	}
	de, err := netmail.ParseAddress(b.De)
	if err != nil {
		return "", err
	}
	nome := de.Name
	if m.RemetenteNome != "" {
		nome = m.RemetenteNome
	}
	dados := map[string]any{
		"sender":  map[string]string{"email": de.Address, "name": nome},
		"to":      []map[string]string{{"email": m.Para}},
		"subject": m.Assunto, "htmlContent": m.HTML, "textContent": m.Corpo,
		"tags": []string{"mk-" + m.CampanhaID.String()},
	}
	// Grafia documentada para o POST /v3/smtp/email:
	// https://developers.brevo.com/reference/send-transac-email
	marca := m.Marca
	if marca == "" {
		marca = "nitrous_envio:" + m.ID.String()
	}
	headers := map[string]string{"IdempotencyKey": m.ID.String(), "X-Mailin-custom": marca}
	if rede.EhHTTPS(m.Descadastro) {
		headers["List-Unsubscribe"] = "<" + m.Descadastro + ">"
		headers["List-Unsubscribe-Post"] = "List-Unsubscribe=One-Click"
	}
	dados["headers"] = headers
	if m.ReplyTo != "" {
		dados["replyTo"] = map[string]string{"email": m.ReplyTo}
	}
	body, err := json.Marshal(dados)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.brevo.com/v3/smtp/email", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("api-key", b.Chave)
	cliente := b.cliente
	if cliente == nil {
		cliente = &http.Client{Timeout: 15 * time.Second, CheckRedirect: rede.SemRedirecionar}
	}
	resp, err := cliente.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return "", ErroBrevo{resp.StatusCode}
	}
	var out struct {
		ID string `json:"messageId"`
	}
	if err := rede.LerJSON(resp.Body, 4096, &out); err != nil {
		return "", fmt.Errorf("%w Falha ao ler a confirmação: %w", ErroBrevo{resp.StatusCode}, err)
	}
	if out.ID == "" {
		return "", fmt.Errorf("Brevo não retornou o identificador da mensagem")
	}
	return out.ID, nil
}

// PromocaoSMTP só entrega no Mailpit da pilha de teste.
type PromocaoSMTP struct{ SMTP SMTP }

func (s PromocaoSMTP) Ativo() bool {
	host, _, err := net.SplitHostPort(s.SMTP.Addr)
	return err == nil && (host == "127.0.0.1" || host == "mailpit")
}
func (s PromocaoSMTP) EnviarPromocao(ctx context.Context, m Promocao) (string, error) {
	if !s.Ativo() || !strings.HasSuffix(m.Para, "@nitrous.test") {
		return "", ErroBrevo{Status: http.StatusUnprocessableEntity}
	}
	smtp := s.SMTP
	smtp.RegistrarEntrega = nil
	smtp.Descadastro = func(string) string { return m.Descadastro }
	m.Aviso = m.Descadastro != ""
	return m.ID.String(), smtp.Enviar(ctx, m.Msg)
}
