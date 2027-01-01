// Package amazon é o conector da Amazon Brasil (Selling Partner API, SP-API) para os canais de venda (CON-05b).
// Só ele conhece as URLs, os nomes de campo e as regras da Amazon; o service dos canais fala com conector.Conector.
//
// Fontes (developer-docs.amazon.com/sp-api e os modelos oficiais em github.com/amzn/selling-partner-api-models, lidos em 03/12/2026).
// O que o modelo oficial confirma está dito como fato; o que só a conta de desenvolvedor confirma está marcado «confirmar»
// (PENDENCIAS.md, CON-05b):
//   - Autorização do vendedor (OAuth «website workflow» do Login with Amazon, LWA): o vendedor abre, na Seller Central do Brasil,
//     https://sellercentral.amazon.com.br/apps/authorize/consent?application_id=<id da solução>&state=<state>&version=beta
//     («version=beta» só enquanto o aplicativo está em rascunho). O retorno traz spapi_oauth_code (de uso único), selling_partner_id
//     (o id do vendedor, que nenhuma outra chamada devolve) e o state. A troca é POST https://api.amazon.com/auth/o2/token
//     (grant_type authorization_code | refresh_token, client_id e client_secret do LWA). O access_token vale 1 hora; o refresh token
//     NÃO gira: é o mesmo até o vendedor revogar. https://developer-docs.amazon.com/sp-api/docs/authorizing-selling-partner-applications
//     Confirmar: se redirect_uri entra na URL de consentimento (mandamos; a Amazon usa a registrada no aplicativo).
//   - Chamadas: https://sellingpartnerapi-na.amazon.com (o Brasil fica na região América do Norte), marketplace A2Q3Y263D00KWC. Desde
//     out/2023 só o cabeçalho x-amz-access-token (LWA) é preciso; a assinatura AWS SigV4 e o papel IAM acabaram.
//   - Pedidos: Orders API v2026-01-01 (GET /orders/2026-01-01/orders = searchOrders e /{orderId} = getOrder). A v0 está obsoleta desde
//     28/01/2026 e sai do ar em 27/03/2027 (calendário de descontinuação do SP-API), por isso NÃO usamos a v0. searchOrders aceita
//     lastUpdatedAfter, paginationToken e includedData (BUYER, RECIPIENT, PROCEEDS, FULFILLMENT, PACKAGES, TAX…); o comprador e o
//     endereço vêm por papel (não há mais Restricted Data Token). Limites padrão: searchOrders 0,0056 req/s (rajada 20), getOrder
//     0,5 req/s (rajada 30). O Brasil traz o CPF/CNPJ do comprador em tax.taxRegistrations e o estado da nota em
//     tax.taxInvoicing.invoiceStatus (NOT_FOUND = a Amazon pede a nota).
//   - Estoque e preço: Listings Items API 2021-08-01 (PATCH /listings/2021-08-01/items/{sellerId}/{sku}, 5 req/s). É a API que a
//     Amazon recomenda para atualizar anúncios um a um; o Feeds API (JSON_LISTINGS_FEED) é o caminho em lote e fica para volumes
//     maiores. O PATCH exige o productType (lido do próprio anúncio). A listagem é searchListingsItems (20 por página, até 1000 SKUs).
//   - NF-e: Shipment Invoicing API v0 (POST /fba/outbound/brazil/v0/shipments/{shipmentId}/invoice, corpo InvoiceContent em base64 e
//     ContentMD5Value, 1,133 req/s). O shipmentId é o fulfillmentOrderId do pedido (a Amazon diz que são idênticos). Papel exigido:
//     Tax Invoicing (Restricted). Confirmar: a documentação restringe este caminho a pedidos FBA Onsite do Brasil; para FBM e Easy Ship
//     o envio da nota pode ser outro (a conta de desenvolvedor diz).
//
// Sem fila de notificações nesta etapa: os pedidos entram por consulta periódica («alterados desde a última rodada»).
package amazon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/texto"
)

// Canal é o código do canal no registro e nas contas.
const Canal = "amazon"

// Endereços oficiais e o marketplace do Brasil.
const (
	APIPadrao     = "https://sellingpartnerapi-na.amazon.com"
	AuthPadrao    = "https://sellercentral.amazon.com.br"
	TokenPadrao   = "https://api.amazon.com"
	MarketplaceBR = "A2Q3Y263D00KWC"
)

const (
	esperaPadrao     = 30 * time.Second
	esperaMaxima     = 10 * time.Minute
	vidaAcessoPadrao = time.Hour
	nome             = "Amazon"
)

var reVendedor = regexp.MustCompile(`^[A-Z0-9]{5,20}$`)

