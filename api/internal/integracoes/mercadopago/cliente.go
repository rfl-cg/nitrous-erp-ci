// Package mercadopago é o conector do Mercado Pago (MP-01): OAuth, link de pagamento (Checkout Pro), consulta de pagamentos,
// assinatura dos avisos (x-signature) e relatório de liberações (repasses). Nenhum dado de cartão passa por aqui: o cliente paga
// na página hospedada do Mercado Pago. Os caminhos e campos vêm da documentação oficial (developers.mercadopago.com); o que não
// pôde ser conferido sem a conta de desenvolvedor está marcado «(confirmar)». Plano: docs/modulos/integracoes.md §4.
package mercadopago

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/httpjson"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

const (
	// Provedor é o id do cartão no catálogo da Central.
	Provedor = "mp"
	// RotaRetorno é o final da URL de retorno cadastrada no aplicativo do Mercado Pago:
	// {API pública}/v1/integracoes/retorno/mercadopago.
	RotaRetorno = "mercadopago"

	apiPadrao  = "https://api.mercadopago.com"
	authPadrao = "https://auth.mercadopago.com.br"
	maxResp    = 32 << 20 // o relatório de liberações pode ser grande; o resto são JSONs pequenos
)

// Config é a configuração do aplicativo do Nitrous no Mercado Pago (vem do ambiente, nunca do repositório).
type Config struct {
	ClientID      string
	ClientSecret  string
	WebhookSecret string // «assinatura secreta» do aplicativo (Webhooks › Configurar notificação)
	APIURL        string // só fora de produção: servidor falso
	AuthURL       string // só fora de produção: servidor falso
	Producao      bool
	HTTP          *http.Client
}

func (c Config) api() string { return rede.URLDeAPI(c.Producao, c.APIURL, apiPadrao) }

func (c Config) auth() string { return rede.URLDeAPI(c.Producao, c.AuthURL, authPadrao) }

// Conector implementa integracoes.Conector e integracoes.ConectorOAuth.
type Conector struct {
	cfg Config
	cli *httpjson.Cliente
}

var (
	_ integracoes.Conector      = (*Conector)(nil)
	_ integracoes.ConectorOAuth = (*Conector)(nil)
)

// Novo cria o conector. Sem client id/secret ele só aceita o token colado (opção avançada).
func Novo(cfg Config) *Conector {
	cli := httpjson.Novo(httpjson.Opcoes{HTTP: cfg.HTTP, Nome: "Mercado Pago", Max: maxResp,
		ErroFn: func(status int, corpo []byte) error {
			return &ErroAPI{Status: status, Msg: mensagemDo(status, corpo), Codigo: codigoDo(corpo)}
		}})
	return &Conector{cfg: cfg, cli: cli}
}

// WebhookSecret é a assinatura secreta do aplicativo, para conferir o x-signature dos avisos.
func (c *Conector) WebhookSecret() string { return c.cfg.WebhookSecret }

func (c *Conector) ID() string { return Provedor }

func (c *Conector) Campos() []integracoes.Campo {
	return []integracoes.Campo{{Nome: "access_token", Rotulo: "Access Token de produção", Secreto: true, Obrigatorio: true,
		Ajuda: "Opção avançada: em vez de autorizar no site do Mercado Pago, cole o Access Token da sua aplicação (Suas integrações › Credenciais)."}}
}

// Iniciar: a autorização no site é feita pelo serviço da Central (ConectorOAuth); aqui só o caminho do token colado.
func (c *Conector) Iniciar(context.Context, integracoes.IniciarEntrada) (string, error) {
	return "", integracoes.ErrSemOAuth
}

func (c *Conector) OAuthDisponivel() bool { return c.cfg.ClientID != "" && c.cfg.ClientSecret != "" }
func (c *Conector) RotaRetorno() string   { return RotaRetorno }

func (c *Conector) URLAutorizacao(state, redirect, _ string) string {
	q := url.Values{"client_id": {c.cfg.ClientID}, "response_type": {"code"}, "platform_id": {"mp"}, "state": {state}, "redirect_uri": {redirect}}
	return c.cfg.auth() + "/authorization?" + q.Encode()
}

// Tokens é a resposta de /oauth/token.
type tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expira  int64  `json:"expires_in"`
	UserID  int64  `json:"user_id"`
}

