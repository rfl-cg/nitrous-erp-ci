// Package tray é o conector da Tray (Tray Commerce, lojas no Brasil) para os canais de venda. Só ele conhece os endereços, os parâmetros
// e os nomes de campo da Tray; o service dos canais fala com a interface conector.Conector. Como a Nuvemshop e a Shopify, a Tray é a
// loja própria do vendedor: não há intermediador na NF-e e a nota não volta à plataforma (Recursos.NFe falso).
//
// Fatos da API que este pacote assume (documentação oficial, conferida em 03/12/2026 em https://developers.tray.com.br e
// https://partners.tray.com.br; ver docs/modulos/integracoes.md §9c):
//   - Autorização: o lojista abre {endereço da loja}/auth.php?response_type=code&consumer_key&callback=<https> e volta ao callback com
//     code (64 caracteres, único por loja), api_address ({endereço da loja}/web_api), store (id da loja), store_host e adm_user. O retorno
//     NÃO é assinado e a documentação não cita um «state»: por isso o state viaja DENTRO do callback (…/retorno/tray?state=…) e o conector
//     não confia em api_address nem em store: confere os dois contra a loja que o vendedor informou e contra o id que a troca do código devolve.
//   - Token: POST {api_address}/auth com consumer_key, consumer_secret e code. A resposta traz access_token, refresh_token,
//     date_expiration_access_token, date_expiration_refresh_token, api_host e store_id. A renovação é GET {api_address}/auth?refresh_token=…
//     (a documentação não diz o prazo de cada token: o conector usa as datas da resposta).
//   - API: {api_address}/…?access_token=… (o token vai na consulta de toda chamada; por isso nenhuma URL vai a log nem a mensagem de
//     erro). Limites: 180 chamadas por minuto por aplicativo e 10.000 por dia por loja (50.000 em loja corporativa); a paginação usa
//     limit (até 50) e page.
//   - Produtos: GET /products, GET /products/{id}, GET /products/variants?product_id=…, PUT /products/{id} {"Product":{stock|price}} e
//     PUT /products/variants/{id} {"Variant":{stock|price}} (o corpo da variação segue o mesmo molde do produto: a página da variação
//     não foi conferida; PENDENCIAS.md). Pedidos: GET /orders (limit, page, sort) e GET /orders/{id}/complete.
//   - Avisos (notificações): POST application/x-www-form-urlencoded com seller_id, scope_id, scope_name (order, product, customer…),
//     act (insert, update, delete), app_code e url_notification. A documentação NÃO cita assinatura nem segredo: o aviso é só um gatilho.
//     O conector exige a chave que o Nitrous põe na URL cadastrada na Tray (…/avisos/tray?chave=…), e o service busca o pedido na API com
//     o token da loja (nada do corpo é confiado). A ativação é um chamado à Tray (escopo «Integrações API»), não uma chamada de API.
//   - Privacidade (LGPD): não há webhooks de privacidade na documentação da Tray, e ela não avisa a desinstalação. A conta passa a
//     «reconectar» quando a renovação do token é recusada.
package tray

import (
	"bytes"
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
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/rede"
	psegredo "nitrous/api/internal/platform/segredo"
)

// Canal é o código do canal no registro e nas contas.
const Canal = "tray"

const (
	// UserAgentPadrao identifica o aplicativo nas chamadas.
	UserAgentPadrao = "Nitrous ERP (https://nitrouserp.com)"

	limiteCorpo  = 8 << 20
	vidaTokenPad = time.Hour // quando a resposta não informa a validade do token de acesso
	esperaPadrao = 30 * time.Second
	minSegredo   = 32 // tamanho mínimo do segredo-base das chaves da URL dos avisos
)

// sufixoTray é o domínio das lojas hospedadas pela Tray (o exemplo da documentação de autorização é «…commercesuite.com.br»). SÓ lojas nesse
// domínio são aceitas: o consumer_secret do Nitrous vai no POST de troca do código para o servidor da loja, e um endereço digitado pelo
// vendedor (ou devolvido no retorno, que não é assinado) em domínio qualquer entregaria o segredo do aplicativo a um terceiro e deixaria esse
// terceiro escolher o id da conta (store_id). Loja com domínio próprio na vitrine fica de fora até haver verificação de CNAME (PENDENCIAS.md).
// Os domínios de marketing da Tray (tray.com.br) NÃO são servidores de loja e não valem.
const sufixoTray = ".commercesuite.com.br"