// Config liga o conector ao aplicativo do Nitrous no SP-API. AppID (application_id da solução), ClientID e ClientSecret (LWA)
// vêm do ambiente da implantação (nunca do repositório nem do banco de uma empresa). APIURL, AuthURL e TokenURL só existem para os
// testes (servidor falso): em produção qualquer valor diferente do vazio é recusado.
type Config struct {
	AppID        string
	ClientID     string
	ClientSecret string
	Rascunho     bool // aplicativo ainda em rascunho na Amazon: a URL de consentimento leva version=beta
	APIURL       string
	AuthURL      string // o que o NAVEGADOR abre (Seller Central)
	TokenURL     string // o que a API chama (LWA); no teste os dois diferem, pela rede do Docker
	Producao     bool
}

// Conector fala com a Amazon.
type Conector struct {
	cfg     Config
	api     string
	auth    string
	token   string
	cliente *http.Client
	agora   func() time.Time
}

// Novo valida a configuração e monta o conector. cliente nil usa o cliente seguro do pacote conector.
func Novo(cfg Config, cliente *http.Client) (*Conector, error) {
	cfg.AppID, cfg.ClientID, cfg.ClientSecret = strings.TrimSpace(cfg.AppID), strings.TrimSpace(cfg.ClientID), strings.TrimSpace(cfg.ClientSecret)
	if cfg.AppID == "" || cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, errors.New("amazon: application_id, client_id e client_secret são obrigatórios")
	}
	if cfg.Producao && (cfg.APIURL != "" || cfg.AuthURL != "" || cfg.TokenURL != "") {
		return nil, errors.New("amazon: os endereços da API só podem ser trocados fora de produção")
	}
	api, auth, tok := strings.TrimRight(cfg.APIURL, "/"), strings.TrimRight(cfg.AuthURL, "/"), strings.TrimRight(cfg.TokenURL, "/")
	if api == "" {
		api = APIPadrao
	}
	if auth == "" {
		auth = AuthPadrao
	}
	if tok == "" {
		tok = TokenPadrao
	}
	if cliente == nil {
		cliente = conector.NovoClienteHTTP(cfg.Producao, 30*time.Second)
	}
	return &Conector{cfg: cfg, api: api, auth: auth, token: tok, cliente: cliente, agora: time.Now}, nil
}

func (c *Conector) Canal() string { return Canal }

func (c *Conector) Recursos() conector.Recursos {
	return conector.Recursos{Anuncios: true, Estoque: true, Preco: true, Pedidos: true, NFe: true}
}

// Limite: as cotas da Amazon são por vendedor e por operação (cabeçalho x-amzn-RateLimit-Limit); o limite do canal inteiro é
// conservador e o 429 faz o canal recuar (conector.ErrLimite).
func (c *Conector) Limite() conector.Limite {
	return conector.Limite{Chamadas: 150, Janela: time.Minute}
}

// ---------- OAuth (LWA) ----------

func (c *Conector) URLAutorizacao(state, retorno string) string {
	q := url.Values{"application_id": {c.cfg.AppID}, "state": {state}, "redirect_uri": {retorno}}
	if c.cfg.Rascunho {
		q.Set("version", "beta")
	}
	return c.auth + "/apps/authorize/consent?" + q.Encode()
}

type tokenResposta struct {
	Acesso    string `json:"access_token"`
	Renovacao string `json:"refresh_token"`
	ExpiraEm  int    `json:"expires_in"`
}

