// Package asaas é o cliente do Asaas para as mensalidades do Nitrous (SAAS-06): clientes, cobranças, exclusão e estorno. A chave é da
// PLATAFORMA e vem só do ambiente do servidor. Nenhum dado de cartão passa por aqui: quem paga usa a fatura hospedada (invoiceUrl).
// Caminhos e campos: docs.asaas.com (conferidos em 02/01/2027); o que não pôde ser conferido sem conta está marcado «(confirmar)».
// O Asaas não documenta cabeçalho de idempotência: quem cria consulta antes pela externalReference.
package asaas

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/integracoes/httpjson"
	"nitrous/api/internal/platform/rede"
)

const (
	URLProducao = "https://api.asaas.com/v3"
	URLTestes   = "https://api-sandbox.asaas.com/v3"
	// dominio é o único para onde um link de fatura pode apontar.
	dominio = "asaas.com"
)

// Situações da cobrança no Asaas que o Nitrous entende.
const (
	StatusPendente   = "PENDING"
	StatusConfirmada = "CONFIRMED"
	StatusRecebida   = "RECEIVED"
	StatusDinheiro   = "RECEIVED_IN_CASH"
	StatusVencida    = "OVERDUE"
	StatusEstornada  = "REFUNDED"
	StatusEstornando = "REFUND_IN_PROGRESS"
	StatusEstornoReq = "REFUND_REQUESTED"
	StatusContestada = "CHARGEBACK_REQUESTED"
	StatusDisputa    = "CHARGEBACK_DISPUTE"
	StatusAguardaRev = "AWAITING_CHARGEBACK_REVERSAL"
)

// Formas de pagamento.
const (
	FormaLivre  = "UNDEFINED" // quem paga escolhe na fatura
	FormaBoleto = "BOLETO"
	FormaPix    = "PIX"
	FormaCartao = "CREDIT_CARD"
)

// Estorno concluído só com este status (R19).
const EstornoConcluido = "DONE"

// Config é a configuração do cliente. HTTP só é trocado pelos testes e pelo Asaas falso.
type Config struct {
	Chave    string
	Producao bool   // usa o endereço de produção (modo «producao»)
	APIURL   string // só fora de produção
	HTTP     *http.Client
}

// Cliente fala com o Asaas. Depois de um 429, recusa chamadas até o RateLimit-Reset.
type Cliente struct {
	cfg  Config
	http *httpjson.Cliente

	mu       sync.Mutex
	pausaAte time.Time
}

// ErroAPI é uma recusa do Asaas: só o status e o código; a descrição do provedor não vai para registro nem para a tela.
type ErroAPI struct {
	Status int
	Codigo string
}

func (e *ErroAPI) Error() string {
	return "o Asaas recusou o pedido (" + strconv.Itoa(e.Status) + " " + e.Codigo + ")"
}

// ErrLimite: o Asaas pediu para esperar (429).
var ErrLimite = errors.New("o Asaas atingiu o limite de requisições; tente mais tarde")

// Incerto diz se a chamada pode ter sido atendida apesar do erro (rede ou 5xx): antes de repetir um POST, consulte.
func Incerto(err error) bool {
	var r httpjson.ErroRede
	var a *ErroAPI
	return errors.As(err, &r) || (errors.As(err, &a) && a.Status >= 500)
}

func Novo(cfg Config) *Cliente {
	c := &Cliente{cfg: cfg}
	base := cfg.HTTP
	if base == nil {
		base = &http.Client{Timeout: 25 * time.Second, CheckRedirect: rede.SemRedirecionar}
	}
	h := *base
	h.Transport = &guardaLimite{c: c, base: base.Transport}
	c.http = httpjson.Novo(httpjson.Opcoes{HTTP: &h, Nome: "Asaas", UserAgent: "NitrousERP", ErroFn: erroDe})
	return c
}

// guardaLimite guarda o RateLimit-Reset (segundos) de um 429: o erro comum não leva os cabeçalhos.
type guardaLimite struct {
	c    *Cliente
	base http.RoundTripper
}