var (
	reHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	reTLD  = regexp.MustCompile(`^[a-z]{2,24}$|^xn--[a-z0-9-]{2,20}$`)
)

// Config liga o conector ao aplicativo do Nitrous na Tray. ConsumerKey e ConsumerSecret vêm do ambiente da implantação (a Tray os envia
// por e-mail depois da homologação). BaseURL e SiteURL só existem para os testes (servidor falso): em produção qualquer valor diferente
// do vazio é recusado.
type Config struct {
	ConsumerKey    string
	ConsumerSecret string
	AvisosSegredo  string // segredo-base: de cada conta sai uma chave própria (ChaveDaConta) para a URL dos avisos cadastrada na Tray; a Tray não assina os avisos. Mínimo de 32 caracteres.
	AppCode        string // opcional: o app_code que a Tray manda nos avisos; quando informado, aviso com outro valor é recusado
	UserAgent      string
	BaseURL        string // testes: a API de uma loja fica em BaseURL/{loja}/web_api
	SiteURL        string // testes: a página de autorização fica em SiteURL/{loja}/auth.php
	Producao       bool
}

// Conector fala com a Tray.
type Conector struct {
	cfg     Config
	cliente *http.Client
	agora   func() time.Time
}

// Novo valida a configuração e monta o conector. cliente nil usa o cliente seguro do pacote conector.
func Novo(cfg Config, cliente *http.Client) (*Conector, error) {
	cfg.ConsumerKey, cfg.ConsumerSecret = strings.TrimSpace(cfg.ConsumerKey), strings.TrimSpace(cfg.ConsumerSecret)
	if cfg.ConsumerKey == "" || len(cfg.ConsumerKey) > 200 || strings.ContainsAny(cfg.ConsumerKey, " &=?/") || cfg.ConsumerSecret == "" {
		return nil, errors.New("tray: consumer_key e consumer_secret são obrigatórios")
	}
	if len(strings.TrimSpace(cfg.AvisosSegredo)) < minSegredo {
		return nil, errors.New("tray: o segredo dos avisos (AvisosSegredo) é obrigatório, com ao menos 32 caracteres: a Tray não assina as notificações")
	}
	cfg.AvisosSegredo = strings.TrimSpace(cfg.AvisosSegredo)
	if cfg.Producao && (cfg.BaseURL != "" || cfg.SiteURL != "") {
		return nil, errors.New("tray: os endereços da API só podem ser trocados fora de produção")
	}
	cfg.BaseURL, cfg.SiteURL = strings.TrimRight(cfg.BaseURL, "/"), strings.TrimRight(cfg.SiteURL, "/")
	if strings.TrimSpace(cfg.UserAgent) == "" {
		cfg.UserAgent = UserAgentPadrao
	}
	if cliente == nil {
		cliente = conector.NovoClienteHTTP(cfg.Producao, 30*time.Second)
	}
	return &Conector{cfg: cfg, cliente: cliente, agora: time.Now}, nil
}

func (c *Conector) Canal() string { return Canal }

// ChaveDaConta é a chave de origem dos avisos de UMA conta: HMAC-SHA256(segredo-base, conta) em hexadecimal. Cada conexão tem a sua, então a
// chave de uma loja não vale para outra nem para forjar aviso de outra empresa; vazar uma URL de avisos não expõe o segredo-base.
func (c *Conector) ChaveDaConta(conta string) string {
	return ChaveDaContaCom(c.cfg.AvisosSegredo, conta)
}

// ChaveDaContaCom é ChaveDaConta com o segredo-base explícito (o servidor falso de teste e quem monta a URL sem o conector usam).
func ChaveDaContaCom(segredo, conta string) string {
	return psegredo.HMACHex([]byte(segredo), []byte("tray-avisos|"+conta))
}

// URLAvisos é o endereço a cadastrar na Tray (chamado ao suporte) para os avisos de uma conta: base é a URL pública da API.
func (c *Conector) URLAvisos(base, conta string) string {
	return strings.TrimRight(base, "/") + "/v1/canais/avisos/tray?" + url.Values{ParamConta: {conta}, ChaveAvisos: {c.ChaveDaConta(conta)}}.Encode()
}

// Recursos: sem NF-e ao canal (a Tray não recebe a nota); o token expira e se renova.
func (c *Conector) Recursos() conector.Recursos {
	return conector.Recursos{Anuncios: true, Estoque: true, Preco: true, Pedidos: true}
}

