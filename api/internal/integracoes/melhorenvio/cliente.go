// Package melhorenvio é o conector do Melhor Envio (ME-01 / CON-03 parte 1): OAuth2 (authorization code) pela Central de
// integrações e cotação de frete (POST /api/v2/me/shipment/calculate). Etiquetas ficam para a parte 2. Os caminhos e campos vêm da
// documentação oficial (docs.melhorenvio.com.br); o que não pôde ser conferido sem o aplicativo registrado está marcado
// «(confirmar)». Nada aqui chama a rede nos testes: o servidor falso (falso.go) responde no lugar.
package melhorenvio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/frete"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/httpjson"
)

const (
	// Provedor é o id do cartão no catálogo da Central.
	Provedor = "me"
	// RotaRetorno é o final da URL de retorno cadastrada no aplicativo: {API pública}/v1/integracoes/retorno/melhorenvio.
	RotaRetorno = "melhorenvio"

	urlProducao = "https://melhorenvio.com.br"
	urlSandbox  = "https://sandbox.melhorenvio.com.br"
	maxResp     = 4 << 20
	// escopos do aplicativo nesta parte (cotação). Etiquetas (shipping-checkout, shipping-generate…) entram na parte 2. (confirmar)
	escopos = "shipping-calculate"
)

// Config é a configuração do aplicativo do Nitrous no Melhor Envio (vem do ambiente, nunca do repositório). O Melhor Envio tem um
// aplicativo para a produção e outro para o sandbox, cada um com o próprio client id/secret.
type Config struct {
	ClientID, ClientSecret               string
	SandboxClientID, SandboxClientSecret string // vazios: o sandbox usa o par principal
	SandboxURL                           string // endereço do sandbox (padrão https://sandbox.melhorenvio.com.br)
	APIURL                               string // só fora de produção: servidor falso (chamadas da API), vale para os dois ambientes
	AuthURL                              string // só fora de produção: onde o navegador autoriza no servidor falso (padrão: o mesmo da API)
	UserAgent                            string // o Melhor Envio exige «Aplicação (e-mail técnico)»
	Producao                             bool
	HTTP                                 *http.Client
}

func (c Config) base(ambiente string) string {
	if !c.Producao && c.APIURL != "" {
		return strings.TrimRight(c.APIURL, "/")
	}
	if ambiente == "sandbox" {
		if c.SandboxURL != "" {
			return strings.TrimRight(c.SandboxURL, "/")
		}
		return urlSandbox
	}
	return urlProducao
}

func (c Config) autorizacao(ambiente string) string {
	if !c.Producao && c.AuthURL != "" {
		return strings.TrimRight(c.AuthURL, "/")
	}
	return c.base(ambiente)
}

func (c Config) par(ambiente string) (id, segredo string) {
	if ambiente == "sandbox" && c.SandboxClientID != "" {
		return c.SandboxClientID, c.SandboxClientSecret
	}
	return c.ClientID, c.ClientSecret
}

// Conector implementa integracoes.Conector e integracoes.ConectorOAuth; a cotação para o frete.Service passa pelo adaptador Cotador.
type Conector struct {
	cfg Config
	cli *httpjson.Cliente
}

var (
	_ integracoes.Conector      = (*Conector)(nil)
	_ integracoes.ConectorOAuth = (*Conector)(nil)
)

func Novo(cfg Config) *Conector {
	cli := httpjson.Novo(httpjson.Opcoes{HTTP: cfg.HTTP, Nome: "Melhor Envio", UserAgent: cfg.UserAgent, Max: maxResp,
		ErroFn: func(status int, corpo []byte) error { return &ErroAPI{Status: status, Msg: mensagemDo(status, corpo)} }})
	return &Conector{cfg: cfg, cli: cli}
}

func (c *Conector) ID() string                  { return Provedor }
func (c *Conector) Campos() []integracoes.Campo { return nil }
func (c *Conector) RotaRetorno() string         { return RotaRetorno }
func (c *Conector) Iniciar(context.Context, integracoes.IniciarEntrada) (string, error) {
	return "", integracoes.ErrSemOAuth
}

// OAuthDisponivel: o aplicativo do Nitrous está registrado (client id e secret no ambiente). Sem isso o cartão fica «aguardando
// credenciais» na Central.
func (c *Conector) OAuthDisponivel() bool {
	return (c.cfg.ClientID != "" && c.cfg.ClientSecret != "") || (c.cfg.SandboxClientID != "" && c.cfg.SandboxClientSecret != "")
}

func (c *Conector) URLAutorizacao(state, redirect, ambiente string) string {
	id, _ := c.cfg.par(ambiente)
	q := url.Values{"client_id": {id}, "redirect_uri": {redirect}, "response_type": {"code"}, "scope": {escopos}, "state": {state}}
	return c.cfg.autorizacao(ambiente) + "/oauth/authorize?" + q.Encode()
}

type tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expira  int64  `json:"expires_in"`
}

func (c *Conector) pedirToken(ctx context.Context, ambiente string, corpo map[string]string) (integracoes.Credenciais, time.Time, error) {
	id, segredo := c.cfg.par(ambiente)
	if id == "" || segredo == "" {
		return nil, time.Time{}, errors.New("o aplicativo do Melhor Envio não está configurado para este ambiente")
	}
	corpo["client_id"], corpo["client_secret"] = id, segredo
	var t tokens
	if err := c.chamar(ctx, ambiente, "", http.MethodPost, "/oauth/token", corpo, &t); err != nil {
		var e *ErroAPI
		if errors.As(err, &e) && (e.Status == 400 || e.Status == 401) && corpo["grant_type"] == "refresh_token" {
			return nil, time.Time{}, integracoes.ErrReautorizar
		}
		return nil, time.Time{}, err
	}
	if t.Access == "" {
		return nil, time.Time{}, errors.New("o Melhor Envio não devolveu o acesso")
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

func (c *Conector) TrocarCodigo(ctx context.Context, code, redirect, ambiente string) (integracoes.Credenciais, time.Time, error) {
	return c.pedirToken(ctx, ambiente, map[string]string{"grant_type": "authorization_code", "code": code, "redirect_uri": redirect})
}

func (c *Conector) Renovar(ctx context.Context, cred integracoes.Credenciais, ambiente string) (integracoes.Credenciais, time.Time, error) {
	novo, exp, err := c.pedirToken(ctx, ambiente, map[string]string{"grant_type": "refresh_token", "refresh_token": cred["refresh_token"]})
	if err == nil && novo["refresh_token"] == "" {
		novo["refresh_token"] = cred["refresh_token"]
	}
	return novo, exp, err
}

// Testar confere o acesso lendo o perfil da conta (GET /api/v2/me).
func (c *Conector) Testar(ctx context.Context, cred integracoes.Credenciais, ambiente string) (integracoes.Teste, error) {
	if cred["access_token"] == "" {
		return integracoes.Teste{}, errors.New("falta o acesso ao Melhor Envio")
	}
	var r struct {
		ID        json.Number `json:"id"`
		Firstname string      `json:"firstname"`
		Lastname  string      `json:"lastname"`
		Email     string      `json:"email"`
	}
	if err := c.chamar(ctx, ambiente, cred["access_token"], http.MethodGet, "/api/v2/me", nil, &r); err != nil {
		return integracoes.Teste{}, err
	}
	if r.ID == "" {
		return integracoes.Teste{}, errors.New("o Melhor Envio não identificou a conta")
	}
	apelido := "Melhor Envio"
	if n := strings.TrimSpace(r.Firstname + " " + r.Lastname); n != "" {
		apelido += " " + n
	}
	return integracoes.Teste{ExtContaID: r.ID.String(), Apelido: apelido, Escopos: []string{"cotacao"}}, nil
}

// ErroAPI é uma recusa do Melhor Envio.
// Tipo comum em frete.ErroAPI (o Cotador o classifica sem conhecer o provedor).
type ErroAPI = frete.ErroAPI

func mensagemDo(status int, corpo []byte) string {
	switch {
	case status == 401 || status == 403:
		return "o Melhor Envio recusou o acesso: reconecte a conta"
	case status == 429:
		return "o Melhor Envio limitou as consultas: tente novamente em instantes"
	case status >= 500:
		return "o Melhor Envio está indisponível agora"
	}
	var e struct {
		Message string              `json:"message"`
		Erros   map[string][]string `json:"errors"` // 422: campo -> mensagens
	}
	msg := ""
	if json.Unmarshal(corpo, &e) == nil {
		msg = strings.TrimSpace(e.Message)
		campos := make([]string, 0, len(e.Erros))
		for k := range e.Erros {
			campos = append(campos, k)
		}
		sort.Strings(campos)
		for _, k := range campos {
			if len(e.Erros[k]) > 0 {
				msg += " (" + k + ": " + strings.TrimSpace(e.Erros[k][0]) + ")"
				break
			}
		}
	}
	if msg != "" && len(msg) < 300 {
		return "o Melhor Envio recusou: " + msg
	}
	return fmt.Sprintf("o Melhor Envio recusou o pedido (%d)", status)
}

func (c *Conector) chamar(ctx context.Context, ambiente, token, metodo, caminho string, corpo, saida any) error {
	return c.cli.JSON(ctx, metodo, c.cfg.base(ambiente)+caminho, token, nil, corpo, saida)
}

// ---- Cotação ----

// Volume é uma caixa da cotação, nas unidades da API do Melhor Envio: peso em kg e medidas em cm.
type Volume struct {
	Peso, Largura, Altura, Comprimento decimal.Decimal
	Quantidade                         int
	Seguro                             decimal.Decimal // valor declarado do volume (0 = sem seguro)
}

// PedidoCotacao é o que o Melhor Envio precisa para calcular.
type PedidoCotacao struct {
	CEPOrigem, CEPDestino string
	Volumes               []Volume
}

// Opcao é um serviço cotado (Correios PAC, SEDEX, Jadlog…).
type Opcao struct {
	ServicoID      string
	Servico        string
	Transportadora string
	Preco          decimal.Decimal
	PrazoMin       int
	PrazoMax       int
	Erro           string // o serviço não atende o trecho ou as medidas (a opção não pode ser escolhida)
}

type produtoME struct {
	ID           string  `json:"id"`
	Width        float64 `json:"width"`
	Height       float64 `json:"height"`
	Length       float64 `json:"length"`
	Weight       float64 `json:"weight"`
	InsuranceVal float64 `json:"insurance_value"`
	Quantity     int     `json:"quantity"`
}

type cotacaoCorpo struct {
	From struct {
		CEP string `json:"postal_code"`
	} `json:"from"`
	To struct {
		CEP string `json:"postal_code"`
	} `json:"to"`
	Products []produtoME `json:"products"`
}

type faixa struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

type servicoResp struct {
	ID            json.Number `json:"id"`
	Name          string      `json:"name"`
	Price         json.Number `json:"price"`
	CustomPrice   json.Number `json:"custom_price"`
	DeliveryTime  int         `json:"delivery_time"`
	CustomTime    int         `json:"custom_delivery_time"`
	DeliveryRange faixa       `json:"delivery_range"`
	CustomRange   faixa       `json:"custom_delivery_range"`
	Company       struct {
		Name string `json:"name"`
	} `json:"company"`
	Error string `json:"error"`
}

func f(d decimal.Decimal) float64 { v, _ := d.Float64(); return v }

// Cotar chama o cálculo do Melhor Envio e devolve os serviços, do mais barato ao mais caro (os que não atendem vão no fim, com Erro).
func (c *Conector) Cotar(ctx context.Context, token, ambiente string, p PedidoCotacao) ([]Opcao, error) {
	var corpo cotacaoCorpo
	corpo.From.CEP, corpo.To.CEP = p.CEPOrigem, p.CEPDestino
	for i, v := range p.Volumes {
		q := v.Quantidade
		if q < 1 {
			q = 1
		}
		corpo.Products = append(corpo.Products, produtoME{ID: fmt.Sprint(i + 1), Width: f(v.Largura), Height: f(v.Altura), Length: f(v.Comprimento), Weight: f(v.Peso), InsuranceVal: f(v.Seguro), Quantity: q})
	}
	var rs []servicoResp
	if err := c.chamar(ctx, ambiente, token, http.MethodPost, "/api/v2/me/shipment/calculate", corpo, &rs); err != nil {
		return nil, err
	}
	return mapear(rs), nil
}

func mapear(rs []servicoResp) []Opcao {
	var ok, ruins []Opcao
	for _, r := range rs {
		o := Opcao{ServicoID: r.ID.String(), Servico: r.Name, Transportadora: r.Company.Name, Erro: strings.TrimSpace(r.Error)}
		// o prazo da conta (custom_*) vale mais que o de tabela; a faixa (min a max) mais que o prazo único
		for _, f := range []faixa{r.CustomRange, r.DeliveryRange, {r.CustomTime, r.CustomTime}, {r.DeliveryTime, r.DeliveryTime}} {
			if f.Max > 0 {
				o.PrazoMin, o.PrazoMax = f.Min, f.Max
				break
			}
		}
		// custom_price é o preço já com os descontos e acréscimos da conta (o que a etiqueta vai custar); price é o de tabela
		preco := r.CustomPrice.String()
		if preco == "" || preco == "0" {
			preco = r.Price.String()
		}
		if d, err := decimal.NewFromString(preco); err == nil {
			o.Preco = d.Round(2)
		} else if o.Erro == "" {
			o.Erro = "serviço sem preço"
		}
		if o.Erro != "" || !o.Preco.IsPositive() {
			if o.Erro == "" {
				o.Erro = "serviço sem preço"
			}
			ruins = append(ruins, o)
			continue
		}
		ok = append(ok, o)
	}
	sort.SliceStable(ok, func(i, j int) bool { return ok[i].Preco.LessThan(ok[j].Preco) })
	return append(ok, ruins...)
}