func (c *Conector) pedirToken(ctx context.Context, corpo map[string]string) (integracoes.Credenciais, time.Time, error) {
	corpo["client_id"], corpo["client_secret"] = c.cfg.ClientID, c.cfg.ClientSecret
	var t tokens
	if err := c.chamar(ctx, "", http.MethodPost, "/oauth/token", nil, corpo, &t); err != nil {
		var e *ErroAPI
		if errors.As(err, &e) && (e.Status == 400 || e.Status == 401) && corpo["grant_type"] == "refresh_token" {
			return nil, time.Time{}, integracoes.ErrReautorizar
		}
		return nil, time.Time{}, err
	}
	if t.Access == "" {
		return nil, time.Time{}, errors.New("o Mercado Pago não devolveu o acesso")
	}
	cred := integracoes.Credenciais{"access_token": t.Access}
	if t.Refresh != "" {
		cred["refresh_token"] = t.Refresh
	}
	var exp time.Time
	if t.Expira > 0 {
		exp = time.Now().Add(time.Duration(t.Expira) * time.Second)
	}
	return cred, exp, nil
}

func (c *Conector) TrocarCodigo(ctx context.Context, code, redirect, _ string) (integracoes.Credenciais, time.Time, error) {
	return c.pedirToken(ctx, map[string]string{"grant_type": "authorization_code", "code": code, "redirect_uri": redirect})
}

func (c *Conector) Renovar(ctx context.Context, cred integracoes.Credenciais, _ string) (integracoes.Credenciais, time.Time, error) {
	novo, exp, err := c.pedirToken(ctx, map[string]string{"grant_type": "refresh_token", "refresh_token": cred["refresh_token"]})
	if err == nil && novo["refresh_token"] == "" { // o Mercado Pago troca o refresh_token a cada renovação; se não vier, mantém o antigo
		novo["refresh_token"] = cred["refresh_token"]
	}
	return novo, exp, err
}

// Usuario é a conta do vendedor.
type Usuario struct {
	ID       string
	Apelido  string
	Email    string
	Cadastro string
}

func (c *Conector) UsuarioAtual(ctx context.Context, token string) (Usuario, error) {
	var r struct {
		ID       json.Number `json:"id"`
		Nickname string      `json:"nickname"`
		Email    string      `json:"email"`
		Nome     string      `json:"first_name"`
	}
	if err := c.chamar(ctx, token, http.MethodGet, "/users/me", nil, nil, &r); err != nil {
		return Usuario{}, err
	}
	if r.ID == "" {
		return Usuario{}, errors.New("o Mercado Pago não identificou a conta")
	}
	return Usuario{ID: r.ID.String(), Apelido: r.Nickname, Email: r.Email}, nil
}

func (c *Conector) Testar(ctx context.Context, cred integracoes.Credenciais, _ string) (integracoes.Teste, error) {
	if cred["access_token"] == "" {
		return integracoes.Teste{}, errors.New("informe o Access Token")
	}
	u, err := c.UsuarioAtual(ctx, cred["access_token"])
	if err != nil {
		return integracoes.Teste{}, err
	}
	apelido := "Mercado Pago"
	if u.Apelido != "" {
		apelido += " " + u.Apelido
	}
	return integracoes.Teste{ExtContaID: u.ID, Apelido: apelido, Escopos: []string{"pagamentos", "relatorios"}}, nil
}

// ErroAPI é uma recusa do Mercado Pago. A mensagem é a que o provedor devolve (sem segredo) ou um texto nosso.
type ErroAPI struct {
	Status int
	Msg    string
	Codigo string // primeiro «errors[].code» (API Orders), quando vem
}

// errosOrdem é o formato de erro da API Orders: {"errors":[{"code","message"}]}.
type errosOrdem struct {
	Erros []struct {
		Codigo   string `json:"code"`
		Mensagem string `json:"message"`
	} `json:"errors"`
}

func codigoDo(corpo []byte) string {
	var r errosOrdem
	_ = json.Unmarshal(corpo, &r) //json:ok corpo de erro torto: fica sem código
	if len(r.Erros) == 0 {
		return ""
	}
	return r.Erros[0].Codigo
}