// Limite: a cota é de 180 chamadas por minuto por aplicativo (compartilhada por todas as lojas); fica uma folga.
func (c *Conector) Limite() conector.Limite {
	return conector.Limite{Chamadas: 150, Janela: time.Minute}
}

// ---------- endereço da loja ----------

// NormalizarLoja aceita o endereço da loja como o vendedor o cola («https://minhaloja.commercesuite.com.br/», «minhaloja.commercesuite.com.br») e
// devolve só o nome do servidor. Vale só nome de domínio público (com ponto, sem porta, sem usuário, sem IP e sem terminação local): é o
// endereço onde a página de autorização e a API vão ser chamadas, e SÓ em domínio da Tray (sufixoTray): nunca se fala com o servidor de um
// terceiro (consumer_secret, SSRF).
func (c *Conector) NormalizarLoja(dominio string) (string, error) { return NormalizarLoja(dominio) }

// NormalizarLoja é a regra de NormalizarLoja sem o conector (o retorno do OAuth usa).
func NormalizarLoja(dominio string) (string, error) {
	d := conector.HostDaLoja(dominio)
	d = strings.TrimSuffix(d, ".")
	erro := errors.New("Informe o endereço da loja na Tray, como minhaloja.commercesuite.com.br (o endereço da plataforma Tray; domínio próprio ainda não é aceito).")
	if d == "" || len(d) > 100 || !reHost.MatchString(d) {
		return "", erro
	}
	rotulos := strings.Split(d, ".")
	if !reTLD.MatchString(rotulos[len(rotulos)-1]) {
		return "", erro // a terminação numérica é de IP
	}
	if !strings.HasSuffix(d, sufixoTray) {
		return "", erro
	}
	for _, ruim := range []string{".local", ".localhost", ".internal", ".lan", ".home", ".intranet", ".corp"} {
		if strings.HasSuffix(d, ruim) {
			return "", erro
		}
	}
	return d, nil
}

func (c *Conector) api(loja string) string {
	if c.cfg.BaseURL != "" {
		return c.cfg.BaseURL + "/" + loja + "/web_api"
	}
	return "https://" + loja + "/web_api"
}

// ---------- OAuth ----------

// URLAutorizacaoComLoja monta o endereço onde o lojista instala e autoriza o aplicativo na própria loja. A Tray só devolve o navegador ao
// callback (e não cita o state), então o state vai dentro do callback.
func (c *Conector) URLAutorizacaoComLoja(state, retorno, loja string) string {
	sep := "?"
	if strings.Contains(retorno, "?") {
		sep = "&"
	}
	callback := retorno + sep + url.Values{"state": {state}}.Encode()
	return conector.URLDaLoja(c.cfg.SiteURL, loja) + "/auth.php?" + url.Values{"response_type": {"code"}, "consumer_key": {c.cfg.ConsumerKey}, "callback": {callback}}.Encode()
}

// URLAutorizacao existe só para cumprir a interface Conector: sem a loja não há endereço de autorização na Tray, então devolve vazio. O
// service sempre usa URLAutorizacaoComLoja (conector.AutorizacaoComLoja).
func (c *Conector) URLAutorizacao(_, _ string) string { return "" }

// ParametrosRetorno: além do code, a Tray devolve api_address e store (a loja).
func (c *Conector) ParametrosRetorno() []string { return []string{"api_address", "store"} }

func recusaAutorizacao() error {
	return &conector.ErrAutenticacao{Codigo: "invalid_grant", Msg: "A Tray recusou a autorização. Conecte a conta novamente."}
}

// regrasAPITray: https, com servidor (o endereço «opaco» não tem), sem usuário, porta, consulta nem fragmento.
var regrasAPITray = rede.Regras{SoHTTPS: true, ExigeHost: true, SemUsuario: true, SemPorta: true, SemQuery: true, SemFragmento: true}

// hostDaAPI confere o api_address que a Tray devolveu e devolve o servidor da API. Só vale https, sem usuário, porta, consulta nem
// caminho além de /web_api, e só no MESMO servidor da loja informada (que já é de domínio da Tray): o conector nunca fala com um endereço
// que veio do retorno e não bate com a loja.
func hostDaAPI(apiAddress, loja string) (string, bool) {
	apiAddress = strings.TrimSpace(apiAddress)
	if apiAddress == "" {
		return loja, true // sem o campo, a API é a da loja informada
	}
	u, motivo := rede.ValidarURL(apiAddress, regrasAPITray)
	if motivo != rede.URLOk {
		return "", false
	}
	if p := strings.TrimSuffix(u.Path, "/"); p != "/web_api" && p != "" {
		return "", false
	}
	host, err := NormalizarLoja(u.Hostname())
	if err != nil || host != strings.ToLower(u.Hostname()) {
		return "", false
	}
	return host, host == loja
}

