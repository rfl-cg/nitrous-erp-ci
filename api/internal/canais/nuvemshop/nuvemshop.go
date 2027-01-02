// Package nuvemshop é o conector da Nuvemshop (Tiendanube, Brasil) para os canais de venda. Só ele conhece as URLs, os cabeçalhos e os
// nomes de campo da Nuvemshop; o service dos canais fala com a interface conector.Conector. Diferente dos marketplaces, a Nuvemshop é a
// loja própria do vendedor: não há intermediador na NF-e e a nota não volta à plataforma (Recursos.NFe falso).
//
// Fatos da API que este pacote assume (documentação oficial, conferida em 02/12/2026 em https://tiendanube.github.io/api-documentation/):
//   - Autorização: o lojista abre https://www.nuvemshop.com.br/apps/{app_id}/authorize?state=... (os endereços tiendanube.com têm
//     equivalente nuvemshop.com.br) e volta ao redirect cadastrado no painel do parceiro com ?code=...&state=... (o code vale 5 minutos).
//     https://tiendanube.github.io/api-documentation/authentication
//   - Token: POST https://www.nuvemshop.com.br/apps/authorize/token, JSON {client_id, client_secret, grant_type: "authorization_code", code}.
//     Resposta: access_token, token_type, scope (separado por vírgula) e user_id (o id da loja). O token NÃO expira: só deixa de valer
//     quando um novo é emitido ou o lojista desinstala o aplicativo. Por isso não há refresh token (Recursos.TokenPermanente).
//   - API: https://api.nuvemshop.com.br/2025-03/{store_id}/..., cabeçalho «Authorization: Bearer <token>» e «User-Agent» obrigatório
//     (sem ele a resposta é 400). Limite: balde de 40 chamadas que esvazia 2 por segundo, por loja e aplicativo; 429 traz
//     x-rate-limit-reset (milissegundos até esvaziar). A paginação traz o cabeçalho Link (rel="next"); per_page vai até 200.
//     https://tiendanube.github.io/api-documentation/intro
//   - Produtos e variações: GET /products (cada produto traz variants[]), GET /products/{id}, GET /products/{id}/variants e
//     PATCH /products/{id}/variants com [{id, stock, price}]. https://tiendanube.github.io/api-documentation/resources/product-variant
//   - Pedidos: GET /orders (page, per_page, updated_at_min, status) e GET /orders/{id}; status open|closed|cancelled, payment_status
//     (pending, authorized, paid, partially_paid, abandoned, refunded, voided…) e shipping_status (unpacked, unshipped, shipped, delivered…).
//     https://tiendanube.github.io/api-documentation/resources/order
//   - Avisos (webhooks): POST /webhooks {event, url} (HTTPS); a Nuvemshop envia {store_id, event, id} com o cabeçalho
//     x-linkedstore-hmac-sha256 = HMAC-SHA256(segredo do aplicativo, corpo bruto) em hexadecimal; responda 2xx em 3 segundos; a entrega
//     pode repetir e chegar fora de ordem. https://tiendanube.github.io/api-documentation/resources/webhook
package nuvemshop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/espera"
)

// Canal é o código do canal no registro e nas contas.
const Canal = "nuvemshop"

const (
	// APIPadrao é a base da API do Brasil (a versão da API vai no caminho).
	APIPadrao = "https://api.nuvemshop.com.br/2025-03"
	// SitePadrao é o site onde o lojista autoriza o aplicativo e onde se troca o código pelo token.
	SitePadrao = "https://www.nuvemshop.com.br"
	// UserAgentPadrao: a Nuvemshop exige nome do aplicativo e um contato (link ou e-mail) em toda chamada.
	UserAgentPadrao = "Nitrous ERP (https://nitrouserp.com)"

	limiteCorpo      = 4 << 20
	porPagina        = 50
	vidaToken        = 50 * 365 * 24 * time.Hour // o token não expira; a data só serve ao cofre
	esperaPadrao     = 30 * time.Second
	caminhoToken     = "/apps/authorize/token"
	caminhoLoja      = "/store"
	caminhoPedidos   = "/orders"
	caminhoProdutos  = "/products"
	caminhoWebhooks  = "/webhooks"
	cabecalhoHMAC    = "X-Linkedstore-Hmac-Sha256"
	escopoPedidos    = "read_orders"
	escopoProdutos   = "read_products"
	escopoProdutosW  = "write_products"
	eventoPedidoNovo = "order/created"
)

