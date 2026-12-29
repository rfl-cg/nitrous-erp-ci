// Package gestaoclick é o cliente da API oficial do GestãoClick (https://api.gestaoclick.com/docs, OpenAPI 3.1), só de leitura.
// Autenticação: os cabeçalhos access-token e secret-access-token, gerados pelo dono da conta na tela «Integração via API».
// Limites documentados: 100 registros por página; até 600 requisições por minuto (teto de 30 por segundo) e 100.000 por dia
// por chave, mas a resposta 429 da própria documentação fala em 3 por segundo e 30.000 por dia: o cliente segue o menor (um
// intervalo mínimo entre requisições, 350 ms por padrão) e, no 429, espera o Retry-After. Sem banco nem regra do ERP: quem
// converte os registros é o pacote migracao. Os formatos ficam em tipos.go, tolerantes (número como texto, lista ou objeto),
// para ajustar com facilidade quando chegarem respostas reais. Os tokens nunca entram em log nem em mensagem de erro.
package gestaoclick

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"nitrous/api/internal/platform/rede"
	"strconv"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/platform/espera"
)

// URLPadrao é o endereço histórico da API; a documentação atual também lista https://app.api.click.app/v1 (mesmas rotas).
const URLPadrao = "https://api.gestaoclick.com"

const (
	LimitePagina       = 100
	intervaloPadrao    = 350 * time.Millisecond
	tentativasPadrao   = 6
	esperaMaxima       = 2 * time.Minute
	tamanhoMaxResposta = 32 << 20
)

// Credenciais são os dois tokens da tela «Integração via API» do GestãoClick.
type Credenciais struct {
	AccessToken       string
	SecretAccessToken string
}

// Opcoes ajustam o cliente (os testes usam um servidor falso e intervalo zero).
type Opcoes struct {
	BaseURL    string
	Intervalo  time.Duration // intervalo mínimo entre duas requisições (negativo = sem intervalo)
	Tentativas int           // tentativas por requisição em 429, 5xx e falha de rede
	HTTP       *http.Client
	Dormir     func(ctx context.Context, d time.Duration) error
	Ritmo      *Ritmo // intervalo compartilhado entre clientes da mesma conta (nil = só deste cliente)
}

// Ritmo guarda quando saiu a última requisição de uma conta: o limite é da chave, então a prévia e a execução ao mesmo tempo
// dividem o mesmo intervalo.
type Ritmo struct {
	mu     sync.Mutex
	ultimo time.Time
}

// Erros que a migração trata de forma própria (errors.Is).
var (
	ErrCredenciais   = errors.New("o GestãoClick recusou os tokens de acesso")
	ErrPlano         = errors.New("o plano do GestãoClick não permite a integração via API")
	ErrPermissao     = errors.New("o usuário dos tokens não tem permissão para este recurso no GestãoClick")
	ErrNaoEncontrado = errors.New("registro não encontrado no GestãoClick")
	ErrLimite        = errors.New("o GestãoClick limitou as requisições (limite por segundo ou diário)")
	ErrIndisponivel  = errors.New("o GestãoClick não respondeu")
)

// Erro carrega o status HTTP e a mensagem que o GestãoClick devolveu (nunca os tokens).
type Erro struct {
	Status   int
	Recurso  string
	Mensagem string
	base     error
}

func (e *Erro) Error() string {
	msg := e.base.Error()
	if e.Recurso != "" {
		msg += " (" + e.Recurso + ")"
	}
	if e.Mensagem != "" {
		msg += ": " + e.Mensagem
	}
	return msg
}

func (e *Erro) Unwrap() error { return e.base }

type Cliente struct {
	base string
	cred Credenciais
	op   Opcoes
}

func Novo(cred Credenciais, op Opcoes) *Cliente {
	if op.Ritmo == nil {
		op.Ritmo = &Ritmo{}
	}
	if op.BaseURL == "" {
		op.BaseURL = URLPadrao
	}
	if op.Intervalo == 0 {
		op.Intervalo = intervaloPadrao
	}
	if op.Tentativas <= 0 {
		op.Tentativas = tentativasPadrao
	}
	if op.HTTP == nil {
		// sem seguir redirecionamento: o Go reenviaria os cabeçalhos dos tokens a outro host
		op.HTTP = &http.Client{Timeout: 60 * time.Second, CheckRedirect: rede.SemRedirecionar}
	}
	cli := *op.HTTP // cópia: o transporte de quem chamou fica como está
	cli.Transport = somenteLeitura{cli.Transport}
	op.HTTP = &cli
	if op.Dormir == nil {
		op.Dormir = espera.Dormir
	}
	return &Cliente{base: strings.TrimRight(op.BaseURL, "/"), cred: cred, op: op}
}

