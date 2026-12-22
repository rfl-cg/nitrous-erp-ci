// Package ml é o conector do Mercado Livre (Brasil, site MLB) para os canais de venda. Só ele conhece as URLs, os nomes de
// campo e os códigos de erro do Mercado Livre; o service dos canais fala com a interface conector.Conector.
//
// Fatos da API e o que ainda precisa ser conferido no portal: docs/modulos/canais-venda.md §2.1. Resumo do que este pacote
// assume:
//   - OAuth2 «authorization code»: autorização em auth.mercadolivre.com.br, troca e renovação em POST api.mercadolibre.com/oauth/token
//     (formulário). O access_token vale 6 horas; o refresh_token é de uso único (cada renovação devolve um novo).
//   - Seller: GET /users/me (identification.type CNPJ ou bloco company = pessoa jurídica; CPF = pessoa física).
//   - Anúncios: GET /users/{id}/items/search?search_type=scan (scroll_id), GET /items?ids= (até 20), PUT /items/{id}.
//   - Pedidos: GET /orders/search?seller=…, GET /orders/{id}.
//   - NF-e: POST /shipments/{id}/invoice_data?siteId=MLB com o XML da NF-e (envio em invoice_pending).
//   - Avisos: POST do Mercado Livre com {_id, topic, resource, user_id, application_id, attempts, sent, received}; sem assinatura,
//     por isso o conector confere o application_id e o serviço sempre busca o recurso no canal.
package ml

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

// Canal é o código do canal no registro e nas contas.
const Canal = "ml"

// Endereços oficiais (Brasil).
const (
	APIPadrao  = "https://api.mercadolibre.com"
	AuthPadrao = "https://auth.mercadolivre.com.br"
)

const (
	limiteCorpo        = 4 << 20
	porPaginaAnuncios  = 20 // o multiget aceita até 20 ids por chamada
	porPaginaPedidos   = 50
	maxCacheUsuarios   = 2000
	esperaPadraoLimite = 30 * time.Second
)

// Config liga o conector ao aplicativo do Nitrous no Mercado Livre. ClientID e ClientSecret vêm do ambiente da implantação
// (nunca do repositório nem do banco de uma empresa). APIURL e AuthURL só existem para os testes (servidor falso): em produção
// qualquer valor diferente do vazio é recusado.
type Config struct {
	ClientID     string
	ClientSecret string
	APIURL       string
	AuthURL      string
	Producao     bool
}

// Conector fala com o Mercado Livre.
type Conector struct {
	cfg     Config
	api     string
	auth    string
	cliente *http.Client

	mu       sync.Mutex
	usuarios map[[32]byte]string // sha256 do token de acesso -> id do vendedor (evita um GET /users/me por chamada)
}

// Novo valida a configuração e monta o conector. cliente nil usa o cliente seguro do pacote conector (sem SSRF; a rede local só
// fora de produção).
func Novo(cfg Config, cliente *http.Client) (*Conector, error) {
	cfg.ClientID, cfg.ClientSecret = strings.TrimSpace(cfg.ClientID), strings.TrimSpace(cfg.ClientSecret)
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, errors.New("mercado livre: client_id e client_secret são obrigatórios")
	}
	if cfg.Producao && (cfg.APIURL != "" || cfg.AuthURL != "") {
		return nil, errors.New("mercado livre: os endereços da API só podem ser trocados fora de produção")
	}
	api, auth := strings.TrimRight(cfg.APIURL, "/"), strings.TrimRight(cfg.AuthURL, "/")
	if api == "" {
		api = APIPadrao
	}
	if auth == "" {
		auth = AuthPadrao
	}
	if cliente == nil {
		cliente = conector.NovoClienteHTTP(cfg.Producao, 30*time.Second)
	}
	return &Conector{cfg: cfg, api: api, auth: auth, cliente: cliente, usuarios: map[[32]byte]string{}}, nil
}

func (c *Conector) Canal() string { return Canal }

func (c *Conector) Recursos() conector.Recursos {
	return conector.Recursos{Anuncios: true, Estoque: true, Preco: true, Pedidos: true, NFe: true, Publicar: true, TituloMax: 60}
}

