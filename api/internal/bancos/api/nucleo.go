package api

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/rede"
)

// nucleo é o miolo comum dos clientes HTTP dos bancos (F-20 e F-21): mTLS com o certificado da integração, OAuth2 client_credentials com
// o token em cache (renovado 1 min antes de vencer e num 401), Retry-After, limite de resposta, sem redirecionamento e filtro SSRF
// (rede.Politica). Cada banco entrega só o que muda: como pedir o token (pedirToken), os cabeçalhos extras (cabecalhos) e os caminhos.
type nucleo struct {
	cred     Credenciais
	base     string // endereço principal do banco no ambiente
	override string // Opcoes.BaseURL: em teste, todo endereço do banco vira este
	http     *http.Client

	mu     sync.Mutex
	token  string
	expira time.Time
	agora  func() time.Time

	// pedirToken monta a requisição do token (o endereço passa por alvo).
	pedirToken func(ctx context.Context) (*http.Request, error)
	// destinos troca um endereço oficial por outro (dev e testes): bancos com mais de um servidor, como o Banco do Brasil (Pix).
	destinos map[string]string
	// traduzirToken devolve um erro mais claro para a recusa do token (nil = vale o erro padrão).
	traduzirToken func(status int, corpo []byte) error
	// tokenFixo dispensa o pedido de token: o banco entrega um token de acesso fixo para o ambiente de testes (Sicoob, no portal do desenvolvedor).
	tokenFixo string
	// cabecalhos acrescenta o que o banco exige em toda chamada autenticada (x-conta-corrente, x-itau-apikey...).
	cabecalhos func(req *http.Request)
}

const limiteResposta = 4 << 20

// novoNucleo carrega o par certificado e chave (um par inválido falha antes de qualquer chamada) e monta o cliente mTLS.
func novoNucleo(c Credenciais, o Opcoes, base string) (*nucleo, error) {
	return novoNucleoCert(c, o, base, true)
}

// novoNucleoSemCert monta o cliente de um banco cuja API não usa mTLS (Sicredi, CON-02d): o certificado, se vier, é ignorado.
func novoNucleoSemCert(c Credenciais, o Opcoes, base string) (*nucleo, error) {
	return novoNucleoCert(c, o, base, false)
}

func novoNucleoCert(c Credenciais, o Opcoes, base string, comCert bool) (*nucleo, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: o.ConfiarEm}
	if comCert {
		par, err := tls.X509KeyPair(c.CertPEM, c.ChavePEM)
		if err != nil {
			return nil, fmt.Errorf("o certificado e a chave privada não formam um par válido")
		}
		cfg.Certificates = []tls.Certificate{par}
	}
	if o.BaseURL != "" {
		base = o.BaseURL
	}
	cli := rede.Politica{PermitirLocal: o.PermitirLocal}.ClienteTLS(20*time.Second, cfg)
	return &nucleo{cred: c, base: strings.TrimRight(base, "/"), override: strings.TrimRight(o.BaseURL, "/"), http: cli, agora: time.Now}, nil
}

// alvo devolve o endereço a chamar: o do servidor de teste quando há um, senão o oficial do banco.
func (n *nucleo) alvo(oficial string) string {
	if n.override != "" {
		return n.override
	}
	if d := n.destinos[strings.TrimRight(oficial, "/")]; d != "" {
		return strings.TrimRight(d, "/")
	}
	return strings.TrimRight(oficial, "/")
}

// autenticar devolve o token em cache; renova um minuto antes de vencer.
func (n *nucleo) autenticar(ctx context.Context, forcar bool) (string, error) {
	if n.tokenFixo != "" {
		return n.tokenFixo, nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if !forcar && n.token != "" && n.agora().Add(time.Minute).Before(n.expira) {
		return n.token, nil
	}
	req, err := n.pedirToken(ctx)
	if err != nil {
		return "", err
	}
	corpo, status, espera, err := n.enviar(req)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		if n.traduzirToken != nil {
			if e := n.traduzirToken(status, corpo); e != nil {
				return "", e
			}
		}
		return "", erroDe(status, corpo, espera)
	}
	var r struct {
		AccessToken string      `json:"access_token"`
		ExpiresIn   json.Number `json:"expires_in"`
	}
	if err := json.Unmarshal(corpo, &r); err != nil || r.AccessToken == "" {
		return "", &ErroBanco{Status: status, Mensagem: "resposta de autenticação inválida"}
	}
	seg, _ := strconv.Atoi(r.ExpiresIn.String())
	if seg <= 0 {
		seg = 3600
	}
	n.token, n.expira = r.AccessToken, n.agora().Add(time.Duration(seg)*time.Second)
	return n.token, nil
}

func (n *nucleo) enviar(req *http.Request) ([]byte, int, time.Duration, error) {
	resp, err := n.http.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return nil, 0, 0, req.Context().Err()
		}
		if certificadoRecusado(err) {
			return nil, 0, 0, fmt.Errorf("%w: o banco recusou o certificado da integração (vencido, revogado ou de outra aplicação): baixe um novo no portal do banco e envie na conta bancária", ErrNaoAutorizado)
		}
		return nil, 0, 0, fmt.Errorf("%w: falha de conexão com o banco", ErrIndisponivel)
	}
	defer resp.Body.Close()
	txt, err := rede.LerLimitado(resp.Body, limiteResposta, 1<<20)
	if err != nil {
		return nil, resp.StatusCode, 0, err
	}
	var espera time.Duration
	if s, e := strconv.Atoi(resp.Header.Get("Retry-After")); e == nil && s > 0 {
		espera = time.Duration(s) * time.Second
	}
	return []byte(txt), resp.StatusCode, espera, nil
}

