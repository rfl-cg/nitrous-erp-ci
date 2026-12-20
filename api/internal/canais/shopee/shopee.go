// Package shopee é o conector da Shopee (Brasil, Open Platform v2) para os canais de venda. Só ele conhece as URLs, as
// assinaturas e os nomes de campo da Shopee; o service dos canais fala com a interface conector.Conector.
//
// Fatos da API que este pacote assume (o portal da Shopee bloqueia a leitura automática; cada item marcado «confirmar» precisa
// ser conferido com a conta de desenvolvedor, antes de produção: docs/modulos/canais-venda.md §2.2):
//   - Assinatura de cada chamada: HMAC-SHA256 em hexadecimal, com a partner_key, sobre
//     partner_id + caminho + timestamp (APIs públicas: autorização e tokens) ou
//     partner_id + caminho + timestamp + access_token + shop_id (APIs da loja). A assinatura, o timestamp, o partner_id e (nas da
//     loja) o access_token e o shop_id vão na query string. https://open.shopee.com/developer-guide/20 (confirmar)
//   - Autorização da loja: o vendedor abre {host}/api/v2/shop/auth_partner?partner_id&timestamp&sign&redirect; a Shopee volta ao
//     redirect com code e shop_id (ou main_account_id) e NÃO devolve o state: por isso o state vai dentro do próprio redirect.
//     https://open.shopee.com/developer-guide/20 (confirmar)
//   - Tokens: POST /api/v2/auth/token/get (code + shop_id) e POST /api/v2/auth/access_token/get (refresh_token + shop_id). O
//     access_token vale 4 horas e o refresh_token 30 dias, de uso único (cada renovação devolve um novo).
//   - Pedidos: GET /api/v2/order/get_order_list (janela de até 15 dias, cursor) e GET /api/v2/order/get_order_detail (até 50
//     order_sn). Status: UNPAID, READY_TO_SHIP, PROCESSED, INVOICE_PENDING (Brasil), SHIPPED, TO_CONFIRM_RECEIVE, COMPLETED,
//     IN_CANCEL, CANCELLED. https://open.shopee.com/documents/v2/v2.order.get_order_list?module=94&type=1
//   - Anúncios: GET /api/v2/product/get_item_list, get_item_base_info, get_model_list; POST update_stock e update_price.
//     https://open.shopee.com/documents/v2/v2.product.get_item_list?module=89&type=1
//   - NF-e: POST /api/v2/order/upload_invoice_doc (multipart) quando o pedido está em INVOICE_PENDING (confirmar o formato).
//   - Push: POST da Shopee com o cabeçalho Authorization = HMAC-SHA256(push_key, url_do_push + "|" + corpo) em hexadecimal.
//     https://open.shopee.com/push-mechanism/ (confirmar)
package shopee

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"nitrous/api/internal/platform/rede"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/br"
	psegredo "nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/texto"
)

// Canal é o código do canal no registro e nas contas.
const Canal = "shopee"

// APIPadrao é o endereço de produção do Brasil (confirmar: a Shopee publica um host por região).
const APIPadrao = "https://openplatform.shopee.com.br"

const (
	limiteCorpo       = 4 << 20
	porPaginaPedidos  = 50
	porPaginaAnuncios = 50
	janelaPedidos     = 15 * 24 * time.Hour // a Shopee aceita no máximo 15 dias entre time_from e time_to
	vidaAcessoPadrao  = 4 * time.Hour
	vidaRenovacao     = 30 * 24 * time.Hour
	esperaPadrao      = 30 * time.Second
	margemRelogio     = 5 * time.Minute
)

// Config liga o conector ao aplicativo do Nitrous na Shopee Open Platform. PartnerID, PartnerKey e PushKey vêm do ambiente da
// implantação (nunca do repositório nem do banco de uma empresa). APIURL e AuthURL só existem para os testes (servidor falso): em
// produção qualquer valor diferente do vazio é recusado.
type Config struct {
	PartnerID  string
	PartnerKey string
	PushKey    string // chave que assina os avisos (push); no console costuma ser a mesma partner_key do aplicativo
	PushURL    string // endereço público do receptor de avisos, exatamente como cadastrado no console (entra na assinatura)
	APIURL     string
	AuthURL    string
	Producao   bool
}