// Limite: o limite do Mercado Livre é por aplicativo e por endpoint e o número oficial não é público (docs §2.1); começamos
// conservadores e o 429 faz o canal inteiro recuar (conector.ErrLimite).
func (c *Conector) Limite() conector.Limite {
	return conector.Limite{Chamadas: 300, Janela: time.Minute}
}

// ---------- OAuth ----------

func (c *Conector) URLAutorizacao(state, retorno string) string {
	return c.auth + "/authorization?" + url.Values{
		"response_type": {"code"}, "client_id": {c.cfg.ClientID}, "redirect_uri": {retorno}, "state": {state},
	}.Encode()
}

type tokenResposta struct {
	Acesso    string `json:"access_token"`
	Renovacao string `json:"refresh_token"`
	ExpiraEm  int    `json:"expires_in"`
	UserID    idFlex `json:"user_id"`
	Scope     string `json:"scope"`
}

func (t tokenResposta) credencial(agora time.Time) (conector.Credencial, error) {
	if t.Acesso == "" || t.Renovacao == "" {
		return conector.Credencial{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada do Mercado Livre ao autorizar."}
	}
	vida := time.Duration(t.ExpiraEm) * time.Second
	if vida <= 0 {
		vida = 6 * time.Hour // valor documentado do access_token
	}
	return conector.Credencial{Acesso: t.Acesso, Renovacao: t.Renovacao, ExpiraEm: agora.Add(vida)}, nil
}

func (c *Conector) pedirToken(ctx context.Context, form url.Values) (tokenResposta, error) {
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", c.cfg.ClientSecret)
	r, err := c.fazer(ctx, http.MethodPost, c.api+"/oauth/token", "", "application/x-www-form-urlencoded", []byte(form.Encode()))
	if err != nil {
		return tokenResposta{}, err
	}
	if r.status == http.StatusOK {
		var t tokenResposta
		if err := json.Unmarshal(r.corpo, &t); err != nil {
			return tokenResposta{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada do Mercado Livre ao autorizar."}
		}
		return t, nil
	}
	e := lerErro(r.corpo)
	switch {
	case r.status == http.StatusTooManyRequests:
		return tokenResposta{}, limite(r)
	case r.status >= 500:
		return tokenResposta{}, indisponivel()
	case e.Erro == "invalid_client":
		return tokenResposta{}, &conector.ErrIndisponivel{Msg: "O aplicativo do Nitrous não foi aceito pelo Mercado Livre (configuração do servidor). Avise o suporte."}
	case strings.Contains(e.Erro+e.Mensagem, "invalid_operator_user_id"):
		return tokenResposta{}, &conector.ErrAutenticacao{Codigo: "operador", Msg: "Entre com a conta principal do vendedor no Mercado Livre, não com um usuário operador."}
	case r.status == http.StatusBadRequest || r.status == http.StatusUnauthorized || r.status == http.StatusForbidden:
		return tokenResposta{}, &conector.ErrAutenticacao{Codigo: "invalid_grant", Msg: "O Mercado Livre recusou a autorização. Conecte a conta de novo."}
	}
	return tokenResposta{}, &conector.ErrIndisponivel{Msg: "Resposta inesperada do Mercado Livre ao autorizar."}
}

// TrocarCodigo troca o código por tokens e confere quem é o vendedor: só pessoa jurídica (CNPJ) é aceita pelo service; o tipo
// volta em ContaExterna.Tipo («PJ», «PF» ou vazio quando o Mercado Livre não permite saber).
func (c *Conector) TrocarCodigo(ctx context.Context, code, retorno string) (conector.Credencial, conector.ContaExterna, error) {
	t, err := c.pedirToken(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {retorno}})
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	cred, err := t.credencial(time.Now())
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	me, err := c.usuarioAtual(ctx, cred.Acesso)
	if err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	id := string(me.ID)
	if id == "" {
		id = string(t.UserID)
	}
	c.lembrar(cred.Acesso, id)
	return cred, conector.ContaExterna{ID: id, Apelido: me.Nickname, Tipo: me.tipoPessoa(), Escopos: strings.Fields(t.Scope)}, nil
}

// Renovar usa o refresh token (de uso único) e devolve o par novo. Quem chama precisa serializar (o service já faz).
func (c *Conector) Renovar(ctx context.Context, cr conector.Credencial) (conector.Credencial, error) {
	t, err := c.pedirToken(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {cr.Renovacao}})
	if err != nil {
		return conector.Credencial{}, err
	}
	nova, err := t.credencial(time.Now())
	if err != nil {
		return conector.Credencial{}, err
	}
	if id := string(t.UserID); id != "" {
		c.lembrar(nova.Acesso, id)
	} else if id, ok := c.lembrado(cr.Acesso); ok {
		c.lembrar(nova.Acesso, id)
	}
	return nova, nil
}

