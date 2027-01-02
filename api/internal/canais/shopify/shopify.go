// Package shopify é o conector da Shopify (lojas no Brasil) para os canais de venda. Só ele conhece os endereços, os cabeçalhos e os
// nomes de campo da Shopify; o service dos canais fala com a interface conector.Conector. Como a Nuvemshop, a Shopify é a loja própria
// do vendedor: não há intermediador na NF-e e a nota não volta à plataforma (Recursos.NFe falso).
//
// Fatos da API que este pacote assume (documentação oficial, conferida em 03/12/2026 em https://shopify.dev/docs):
//   - Versão: 2026-10 (a mais recente estável; cada versão vale ao menos 12 meses e sai uma por trimestre). A versão vai no caminho e
//     sempre é informada. https://shopify.dev/docs/api/usage/versioning
//   - API: só a GraphQL Admin API (a REST Admin API é legada e apps públicos novos não a usam):
//     POST https://{loja}.myshopify.com/admin/api/2026-10/graphql.json, cabeçalho «X-Shopify-Access-Token».
//   - Instalação (OAuth, authorization code grant): o vendedor abre https://{loja}/admin/oauth/authorize?client_id&scope&redirect_uri&state
//     (scope separado por vírgula) e volta ao redirect_uri com code, hmac, host, shop, state e timestamp. O retorno é conferido assim:
//     (1) state, (2) hmac = HMAC-SHA256 hexadecimal, com o client secret, dos demais parâmetros ordenados e unidos como «k=v&k=v»,
//     em tempo constante, (3) shop casa com ^[a-zA-Z0-9][a-zA-Z0-9\-]*\.myshopify\.com$ (âncoras nas duas pontas).
//     https://shopify.dev/docs/apps/build/authentication-authorization/access-tokens/authorization-code-grant
//   - Token: POST https://{loja}/admin/oauth/access_token (application/x-www-form-urlencoded: client_id, client_secret, code e expiring=1).
//     Apps novos DEVEM usar token offline que expira: a resposta traz access_token, scope, expires_in, refresh_token e
//     refresh_token_expires_in (90 dias). A renovação é o mesmo endereço com grant_type=refresh_token; o refresh token gira (o antigo
//     morre) e 401 {"error":"invalid_request"} diz que ele é inválido (a conta passa a «reconectar»). Um write_* implica o read_* igual.
//   - Avisos (webhooks HTTPS): cabeçalho X-Shopify-Hmac-SHA256 = base64(HMAC-SHA256(client secret, corpo bruto)), conferido em tempo
//     constante; também chegam X-Shopify-Topic, X-Shopify-Shop-Domain, X-Shopify-Webhook-Id (único por entrega; serve ao dedupe) e
//     X-Shopify-Event-Id. Responder 200 em até 5 s (1 s de conexão); qualquer outro código é erro; são 8 tentativas em 4 horas e, depois
//     de 8 falhas, a assinatura criada pela Admin API é apagada. https://shopify.dev/docs/apps/build/webhooks/subscribe/https
//   - Webhooks obrigatórios de privacidade (customers/data_request, customers/redact, shop/redact): valem para todo app da App Store e são
//     declarados no shopify.app.toml (compliance_topics + uri), não por API. Corpos: shop_id, shop_domain, customer{id,email,phone},
//     orders_requested / orders_to_redact, data_request{id}. HMAC inválido: 401. shop/redact chega 48 h depois da desinstalação;
//     customers/redact, 5 dias depois do pedido; a ação vale em até 30 dias. https://shopify.dev/docs/apps/build/privacy-law-compliance
//   - Limite: balde de pontos de «custo calculado» por loja e aplicativo (a cota depende do plano da loja). Toda resposta traz
//     extensions.cost.throttleStatus {maximumAvailable, currentlyAvailable, restoreRate}; o estouro volta como erro THROTTLED (HTTP 200) e
//     o 429 traz Retry-After; o backoff recomendado é de 1 s. https://shopify.dev/docs/api/usage/rate-limits
//     (os números do balde não estão nas páginas conferidas: o conector só confia no throttleStatus de cada resposta).
//   - Estoque: inventorySetQuantities (escopo write_inventory) por inventoryItemId e locationId; a partir da 2026-04 exige
//     @idempotent(key:) no campo e changeFromQuantity em cada item (null desliga a conferência).
//     https://shopify.dev/docs/api/admin-graphql/2026-10/mutations/inventorySetQuantities e https://shopify.dev/docs/api/usage/idempotent-requests
//   - Preço: productVariantsBulkUpdate (write_products). Pedidos: orders(query: "updated_at:>=…") (read_orders; sem read_all_orders só
//     os últimos 60 dias; nome, e-mail, endereço e telefone do comprador exigem a aprovação de «protected customer data» do app).
//     Estados: OrderDisplayFinancialStatus (AUTHORIZED, EXPIRED, PAID, PARTIALLY_PAID, PARTIALLY_REFUNDED, PENDING, REFUNDED, VOIDED),
//     OrderDisplayFulfillmentStatus e OrderCancelReason (CUSTOMER, DECLINED, FRAUD, INVENTORY, OTHER, STAFF).
package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/espera"
	psegredo "nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/texto"
)