// textoCodigo explica em português os códigos da maquininha que o caixa pode ver.
var textoCodigo = map[string]string{
	"already_queued_order_for_terminal": "a maquininha já tem uma cobrança aguardando: conclua ou cancele no aparelho e tente novamente",
	"forbidden_checking_terminal_owner": "esta maquininha não pertence à conta conectada",
	"idempotency_key_already_used":      "este envio já foi feito com outros dados",
	"resource_locked":                   "o envio anterior ainda está sendo processado",
}

func (e *ErroAPI) Error() string { return e.Msg }

// Credencial diz se o erro é de autorização (token inválido, vencido ou sem permissão).
func (e *ErroAPI) Credencial() bool {
	// o 403 de um aparelho que não é da conta recusa só aquele envio; a conexão continua boa
	return e.Status == 401 || e.Status == 403 && e.Codigo != "forbidden_checking_terminal_owner"
}

// NaoEncontrado diz se o recurso não existe.
func (e *ErroAPI) NaoEncontrado() bool { return e.Status == 404 }

func mensagemDo(status int, corpo []byte) string {
	var r struct {
		Message string `json:"message"`
		Error   string `json:"error"`
		Causas  []struct {
			Descricao string `json:"description"`
		} `json:"cause"`
	}
	_ = json.Unmarshal(corpo, &r) //json:ok corpo de erro do Mercado Pago: se vier torto, a mensagem cai no texto padrão
	msg := r.Message
	if msg == "" {
		msg = r.Error
	}
	if len(r.Causas) > 0 && r.Causas[0].Descricao != "" {
		msg += ": " + r.Causas[0].Descricao
	}
	if t, ok := textoCodigo[codigoDo(corpo)]; ok {
		return t
	}
	if msg == "" {
		var o errosOrdem
		_ = json.Unmarshal(corpo, &o) //json:ok idem
		if len(o.Erros) > 0 {
			msg = o.Erros[0].Mensagem
			if msg == "" {
				msg = o.Erros[0].Codigo
			}
		}
	}
	switch {
	case status == 401:
		return "o Mercado Pago recusou a credencial (token inválido ou vencido)"
	case status == 403:
		return "o Mercado Pago negou a permissão para esta operação"
	case status == 429:
		return "o Mercado Pago solicitou aguardar (limite de chamadas atingido)"
	case status >= 500:
		return "o Mercado Pago está indisponível agora"
	case msg == "":
		return "o Mercado Pago recusou o pedido (HTTP " + strconv.Itoa(status) + ")"
	}
	msg = texto.LimitarBytes(msg, 300)
	return "o Mercado Pago recusou o pedido: " + msg
}

// chamar faz uma chamada JSON. token vazio = sem Authorization (rota do OAuth). saida pode ser nil.
func (c *Conector) chamar(ctx context.Context, token, metodo, caminho string, query url.Values, corpo any, saida any, cabecalhos ...string) error {
	return c.cli.JSON(ctx, metodo, c.cfg.api()+caminho, token, query, corpo, saida, cabecalhos...)
}

func (c *Conector) bruto(ctx context.Context, token, metodo, caminho string, query url.Values, corpo any, cabecalhos ...string) ([]byte, error) {
	return c.cli.Bruto(ctx, metodo, c.cfg.api()+caminho, token, query, corpo, cabecalhos...)
}

// ---------- Link de pagamento (Checkout Pro) ----------

// PreferenciaPedido é o que o Nitrous pede: uma cobrança única, um item, sem dado do cartão.
type PreferenciaPedido struct {
	Titulo          string
	Valor           decimal.Decimal
	Referencia      string // external_reference: o id da cobrança no Nitrous
	NotificationURL string
	Expira          time.Time
	Chave           string // X-Idempotency-Key: refazer o pedido não cria outra preferência
}

type Preferencia struct {
	ID               string
	InitPoint        string
	SandboxInitPoint string
}

func (c *Conector) CriarPreferencia(ctx context.Context, token string, p PreferenciaPedido) (Preferencia, error) {
	corpo := map[string]any{
		"items":                []map[string]any{{"id": p.Referencia, "title": p.Titulo, "quantity": 1, "currency_id": "BRL", "unit_price": json.Number(p.Valor.StringFixed(2))}},
		"external_reference":   p.Referencia,
		"notification_url":     p.NotificationURL,
		"expires":              true,
		"expiration_date_from": time.Now().Format("2006-01-02T15:04:05.000-07:00"),
		"expiration_date_to":   p.Expira.Format("2006-01-02T15:04:05.000-07:00"),
	}
	var r struct {
		ID      string `json:"id"`
		Init    string `json:"init_point"`
		Sandbox string `json:"sandbox_init_point"`
	}
	if err := c.chamar(ctx, token, http.MethodPost, "/checkout/preferences", nil, corpo, &r, "X-Idempotency-Key", p.Chave); err != nil {
		return Preferencia{}, err
	}
	if r.ID == "" || (r.Init == "" && r.Sandbox == "") {
		return Preferencia{}, errors.New("o Mercado Pago não devolveu o link de pagamento")
	}
	return Preferencia{ID: r.ID, InitPoint: r.Init, SandboxInitPoint: r.Sandbox}, nil
}