// ErrSomenteLeitura: o GestãoClick do cliente nunca é alterado por aqui (regra do Rafael, 25/12/2026).
var ErrSomenteLeitura = errors.New("a integração com o GestãoClick é somente leitura: apenas o método GET é permitido")

// somenteLeitura recusa, no transporte, qualquer requisição que não seja GET: nem um código novo neste pacote consegue
// gravar, apagar ou alterar algo no GestãoClick.
type somenteLeitura struct{ base http.RoundTripper }

func (s somenteLeitura) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, ErrSomenteLeitura
	}
	base := s.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}

// Meta é a paginação que toda listagem devolve.
type Meta struct {
	TotalRegistros  Num `json:"total_registros"`
	TotalDaPagina   Num `json:"total_da_pagina"`
	PaginaAtual     Num `json:"pagina_atual"`
	LimitePorPagina Num `json:"limite_por_pagina"`
	ProximaPagina   Txt `json:"proxima_pagina"`
}

// Pagina é uma página de uma listagem: os registros crus (cada recurso tem o seu formato em tipos.go).
type Pagina struct {
	Meta  Meta
	Itens []json.RawMessage
	// Proxima diz se há outra página depois desta.
	Proxima bool
}

type envelope struct {
	Code   Num             `json:"code"`
	Status string          `json:"status"`
	Meta   json.RawMessage `json:"meta"`
	Data   json.RawMessage `json:"data"`
}

// Listar lê uma página de um recurso (ex.: "clientes", "vendas", "relatorios/estoque").
func (c *Cliente) Listar(ctx context.Context, recurso string, q url.Values, pagina, limite int) (Pagina, error) {
	if q == nil {
		q = url.Values{}
	} else {
		q = cloneValues(q)
	}
	if pagina < 1 {
		pagina = 1
	}
	if limite < 1 || limite > LimitePagina {
		limite = LimitePagina
	}
	q.Set("pagina", strconv.Itoa(pagina))
	q.Set("limite", strconv.Itoa(limite))
	env, err := c.get(ctx, recurso, q)
	if err != nil {
		return Pagina{}, err
	}
	p := Pagina{}
	if len(env.Meta) > 0 && env.Meta[0] == '{' {
		_ = json.Unmarshal(env.Meta, &p.Meta) //json:ok metadados de paginação da resposta do GestãoClick: sem eles a página segue só com os itens
	}
	itens, err := itensDe(env.Data)
	if err != nil {
		return Pagina{}, &Erro{Status: 200, Recurso: recurso, Mensagem: "resposta em formato inesperado", base: ErrIndisponivel}
	}
	for i := range itens {
		itens[i] = desembrulhar(itens[i])
	}
	p.Itens = itens
	total, lim, atual := int(p.Meta.TotalRegistros), int(p.Meta.LimitePorPagina), int(p.Meta.PaginaAtual)
	if lim <= 0 {
		lim = limite
	}
	if atual <= 0 {
		atual = pagina
	}
	switch {
	case p.Meta.ProximaPagina != "":
		p.Proxima = true
	case total > 0:
		p.Proxima = atual*lim < total
	default:
		// sem total: só segue se a página veio cheia
		p.Proxima = len(itens) >= limite
	}
	if len(itens) == 0 {
		p.Proxima = false
	}
	return p, nil
}

// Obter lê o detalhe de um registro (ex.: "lojas", "123").
func (c *Cliente) Obter(ctx context.Context, recurso, id string, q url.Values) (json.RawMessage, error) {
	env, err := c.get(ctx, recurso+"/"+url.PathEscape(id), q)
	if err != nil {
		return nil, err
	}
	return env.Data, nil
}