// Canal é o código do canal no registro e nas contas.
const Canal = "shopify"

const (
	// VersaoAPI é a versão estável da GraphQL Admin API usada.
	VersaoAPI = "2026-10"
	// UserAgentPadrao identifica o aplicativo nas chamadas.
	UserAgentPadrao = "Nitrous ERP (https://nitrouserp.com)"

	limiteCorpo  = 8 << 20
	vidaTokenPad = time.Hour // quando a resposta não informa expires_in
	esperaPadrao = 2 * time.Second
	esperaMaxima = 5 * time.Second
	validadeLoc  = 10 * time.Minute

	caminhoAutorizar = "/admin/oauth/authorize"
	caminhoToken     = "/admin/oauth/access_token"
	cabecalhoHMAC    = "X-Shopify-Hmac-Sha256"
	cabecalhoTopico  = "X-Shopify-Topic"
	cabecalhoLoja    = "X-Shopify-Shop-Domain"
	cabecalhoEntrega = "X-Shopify-Webhook-Id"
)

// Escopos que o aplicativo pede; o conector confere se a loja os concedeu (um write_* cobre o read_* igual).
var escoposPedidos = []string{"read_orders", "read_products", "write_products", "read_inventory", "write_inventory", "read_locations"}

// topicosCadastrados são os avisos que o conector pede à loja depois de conectar (os pedidos também são consultados de tempos em tempos,
// então um aviso perdido só atrasa a importação). Os de privacidade NÃO entram: vão no shopify.app.toml.
var topicosCadastrados = []string{"ORDERS_CREATE", "ORDERS_PAID", "ORDERS_CANCELLED", "ORDERS_UPDATED", "ORDERS_FULFILLED", "ORDERS_EDITED", "APP_UNINSTALLED"}

var reLoja = regexp.MustCompile(`^[a-z0-9][a-z0-9\-]*\.myshopify\.com$`)

// Config liga o conector ao aplicativo do Nitrous no painel de parceiros da Shopify. ClientID e ClientSecret vêm do ambiente da
// implantação. BaseURL e SiteURL só existem para os testes (servidor falso): em produção qualquer valor diferente do vazio é recusado.
type Config struct {
	ClientID     string
	ClientSecret string // também assina os avisos (X-Shopify-Hmac-SHA256) e o retorno da instalação
	AvisosURL    string // endereço público do receptor de avisos, cadastrado em cada loja; vazio = não cadastra
	UserAgent    string
	BaseURL      string // testes: a API e o token ficam em BaseURL/{loja}/admin/...
	SiteURL      string // testes: página de autorização aberta no navegador, em SiteURL/{loja}/admin/oauth/authorize
	Versao       string // vazio = VersaoAPI
	Producao     bool
}