// Pagamento é o que o Mercado Pago diz de um pagamento (a única fonte para baixar). Sem dado de cartão.
type Pagamento struct {
	ID            string
	Status        string // approved, pending, in_process, rejected, cancelled, refunded, charged_back, authorized, in_mediation
	Detalhe       string
	Valor         decimal.Decimal
	Reembolsado   decimal.Decimal
	Taxa          decimal.Decimal
	Referencia    string
	AprovadoEm    time.Time
	Metodo        string // pix, credit_card, debit_card, account_money…
	PreferenciaID string
	LiberaEm      time.Time // money_release_date: quando o dinheiro fica disponível na conta Mercado Pago
	Parcelas      int
}

type pagamentoJSON struct {
	ID          json.Number     `json:"id"`
	Status      string          `json:"status"`
	Detalhe     string          `json:"status_detail"`
	Valor       decimal.Decimal `json:"transaction_amount"`
	Reembolsado decimal.Decimal `json:"transaction_amount_refunded"`
	Referencia  string          `json:"external_reference"`
	Aprovado    string          `json:"date_approved"`
	Metodo      string          `json:"payment_type_id"`
	Libera      string          `json:"money_release_date"`
	Parcelas    int             `json:"installments"`
	Taxas       []struct {
		Valor decimal.Decimal `json:"amount"`
	} `json:"fee_details"`
	Ordem struct {
		ID json.Number `json:"id"`
	} `json:"order"`
}

func (j pagamentoJSON) pagamento() Pagamento {
	p := Pagamento{ID: j.ID.String(), Status: j.Status, Detalhe: j.Detalhe, Valor: j.Valor, Reembolsado: j.Reembolsado, Referencia: j.Referencia, Metodo: j.Metodo}
	for _, t := range j.Taxas {
		p.Taxa = p.Taxa.Add(t.Valor)
	}
	p.AprovadoEm, p.LiberaEm, p.Parcelas = instante(j.Aprovado), instante(j.Libera), j.Parcelas
	return p
}

func instante(v string) time.Time {
	for _, f := range []string{"2006-01-02T15:04:05.000Z07:00", time.RFC3339Nano} {
		if t, err := time.Parse(f, v); err == nil {
			return t
		}
	}
	return time.Time{}
}

// ObterPagamento consulta um pagamento (GET /v1/payments/{id}).
func (c *Conector) ObterPagamento(ctx context.Context, token, id string) (Pagamento, error) {
	if id == "" || strings.ContainsAny(id, "/?#% ") {
		return Pagamento{}, errors.New("identificador de pagamento inválido")
	}
	var j pagamentoJSON
	if err := c.chamar(ctx, token, http.MethodGet, "/v1/payments/"+id, nil, nil, &j); err != nil {
		return Pagamento{}, err
	}
	return j.pagamento(), nil
}

// BuscarPagamentos acha os pagamentos de uma cobrança pelo external_reference (rotina de reserva, quando o aviso não chegou).
func (c *Conector) BuscarPagamentos(ctx context.Context, token, referencia string) ([]Pagamento, error) {
	var r struct {
		Results []pagamentoJSON `json:"results"`
	}
	q := url.Values{"external_reference": {referencia}, "sort": {"date_created"}, "criteria": {"desc"}, "limit": {"20"}}
	if err := c.chamar(ctx, token, http.MethodGet, "/v1/payments/search", q, nil, &r); err != nil {
		return nil, err
	}
	out := make([]Pagamento, 0, len(r.Results))
	for _, j := range r.Results {
		out = append(out, j.pagamento())
	}
	return out, nil
}

func (e *ErroAPI) String() string { return fmt.Sprintf("%d %s", e.Status, e.Msg) }