// Conector fala com a Shopee.
type Conector struct {
	cfg     Config
	pid     int64
	api     string
	auth    string
	cliente *http.Client
	agora   func() time.Time
}

// Novo valida a configuração e monta o conector. cliente nil usa o cliente seguro do pacote conector.
func Novo(cfg Config, cliente *http.Client) (*Conector, error) {
	cfg.PartnerID, cfg.PartnerKey, cfg.PushKey = strings.TrimSpace(cfg.PartnerID), strings.TrimSpace(cfg.PartnerKey), strings.TrimSpace(cfg.PushKey)
	pid, err := strconv.ParseInt(cfg.PartnerID, 10, 64)
	if err != nil || pid <= 0 || cfg.PartnerKey == "" {
		return nil, errors.New("shopee: partner_id (numérico) e partner_key são obrigatórios")
	}
	if cfg.PushKey == "" {
		cfg.PushKey = cfg.PartnerKey
	}
	if cfg.Producao && (cfg.APIURL != "" || cfg.AuthURL != "") {
		return nil, errors.New("shopee: os endereços da API só podem ser trocados fora de produção")
	}
	api, auth := strings.TrimRight(cfg.APIURL, "/"), strings.TrimRight(cfg.AuthURL, "/")
	if api == "" {
		api = APIPadrao
	}
	if auth == "" {
		auth = api
	}
	if cliente == nil {
		cliente = conector.NovoClienteHTTP(cfg.Producao, 30*time.Second)
	}
	return &Conector{cfg: cfg, pid: pid, api: api, auth: auth, cliente: cliente, agora: time.Now}, nil
}

func (c *Conector) Canal() string { return Canal }

func (c *Conector) Recursos() conector.Recursos {
	return conector.Recursos{Anuncios: true, Estoque: true, Preco: true, Pedidos: true, NFe: true}
}

// Limite: a cota oficial da Shopee é por aplicativo e por API (confirmar); começamos conservadores e o 429 faz o canal recuar.
func (c *Conector) Limite() conector.Limite {
	return conector.Limite{Chamadas: 300, Janela: time.Minute}
}

// Assinar calcula a assinatura da Shopee: HMAC-SHA256 em hexadecimal minúsculo. Exportada para o servidor falso e os testes.
func Assinar(chave, base string) string {
	return psegredo.HMACHex([]byte(chave), []byte(base))
}

// BasePublica é a base assinada das APIs sem loja; BaseLoja, a das APIs da loja.
func BasePublica(partnerID int64, caminho string, ts int64) string {
	return strconv.FormatInt(partnerID, 10) + caminho + strconv.FormatInt(ts, 10)
}

func BaseLoja(partnerID int64, caminho string, ts int64, acesso, shopID string) string {
	return BasePublica(partnerID, caminho, ts) + acesso + shopID
}

// ---------- OAuth ----------

const (
	caminhoAutorizar = "/api/v2/shop/auth_partner"
	caminhoToken     = "/api/v2/auth/token/get"
	caminhoRenovar   = "/api/v2/auth/access_token/get"
	caminhoLoja      = "/api/v2/shop/get_shop_info"
)

// URLAutorizacao monta o endereço onde o vendedor autoriza a loja. A Shopee não devolve o state: ele vai dentro do redirect.
func (c *Conector) URLAutorizacao(state, retorno string) string {
	ts := c.agora().Unix()
	sep := "?"
	if strings.Contains(retorno, "?") {
		sep = "&"
	}
	redirect := retorno + sep + url.Values{"state": {state}}.Encode()
	return c.auth + caminhoAutorizar + "?" + url.Values{
		"partner_id": {strconv.FormatInt(c.pid, 10)}, "timestamp": {strconv.FormatInt(ts, 10)},
		"sign": {Assinar(c.cfg.PartnerKey, BasePublica(c.pid, caminhoAutorizar, ts))}, "redirect": {redirect},
	}.Encode()
}