// Conector fala com a Shopify.
type Conector struct {
	cfg     Config
	cliente *http.Client
	agora   func() time.Time
	dorme   func(context.Context, time.Duration) error

	// Limite proativo: o balde da Shopify é de pontos por loja. Cada resposta informa quantos pontos ainda cabem; antes da próxima
	// chamada o conector estima o saldo (restoreRate por segundo) e espera o que falta, em vez de ir bater no THROTTLED.
	mu     sync.Mutex
	baldes map[string]balde
	locais map[string]localCache
}

type balde struct {
	disponivel, maximo, taxa float64
	em                       time.Time
}

type localCache struct {
	id  string
	ate time.Time
}

// Novo valida a configuração e monta o conector. cliente nil usa o cliente seguro do pacote conector.
func Novo(cfg Config, cliente *http.Client) (*Conector, error) {
	cfg.ClientID, cfg.ClientSecret = strings.TrimSpace(cfg.ClientID), strings.TrimSpace(cfg.ClientSecret)
	if cfg.ClientID == "" || len(cfg.ClientID) > 100 || strings.ContainsAny(cfg.ClientID, " &=?/") || cfg.ClientSecret == "" {
		return nil, errors.New("shopify: client_id e client_secret são obrigatórios")
	}
	if cfg.Producao && (cfg.BaseURL != "" || cfg.SiteURL != "") {
		return nil, errors.New("shopify: os endereços da API só podem ser trocados fora de produção")
	}
	cfg.BaseURL, cfg.SiteURL = strings.TrimRight(cfg.BaseURL, "/"), strings.TrimRight(cfg.SiteURL, "/")
	if strings.TrimSpace(cfg.UserAgent) == "" {
		cfg.UserAgent = UserAgentPadrao
	}
	if strings.TrimSpace(cfg.Versao) == "" {
		cfg.Versao = VersaoAPI
	}
	if cliente == nil {
		cliente = conector.NovoClienteHTTP(cfg.Producao, 30*time.Second)
	}
	return &Conector{cfg: cfg, cliente: cliente, agora: time.Now, dorme: espera.Dormir, baldes: map[string]balde{}, locais: map[string]localCache{}}, nil
}

func (c *Conector) Canal() string { return Canal }

// Recursos: sem NF-e ao canal (a Shopify não recebe a nota); o token expira e se renova (token offline expirável).
func (c *Conector) Recursos() conector.Recursos {
	return conector.Recursos{Anuncios: true, Estoque: true, Preco: true, Pedidos: true}
}

// Limite: cota global do aplicativo para o limitador do service (o saldo exato por loja vem das respostas).
func (c *Conector) Limite() conector.Limite {
	return conector.Limite{Chamadas: 120, Janela: time.Minute}
}

// ---------- loja e OAuth ----------

// NormalizarLoja aceita «minha-loja», «minha-loja.myshopify.com» ou a URL do painel e devolve «minha-loja.myshopify.com». Só o domínio
// myshopify.com da Shopify vale (é o endereço da API e da autorização; domínio próprio da vitrine não serve).
func (c *Conector) NormalizarLoja(dominio string) (string, error) { return NormalizarLoja(dominio) }

// NormalizarLoja é a regra de NormalizarLoja sem o conector (o retorno do OAuth e os avisos usam).
func NormalizarLoja(dominio string) (string, error) {
	d := conector.HostDaLoja(dominio)
	if d != "" && !strings.Contains(d, ".") {
		d += ".myshopify.com"
	}
	if d == "" || len(d) > 100 || !reLoja.MatchString(d) {
		return "", errors.New("Informe o endereço da loja na Shopify, como minha-loja.myshopify.com.")
	}
	return d, nil
}

func (c *Conector) base(loja string) string {
	return conector.URLDaLoja(c.cfg.BaseURL, loja)
}

