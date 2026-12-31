// Package magalu é o conector do Magalu Marketplace (Magalu Open API / «Magalu Seller API») para os canais de venda (CON-05).
// Só ele conhece as URLs, os nomes de campo e a assinatura do Magalu; o service dos canais fala com conector.Conector.
//
// Fontes (developers.magalu.com, lidas em 02/12/2026) e o que cada uma sustenta. O portal só publica o desenho dos
// caminhos e das permissões; os corpos de pedido e resposta não renderizam sem JavaScript. Tudo marcado «confirmar» é suposição
// a conferir com uma conta de desenvolvedor antes de produção (PENDENCIAS.md, CON-05):
//   - OAuth 2.0 «authorization code»: autorização em https://id.magalu.com/login (client_id, redirect_uri, response_type=code,
//     scope, state, choose_tenants=true para o vendedor escolher a loja); o code é de uso único e vale 10 minutos. Troca e
//     renovação em POST https://id.magalu.com/oauth/token (grant_type authorization_code | refresh_token). O access_token vale
//     2 horas (expires_in). https://developers.magalu.com/docs/first-steps/create-an-application/authentication-authorization
//   - API: https://api.magalu.com. Escopos: open:portfolio-skus-seller:read|write, open:portfolio-stocks-seller:read|write,
//     open:portfolio-prices-seller:read|write, open:order-order-seller:read, open:order-delivery-seller:read|write,
//     open:order-invoice-seller:read. https://developers.magalu.com/docs/apis/products/overview e /orders/overview
//   - Caminhos: GET /seller/v1/portfolios/skus (e /{sku}), PATCH /seller/v1/portfolios/stocks/{sku} (202),
//     PATCH /seller/v1/portfolios/prices/{sku}, GET /seller/v1/orders (e /{code}), GET /seller/v1/deliveries/{id}/invoices.
//   - Confirmar: o cabeçalho X-Tenant-Id com a loja escolhida; o corpo de cada PATCH; os parâmetros de paginação e de data;
//     o formato do pedido; o caminho para ENVIAR a NF-e (a documentação só mostra a leitura: assumimos
//     POST /seller/v1/deliveries/{id}/invoices); como descobrir o id da loja logo após o OAuth (assumimos GET /seller/v1/me).
//   - Webhooks v1: POST do Magalu com X-Signature-256 = «sha256=<hex>» e X-Timestamp (segundos); a assinatura é
//     HMAC-SHA256(secret, timestamp + "." + corpo bruto). Durante a troca do segredo o cabeçalho traz duas assinaturas separadas por
//     vírgula. O corpo traz {data:{status, params, resource}, tenant_id, topic} e nunca o registro: o service busca o recurso.
//     https://developers.magalu.com/docs/development-guide/webhooks
package magalu

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/texto"
)

// Canal é o código do canal no registro e nas contas.
const Canal = "magalu"

// Endereços oficiais.
const (
	APIPadrao  = "https://api.magalu.com"
	AuthPadrao = "https://id.magalu.com"
)

// Escopos que o Nitrous pede (os mínimos para anúncios, estoque, preço, pedidos, entregas e notas).
var Escopos = []string{
	"open:portfolio-skus-seller:read", "open:portfolio-stocks-seller:read", "open:portfolio-stocks-seller:write",
	"open:portfolio-prices-seller:read", "open:portfolio-prices-seller:write",
	"open:order-order-seller:read", "open:order-delivery-seller:read", "open:order-delivery-seller:write", "open:order-invoice-seller:read",
}

const (
	porPaginaAnuncios = 50
	porPaginaPedidos  = 50
	esperaPadrao      = 30 * time.Second
	vidaAcessoPadrao  = 2 * time.Hour // o exemplo da documentação mostra expires_in 7200
	toleranciaAviso   = 5 * time.Minute
	nome              = "Magalu"
)

// Config liga o conector ao aplicativo do Nitrous na Magalu Open API. ClientID, ClientSecret e WebhookSecret vêm do ambiente da
// implantação (nunca do repositório nem do banco de uma empresa). APIURL, AuthURL e TokenURL só existem para os testes
// (servidor falso): em produção qualquer valor diferente do vazio é recusado. AuthURL é o endereço que o NAVEGADOR abre;
// TokenURL, o que a API chama (no teste os dois diferem, pela rede do Docker).
type Config struct {
	ClientID      string
	ClientSecret  string
	WebhookSecret string // segredo(s) do webhook v1, separados por vírgula durante a troca; vazio = nenhum aviso é aceito
	APIURL        string
	AuthURL       string
	TokenURL      string
	Producao      bool
}