// ParametrosRetorno: além do code, o retorno traz o shop_id (loja) ou o main_account_id (conta mestre, ainda não suportada).
func (c *Conector) ParametrosRetorno() []string { return []string{"shop_id", "main_account_id"} }

// TrocarCodigoComExtras é o caminho do service: o shop_id vem do retorno.
func (c *Conector) TrocarCodigoComExtras(ctx context.Context, code, retorno string, extras map[string]string) (conector.Credencial, conector.ContaExterna, error) {
	shop := strings.TrimSpace(extras["shop_id"])
	if shop == "" {
		msg := "A Shopee não informou a loja autorizada. Conecte de novo."
		if strings.TrimSpace(extras["main_account_id"]) != "" {
			msg = "Autorize uma loja (não a conta principal do grupo de lojas). Contas principais ainda não são aceitas."
		}
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "sem_loja", Msg: msg}
	}
	return c.TrocarCodigo(ctx, code+"|"+shop, retorno)
}

// TrocarCodigo aceita o código no formato «code|shop_id» (o service o monta; a suíte de contrato o usa assim).
func (c *Conector) TrocarCodigo(ctx context.Context, code, _ string) (conector.Credencial, conector.ContaExterna, error) {
	code, shop, ok := strings.Cut(code, "|")
	if !ok || strings.TrimSpace(code) == "" || !br.SoDigitos(shop) {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "invalid_grant", Msg: "A Shopee recusou a autorização. Conecte a conta de novo."}
	}
	shopN, _ := strconv.ParseInt(shop, 10, 64)
	t, err := c.pedirToken(ctx, caminhoToken, map[string]any{"code": code, "shop_id": shopN, "partner_id": c.pid})
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	cred, err := t.credencial(c.agora())
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	cred.ContaExtID = shop
	var info struct {
		Nome   string `json:"shop_name"`
		Regiao string `json:"region"`
		Status string `json:"status"`
	}
	if err := c.chamar(ctx, cred, http.MethodGet, caminhoLoja, nil, nil, &info); err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	if r := strings.ToUpper(strings.TrimSpace(info.Regiao)); r != "" && r != "BR" {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "regiao", Msg: "Só lojas da Shopee Brasil podem ser conectadas."}
	}
	// A API da Shopee não informa se a loja é pessoa jurídica: o vendedor responde por isso (PENDENCIAS.md). O CNPJ é conferido na NF-e.
	return cred, conector.ContaExterna{ID: shop, Apelido: strings.TrimSpace(info.Nome), Tipo: "PJ"}, nil
}

// Renovar usa o refresh token (de uso único) e devolve o par novo. Quem chama precisa serializar (o service já faz).
func (c *Conector) Renovar(ctx context.Context, cr conector.Credencial) (conector.Credencial, error) {
	shop, err := strconv.ParseInt(cr.ContaExtID, 10, 64)
	if err != nil {
		return conector.Credencial{}, &conector.ErrAutenticacao{Codigo: "sem_loja", Msg: "A conta não tem loja da Shopee ligada. Reconecte a conta."}
	}
	t, err := c.pedirToken(ctx, caminhoRenovar, map[string]any{"refresh_token": cr.Renovacao, "shop_id": shop, "partner_id": c.pid})
	if err != nil {
		return conector.Credencial{}, err
	}
	nova, err := t.credencial(c.agora())
	nova.ContaExtID = cr.ContaExtID
	return nova, err
}

type tokenResposta struct {
	Acesso    string `json:"access_token"`
	Renovacao string `json:"refresh_token"`
	ExpiraEm  int    `json:"expire_in"`
}