// URLAutorizacaoComLoja monta o endereço onde o lojista instala e autoriza o aplicativo na própria loja.
func (c *Conector) URLAutorizacaoComLoja(state, retorno, loja string) string {
	return conector.URLDaLoja(c.cfg.SiteURL, loja) + caminhoAutorizar + "?" + url.Values{"client_id": {c.cfg.ClientID}, "scope": {strings.Join(escoposPedidos, ",")},
		"redirect_uri": {retorno}, "state": {state}}.Encode()
}

// URLAutorizacao existe só para cumprir a interface Conector: sem a loja não há endereço de autorização na Shopify, então devolve vazio.
// O service sempre usa URLAutorizacaoComLoja (conector.AutorizacaoComLoja).
func (c *Conector) URLAutorizacao(_, _ string) string { return "" }

// ParametrosRetorno: além do code, a Shopify devolve shop, hmac, host e timestamp.
func (c *Conector) ParametrosRetorno() []string {
	return []string{"shop", "hmac", "timestamp", "consulta_bruta"}
}

func recusaAutorizacao() error {
	return &conector.ErrAutenticacao{Codigo: "invalid_grant", Msg: "A Shopify recusou a autorização. Conecte a conta novamente."}
}

// TrocarCodigoComExtras é o caminho do service: confere o retorno assinado, a loja pedida e troca o código.
func (c *Conector) TrocarCodigoComExtras(ctx context.Context, code, _ string, extras map[string]string) (conector.Credencial, conector.ContaExterna, error) {
	loja, err := NormalizarLoja(extras["shop"])
	if err != nil || loja != extras["estado_extra"] {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "loja_diferente", Msg: "A loja que autorizou não é a que foi informada. Conecte novamente."}
	}
	if !c.retornoAssinado(extras["consulta_bruta"], extras["hmac"]) || !c.carimboRecente(extras["timestamp"]) {
		return conector.Credencial{}, conector.ContaExterna{}, recusaAutorizacao()
	}
	return c.TrocarCodigo(ctx, code+"|"+loja, "")
}

// carimboRecente aceita o timestamp do retorno da instalação só se for de até 10 minutos atrás (e não do futuro além de 5 minutos):
// um retorno assinado antigo não pode ser repetido depois.
func (c *Conector) carimboRecente(ts string) bool {
	n, err := strconv.ParseInt(strings.TrimSpace(ts), 10, 64)
	if err != nil {
		return false
	}
	d := c.agora().Sub(time.Unix(n, 0))
	return d <= 10*time.Minute && d >= -5*time.Minute
}