func (g *guardaLimite) RoundTrip(r *http.Request) (*http.Response, error) {
	t := g.base
	if t == nil {
		t = http.DefaultTransport
	}
	res, err := t.RoundTrip(r)
	if err == nil && res.StatusCode == http.StatusTooManyRequests {
		s, e := strconv.Atoi(res.Header.Get("RateLimit-Reset"))
		if e != nil || s < 1 {
			s = 60
		}
		g.c.mu.Lock()
		g.c.pausaAte = time.Now().Add(time.Duration(min(s, 3600)) * time.Second)
		g.c.mu.Unlock()
	}
	return res, err
}

func erroDe(status int, corpo []byte) error {
	var r struct {
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(corpo, &r)
	e := &ErroAPI{Status: status}
	if len(r.Errors) > 0 {
		e.Codigo = r.Errors[0].Code
	}
	return e
}

func (c *Cliente) base() string {
	padrao := URLTestes
	if c.cfg.Producao {
		padrao = URLProducao
	}
	return rede.URLDeAPI(c.cfg.Producao, c.cfg.APIURL, padrao)
}

func (c *Cliente) chamar(ctx context.Context, metodo, caminho string, q url.Values, corpo, saida any) error {
	c.mu.Lock()
	pausado := time.Now().Before(c.pausaAte)
	c.mu.Unlock()
	if pausado {
		return ErrLimite
	}
	err := c.http.JSON(ctx, metodo, c.base()+caminho, "", q, corpo, saida, "access_token", c.cfg.Chave)
	var a *ErroAPI
	if errors.As(err, &a) && a.Status == http.StatusTooManyRequests {
		return ErrLimite
	}
	return err
}

// ---------- clientes ----------

// NovoClienteExterno é o que vai ao Asaas sobre a empresa (LGPD: só isto). Os avisos do Asaas ficam desligados (R25).
type NovoClienteExterno struct {
	Nome                string `json:"name"`
	CpfCnpj             string `json:"cpfCnpj"`
	Email               string `json:"email,omitempty"`
	Telefone            string `json:"mobilePhone,omitempty"`
	ReferenciaExterna   string `json:"externalReference"`
	SemAvisosDoProvedor bool   `json:"notificationDisabled"`
}

// ClienteExterno é o cliente no Asaas.
type ClienteExterno struct {
	ID                string `json:"id"`
	CpfCnpj           string `json:"cpfCnpj"`
	ReferenciaExterna string `json:"externalReference"`
}

func (c *Cliente) CriarCliente(ctx context.Context, in NovoClienteExterno) (ClienteExterno, error) {
	var out ClienteExterno
	err := c.chamar(ctx, http.MethodPost, "/customers", nil, in, &out)
	return out, err
}

// BuscarClientes procura pelo CNPJ ou CPF (a API permite duplicados; quem chama escolhe pela referência).
func (c *Cliente) BuscarClientes(ctx context.Context, cpfCnpj string) ([]ClienteExterno, error) {
	var out struct {
		Data []ClienteExterno `json:"data"`
	}
	err := c.chamar(ctx, http.MethodGet, "/customers", url.Values{"cpfCnpj": {cpfCnpj}, "limit": {"100"}}, nil, &out)
	return out.Data, err
}

// ---------- cobranças ----------

// NovaCobranca é um POST /v3/payments. Valor vai como número decimal (nunca float).
type NovaCobranca struct {
	Cliente           string      `json:"customer"`
	Forma             string      `json:"billingType"`
	Valor             json.Number `json:"value"`
	Vencimento        string      `json:"dueDate"` // AAAA-MM-DD
	ReferenciaExterna string      `json:"externalReference"`
	Descricao         string      `json:"description,omitempty"`
}

// Estorno é um item de payment.refunds (confirmar no ambiente de testes).
type Estorno struct {
	Status string          `json:"status"`
	Valor  decimal.Decimal `json:"value"`
}

// Cobranca é a cobrança como o Asaas a devolve.
type Cobranca struct {
	ID                string          `json:"id"`
	Cliente           string          `json:"customer"`
	Status            string          `json:"status"`
	Forma             string          `json:"billingType"`
	Valor             decimal.Decimal `json:"value"`
	Vencimento        string          `json:"dueDate"`
	PagoEm            string          `json:"paymentDate"`
	ReferenciaExterna string          `json:"externalReference"`
	Link              string          `json:"invoiceUrl"`
	LinkBoleto        string          `json:"bankSlipUrl"`
	Excluida          bool            `json:"deleted"`
	Estornos          []Estorno       `json:"refunds"`
}

// Paga diz se o dinheiro foi confirmado (R8).
func (c Cobranca) Paga() bool {
	return c.Status == StatusConfirmada || c.Status == StatusRecebida || c.Status == StatusDinheiro
}

// Estornado soma os estornos concluídos.
func (c Cobranca) Estornado() decimal.Decimal {
	var t decimal.Decimal
	for _, e := range c.Estornos {
		if e.Status == EstornoConcluido {
			t = t.Add(e.Valor)
		}
	}
	if t.IsZero() && c.Status == StatusEstornada {
		return c.Valor
	}
	return t
}

func (c *Cliente) CriarCobranca(ctx context.Context, in NovaCobranca) (Cobranca, error) {
	var out Cobranca
	err := c.chamar(ctx, http.MethodPost, "/payments", nil, in, &out)
	return out, err
}

func (c *Cliente) ObterCobranca(ctx context.Context, id string) (Cobranca, error) {
	var out Cobranca
	err := c.chamar(ctx, http.MethodGet, "/payments/"+url.PathEscape(id), nil, nil, &out)
	return out, err
}

// Filtro da lista de cobranças; campos vazios não filtram.
type Filtro struct {
	ReferenciaExterna, Cliente, Status string
	PagasDesde                         string // AAAA-MM-DD (paymentDate[ge], confirmar)
	Deslocamento                       int
}

// ListarCobrancas devolve até 100 por página e se há mais.
func (c *Cliente) ListarCobrancas(ctx context.Context, f Filtro) ([]Cobranca, bool, error) {
	q := url.Values{"limit": {"100"}, "offset": {strconv.Itoa(f.Deslocamento)}}
	for k, v := range map[string]string{"externalReference": f.ReferenciaExterna, "customer": f.Cliente, "status": f.Status, "paymentDate[ge]": f.PagasDesde} {
		if v != "" {
			q.Set(k, v)
		}
	}
	var out struct {
		Data    []Cobranca `json:"data"`
		HasMore bool       `json:"hasMore"`
	}
	err := c.chamar(ctx, http.MethodGet, "/payments", q, nil, &out)
	return out.Data, out.HasMore, err
}

// ExcluirCobranca remove uma cobrança não paga (não é estorno).
func (c *Cliente) ExcluirCobranca(ctx context.Context, id string) error {
	return c.chamar(ctx, http.MethodDelete, "/payments/"+url.PathEscape(id), nil, nil, nil)
}

// Estornar devolve cartão ou Pix; valor zero é o total.
func (c *Cliente) Estornar(ctx context.Context, id string, valor decimal.Decimal) (Cobranca, error) {
	corpo := map[string]any{}
	if valor.IsPositive() {
		corpo["value"] = json.Number(valor.StringFixed(2))
	}
	var out Cobranca
	err := c.chamar(ctx, http.MethodPost, "/payments/"+url.PathEscape(id)+"/refund", nil, corpo, &out)
	return out, err
}

// EstornarBoleto devolve o endereço onde o pagador informa a conta.
func (c *Cliente) EstornarBoleto(ctx context.Context, id string) (string, error) {
	var out struct {
		URL string `json:"requestUrl"`
	}
	err := c.chamar(ctx, http.MethodPost, "/payments/"+url.PathEscape(id)+"/bankSlip/refund", nil, map[string]any{}, &out)
	return out.URL, err
}

// LinkSeguro devolve o endereço só se for https num domínio do Asaas; senão, vazio (nunca gravar nem abrir outro).
func LinkSeguro(bruto string) string {
	u, motivo := rede.ValidarURL(strings.TrimSpace(bruto), rede.Regras{SoHTTPS: true, ExigeHost: true, SemUsuario: true, SemPorta: true, MaxBytes: 500})
	if motivo != rede.URLOk {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	if h != dominio && !strings.HasSuffix(h, "."+dominio) {
		return ""
	}
	return u.String()
}