func (t tokenResposta) credencial(agora time.Time, renovacaoAnterior string) (conector.Credencial, error) {
	if t.Renovacao == "" {
		t.Renovacao = renovacaoAnterior // o LWA não gira o refresh token: vale o mesmo
	}
	if t.Acesso == "" || t.Renovacao == "" {
		return conector.Credencial{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada da Amazon ao autorizar."}
	}
	vida := time.Duration(t.ExpiraEm) * time.Second
	if vida <= 0 {
		vida = vidaAcessoPadrao
	}
	return conector.Credencial{Acesso: t.Acesso, Renovacao: t.Renovacao, ExpiraEm: agora.Add(vida)}, nil
}

func (c *Conector) pedirToken(ctx context.Context, corpo url.Values) (tokenResposta, error) {
	corpo.Set("client_id", c.cfg.ClientID)
	corpo.Set("client_secret", c.cfg.ClientSecret)
	r, err := conector.Fazer(ctx, c.cliente, nome, conector.Pedido{Metodo: http.MethodPost, URL: c.token + "/auth/o2/token",
		Tipo: "application/x-www-form-urlencoded;charset=UTF-8", Corpo: []byte(corpo.Encode())})
	if err != nil {
		return tokenResposta{}, err
	}
	if r.Status == http.StatusOK {
		var t tokenResposta
		if err := json.Unmarshal(r.Corpo, &t); err != nil {
			return tokenResposta{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada da Amazon ao autorizar."}
		}
		return t, nil
	}
	var e struct {
		Erro string `json:"error"`
	}
	_ = json.Unmarshal(r.Corpo, &e) //json:ok resposta de erro da Amazon: corpo ilegível cai na tradução pelo status HTTP
	switch {
	case r.Status == http.StatusTooManyRequests:
		return tokenResposta{}, limiteDe(r.Cab)
	case r.Status >= 500:
		return tokenResposta{}, indisponivel()
	case e.Erro == "invalid_client" || e.Erro == "unauthorized_client":
		return tokenResposta{}, &conector.ErrIndisponivel{Msg: "O aplicativo do Nitrous não foi aceito pela Amazon (configuração do servidor). Avise o suporte."}
	case r.Status == http.StatusBadRequest || r.Status == http.StatusUnauthorized || r.Status == http.StatusForbidden:
		return tokenResposta{}, &conector.ErrAutenticacao{Codigo: "invalid_grant", Msg: "A Amazon recusou a autorização. Conecte a conta novamente."}
	}
	return tokenResposta{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada da Amazon ao autorizar."}
}

// ParametrosRetorno: além do código (spapi_oauth_code, que o service lê no lugar do «code»), o retorno traz o selling_partner_id.
func (c *Conector) ParametrosRetorno() []string { return []string{"selling_partner_id"} }

// TrocarCodigoComExtras é o caminho do service: o id do vendedor vem do retorno.
func (c *Conector) TrocarCodigoComExtras(ctx context.Context, code, retorno string, extras map[string]string) (conector.Credencial, conector.ContaExterna, error) {
	vendedor := strings.TrimSpace(extras["selling_partner_id"])
	if vendedor == "" {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "sem_vendedor", Msg: "A Amazon não informou o vendedor autorizado. Conecte novamente."}
	}
	return c.TrocarCodigo(ctx, code+"|"+vendedor, retorno)
}

// TrocarCodigo aceita o código no formato «código|selling_partner_id» (o service o monta; a suíte de contrato o usa assim). A Amazon
// não diz se o vendedor é pessoa jurídica: a conta entra como PJ (decisão em PENDENCIAS.md) e só vale se vender no Brasil.
func (c *Conector) TrocarCodigo(ctx context.Context, code, retorno string) (conector.Credencial, conector.ContaExterna, error) {
	code, vendedor, ok := strings.Cut(code, "|")
	if !ok || strings.TrimSpace(code) == "" || !reVendedor.MatchString(vendedor) {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "invalid_grant", Msg: "A Amazon recusou a autorização. Conecte a conta novamente."}
	}
	t, err := c.pedirToken(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {retorno}})
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	cred, err := t.credencial(c.agora(), "")
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	cred.ContaExtID = vendedor
	vendeNoBrasil := false
	var part struct {
		Payload []struct {
			Marketplace struct {
				ID string `json:"id"`
			} `json:"marketplace"`
			Loja         string `json:"storeName"`
			Participacao struct {
				Participa bool `json:"isParticipating"`
			} `json:"participation"`
		} `json:"payload"`
	}
	if err := c.get(ctx, cred, "/sellers/v1/marketplaceParticipations", &part); err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	loja := ""
	for _, p := range part.Payload {
		if p.Marketplace.ID == MarketplaceBR && p.Participacao.Participa {
			loja = strings.TrimSpace(p.Loja)
			vendeNoBrasil = true
		}
	}
	if !vendeNoBrasil {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "sem_marketplace", Msg: "Este vendedor não vende na Amazon Brasil. Conecte uma conta do marketplace brasileiro."}
	}
	if err := c.confirmarVendedor(ctx, cred, vendedor); err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	return cred, conector.ContaExterna{ID: vendedor, Apelido: loja, Tipo: "PJ"}, nil
}

// confirmarVendedor amarra o selling_partner_id do retorno ao token: o retorno do OAuth passa pelo navegador, e só o token prova de quem
// é a conta. searchListingsItems leva o id do vendedor no caminho e a Amazon recusa (403) um id que não é o do token; nesse caso nada é
// salvo.
func (c *Conector) confirmarVendedor(ctx context.Context, cred conector.Credencial, vendedor string) error {
	r, err := c.chamar(ctx, cred, http.MethodGet, caminhoListagem+url.PathEscape(vendedor)+"?"+url.Values{"marketplaceIds": {MarketplaceBR}, "pageSize": {"1"}}.Encode(), nil)
	if err != nil {
		return err
	}
	if r.Status == http.StatusForbidden || r.Status == http.StatusNotFound || r.Status == http.StatusUnauthorized {
		return &conector.ErrAutenticacao{Codigo: "vendedor_diferente", Msg: "A Amazon não confirmou o vendedor desta autorização. Conecte a conta novamente."}
	}
	return traduzir(r)
}