// TrocarCodigoComExtras é o caminho do service: confere o endereço da API e o id da loja devolvidos contra a loja informada e troca o código.
func (c *Conector) TrocarCodigoComExtras(ctx context.Context, code, _ string, extras map[string]string) (conector.Credencial, conector.ContaExterna, error) {
	loja, err := NormalizarLoja(extras["estado_extra"])
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "loja_diferente", Msg: "A loja que autorizou não é a que foi informada. Conecte novamente."}
	}
	host, ok := hostDaAPI(extras["api_address"], loja)
	if !ok {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "loja_diferente", Msg: "A loja que autorizou não é a que foi informada. Conecte novamente."}
	}
	if s := strings.TrimSpace(extras["store"]); s != "" && !br.SoDigitos(s) {
		return conector.Credencial{}, conector.ContaExterna{}, recusaAutorizacao()
	}
	cred, conta, err := c.TrocarCodigo(ctx, code+"|"+host, "")
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	if s := strings.TrimSpace(extras["store"]); s != "" && s != conta.ID {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "loja_diferente", Msg: "A loja que autorizou não é a que foi informada. Conecte novamente."}
	}
	return cred, conta, nil
}

// TrocarCodigo aceita o código no formato «code|servidor da API». SÓ PARA CHAMADOR CONFIÁVEL: o service dos canais usa
// TrocarCodigoComExtras, que confere o api_address e a loja antes de chamar este; a suíte de contrato o chama direto. Nunca monte o
// argumento com dado de fora. Troca o código pelos tokens, confere as permissões do aplicativo e devolve a conta (o id da loja).
func (c *Conector) TrocarCodigo(ctx context.Context, code, _ string) (conector.Credencial, conector.ContaExterna, error) {
	code, host, ok := strings.Cut(code, "|")
	host, errLoja := NormalizarLoja(host)
	if !ok || strings.TrimSpace(code) == "" || len(code) > 2000 || errLoja != nil {
		return conector.Credencial{}, conector.ContaExterna{}, recusaAutorizacao()
	}
	t, err := c.pedirToken(ctx, host, http.MethodPost, url.Values{"consumer_key": {c.cfg.ConsumerKey}, "consumer_secret": {c.cfg.ConsumerSecret}, "code": {code}})
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	if !br.SoDigitos(string(t.Loja)) {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrIndisponivel{Msg: "A Tray não informou a loja autorizada."}
	}
	cred := t.credencial(c.agora(), host, "")
	// Sondagem: o aplicativo precisa enxergar produtos e pedidos (as permissões são as do cadastro do aplicativo na Tray).
	for _, caminho := range []string{"/products", "/orders"} {
		if err := c.chamar(ctx, cred, http.MethodGet, caminho, url.Values{"limit": {"1"}}, nil, nil); err != nil {
			if reg, ok := conector.Regra(err); ok && (reg.Codigo == "proibido" || reg.Codigo == "nao_encontrado") {
				return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "escopo", Msg: "A Tray não liberou todas as permissões do aplicativo (produtos e pedidos). Conecte novamente e aceite todas."}
			}
			return conector.Credencial{}, conector.ContaExterna{}, err
		}
	}
	// Sem documento da loja na API: a loja segue como PJ e o CNPJ é conferido na NF-e (PENDENCIAS.md).
	return cred, conector.ContaExterna{ID: string(t.Loja), Apelido: host, Tipo: "PJ"}, nil
}

// Renovar troca o refresh token por um par novo. Recusa do refresh token = reconectar.
func (c *Conector) Renovar(ctx context.Context, cr conector.Credencial) (conector.Credencial, error) {
	host, refresh, err := alvoDaCredencial(cr)
	reconectar := &conector.ErrAutenticacao{Codigo: "revogado", Msg: "A Tray não aceita mais o acesso (o aplicativo foi desinstalado ou a autorização venceu). Reconecte a conta."}
	if err != nil || refresh == "" {
		return conector.Credencial{}, reconectar
	}
	t, err := c.pedirToken(ctx, host, http.MethodGet, url.Values{"refresh_token": {refresh}})
	var aut *conector.ErrAutenticacao
	if errors.As(err, &aut) {
		return conector.Credencial{}, reconectar
	}
	if err != nil {
		return conector.Credencial{}, err
	}
	return t.credencial(c.agora(), host, refresh), nil
}