// Conector fala com o Magalu.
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
	cfg.ClientID, cfg.ClientSecret, cfg.WebhookSecret = strings.TrimSpace(cfg.ClientID), strings.TrimSpace(cfg.ClientSecret), strings.TrimSpace(cfg.WebhookSecret)
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, errors.New("magalu: client_id e client_secret são obrigatórios")
	}
	if cfg.Producao && (cfg.APIURL != "" || cfg.AuthURL != "" || cfg.TokenURL != "") {
		return nil, errors.New("magalu: os endereços da API só podem ser trocados fora de produção")
	}
	api, auth, tok := strings.TrimRight(cfg.APIURL, "/"), strings.TrimRight(cfg.AuthURL, "/"), strings.TrimRight(cfg.TokenURL, "/")
	if api == "" {
		api = APIPadrao
	}
	if auth == "" {
		auth = AuthPadrao
	}
	if tok == "" {
		tok = auth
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

// Limite: a cota do Magalu não é pública; começamos conservadores e o 429 faz o canal inteiro recuar (conector.ErrLimite).
func (c *Conector) Limite() conector.Limite {
	return conector.Limite{Chamadas: 120, Janela: time.Minute}
}

// ---------- OAuth ----------

func (c *Conector) URLAutorizacao(state, retorno string) string {
	return c.auth + "/login?" + url.Values{
		"response_type": {"code"}, "client_id": {c.cfg.ClientID}, "redirect_uri": {retorno}, "state": {state},
		"scope": {strings.Join(Escopos, " ")}, "choose_tenants": {"true"},
	}.Encode()
}

type tokenResposta struct {
	Acesso    string `json:"access_token"`
	Renovacao string `json:"refresh_token"`
	ExpiraEm  int    `json:"expires_in"`
	Scope     string `json:"scope"`
}

func (t tokenResposta) credencial(agora time.Time, renovacaoAnterior string) (conector.Credencial, error) {
	if t.Renovacao == "" {
		t.Renovacao = renovacaoAnterior // o Magalu não diz se o refresh gira: se não vier um novo, vale o anterior
	}
	if t.Acesso == "" || t.Renovacao == "" {
		return conector.Credencial{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada do Magalu ao autorizar."}
	}
	vida := time.Duration(t.ExpiraEm) * time.Second
	if vida <= 0 {
		vida = vidaAcessoPadrao
	}
	return conector.Credencial{Acesso: t.Acesso, Renovacao: t.Renovacao, ExpiraEm: agora.Add(vida)}, nil
}

func (c *Conector) pedirToken(ctx context.Context, corpo map[string]string, json_ bool) (tokenResposta, error) {
	corpo["client_id"], corpo["client_secret"] = c.cfg.ClientID, c.cfg.ClientSecret
	var b []byte
	tipo := "application/x-www-form-urlencoded"
	if json_ { // a documentação mostra a troca do code em JSON e a renovação em formulário
		b, _ = json.Marshal(corpo)
		tipo = "application/json"
	} else {
		f := url.Values{}
		for k, v := range corpo {
			f.Set(k, v)
		}
		b = []byte(f.Encode())
	}
	r, err := conector.Fazer(ctx, c.cliente, nome, conector.Pedido{Metodo: http.MethodPost, URL: c.token + "/oauth/token", Tipo: tipo, Corpo: b})
	if err != nil {
		return tokenResposta{}, err
	}
	if r.Status == http.StatusOK {
		var t tokenResposta
		if err := json.Unmarshal(r.Corpo, &t); err != nil {
			return tokenResposta{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada do Magalu ao autorizar."}
		}
		return t, nil
	}
	e := lerErro(r.Corpo)
	switch {
	case r.Status == http.StatusTooManyRequests:
		return tokenResposta{}, conector.ErroLimite(r.Cab, esperaPadrao, "")
	case r.Status >= 500:
		return tokenResposta{}, indisponivel()
	case e.Erro == "invalid_client":
		return tokenResposta{}, &conector.ErrIndisponivel{Msg: "O aplicativo do Nitrous não foi aceito pelo Magalu (configuração do servidor). Avise o suporte."}
	case r.Status == http.StatusBadRequest || r.Status == http.StatusUnauthorized || r.Status == http.StatusForbidden:
		return tokenResposta{}, &conector.ErrAutenticacao{Codigo: "invalid_grant", Msg: "O Magalu recusou a autorização. Conecte a conta novamente."}
	}
	return tokenResposta{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada do Magalu ao autorizar."}
}

// TrocarCodigo troca o código por tokens e descobre a loja (tenant) que o vendedor escolheu. O service só aceita pessoa jurídica.
func (c *Conector) TrocarCodigo(ctx context.Context, code, retorno string) (conector.Credencial, conector.ContaExterna, error) {
	t, err := c.pedirToken(ctx, map[string]string{"grant_type": "authorization_code", "code": code, "redirect_uri": retorno}, true)
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	cred, err := t.credencial(c.agora(), "")
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	var eu struct {
		Tenant  conector.IDFlex `json:"tenant_id"`
		Nome    string          `json:"name"`
		TipoDoc string          `json:"document_type"`
	}
	if err := c.get(ctx, cred, "/seller/v1/me", &eu); err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	if eu.Tenant == "" {
		return conector.Credencial{}, conector.ContaExterna{}, &conector.ErrAutenticacao{Codigo: "sem_loja", Msg: "O Magalu não informou a loja autorizada. Conecte novamente."}
	}
	cred.ContaExtID = string(eu.Tenant)
	tipo := ""
	switch strings.ToUpper(strings.TrimSpace(eu.TipoDoc)) {
	case "CNPJ", "PJ":
		tipo = "PJ"
	case "CPF", "PF":
		tipo = "PF"
	}
	return cred, conector.ContaExterna{ID: string(eu.Tenant), Apelido: strings.TrimSpace(eu.Nome), Tipo: tipo, Escopos: strings.Fields(t.Scope)}, nil
}

// Renovar usa o refresh token e devolve o par novo. Quem chama precisa serializar (o service já faz).
func (c *Conector) Renovar(ctx context.Context, cr conector.Credencial) (conector.Credencial, error) {
	t, err := c.pedirToken(ctx, map[string]string{"grant_type": "refresh_token", "refresh_token": cr.Renovacao}, false)
	if err != nil {
		return conector.Credencial{}, err
	}
	nova, err := t.credencial(c.agora(), cr.Renovacao)
	nova.ContaExtID = cr.ContaExtID
	return nova, err
}

// ---------- HTTP ----------

type erroMagalu struct {
	Erro     string
	Mensagem string
}

// lerErro aceita os formatos que o Magalu usa: {error, message} e o de validação {detail: "texto" | [{msg}]}.
func lerErro(corpo []byte) erroMagalu {
	var e struct {
		Erro     string          `json:"error"`
		Mensagem string          `json:"message"`
		Detalhe  json.RawMessage `json:"detail"`
	}
	_ = json.Unmarshal(corpo, &e) //json:ok resposta de erro do Magalu: corpo ilegível segue sem mensagem
	out := erroMagalu{Erro: e.Erro, Mensagem: strings.TrimSpace(e.Mensagem)}
	if out.Mensagem == "" && len(e.Detalhe) > 0 {
		var s string
		var lista []struct {
			Msg string `json:"msg"`
		}
		if json.Unmarshal(e.Detalhe, &s) == nil {
			out.Mensagem = strings.TrimSpace(s)
		} else if json.Unmarshal(e.Detalhe, &lista) == nil && len(lista) > 0 {
			out.Mensagem = strings.TrimSpace(lista[0].Msg)
		}
	}
	return out
}

func indisponivel() error {
	return &conector.ErrIndisponivel{Msg: "O Magalu está indisponível no momento."}
}

// traduzir converte uma resposta de erro nos erros do contrato. Nunca devolve o corpo bruto: só a mensagem do Magalu, cortada.
func traduzir(r conector.Resposta) error {
	if r.Status >= 200 && r.Status < 300 {
		return nil
	}
	switch {
	case r.Status == http.StatusUnauthorized:
		return &conector.ErrAutenticacao{Codigo: "token_invalido", Msg: "O Magalu recusou o acesso da conta. Reconecte a conta."}
	case r.Status == http.StatusTooManyRequests:
		return conector.ErroLimite(r.Cab, esperaPadrao, "")
	case r.Status >= 500:
		return indisponivel()
	case r.Status == http.StatusNotFound:
		return &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "O Magalu não encontrou o registro."}
	case r.Status == http.StatusForbidden:
		return &conector.ErrRegra{Codigo: "proibido", Msg: "O Magalu não permitiu esta operação para a conta."}
	}
	e := lerErro(r.Corpo)
	msg := e.Mensagem
	if msg == "" {
		msg = "pedido recusado"
	}
	msg = texto.LimitarBytes(msg, 200)
	cod := e.Erro
	if cod == "" {
		cod = "recusado"
	}
	return &conector.ErrRegra{Codigo: cod, Msg: "O Magalu recusou: " + msg}
}

// chamar faz uma chamada autenticada à API (o cabeçalho X-Tenant-Id leva a loja da conta: confirmar).
func (c *Conector) chamar(ctx context.Context, cr conector.Credencial, metodo, caminho string, corpo any) (conector.Resposta, error) {
	cab := map[string]string{"Authorization": "Bearer " + cr.Acesso}
	if cr.ContaExtID != "" {
		cab["X-Tenant-Id"] = cr.ContaExtID
	}
	p := conector.Pedido{Metodo: metodo, URL: c.api + caminho, Cab: cab}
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
		return &conector.ErrIndisponivel{Msg: "Resposta inesperada do Magalu."}
	}
	return nil
}

func (c *Conector) enviar(ctx context.Context, cr conector.Credencial, metodo, caminho string, corpo any) error {
	r, err := c.chamar(ctx, cr, metodo, caminho, corpo)
	if err != nil {
		return err
	}
	return traduzir(r)
}