// chamar faz uma chamada autenticada no endereço principal do banco.
func (n *nucleo) chamar(ctx context.Context, metodo, caminho string, query url.Values, corpo any) ([]byte, int, error) {
	return n.chamarEm(ctx, n.base, metodo, caminho, query, corpo)
}

// chamarEm faz uma chamada autenticada num endereço específico (bancos com mais de um servidor, como o Itaú); um 401 com token em
// cache renova o token e tenta uma vez mais.
func (n *nucleo) chamarEm(ctx context.Context, base, metodo, caminho string, query url.Values, corpo any) ([]byte, int, error) {
	return n.chamarComCabecalhos(ctx, base, metodo, caminho, query, corpo, nil)
}

// chamarComCabecalhos é o chamarEm com cabeçalhos a mais só nesta chamada (Sicredi: codigoBeneficiario na baixa).
func (n *nucleo) chamarComCabecalhos(ctx context.Context, base, metodo, caminho string, query url.Values, corpo any, extra map[string]string) ([]byte, int, error) {
	var bs []byte
	if corpo != nil {
		var err error
		if bs, err = json.Marshal(corpo); err != nil {
			return nil, 0, err
		}
	}
	for tentativa := 0; ; tentativa++ {
		tok, err := n.autenticar(ctx, tentativa > 0)
		if err != nil {
			return nil, 0, err
		}
		u := n.alvo(base) + caminho
		if len(query) > 0 {
			u += "?" + query.Encode()
		}
		req, err := http.NewRequestWithContext(ctx, metodo, u, bytes.NewReader(bs))
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Accept", "application/json")
		if bs != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if n.cabecalhos != nil {
			n.cabecalhos(req)
		}
		for k, v := range extra {
			req.Header.Set(k, v)
		}
		resp, status, espera, err := n.enviar(req)
		if err != nil {
			return nil, 0, err
		}
		if status == http.StatusUnauthorized && tentativa == 0 {
			continue
		}
		if status >= 400 {
			return resp, status, erroDe(status, resp, espera)
		}
		return resp, status, nil
	}
}

// Testar autentica (token novo) e não altera nada.
func (n *nucleo) Testar(ctx context.Context) error {
	_, err := n.autenticar(ctx, true)
	return err
}

// certificadoRecusado reconhece o alerta TLS com que o banco rejeita o certificado de cliente (mTLS) no aperto de mão: certificado vencido,
// revogado, de outra autoridade ou ausente. Sem isso a falha pareceria uma queda do banco. Pelo tipo do erro (ROB-55), com a detecção
// que os webhooks também usam (rede.AlertaTLSRecebido).
func certificadoRecusado(err error) bool { return rede.CertificadoRecusadoPeloServidor(err) }

// traduzirEscopoRecusado devolve o tradutor do erro do token para os bancos que recusam a aplicação sem o escopo pedido (invalid_scope):
// a mensagem diz o que habilitar no portal do desenvolvedor. nome é o do banco na frase («BB», «Sicoob»); escopos, o que foi pedido.
func traduzirEscopoRecusado(nome string, escopos func() string) func(int, []byte) error {
	return func(status int, corpo []byte) error {
		var e struct {
			Erro      string `json:"error"`
			Descricao string `json:"error_description"`
		}
		_ = json.Unmarshal(corpo, &e) //json:ok corpo de erro do banco: se vier torto, vale o erro HTTP padrão
		if status >= 400 && status < 500 && (e.Erro == "invalid_scope" || strings.Contains(strings.ToLower(e.Descricao), "scope")) {
			return &ErroBanco{Status: 422, Mensagem: "a credencial do " + nome + " não tem o escopo habilitado (" + escopos() + "): habilite as APIs no portal do desenvolvedor ou desative o recurso que não utiliza"}
		}
		return nil
	}
}

// valorPlausivel (Bradesco e Sicredi) confere o valor pago contra o nominal do mesmo título: onde a escala dos valores da consulta (reais ou centavos)
// não está confirmada (confirmar no sandbox), um pago 10 vezes maior ou menor que o nominal não baixa sozinho e fica para conferência de uma
// pessoa. Sem nominal legível, nada a comparar.
func valorPlausivel(pago, nominal decimal.Decimal) bool {
	if !nominal.IsPositive() {
		return true
	}
	r := pago.Div(nominal)
	return r.GreaterThanOrEqual(decimal.RequireFromString("0.1")) && r.LessThanOrEqual(decimal.NewFromInt(10))
}

// tituloInexistente (BB e Bradesco, CON-02c) diz se a consulta falhou porque o título não existe: 404, ou 400 com mensagem de «não encontrado» (confirmar no
// sandbox qual dos dois o banco devolve e com que texto). A lista de textos fica só aqui.
func tituloInexistente(err error) bool {
	if errors.Is(err, ErrNaoEncontrado) {
		return true
	}
	var eb *ErroBanco
	if !errors.As(err, &eb) || eb.Status != http.StatusBadRequest {
		return false
	}
	m := strings.ToLower(eb.Mensagem)
	for _, t := range []string{"não encontrad", "nao encontrad", "inexistente", "não existe", "nao existe"} {
		if strings.Contains(m, t) {
			return true
		}
	}
	return false
}