func (t tokenResposta) credencial(agora time.Time) (conector.Credencial, error) {
	if t.Acesso == "" || t.Renovacao == "" {
		return conector.Credencial{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada da Shopee ao autorizar."}
	}
	vida := time.Duration(t.ExpiraEm) * time.Second
	if vida <= 0 {
		vida = vidaAcessoPadrao
	}
	return conector.Credencial{Acesso: t.Acesso, Renovacao: t.Renovacao, ExpiraEm: agora.Add(vida), RenovacaoExpiraEm: agora.Add(vidaRenovacao)}, nil
}

func (c *Conector) pedirToken(ctx context.Context, caminho string, corpo map[string]any) (tokenResposta, error) {
	ts := c.agora().Unix()
	q := url.Values{"partner_id": {strconv.FormatInt(c.pid, 10)}, "timestamp": {strconv.FormatInt(ts, 10)}, "sign": {Assinar(c.cfg.PartnerKey, BasePublica(c.pid, caminho, ts))}}
	b, _ := json.Marshal(corpo)
	r, err := c.fazer(ctx, http.MethodPost, c.api+caminho+"?"+q.Encode(), "application/json", b)
	if err != nil {
		return tokenResposta{}, err
	}
	var env envelope
	_ = json.Unmarshal(r.corpo, &env)
	if r.status == http.StatusOK && env.Erro == "" {
		var t tokenResposta
		if err := json.Unmarshal(r.corpo, &t); err != nil {
			return tokenResposta{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada da Shopee ao autorizar."}
		}
		return t, nil
	}
	switch {
	case r.status == http.StatusTooManyRequests || env.Erro == "error_too_many_request":
		return tokenResposta{}, limite(r)
	case r.status >= 500 || env.Erro == "error_server" || env.Erro == "error_inner":
		return tokenResposta{}, indisponivel()
	case env.Erro == "error_sign" || env.Erro == "error_partner":
		return tokenResposta{}, &conector.ErrIndisponivel{Msg: "O aplicativo do Nitrous não foi aceito pela Shopee (configuração do servidor). Avise o suporte."}
	}
	return tokenResposta{}, &conector.ErrAutenticacao{Codigo: "invalid_grant", Msg: "A Shopee recusou a autorização. Conecte a conta de novo."}
}

// ---------- HTTP ----------

type resposta struct {
	status int
	corpo  []byte
	cab    http.Header
}

// envelope é o formato comum das respostas da Shopee: erro vazio = sucesso; o dado vem em «response».
type envelope struct {
	Erro     string          `json:"error"`
	Mensagem string          `json:"message"`
	Resposta json.RawMessage `json:"response"`
}

func (c *Conector) fazer(ctx context.Context, metodo, destino, tipo string, corpo []byte) (resposta, error) {
	var rd io.Reader
	if corpo != nil {
		rd = bytes.NewReader(corpo)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, destino, rd)
	if err != nil {
		return resposta{}, &conector.ErrIndisponivel{Msg: "Não foi possível preparar a chamada à Shopee."}
	}
	req.Header.Set("Accept", "application/json")
	if tipo != "" {
		req.Header.Set("Content-Type", tipo)
	}
	resp, err := c.cliente.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return resposta{}, ctx.Err()
		}
		return resposta{}, &conector.ErrIndisponivel{Msg: "Não foi possível falar com a Shopee agora."}
	}
	defer resp.Body.Close()
	b, err := rede.LerResposta(resp, limiteCorpo)
	if errors.Is(err, rede.ErrCorpoGrande) {
		return resposta{}, &conector.ErrIndisponivel{Msg: "A resposta da Shopee veio grande demais."}
	}
	if err != nil {
		if ctx.Err() != nil {
			return resposta{}, ctx.Err()
		}
		return resposta{}, &conector.ErrIndisponivel{Msg: "A resposta da Shopee foi interrompida."}
	}
	return resposta{status: resp.StatusCode, corpo: b, cab: resp.Header}, nil
}

func indisponivel() error { return conector.Indisponivel("Shopee") }

func limite(r resposta) error { return conector.ErroLimite(r.cab, esperaPadrao, "") }