// Lojas lista as lojas que o usuário dos tokens acessa (sem paginação). Serve também de teste da conexão.
func (c *Cliente) Lojas(ctx context.Context) ([]Loja, error) {
	env, err := c.get(ctx, "lojas", nil)
	if err != nil {
		return nil, err
	}
	itens, err := itensDe(env.Data)
	if err != nil {
		return nil, &Erro{Status: 200, Recurso: "lojas", Mensagem: "resposta em formato inesperado", base: ErrIndisponivel}
	}
	out := make([]Loja, 0, len(itens))
	for _, raw := range itens {
		var l Loja
		if err := Decodificar(raw, &l); err == nil && l.ID != "" {
			out = append(out, l)
		}
	}
	return out, nil
}

// itensDe aceita data como lista, como objeto com «itens» (relatórios, notas de entrada) ou como um registro só.
func itensDe(data json.RawMessage) ([]json.RawMessage, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || string(data) == "null" {
		return nil, nil
	}
	switch data[0] {
	case '[':
		var l []json.RawMessage
		err := json.Unmarshal(data, &l)
		return l, err
	case '{':
		var o map[string]json.RawMessage
		if err := json.Unmarshal(data, &o); err != nil {
			return nil, err
		}
		for _, k := range []string{"itens", "registros", "data"} {
			if v, ok := o[k]; ok {
				return itensDe(v)
			}
		}
		return []json.RawMessage{data}, nil
	}
	return nil, fmt.Errorf("data inesperado")
}

// desembrulhar tira o invólucro que algumas listagens põem em cada registro: /compras devolve {"Compra": {…}} e
// /formas_pagamentos {"FormasPagamento": {…}}. Só vale para objeto de uma chave só, começando em maiúscula, com objeto dentro.
func desembrulhar(item json.RawMessage) json.RawMessage {
	var o map[string]json.RawMessage
	if json.Unmarshal(item, &o) != nil || len(o) != 1 {
		return item
	}
	for k, v := range o {
		v = bytes.TrimSpace(v)
		if k != "" && k[0] >= 'A' && k[0] <= 'Z' && len(v) > 0 && v[0] == '{' {
			return v
		}
	}
	return item
}

func cloneValues(q url.Values) url.Values {
	out := url.Values{}
	for k, v := range q {
		out[k] = append([]string(nil), v...)
	}
	return out
}

// esperarVez respeita o intervalo mínimo entre requisições (o Ritmo cobre uso concorrente, inclusive de outro cliente da conta).
func (c *Cliente) esperarVez(ctx context.Context) error {
	if c.op.Intervalo <= 0 {
		return ctx.Err()
	}
	r := c.op.Ritmo
	r.mu.Lock()
	espera := time.Until(r.ultimo.Add(c.op.Intervalo))
	if espera < 0 {
		espera = 0
	}
	r.ultimo = time.Now().Add(espera)
	r.mu.Unlock()
	return c.op.Dormir(ctx, espera)
}