// Renovar usa o refresh token (que não muda) e devolve o novo token de acesso. Quem chama precisa serializar (o service já faz).
func (c *Conector) Renovar(ctx context.Context, cr conector.Credencial) (conector.Credencial, error) {
	t, err := c.pedirToken(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {cr.Renovacao}})
	if err != nil {
		return conector.Credencial{}, err
	}
	nova, err := t.credencial(c.agora(), cr.Renovacao)
	nova.ContaExtID = cr.ContaExtID
	return nova, err
}

// ---------- HTTP ----------

// lerErro devolve o primeiro erro do formato do SP-API: {"errors":[{"code","message","details"}]}.
func lerErro(corpo []byte) (codigo, msg string) {
	var e struct {
		Erros []struct {
			Codigo   string `json:"code"`
			Mensagem string `json:"message"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(corpo, &e) //json:ok resposta de erro da Amazon: corpo ilegível segue sem código nem mensagem
	if len(e.Erros) > 0 {
		return e.Erros[0].Codigo, strings.TrimSpace(e.Erros[0].Mensagem)
	}
	return "", ""
}

func indisponivel() error {
	return &conector.ErrIndisponivel{Msg: "A Amazon está indisponível no momento."}
}

// limiteDe monta ErrLimite pela espera que a Amazon informa: Retry-After, quando vier, ou a taxa do plano de uso
// (x-amzn-RateLimit-Limit, requisições por segundo: a espera é o intervalo entre duas). Sem nenhum dos dois, a espera padrão.
func limiteDe(cab http.Header) error {
	espera := esperaPadrao
	if taxa, err := decimal.NewFromString(strings.TrimSpace(cab.Get("x-amzn-RateLimit-Limit"))); err == nil && taxa.IsPositive() {
		espera = min(max(time.Duration(decimal.NewFromInt(1).Div(taxa).Ceil().IntPart())*time.Second, time.Second), esperaMaxima)
	}
	return conector.ErroLimite(cab, espera, "")
}

// traduzir converte uma resposta de erro nos erros do contrato. Nunca devolve o corpo bruto: só a mensagem da Amazon, cortada.
func traduzir(r conector.Resposta) error {
	if r.Status >= 200 && r.Status < 300 {
		return nil
	}
	switch {
	case r.Status == http.StatusUnauthorized:
		return &conector.ErrAutenticacao{Codigo: "token_invalido", Msg: "A Amazon recusou o acesso da conta. Reconecte a conta."}
	case r.Status == http.StatusTooManyRequests:
		return limiteDe(r.Cab)
	case r.Status >= 500:
		return indisponivel()
	case r.Status == http.StatusNotFound:
		return &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "A Amazon não encontrou o registro."}
	case r.Status == http.StatusForbidden:
		return &conector.ErrRegra{Codigo: "proibido", Msg: "A Amazon não permitiu esta operação para a conta (falta o papel ou a autorização do aplicativo)."}
	}
	cod, msg := lerErro(r.Corpo)
	if msg == "" {
		msg = "pedido recusado"
	}
	msg = texto.LimitarBytes(msg, 200)
	if cod == "" {
		cod = "recusado"
	}
	return &conector.ErrRegra{Codigo: cod, Msg: "A Amazon recusou: " + msg}
}

// chamar faz uma chamada autenticada à API (x-amz-access-token; sem assinatura AWS desde out/2023).
func (c *Conector) chamar(ctx context.Context, cr conector.Credencial, metodo, caminho string, corpo any) (conector.Resposta, error) {
	p := conector.Pedido{Metodo: metodo, URL: c.api + caminho, Cab: map[string]string{"x-amz-access-token": cr.Acesso, "User-Agent": "Nitrous/1.0 (Language=Go)"}}
	if corpo != nil {
		p.Tipo = "application/json"
		p.Corpo, _ = json.Marshal(corpo)
	}
	return conector.Fazer(ctx, c.cliente, nome, p)
}

func (c *Conector) get(ctx context.Context, cr conector.Credencial, caminho string, saida any) error {
	r, err := c.chamar(ctx, cr, http.MethodGet, caminho, nil)
	if err != nil {
		return err
	}
	if err := traduzir(r); err != nil {
		return err
	}
	if err := json.Unmarshal(r.Corpo, saida); err != nil {
		return &conector.ErrIndisponivel{Msg: "Resposta inesperada da Amazon."}
	}
	return nil
}