// EnviarNFe: a Tray não recebe a nota fiscal pela API.
func (c *Conector) EnviarNFe(context.Context, conector.Credencial, string, string, []byte) error {
	return conector.ErrNaoSuportado
}

// A Credencial guarda o servidor da API da loja junto do refresh token, num JSON {"r":refresh,"h":servidor}: a conta não tem outro campo para
// isso e a Credencial já é cifrada no cofre e nunca vai a log. O servidor é conferido de novo (NormalizarLoja) a cada uso.
type renovacaoTray struct {
	Refresh string `json:"r"`
	Host    string `json:"h"`
}

func empacotar(refresh, host string) string {
	b, _ := json.Marshal(renovacaoTray{Refresh: refresh, Host: host})
	return string(b)
}

func alvoDaCredencial(cr conector.Credencial) (host, refresh string, err error) {
	semLoja := &conector.ErrAutenticacao{Codigo: "sem_loja", Msg: "A conta não tem a loja da Tray vinculada. Reconecte a conta."}
	var r renovacaoTray
	if json.Unmarshal([]byte(cr.Renovacao), &r) != nil {
		return "", "", semLoja
	}
	host, errLoja := NormalizarLoja(r.Host)
	if errLoja != nil {
		return "", "", semLoja
	}
	return host, r.Refresh, nil
}

type respostaToken struct {
	Acesso       string          `json:"access_token"`
	Renovacao    string          `json:"refresh_token"`
	AcessoAte    string          `json:"date_expiration_access_token"`
	RenovacaoAte string          `json:"date_expiration_refresh_token"`
	Loja         conector.IDFlex `json:"store_id"`
}

func (t respostaToken) credencial(agora time.Time, host, refreshAnterior string) conector.Credencial {
	refresh := t.Renovacao
	if refresh == "" {
		refresh = refreshAnterior // se a renovação não girar o refresh token, o atual continua valendo
	}
	cr := conector.Credencial{Acesso: t.Acesso, Renovacao: empacotar(refresh, host), ExpiraEm: agora.Add(vidaTokenPad)}
	if d := tempoTray(t.AcessoAte); !d.IsZero() {
		cr.ExpiraEm = d
	}
	if d := tempoTray(t.RenovacaoAte); !d.IsZero() {
		cr.RenovacaoExpiraEm = d
	}
	return cr
}