type usuario struct {
	ID             idFlex `json:"id"`
	Nickname       string `json:"nickname"`
	Identification struct {
		Type string `json:"type"`
	} `json:"identification"`
	Company struct {
		Identification string `json:"identification"`
	} `json:"company"`
}

// tipoPessoa: CNPJ ou bloco «company» = PJ; CPF = PF; sem dado = "" (o service recusa com a mesma mensagem da PF).
func (u usuario) tipoPessoa() string {
	switch {
	case strings.EqualFold(u.Identification.Type, "CNPJ") || strings.TrimSpace(u.Company.Identification) != "":
		return "PJ"
	case strings.EqualFold(u.Identification.Type, "CPF"):
		return "PF"
	}
	return ""
}

func (c *Conector) usuarioAtual(ctx context.Context, acesso string) (usuario, error) {
	var u usuario
	if err := c.get(ctx, conector.Credencial{Acesso: acesso}, "/users/me", &u); err != nil {
		return u, err
	}
	return u, nil
}

func (c *Conector) lembrar(acesso, id string) {
	if acesso == "" || id == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.usuarios) >= maxCacheUsuarios {
		c.usuarios = map[[32]byte]string{}
	}
	c.usuarios[sha256.Sum256([]byte(acesso))] = id
}

func (c *Conector) lembrado(acesso string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	id, ok := c.usuarios[sha256.Sum256([]byte(acesso))]
	return id, ok
}

// vendedor devolve o id do dono do token: da memória ou de GET /users/me.
func (c *Conector) vendedor(ctx context.Context, cr conector.Credencial) (string, error) {
	if id, ok := c.lembrado(cr.Acesso); ok {
		return id, nil
	}
	u, err := c.usuarioAtual(ctx, cr.Acesso)
	if err != nil {
		return "", err
	}
	if u.ID == "" {
		return "", &conector.ErrAutenticacao{Codigo: "sem_usuario", Msg: "O Mercado Livre não identificou o vendedor."}
	}
	c.lembrar(cr.Acesso, string(u.ID))
	return string(u.ID), nil
}

// ---------- HTTP ----------

type resposta struct {
	status int
	corpo  []byte
	cab    http.Header
}

func (c *Conector) fazer(ctx context.Context, metodo, destino, token, tipo string, corpo []byte) (resposta, error) {
	return c.fazerLimite(ctx, metodo, destino, token, tipo, corpo, limiteCorpo)
}

// fazerLimite lê no máximo limite bytes da resposta; se o corpo for maior, devolve erro em vez de truncar em silêncio.
func (c *Conector) fazerLimite(ctx context.Context, metodo, destino, token, tipo string, corpo []byte, limite int64) (resposta, error) {
	var rd io.Reader
	if corpo != nil {
		rd = bytes.NewReader(corpo)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, destino, rd)
	if err != nil {
		return resposta{}, &conector.ErrIndisponivel{Msg: "Não foi possível preparar a chamada ao Mercado Livre."}
	}
	req.Header.Set("Accept", "application/json")
	if tipo != "" {
		req.Header.Set("Content-Type", tipo)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.cliente.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return resposta{}, ctx.Err()
		}
		return resposta{}, &conector.ErrIndisponivel{Msg: "Não foi possível falar com o Mercado Livre agora."}
	}
	defer resp.Body.Close()
	b, err := rede.LerResposta(resp, limite)
	if errors.Is(err, rede.ErrCorpoGrande) {
		if limite == limiteCorpo {
			return resposta{}, &conector.ErrIndisponivel{Msg: "A resposta do Mercado Livre veio grande demais."}
		}
		return resposta{}, &conector.ErrIndisponivel{Msg: "O arquivo de etiquetas do Mercado Livre é grande demais. Gere com menos pedidos."}
	}
	if err != nil {
		if ctx.Err() != nil {
			return resposta{}, ctx.Err()
		}
		return resposta{}, &conector.ErrIndisponivel{Msg: "A resposta do Mercado Livre foi interrompida."}
	}
	return resposta{status: resp.StatusCode, corpo: b, cab: resp.Header}, nil
}