// eventosCadastrados são os avisos que o conector pede à loja depois de conectar. Os pedidos também são consultados de tempos em
// tempos, então um aviso perdido só atrasa a importação.
var eventosCadastrados = []string{eventoPedidoNovo, "order/paid", "order/cancelled", "order/packed", "order/fulfilled", "order/updated", "order/edited"}

// Config liga o conector ao aplicativo do Nitrous no painel de parceiros da Nuvemshop. AppID e ClientSecret vêm do ambiente da
// implantação. APIURL e SiteURL só existem para os testes (servidor falso): em produção qualquer valor diferente do vazio é recusado.
type Config struct {
	AppID        string
	ClientSecret string // também assina os avisos (x-linkedstore-hmac-sha256)
	AvisosURL    string // endereço público do receptor de avisos, cadastrado em cada loja; vazio = não cadastra
	UserAgent    string
	APIURL       string // base da API com a versão (testes)
	SiteURL      string // site da autorização, aberto no navegador do lojista (testes)
	TokenURL     string // endereço da troca do código pelo token, chamado pelo servidor (testes; vazio = SiteURL + /apps/authorize/token)
	Producao     bool
}

// Conector fala com a Nuvemshop.
type Conector struct {
	cfg     Config
	api     string
	site    string
	token   string
	cliente *http.Client
	agora   func() time.Time
	// Limite proativo: o balde da Nuvemshop (40, esvazia 2 por segundo) é por loja. Cada resposta informa quantas chamadas ainda cabem
	// (x-rate-limit-remaining); com pouco saldo a próxima chamada da loja espera o balde esvaziar um pouco, em vez de ir bater no 429.
	mu     sync.Mutex
	pausas map[string]time.Time
	dorme  func(context.Context, time.Duration) error
}

// Novo valida a configuração e monta o conector. cliente nil usa o cliente seguro do pacote conector.
func Novo(cfg Config, cliente *http.Client) (*Conector, error) {
	cfg.AppID, cfg.ClientSecret = strings.TrimSpace(cfg.AppID), strings.TrimSpace(cfg.ClientSecret)
	if !br.SoDigitos(cfg.AppID) || cfg.ClientSecret == "" {
		return nil, errors.New("nuvemshop: app_id (numérico) e client_secret são obrigatórios")
	}
	if cfg.Producao && (cfg.APIURL != "" || cfg.SiteURL != "" || cfg.TokenURL != "") {
		return nil, errors.New("nuvemshop: os endereços da API só podem ser trocados fora de produção")
	}
	api, site := strings.TrimRight(cfg.APIURL, "/"), strings.TrimRight(cfg.SiteURL, "/")
	if api == "" {
		api = APIPadrao
	}
	if site == "" {
		site = SitePadrao
	}
	token := strings.TrimSpace(cfg.TokenURL)
	if token == "" {
		token = site + caminhoToken
	}
	if strings.TrimSpace(cfg.UserAgent) == "" {
		cfg.UserAgent = UserAgentPadrao
	}
	if cliente == nil {
		cliente = conector.NovoClienteHTTP(cfg.Producao, 30*time.Second)
	}
	return &Conector{cfg: cfg, api: api, site: site, token: token, cliente: cliente, agora: time.Now, pausas: map[string]time.Time{}, dorme: espera.Dormir}, nil
}

func (c *Conector) Canal() string { return Canal }

// Recursos: sem NF-e ao canal (a Nuvemshop não recebe a nota) e com token permanente (sem refresh).
func (c *Conector) Recursos() conector.Recursos {
	return conector.Recursos{Anuncios: true, Estoque: true, Preco: true, Pedidos: true, TokenPermanente: true}
}