func (c *Cliente) get(ctx context.Context, recurso string, q url.Values) (envelope, error) {
	u := c.base + "/" + strings.TrimLeft(recurso, "/")
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var ultimoErr error
	for tentativa := 0; tentativa < c.op.Tentativas; tentativa++ {
		if err := c.esperarVez(ctx); err != nil {
			return envelope{}, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return envelope{}, err
		}
		req.Header.Set("access-token", c.cred.AccessToken)
		req.Header.Set("secret-access-token", c.cred.SecretAccessToken)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "Nitrous-ERP-migracao/1")
		res, err := c.op.HTTP.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return envelope{}, ctx.Err()
			}
			// a mensagem do net/http traz a URL (sem tokens: eles vão no cabeçalho), mas não precisa sair daqui
			ultimoErr = &Erro{Recurso: recurso, Mensagem: "falha de rede", base: ErrIndisponivel}
			if err := c.op.Dormir(ctx, recuo(tentativa)); err != nil {
				return envelope{}, err
			}
			continue
		}
		body, err := rede.LerResposta(res, tamanhoMaxResposta)
		res.Body.Close()
		if errors.Is(err, rede.ErrCorpoGrande) {
			return envelope{}, &Erro{Status: res.StatusCode, Recurso: recurso, Mensagem: "resposta grande demais", base: ErrIndisponivel}
		}
		if err != nil { // conexão caiu no meio da resposta: como a falha de rede, tenta de novo
			if ctx.Err() != nil {
				return envelope{}, ctx.Err()
			}
			ultimoErr = &Erro{Status: res.StatusCode, Recurso: recurso, Mensagem: "resposta interrompida", base: ErrIndisponivel}
			if err := c.op.Dormir(ctx, recuo(tentativa)); err != nil {
				return envelope{}, err
			}
			continue
		}
		switch {
		case res.StatusCode == http.StatusOK || res.StatusCode == http.StatusCreated:
			var env envelope
			if err := json.Unmarshal(body, &env); err != nil {
				return envelope{}, &Erro{Status: res.StatusCode, Recurso: recurso, Mensagem: "resposta que não é JSON", base: ErrIndisponivel}
			}
			if strings.EqualFold(env.Status, "error") {
				return envelope{}, &Erro{Status: res.StatusCode, Recurso: recurso, Mensagem: mensagemDe(body), base: ErrIndisponivel}
			}
			return env, nil
		case res.StatusCode == http.StatusTooManyRequests:
			ultimoErr = &Erro{Status: 429, Recurso: recurso, Mensagem: mensagemDe(body), base: ErrLimite}
			if err := c.op.Dormir(ctx, retryAfter(res.Header.Get("Retry-After"), tentativa)); err != nil {
				return envelope{}, err
			}
			continue
		case res.StatusCode >= 500:
			ultimoErr = &Erro{Status: res.StatusCode, Recurso: recurso, Mensagem: mensagemDe(body), base: ErrIndisponivel}
			if err := c.op.Dormir(ctx, recuo(tentativa)); err != nil {
				return envelope{}, err
			}
			continue
		case res.StatusCode == http.StatusUnauthorized:
			return envelope{}, &Erro{Status: 401, Recurso: recurso, Mensagem: mensagemDe(body), base: ErrCredenciais}
		case res.StatusCode == http.StatusPaymentRequired:
			return envelope{}, &Erro{Status: 402, Recurso: recurso, Mensagem: mensagemDe(body), base: ErrPlano}
		case res.StatusCode == http.StatusForbidden:
			return envelope{}, &Erro{Status: 403, Recurso: recurso, Mensagem: mensagemDe(body), base: ErrPermissao}
		case res.StatusCode == http.StatusNotFound:
			return envelope{}, &Erro{Status: 404, Recurso: recurso, Mensagem: mensagemDe(body), base: ErrNaoEncontrado}
		default:
			return envelope{}, &Erro{Status: res.StatusCode, Recurso: recurso, Mensagem: mensagemDe(body), base: ErrIndisponivel}
		}
	}
	return envelope{}, ultimoErr
}

// RecuoBase é o primeiro intervalo do recuo exponencial (os testes encurtam).
var RecuoBase = time.Second

// recuo exponencial: 1 s, 2 s, 4 s… até 30 s.
func recuo(tentativa int) time.Duration {
	d := RecuoBase << tentativa
	if d > 30*time.Second || d <= 0 {
		d = 30 * time.Second
	}
	return d
}

func retryAfter(v string, tentativa int) time.Duration {
	if s, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && s >= 0 {
		d := time.Duration(s) * time.Second
		if d > esperaMaxima {
			d = esperaMaxima
		}
		return d
	}
	if t, err := http.ParseTime(v); err == nil {
		d := time.Until(t)
		if d > esperaMaxima {
			d = esperaMaxima
		}
		return d
	}
	return recuo(tentativa)
}

// mensagemDe tira a mensagem do corpo de erro do GestãoClick ({"data":{"mensagem":"…"}}), com tamanho limitado.
func mensagemDe(body []byte) string {
	var e struct {
		Message string `json:"message"`
		Data    struct {
			Mensagem string `json:"mensagem"`
			Erro     string `json:"erro"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &e) //json:ok corpo de erro do GestãoClick: se vier torto, a mensagem cai no texto padrão
	m := e.Data.Mensagem
	if m == "" {
		m = e.Message
	}
	if m == "" {
		m = e.Data.Erro
	}
	if r := []rune(m); len(r) > 200 {
		m = string(r[:200])
	}
	return m
}