// traduzir converte a resposta de uma API da loja nos erros do contrato. Nunca devolve o corpo bruto nem token: só a mensagem da
// Shopee, cortada.
func traduzir(r resposta) (envelope, error) {
	var env envelope
	_ = json.Unmarshal(r.corpo, &env)
	switch {
	case r.status == http.StatusTooManyRequests || env.Erro == "error_too_many_request":
		return env, limite(r)
	case r.status >= 500 || env.Erro == "error_server" || env.Erro == "error_inner":
		return env, indisponivel()
	case r.status == http.StatusUnauthorized || r.status == http.StatusForbidden && env.Erro == "" || strings.HasPrefix(env.Erro, "error_auth") || env.Erro == "invalid_access_token":
		return env, &conector.ErrAutenticacao{Codigo: "token_invalido", Msg: "A Shopee recusou o acesso da loja. Reconecte a conta."}
	case env.Erro == "error_sign" || env.Erro == "error_partner":
		return env, &conector.ErrIndisponivel{Msg: "O aplicativo do Nitrous não foi aceito pela Shopee (configuração do servidor). Avise o suporte."}
	case env.Erro == "error_permission":
		return env, &conector.ErrRegra{Codigo: "proibido", Msg: "A Shopee não permitiu esta operação para a loja."}
	case env.Erro != "" || r.status >= 400:
		msg := strings.TrimSpace(env.Mensagem)
		if msg == "" {
			msg = "pedido recusado"
		}
		msg = texto.LimitarBytes(msg, 200)
		cod := env.Erro
		if cod == "" {
			cod = "recusado"
		}
		return env, &conector.ErrRegra{Codigo: cod, Msg: "A Shopee recusou: " + msg}
	}
	return env, nil
}

// chamar faz uma chamada assinada a uma API da loja. query leva os parâmetros próprios da API; corpo (JSON) só em POST.
func (c *Conector) chamar(ctx context.Context, cr conector.Credencial, metodo, caminho string, query url.Values, corpo any, saida any) error {
	r, err := c.enviar(ctx, cr, metodo, caminho, query, "application/json", corpo)
	if err != nil {
		return err
	}
	return lerSaida(r, saida)
}

func (c *Conector) enviar(ctx context.Context, cr conector.Credencial, metodo, caminho string, query url.Values, tipo string, corpo any) (resposta, error) {
	if strings.TrimSpace(cr.ContaExtID) == "" {
		return resposta{}, &conector.ErrAutenticacao{Codigo: "sem_loja", Msg: "A conta não tem loja da Shopee ligada. Reconecte a conta."}
	}
	ts := c.agora().Unix()
	q := url.Values{}
	for k, v := range query {
		q[k] = v
	}
	q.Set("partner_id", strconv.FormatInt(c.pid, 10))
	q.Set("timestamp", strconv.FormatInt(ts, 10))
	q.Set("access_token", cr.Acesso)
	q.Set("shop_id", cr.ContaExtID)
	q.Set("sign", Assinar(c.cfg.PartnerKey, BaseLoja(c.pid, caminho, ts, cr.Acesso, cr.ContaExtID)))
	var b []byte
	switch t := corpo.(type) {
	case nil:
	case []byte:
		b = t
	default:
		b, _ = json.Marshal(t)
	}
	if b == nil && metodo == http.MethodPost && tipo == "application/json" {
		b = []byte("{}")
	}
	return c.fazer(ctx, metodo, c.api+caminho+"?"+q.Encode(), tipo, b)
}

func lerSaida(r resposta, saida any) error {
	env, err := traduzir(r)
	if err != nil {
		return err
	}
	if saida == nil {
		return nil
	}
	alvo := env.Resposta
	if len(alvo) == 0 {
		alvo = r.corpo // algumas APIs (get_shop_info) trazem os campos no topo
	}
	if err := json.Unmarshal(alvo, saida); err != nil {
		return &conector.ErrIndisponivel{Msg: "Resposta inesperada da Shopee."}
	}
	return nil
}

// idFlex lê um id que a Shopee manda como número ou texto.
type idFlex = conector.IDFlex