// Limite: 2 chamadas por segundo por loja (balde de 40). Conservador e por aplicativo: o 429 faz o canal recuar.
func (c *Conector) Limite() conector.Limite {
	return conector.Limite{Chamadas: 100, Janela: time.Minute}
}

// ---------- OAuth ----------

// URLAutorizacao monta o endereço onde o lojista instala e autoriza o aplicativo. O retorno é o cadastrado no painel do parceiro
// (a Nuvemshop não aceita outro), por isso só o state viaja na URL.
func (c *Conector) URLAutorizacao(state, _ string) string {
	return c.site + "/apps/" + url.PathEscape(c.cfg.AppID) + "/authorize?" + url.Values{"state": {state}}.Encode()
}

var escoposObrigatorios = []string{escopoPedidos, escopoProdutos, escopoProdutosW}

// TrocarCodigo troca o código pelo token da loja, confere as permissões concedidas, lê o nome e o documento da loja e cadastra os
// avisos (sem falhar a conexão se o cadastro não der: a consulta periódica cobre).
func (c *Conector) TrocarCodigo(ctx context.Context, code, _ string) (conector.Credencial, conector.ContaExterna, error) {
	recusa := &conector.ErrAutenticacao{Codigo: "invalid_grant", Msg: "A Nuvemshop recusou a autorização. Conecte a conta novamente."}
	if strings.TrimSpace(code) == "" || len(code) > 2000 {
		return conector.Credencial{}, conector.ContaExterna{}, recusa
	}
	corpo, _ := json.Marshal(map[string]string{"client_id": c.cfg.AppID, "client_secret": c.cfg.ClientSecret, "grant_type": "authorization_code", "code": code})
	r, err := c.fazer(ctx, http.MethodPost, c.token, "", corpo)
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	switch {
	case r.status == http.StatusTooManyRequests:
		return conector.Credencial{}, conector.ContaExterna{}, limite(r)
	case r.status >= 500:
		return conector.Credencial{}, conector.ContaExterna{}, indisponivel()
	case r.status != http.StatusOK:
		return conector.Credencial{}, conector.ContaExterna{}, recusa
	}
	var t struct {
		Acesso string `json:"access_token"`
		Escopo string `json:"scope"`
		Loja   idFlex `json:"user_id"`
		LojaID idFlex `json:"store_id"`
	}
	if json.Unmarshal(r.corpo, &t) != nil || t.Acesso == "" {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada da Nuvemshop ao autorizar."}
	}
	loja := string(t.Loja)
	if loja == "" {
		loja = string(t.LojaID)
	}
	if !br.SoDigitos(loja) {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrIndisponivel{Msg: "A Nuvemshop não informou a loja autorizada."}
	}
	escopos := conector.SepararEscopos(t.Escopo)
	if falta := escoposFaltando(escopos); len(falta) > 0 {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "escopo", Msg: "A Nuvemshop não liberou todas as permissões do aplicativo (faltam " + strings.Join(falta, ", ") + "). Conecte novamente e aceite todas."}
	}
	cred := conector.Credencial{Acesso: t.Acesso, ExpiraEm: c.agora().Add(vidaToken), ContaExtID: loja}
	var info struct {
		Nome      lingua `json:"name"`
		Razao     string `json:"business_name"`
		Documento string `json:"business_id"`
	}
	if err := c.chamar(ctx, cred, http.MethodGet, caminhoLoja, nil, nil, &info); err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	tipo := "PJ" // sem documento informado a loja segue como PJ; o CNPJ é conferido na NF-e (PENDENCIAS.md)
	if br.DigitosExatos(conector.DocumentoDoComprador(info.Documento), 11) {
		tipo = "PF"
	}
	apelido := strings.TrimSpace(info.Nome.texto())
	if apelido == "" {
		apelido = strings.TrimSpace(info.Razao)
	}
	if apelido == "" {
		apelido = "Loja " + loja
	}
	if c.cfg.AvisosURL != "" {
		_ = c.cadastrarAvisos(ctx, cred) // melhor esforço: a consulta periódica de pedidos cobre um aviso que não foi cadastrado
	}
	return cred, conector.ContaExterna{ID: loja, Apelido: apelido, Tipo: tipo, Escopos: escopos}, nil
}