type erroML struct {
	Mensagem string `json:"message"`
	Erro     string `json:"error"`
	Causas   []struct {
		Codigo   string `json:"code"`
		Mensagem string `json:"message"`
	} `json:"cause"`
}

func lerErro(corpo []byte) erroML {
	var e erroML
	_ = json.Unmarshal(corpo, &e)
	return e
}

func indisponivel() error {
	return &conector.ErrIndisponivel{Msg: "O Mercado Livre está indisponível no momento."}
}

func limite(r resposta) error { return conector.ErroLimite(r.cab, esperaPadraoLimite, "") }

// traduzir converte uma resposta de erro nos erros do contrato. Nunca devolve o corpo bruto: só a mensagem do Mercado Livre,
// cortada (não leva token).
func traduzir(r resposta) error {
	if r.status >= 200 && r.status < 300 {
		return nil
	}
	switch {
	case r.status == http.StatusUnauthorized:
		return &conector.ErrAutenticacao{Codigo: "token_invalido", Msg: "O Mercado Livre recusou o acesso da conta. Reconecte a conta."}
	case r.status == http.StatusTooManyRequests:
		return limite(r)
	case r.status >= 500:
		return indisponivel()
	case r.status == http.StatusNotFound:
		return &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "O Mercado Livre não encontrou o registro."}
	case r.status == http.StatusForbidden:
		return &conector.ErrRegra{Codigo: "proibido", Msg: "O Mercado Livre não permitiu esta operação para a conta."}
	}
	e := lerErro(r.corpo)
	msg := strings.TrimSpace(e.Mensagem)
	if len(e.Causas) > 0 && strings.TrimSpace(e.Causas[0].Mensagem) != "" {
		msg = strings.TrimSpace(e.Causas[0].Mensagem)
	}
	if msg == "" {
		msg = "pedido recusado"
	}
	msg = texto.LimitarBytes(msg, 200)
	codigo := e.Erro
	if len(e.Causas) > 0 && e.Causas[0].Codigo != "" {
		codigo = e.Causas[0].Codigo
	}
	return &conector.ErrRegra{Codigo: codigo, Msg: "O Mercado Livre recusou: " + msg}
}

func (c *Conector) get(ctx context.Context, cr conector.Credencial, caminho string, saida any) error {
	r, err := c.fazer(ctx, http.MethodGet, c.api+caminho, cr.Acesso, "", nil)
	if err != nil {
		return err
	}
	if err := traduzir(r); err != nil {
		return err
	}
	if err := json.Unmarshal(r.corpo, saida); err != nil {
		return &conector.ErrIndisponivel{Msg: "Resposta inesperada do Mercado Livre."}
	}
	return nil
}

func (c *Conector) enviarJSON(ctx context.Context, cr conector.Credencial, metodo, caminho string, corpo any) error {
	b, err := json.Marshal(corpo)
	if err != nil {
		return err
	}
	r, err := c.fazer(ctx, metodo, c.api+caminho, cr.Acesso, "application/json", b)
	if err != nil {
		return err
	}
	return traduzir(r)
}

// idFlex lê um id que o Mercado Livre manda ora como número, ora como texto (ou nulo).
type idFlex = conector.IDFlex

// jsonNumero é o número JSON já formatado (sem aspas) comum aos conectores.
type jsonNumero = conector.JSONNumero