// retornoAssinado confere o hmac do retorno da instalação: HMAC-SHA256 hexadecimal dos parâmetros (menos o hmac) ordenados, «k=v» unidos
// por «&», em tempo constante. Os valores entram DECODIFICADOS (como url.ParseQuery os entrega), sem recodificar: é o que a Shopify
// assina, inclusive para valores com «%» ou «=» (o host vem em base64).
func (c *Conector) retornoAssinado(consulta, recebido string) bool {
	q, err := url.ParseQuery(consulta)
	if err != nil || recebido == "" || strings.TrimSpace(q.Get("shop")) == "" {
		return false
	}
	q.Del("hmac")
	chaves := make([]string, 0, len(q))
	for k := range q {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	partes := make([]string, 0, len(chaves))
	for _, k := range chaves {
		partes = append(partes, k+"="+q.Get(k))
	}
	return psegredo.HMACHexIgual([]byte(c.cfg.ClientSecret), strings.TrimSpace(recebido), []byte(strings.Join(partes, "&")))
}

// AssinaturaRetorno assina a mensagem do retorno da instalação (hexadecimal).
func AssinaturaRetorno(segredo, mensagem string) string {
	return psegredo.HMACHex([]byte(segredo), []byte(mensagem))
}

// TrocarCodigo aceita o código no formato «code|loja». SÓ PARA CHAMADOR CONFIÁVEL: o service dos canais usa TrocarCodigoComExtras, que confere
// o hmac, o timestamp e a loja pedida antes de chamar este; a suíte de contrato o chama direto. Nunca monte o argumento com dado de fora. Troca o código pelo token
// (expirável), confere as permissões e a moeda da loja, lê o nome e cadastra os avisos (sem falhar a conexão se o cadastro não der).
func (c *Conector) TrocarCodigo(ctx context.Context, code, _ string) (conector.Credencial, conector.ContaExterna, error) {
	code, loja, ok := strings.Cut(code, "|")
	loja, errLoja := NormalizarLoja(loja)
	if !ok || strings.TrimSpace(code) == "" || len(code) > 2000 || errLoja != nil {
		return conector.Credencial{}, conector.ContaExterna{}, recusaAutorizacao()
	}
	t, err := c.pedirToken(ctx, loja, url.Values{"client_id": {c.cfg.ClientID}, "client_secret": {c.cfg.ClientSecret}, "code": {code}, "expiring": {"1"}})
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	escopos := conector.SepararEscopos(t.Escopo)
	if falta := escoposFaltando(escopos); len(falta) > 0 {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "escopo", Msg: "A Shopify não liberou todas as permissões do aplicativo (faltam " + strings.Join(falta, ", ") + "). Conecte novamente e aceite todas."}
	}
	cred := t.credencial(c.agora(), loja)
	var info struct {
		Shop struct {
			Nome    string `json:"name"`
			Moeda   string `json:"currencyCode"`
			Dominio string `json:"myshopifyDomain"`
		} `json:"shop"`
	}
	if err := c.graphql(ctx, cred, "Loja", consultaLoja, nil, 5, &info); err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	if m := strings.ToUpper(strings.TrimSpace(info.Shop.Moeda)); m != "" && m != "BRL" {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "moeda", Msg: "A loja da Shopify precisa vender em reais (BRL). Esta vende em " + m + "."}
	}
	apelido := strings.TrimSpace(info.Shop.Nome)
	if apelido == "" {
		apelido = "Loja " + strings.TrimSuffix(loja, ".myshopify.com")
	}
	if c.cfg.AvisosURL != "" {
		_ = c.cadastrarAvisos(ctx, cred) // melhor esforço: a consulta periódica de pedidos cobre um aviso que não foi cadastrado
	}
	// Sem documento da loja na API: a loja segue como PJ e o CNPJ é conferido na NF-e (PENDENCIAS.md).
	return cred, conector.ContaExterna{ID: loja, Apelido: apelido, Tipo: "PJ", Escopos: escopos}, nil
}

// Renovar troca o refresh token por um par novo (o refresh token gira). Recusa do refresh token = reconectar.
func (c *Conector) Renovar(ctx context.Context, cr conector.Credencial) (conector.Credencial, error) {
	loja, err := NormalizarLoja(cr.ContaExtID)
	if err != nil || cr.Renovacao == "" {
		return conector.Credencial{}, &conector.ErrAutenticacao{Codigo: "revogado", Msg: "A Shopify não aceita mais o acesso. Reconecte a conta."}
	}
	t, err := c.pedirToken(ctx, loja, url.Values{"client_id": {c.cfg.ClientID}, "client_secret": {c.cfg.ClientSecret}, "grant_type": {"refresh_token"}, "refresh_token": {cr.Renovacao}})
	var aut *conector.ErrAutenticacao
	if errors.As(err, &aut) {
		return conector.Credencial{}, &conector.ErrAutenticacao{Codigo: "revogado", Msg: "A Shopify não aceita mais o acesso (o aplicativo foi desinstalado ou a autorização venceu). Reconecte a conta."}
	}
	if err != nil {
		return conector.Credencial{}, err
	}
	return t.credencial(c.agora(), loja), nil
}