// Renovar: o token da Nuvemshop não expira nem se renova. O service só chega aqui depois de um 401, então o acesso foi revogado.
func (c *Conector) Renovar(context.Context, conector.Credencial) (conector.Credencial, error) {
	return conector.Credencial{}, &conector.ErrAutenticacao{Codigo: "revogado", Msg: "A Nuvemshop não aceita mais o acesso (o aplicativo foi desinstalado ou o token trocado). Reconecte a conta."}
}

// EnviarNFe: a Nuvemshop não recebe a nota fiscal pela API.
func (c *Conector) EnviarNFe(context.Context, conector.Credencial, string, string, []byte) error {
	return conector.ErrNaoSuportado
}

func escoposFaltando(tem []string) []string {
	var falta []string
	for _, e := range escoposObrigatorios {
		achou := false
		for _, t := range tem {
			achou = achou || t == e || (e == escopoProdutos && t == escopoProdutosW) // quem escreve produtos também lê
		}
		if !achou {
			falta = append(falta, e)
		}
	}
	return falta
}

// cadastrarAvisos garante um webhook por evento na loja (lista o que já existe para não duplicar na reconexão).
func (c *Conector) cadastrarAvisos(ctx context.Context, cr conector.Credencial) error {
	var existentes []struct {
		Evento string `json:"event"`
		URL    string `json:"url"`
	}
	if err := c.chamar(ctx, cr, http.MethodGet, caminhoWebhooks, url.Values{"per_page": {"200"}}, nil, &existentes); err != nil {
		return err
	}
	tem := map[string]bool{}
	for _, w := range existentes {
		if w.URL == c.cfg.AvisosURL {
			tem[w.Evento] = true
		}
	}
	for _, ev := range eventosCadastrados {
		if tem[ev] {
			continue
		}
		if err := c.chamar(ctx, cr, http.MethodPost, caminhoWebhooks, nil, map[string]string{"event": ev, "url": c.cfg.AvisosURL}, nil); err != nil {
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

func (c *Conector) fazer(ctx context.Context, metodo, destino, token string, corpo []byte) (resposta, error) {
	req, err := conector.NovaRequisicao(ctx, "Nuvemshop", c.cfg.UserAgent, metodo, destino, corpo, "application/json")
	if err != nil {
		return resposta{}, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	st, b, cab, err := conector.Executar(ctx, c.cliente, "Nuvemshop", req, limiteCorpo)
	if err != nil {
		return resposta{}, err
	}
	return resposta{status: st, corpo: b, cab: cab}, nil
}

func indisponivel() error { return conector.Indisponivel("Nuvemshop") }

// limite lê x-rate-limit-reset (milissegundos até o balde esvaziar) e, sem ele, Retry-After (segundos).
func limite(r resposta) error {
	return conector.ErroLimite(r.cab, esperaPadrao, "X-Rate-Limit-Reset")
}

// traduzir converte a resposta numa das falhas do contrato. Nunca devolve o corpo bruto nem token: só a descrição da Nuvemshop, cortada.
func traduzir(r resposta) error {
	return conector.TraduzirStatus("Nuvemshop", r.status, r.corpo, func() error { return limite(r) }, "description", "message")
}

// chamar faz uma chamada à API da loja (cr.ContaExtID). corpo (JSON) só em POST/PATCH; saida nil descarta a resposta.
func (c *Conector) chamar(ctx context.Context, cr conector.Credencial, metodo, caminho string, query url.Values, corpo any, saida any) error {
	r, err := c.enviar(ctx, cr, metodo, caminho, query, corpo)
	if err != nil {
		return err
	}
	if err := traduzir(r); err != nil {
		return err
	}
	if saida == nil || len(bytes.TrimSpace(r.corpo)) == 0 {
		return nil
	}
	if err := json.Unmarshal(r.corpo, saida); err != nil {
		return &conector.ErrIndisponivel{Msg: "Resposta inesperada da Nuvemshop."}
	}
	return nil
}

func (c *Conector) enviar(ctx context.Context, cr conector.Credencial, metodo, caminho string, query url.Values, corpo any) (resposta, error) {
	if !br.SoDigitos(cr.ContaExtID) {
		return resposta{}, &conector.ErrAutenticacao{Codigo: "sem_loja", Msg: "A conta não tem loja da Nuvemshop vinculada. Reconecte a conta."}
	}
	destino := c.api + "/" + cr.ContaExtID + caminho
	if len(query) > 0 {
		destino += "?" + query.Encode()
	}
	var b []byte
	if corpo != nil {
		b, _ = json.Marshal(corpo)
	}
	if err := c.aguardar(ctx, cr.ContaExtID); err != nil {
		return resposta{}, err
	}
	r, err := c.fazer(ctx, metodo, destino, cr.Acesso, b)
	if err == nil {
		c.anotarSaldo(cr.ContaExtID, r.cab)
	}
	return r, err
}

const (
	saldoMinimo  = 3 // com este saldo ou menos o conector espera antes da próxima chamada da loja
	vazaoPorSeg  = 2 // o balde esvazia 2 chamadas por segundo
	esperaMaxima = 5 * time.Second
)

// anotarSaldo lê x-rate-limit-remaining da resposta e, com o balde quase cheio, marca até quando a loja deve esperar.
func (c *Conector) anotarSaldo(loja string, cab http.Header) {
	restante, err := strconv.Atoi(strings.TrimSpace(cab.Get("X-Rate-Limit-Remaining")))
	if err != nil || restante > saldoMinimo {
		return
	}
	espera := time.Duration(saldoMinimo+1-max(restante, 0)) * time.Second / vazaoPorSeg
	if espera > esperaMaxima {
		espera = esperaMaxima
	}
	c.mu.Lock()
	if ate := c.agora().Add(espera); ate.After(c.pausas[loja]) {
		c.pausas[loja] = ate
	}
	c.mu.Unlock()
}

// aguardar espera o que a última resposta da loja pediu (nada, na maioria das chamadas).
func (c *Conector) aguardar(ctx context.Context, loja string) error {
	c.mu.Lock()
	falta := c.pausas[loja].Sub(c.agora())
	c.mu.Unlock()
	if falta <= 0 {
		return nil
	}
	return c.dorme(ctx, falta)
}

// temProxima diz se o cabeçalho Link aponta uma próxima página.
func temProxima(cab http.Header) bool {
	for _, l := range cab.Values("Link") {
		for _, parte := range strings.Split(l, ",") {
			if strings.Contains(parte, `rel="next"`) || strings.Contains(parte, "rel=next") {
				return true
			}
		}
	}
	return false
}

// idFlex lê um id que a Nuvemshop manda como número ou texto.
type idFlex = conector.IDFlex

// lingua lê um texto que a Nuvemshop manda como string única ou como objeto por idioma ({"pt": "...", "es": "..."}).
type lingua struct{ porIdioma map[string]string }

func (l *lingua) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		l.porIdioma = map[string]string{"": s}
		return nil
	}
	m := map[string]string{}
	if err := json.Unmarshal(b, &m); err != nil {
		l.porIdioma = nil
		return nil // texto em formato inesperado vira vazio, sem derrubar a leitura
	}
	l.porIdioma = m
	return nil
}

func (l lingua) texto() string {
	for _, k := range []string{"", "pt", "pt_BR", "es", "en"} {
		if v := strings.TrimSpace(l.porIdioma[k]); v != "" {
			return v
		}
	}
	for _, v := range l.porIdioma {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// jsonLer decodifica a resposta; formato inesperado vira indisponibilidade (nunca o corpo no erro).
func jsonLer(corpo []byte, alvo any) error {
	if err := json.Unmarshal(corpo, alvo); err != nil {
		return &conector.ErrIndisponivel{Msg: "Resposta inesperada da Nuvemshop."}
	}
	return nil
}