// pedirToken fala com o endereço de autorização da API da loja: POST (troca do código) ou GET (renovação). Nada do corpo da resposta vai
// a erro: só o que o contrato traduz.
func (c *Conector) pedirToken(ctx context.Context, host, metodo string, form url.Values) (respostaToken, error) {
	destino := c.api(host) + "/auth"
	var corpo []byte
	tipo := ""
	if metodo == http.MethodGet {
		destino += "?" + form.Encode()
	} else {
		corpo, tipo = []byte(form.Encode()), "application/x-www-form-urlencoded"
	}
	r, err := c.fazer(ctx, metodo, destino, corpo, tipo)
	if err != nil {
		return respostaToken{}, err
	}
	switch {
	case r.status == http.StatusTooManyRequests:
		return respostaToken{}, limite(r)
	case r.status >= 500:
		return respostaToken{}, indisponivel()
	case r.status < 200 || r.status > 299:
		return respostaToken{}, recusaAutorizacao()
	}
	var t respostaToken
	if json.Unmarshal(r.corpo, &t) != nil || t.Acesso == "" {
		return respostaToken{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada da Tray ao autorizar."}
	}
	return t, nil
}

// ---------- HTTP ----------

type resposta struct {
	status int
	corpo  []byte
	cab    http.Header
}

func (c *Conector) fazer(ctx context.Context, metodo, destino string, corpo []byte, tipo string) (resposta, error) {
	req, err := conector.NovaRequisicao(ctx, "Tray", c.cfg.UserAgent, metodo, destino, corpo, tipo)
	if err != nil {
		return resposta{}, err
	}
	st, b, cab, err := conector.Executar(ctx, c.cliente, "Tray", req, limiteCorpo)
	if err != nil {
		return resposta{}, err
	}
	return resposta{status: st, corpo: b, cab: cab}, nil
}

func indisponivel() error { return conector.Indisponivel("Tray") }

// limite lê Retry-After (segundos); sem ele, a espera padrão.
func limite(r resposta) error { return conector.ErroLimite(r.cab, esperaPadrao, "") }

// traduzir converte a resposta numa das falhas do contrato. Nunca devolve o corpo bruto nem token: só a mensagem da Tray, cortada.
func traduzir(r resposta) error {
	return conector.TraduzirStatus("Tray", r.status, r.corpo, func() error { return limite(r) }, "message")
}

// enviar faz uma chamada à API da loja (o servidor vem da credencial). corpo (JSON) só em PUT/POST.
func (c *Conector) enviar(ctx context.Context, cr conector.Credencial, metodo, caminho string, query url.Values, corpo any) (resposta, error) {
	host, _, err := alvoDaCredencial(cr)
	if err != nil {
		return resposta{}, err
	}
	q := url.Values{}
	for k, v := range query {
		q[k] = v
	}
	q.Set("access_token", cr.Acesso)
	var b []byte
	tipo := ""
	if corpo != nil {
		b, _ = json.Marshal(corpo)
		tipo = "application/json"
	}
	return c.fazer(ctx, metodo, c.api(host)+caminho+"?"+q.Encode(), b, tipo)
}

// chamar faz a chamada, traduz as falhas e lê a resposta em saida (nil descarta).
func (c *Conector) chamar(ctx context.Context, cr conector.Credencial, metodo, caminho string, query url.Values, corpo any, saida any) error {
	r, err := c.enviar(ctx, cr, metodo, caminho, query, corpo)
	if err != nil {
		return err
	}
	if err := traduzir(r); err != nil {
		return err
	}
	return lerCorpo(r.corpo, saida)
}

func lerCorpo(corpo []byte, saida any) error {
	if saida == nil || len(bytes.TrimSpace(corpo)) == 0 {
		return nil
	}
	if err := json.Unmarshal(corpo, saida); err != nil {
		return &conector.ErrIndisponivel{Msg: "Resposta inesperada da Tray."}
	}
	return nil
}

// ---------- tipos leves ----------

// A Tray manda números como texto («12.50», «10») e, às vezes, texto vazio ou nulo no lugar do número: estes tipos leem os dois sem
// derrubar a leitura.

type valor struct{ d decimal.Decimal }

func (v *valor) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	d, err := decimal.NewFromString(strings.TrimSpace(s))
	if err != nil {
		d = decimal.Zero
	}
	v.d = d
	return nil
}

type inteiro int

func (n *inteiro) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	d, err := decimal.NewFromString(strings.TrimSpace(s))
	if err != nil {
		*n = 0
		return nil
	}
	*n = inteiro(d.IntPart())
	return nil
}

// permalink lê a URL do produto, que vem como texto ou como {"http": …, "https": …}.
type permalink string

func (p *permalink) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*p = permalink(strings.TrimSpace(s))
		return nil
	}
	var o struct {
		HTTPS string `json:"https"`
		HTTP  string `json:"http"`
	}
	if json.Unmarshal(b, &o) == nil {
		if o.HTTPS != "" {
			*p = permalink(strings.TrimSpace(o.HTTPS))
		} else {
			*p = permalink(strings.TrimSpace(o.HTTP))
		}
	}
	return nil
}

// A Tray usa o horário de Brasília nas datas sem fuso («2026-12-03 14:30:00»).
var layoutsTray = []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", time.RFC3339, "2006-01-02"}

func tempoTray(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "0000-00-00") {
		return time.Time{}
	}
	for _, l := range layoutsTray {
		if t, err := time.ParseInLocation(l, s, br.Local()); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// pagina lê o bloco «paging» das listas da Tray.
type pagina struct {
	Total  inteiro `json:"total"`
	Pagina inteiro `json:"page"`
	Limite inteiro `json:"limit"`
}

// temProxima diz se há página depois desta: pelo total informado ou, sem ele, porque a página veio cheia.
func (p pagina) temProxima(recebidos, pedidos int) bool {
	if p.Total > 0 && p.Pagina > 0 && p.Limite > 0 {
		return int(p.Total) > int(p.Pagina)*int(p.Limite)
	}
	return recebidos >= pedidos
}