// EnviarNFe: a Shopify não recebe a nota fiscal pela API.
func (c *Conector) EnviarNFe(context.Context, conector.Credencial, string, string, []byte) error {
	return conector.ErrNaoSuportado
}

type respostaToken struct {
	Acesso        string `json:"access_token"`
	Escopo        string `json:"scope"`
	ExpiraEm      int64  `json:"expires_in"`
	Renovacao     string `json:"refresh_token"`
	RenovacaoVida int64  `json:"refresh_token_expires_in"`
}

func (t respostaToken) credencial(agora time.Time, loja string) conector.Credencial {
	cr := conector.Credencial{Acesso: t.Acesso, Renovacao: t.Renovacao, ExpiraEm: agora.Add(vidaTokenPad), ContaExtID: loja}
	if t.ExpiraEm > 0 {
		cr.ExpiraEm = agora.Add(time.Duration(t.ExpiraEm) * time.Second)
	}
	if t.RenovacaoVida > 0 {
		cr.RenovacaoExpiraEm = agora.Add(time.Duration(t.RenovacaoVida) * time.Second)
	}
	return cr
}

// pedirToken fala com o endereço de token da loja (troca do código e renovação).
func (c *Conector) pedirToken(ctx context.Context, loja string, form url.Values) (respostaToken, error) {
	r, err := c.fazer(ctx, http.MethodPost, c.base(loja)+caminhoToken, "", []byte(form.Encode()), "application/x-www-form-urlencoded")
	if err != nil {
		return respostaToken{}, err
	}
	switch {
	case r.status == http.StatusTooManyRequests:
		return respostaToken{}, limite(r)
	case r.status >= 500:
		return respostaToken{}, indisponivel()
	case r.status != http.StatusOK:
		return respostaToken{}, recusaAutorizacao()
	}
	var t respostaToken
	if json.Unmarshal(r.corpo, &t) != nil || t.Acesso == "" {
		return respostaToken{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada da Shopify ao autorizar."}
	}
	return t, nil
}

func escoposFaltando(tem []string) []string {
	var falta []string
	for _, e := range escoposPedidos {
		achou := false
		for _, t := range tem {
			achou = achou || t == e || (strings.HasPrefix(e, "read_") && t == "write_"+strings.TrimPrefix(e, "read_"))
		}
		if !achou {
			falta = append(falta, e)
		}
	}
	return falta
}

const consultaLoja = `query Loja { shop { name currencyCode myshopifyDomain } }`

const consultaAvisos = `query Avisos { webhookSubscriptions(first: 100) { nodes { topic uri } } }`

const mutacaoAviso = `mutation Aviso($topic: WebhookSubscriptionTopic!, $sub: WebhookSubscriptionInput!) {
  webhookSubscriptionCreate(topic: $topic, webhookSubscription: $sub) { userErrors { field message } }
}`

// cadastrarAvisos garante uma assinatura por tópico na loja (lista o que já existe para não duplicar na reconexão).
func (c *Conector) cadastrarAvisos(ctx context.Context, cr conector.Credencial) error {
	var existentes struct {
		Assinaturas struct {
			Nos []struct {
				Topico string `json:"topic"`
				URI    string `json:"uri"`
			} `json:"nodes"`
		} `json:"webhookSubscriptions"`
	}
	if err := c.graphql(ctx, cr, "Avisos", consultaAvisos, nil, 10, &existentes); err != nil {
		return err
	}
	tem := map[string]bool{}
	for _, w := range existentes.Assinaturas.Nos {
		if w.URI == c.cfg.AvisosURL {
			tem[w.Topico] = true
		}
	}
	for _, t := range topicosCadastrados {
		if tem[t] {
			continue
		}
		var saida struct {
			Criar struct {
				Erros []userErro `json:"userErrors"`
			} `json:"webhookSubscriptionCreate"`
		}
		if err := c.graphql(ctx, cr, "Aviso", mutacaoAviso, map[string]any{"topic": t, "sub": map[string]any{"uri": c.cfg.AvisosURL}}, 5, &saida); err != nil {
			return err
		}
		if err := erroDoUsuario(saida.Criar.Erros); err != nil {
			return err
		}
	}
	return nil
}

// ---------- HTTP ----------

type resposta struct {
	status int
	corpo  []byte
	cab    http.Header
}

func (c *Conector) fazer(ctx context.Context, metodo, destino, token string, corpo []byte, tipo string) (resposta, error) {
	req, err := conector.NovaRequisicao(ctx, "Shopify", c.cfg.UserAgent, metodo, destino, corpo, tipo)
	if err != nil {
		return resposta{}, err
	}
	if token != "" {
		req.Header.Set("X-Shopify-Access-Token", token)
	}
	st, b, cab, err := conector.Executar(ctx, c.cliente, "Shopify", req, limiteCorpo)
	if err != nil {
		return resposta{}, err
	}
	return resposta{status: st, corpo: b, cab: cab}, nil
}

func indisponivel() error { return conector.Indisponivel("Shopify") }

// limite lê Retry-After (segundos); sem ele, a espera padrão.
func limite(r resposta) error { return conector.ErroLimite(r.cab, esperaPadrao, "") }

type userErro struct {
	Campo    []string `json:"field"`
	Mensagem string   `json:"message"`
}

// erroDoUsuario traduz os userErrors de uma mutation (recusa por regra de negócio da Shopify).
func erroDoUsuario(es []userErro) error {
	if len(es) == 0 {
		return nil
	}
	msg := strings.TrimSpace(es[0].Mensagem)
	if msg == "" {
		msg = "pedido recusado"
	}
	msg = texto.LimitarBytes(msg, 200)
	return &conector.ErrRegra{Codigo: "recusado", Msg: "A Shopify recusou: " + msg}
}

type erroGraphQL struct {
	Mensagem   string `json:"message"`
	Extensions struct {
		Codigo string `json:"code"`
	} `json:"extensions"`
}

type envelope struct {
	Data       json.RawMessage `json:"data"`
	Errors     []erroGraphQL   `json:"errors"`
	Extensions struct {
		Custo struct {
			Pedido float64 `json:"requestedQueryCost"`
			Balde  struct {
				Maximo     float64 `json:"maximumAvailable"`
				Disponivel float64 `json:"currentlyAvailable"`
				Taxa       float64 `json:"restoreRate"`
			} `json:"throttleStatus"`
		} `json:"cost"`
	} `json:"extensions"`
}

// traduzir converte o status HTTP numa das falhas do contrato. Só o 402/423 (loja suspensa) é da Shopify; o resto é do contrato
// (conector.TraduzirStatus). Nunca devolve o corpo bruto nem token.
func traduzir(r resposta) error {
	if r.status == http.StatusPaymentRequired || r.status == http.StatusLocked {
		return &conector.ErrRegra{Codigo: "loja_bloqueada", Msg: "A loja da Shopify está suspensa ou bloqueada (confira o plano da loja)."}
	}
	return conector.TraduzirStatus("Shopify", r.status, r.corpo, func() error { return limite(r) }, "errors", "message")
}

// graphql faz uma chamada à GraphQL Admin API da loja (cr.ContaExtID). custo é a estimativa de pontos da consulta, usada na espera
// proativa; saida (o conteúdo de «data») nil descarta a resposta.
func (c *Conector) graphql(ctx context.Context, cr conector.Credencial, operacao, consulta string, variaveis map[string]any, custo int, saida any) error {
	loja, err := NormalizarLoja(cr.ContaExtID)
	if err != nil {
		return &conector.ErrAutenticacao{Codigo: "sem_loja", Msg: "A conta não tem loja da Shopify vinculada. Reconecte a conta."}
	}
	corpo, _ := json.Marshal(map[string]any{"query": consulta, "operationName": operacao, "variables": variaveis})
	if err := c.aguardar(ctx, loja, float64(custo)); err != nil {
		return err
	}
	r, err := c.fazer(ctx, http.MethodPost, c.base(loja)+"/admin/api/"+c.cfg.Versao+"/graphql.json", cr.Acesso, corpo, "application/json")
	if err != nil {
		return err
	}
	if err := traduzir(r); err != nil {
		return err
	}
	var env envelope
	if json.Unmarshal(r.corpo, &env) != nil {
		return &conector.ErrIndisponivel{Msg: "Resposta inesperada da Shopify."}
	}
	c.anotarBalde(loja, env)
	temDados := len(env.Data) > 0 && string(env.Data) != "null"
	for _, e := range env.Errors {
		switch strings.ToUpper(e.Extensions.Codigo) {
		case "THROTTLED":
			return &conector.ErrLimite{Espera: c.esperaDoBalde(loja, env)}
		case "ACCESS_DENIED":
			if !temDados { // com dados, só os campos protegidos (dados do cliente) vieram vazios
				return &conector.ErrRegra{Codigo: "proibido", Msg: "A Shopify não liberou esta informação ao aplicativo (permissão ou acesso a dados protegidos do cliente)."}
			}
		case "INTERNAL_SERVER_ERROR":
			return indisponivel()
		default:
			if !temDados {
				msg := strings.TrimSpace(e.Mensagem)
				msg = texto.LimitarBytes(msg, 200)
				return &conector.ErrRegra{Codigo: "recusado", Msg: "A Shopify recusou: " + msg}
			}
		}
	}
	if saida == nil || !temDados {
		return nil
	}
	if err := json.Unmarshal(env.Data, saida); err != nil {
		return &conector.ErrIndisponivel{Msg: "Resposta inesperada da Shopify."}
	}
	return nil
}

// anotarBalde guarda o saldo de pontos que a resposta informou.
func (c *Conector) anotarBalde(loja string, env envelope) {
	b := env.Extensions.Custo.Balde
	if b.Taxa <= 0 {
		return
	}
	c.mu.Lock()
	c.baldes[loja] = balde{disponivel: b.Disponivel, maximo: b.Maximo, taxa: b.Taxa, em: c.agora()}
	c.mu.Unlock()
}

// esperaDoBalde diz quanto esperar para o balde repor o custo da consulta recusada (no mínimo 1 s, o recuo recomendado).
func (c *Conector) esperaDoBalde(loja string, env envelope) time.Duration {
	b := env.Extensions.Custo.Balde
	espera := time.Second
	if b.Taxa > 0 && env.Extensions.Custo.Pedido > b.Disponivel {
		espera = max(espera, time.Duration((env.Extensions.Custo.Pedido-b.Disponivel)/b.Taxa*float64(time.Second)))
	}
	return min(espera, 30*time.Second)
}

// aguardar espera, antes da chamada, o que falta para o balde da loja comportar o custo (nada, na maioria das chamadas).
func (c *Conector) aguardar(ctx context.Context, loja string, custo float64) error {
	c.mu.Lock()
	b, ok := c.baldes[loja]
	c.mu.Unlock()
	if !ok || b.taxa <= 0 {
		return nil
	}
	saldo := min(b.disponivel+b.taxa*c.agora().Sub(b.em).Seconds(), max(b.maximo, b.disponivel))
	if saldo >= custo {
		return nil
	}
	espera := min(time.Duration((custo-saldo)/b.taxa*float64(time.Second)), esperaMaxima)
	return c.dorme(ctx, espera)
}

// ---------- ids ----------

// numeroDoID tira o prefixo do id global («gid://shopify/Product/123» vira «123»).
func numeroDoID(gid string) string {
	if i := strings.LastIndex(gid, "/"); i >= 0 {
		return gid[i+1:]
	}
	return gid
}

// globalID monta o id global a partir do número (o Nitrous guarda só o número).
func globalID(tipo, numero string) string { return "gid://shopify/" + tipo + "/" + numero }
