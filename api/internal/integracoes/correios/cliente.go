// Package correios é o conector dos Correios (CON-03a): cotação de preço e prazo pela API oficial (Correios Web Service, CWS),
// autenticada com o contrato e o cartão de postagem da empresa. Só cotação: etiqueta e pré-postagem não entram aqui. As rotas, os campos
// e os limites vêm dos manuais oficiais (www.correios.com.br/atendimento/developers: API Token, API Preço e API Prazo; fontes em
// docs/modulos/integracoes.md); o que os manuais deixam ambíguo está marcado «(confirmar)». Nada aqui chama a rede nos testes: o
// servidor falso (falso.go) responde no lugar.
package correios

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/frete"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/httpjson"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

const (
	// Provedor é o id do cartão no catálogo da Central.
	Provedor = "correios"

	urlProducao    = "https://api.correios.com.br"
	urlHomologacao = "https://apihom.correios.com.br" // ambiente «sandbox» da Central (confirmar: o manual de prazo cita a mesma URL da produção)
	maxResp        = 4 << 20
	margemToken    = 2 * time.Minute
)

// Config do conector. Os Correios não têm aplicativo do Nitrous: cada empresa usa o próprio contrato, então nada vem do ambiente
// do servidor além do endereço do servidor falso (só fora de produção).
type Config struct {
	APIURL    string // só fora de produção: servidor falso, vale para os dois ambientes
	UserAgent string
	Producao  bool
	HTTP      *http.Client
}

func (c Config) base(ambiente string) string {
	if !c.Producao && c.APIURL != "" {
		return strings.TrimRight(c.APIURL, "/")
	}
	if ambiente == "sandbox" {
		return urlHomologacao
	}
	return urlProducao
}

// Conector implementa integracoes.Conector (conexão por chaves) e integracoes.ConectorConfig (serviços cotados). A cotação para o
// frete.Service passa pelo adaptador Cotador.
type Conector struct {
	cfg Config
	cli *httpjson.Cliente

	mu     sync.Mutex
	tokens map[string]tokenGuardado // chave = hash das credenciais (o segredo nunca é chave nem aparece em log)
}

type tokenGuardado struct {
	token string
	ate   time.Time
}

var (
	_ integracoes.Conector       = (*Conector)(nil)
	_ integracoes.ConectorConfig = (*Conector)(nil)
)

func Novo(cfg Config) *Conector {
	cli := httpjson.Novo(httpjson.Opcoes{HTTP: cfg.HTTP, Nome: "Correios", UserAgent: cfg.UserAgent, Max: maxResp,
		ErroFn: func(status int, corpo []byte) error { return &ErroAPI{Status: status, Msg: mensagemDo(status, corpo)} }})
	return &Conector{cfg: cfg, tokens: map[string]tokenGuardado{}, cli: cli}
}

func (c *Conector) ID() string { return Provedor }

func (c *Conector) Campos() []integracoes.Campo {
	return []integracoes.Campo{
		{Nome: "usuario", Rotulo: "ID Correios (usuário)", Obrigatorio: true, Ajuda: "O usuário do Meu Correios (CNPJ) que gerou o código de acesso."},
		{Nome: "codigo_acesso", Rotulo: "Código de acesso à API", Secreto: true, Obrigatorio: true, Ajuda: "Gerado no portal CWS (cws.correios.com.br) › Gestão de acesso a APIs. Válido por até 180 dias e não é renovado: gere outro antes do vencimento."},
		{Nome: "cartao_postagem", Rotulo: "Cartão de postagem", Obrigatorio: true, Ajuda: "Informe com os zeros à esquerda, como está no contrato."},
		{Nome: "contrato", Rotulo: "Número do contrato", Ajuda: "Os preços do seu contrato valem quando ele é informado."},
		{Nome: "dr", Rotulo: "Diretoria regional (DR)", Ajuda: "Só o número, se o contrato pedir (obrigatório quando há contrato)."},
	}
}

func (c *Conector) Iniciar(context.Context, integracoes.IniciarEntrada) (string, error) {
	return "", integracoes.ErrSemOAuth
}

// ErroAPI é uma recusa dos Correios.
// Tipo comum em frete.ErroAPI (o Cotador o classifica sem conhecer o provedor).
type ErroAPI = frete.ErroAPI

func mensagemDo(status int, corpo []byte) string {
	switch {
	case status == 401:
		return "os Correios recusaram o acesso: confira o ID, o código de acesso e o cartão de postagem"
	case status == 403:
		return "os Correios negaram o acesso: confira se o contrato e o cartão têm os serviços API Preços (38202) e API Prazos (38210)"
	case status == 429:
		return "os Correios limitaram as consultas: tente novamente em instantes"
	case status >= 500:
		return "os Correios estão indisponíveis agora"
	}
	var e struct {
		Msg   string `json:"msgs"`
		Erro  string `json:"txErro"`
		Campo string `json:"mensagem"`
	}
	if json.Unmarshal(corpo, &e) == nil {
		for _, m := range []string{e.Erro, e.Campo, e.Msg} {
			if m = strings.TrimSpace(m); m != "" && len(m) < 200 {
				return "os Correios recusaram: " + m
			}
		}
	}
	return "os Correios recusaram o pedido"
}

func (c *Conector) hash(cred integracoes.Credenciais, ambiente string) string {
	return token.HashHex(strings.Join([]string{cred["usuario"], cred["codigo_acesso"], cred["cartao_postagem"], cred["contrato"], cred["dr"], ambiente, c.cfg.base(ambiente)}, "\x00"))
}

type tokenResp struct {
	Token    string `json:"token"`
	ExpiraEm string `json:"expiraEm"`
	Cartao   struct {
		Numero string `json:"numero"`
	} `json:"cartaoPostagem"`
	CNPJ string `json:"cnpj"`
}

func faltaCampo(cred integracoes.Credenciais) error {
	if strings.TrimSpace(cred["usuario"]) == "" || cred["codigo_acesso"] == "" || strings.TrimSpace(cred["cartao_postagem"]) == "" {
		return errors.New("informe o ID Correios, o código de acesso e o cartão de postagem")
	}
	return nil
}

// obterToken pega (ou reaproveita) o token de curta duração. POST /token/v1/autentica/cartaopostagem com Basic usuario:codigo.
func (c *Conector) obterToken(ctx context.Context, cred integracoes.Credenciais, ambiente string, renovar bool) (string, tokenResp, error) {
	if err := faltaCampo(cred); err != nil {
		return "", tokenResp{}, err
	}
	k := c.hash(cred, ambiente)
	if !renovar {
		c.mu.Lock()
		g, ok := c.tokens[k]
		c.mu.Unlock()
		if ok && time.Until(g.ate) > margemToken {
			return g.token, tokenResp{}, nil
		}
	}
	corpo := map[string]any{"numero": strings.TrimSpace(cred["cartao_postagem"])}
	if v := strings.TrimSpace(cred["contrato"]); v != "" {
		corpo["contrato"] = v
	}
	if v := strings.TrimSpace(cred["dr"]); v != "" {
		corpo["dr"] = numeroOuTexto(v)
	}
	basic := base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(cred["usuario"]) + ":" + cred["codigo_acesso"]))
	var t tokenResp
	if err := c.cli.JSON(ctx, http.MethodPost, c.cfg.base(ambiente)+"/token/v1/autentica/cartaopostagem", "", nil, corpo, &t, "Authorization", "Basic "+basic); err != nil {
		return "", tokenResp{}, err
	}
	if t.Token == "" {
		return "", tokenResp{}, errors.New("os Correios não devolveram o acesso")
	}
	ate := time.Now().Add(30 * time.Minute)
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04:05.000"} {
		if x, err := time.ParseInLocation(layout, t.ExpiraEm, time.Local); err == nil {
			ate = x
			break
		}
	}
	c.mu.Lock()
	if len(c.tokens) > 200 {
		c.tokens = map[string]tokenGuardado{}
	}
	c.tokens[k] = tokenGuardado{token: t.Token, ate: ate}
	c.mu.Unlock()
	return t.Token, t, nil
}

// numeroOuTexto: o DR vai como número no corpo do token.
func numeroOuTexto(v string) any {
	var n json.Number = json.Number(v)
	if _, err := n.Int64(); err == nil {
		return n
	}
	return v
}

func (c *Conector) esquecerToken(cred integracoes.Credenciais, ambiente string) {
	c.mu.Lock()
	delete(c.tokens, c.hash(cred, ambiente))
	c.mu.Unlock()
}

// Testar confere as chaves pedindo o token. A conta é o cartão de postagem.
func (c *Conector) Testar(ctx context.Context, cred integracoes.Credenciais, ambiente string) (integracoes.Teste, error) {
	_, _, err := c.obterToken(ctx, cred, ambiente, true)
	if err != nil {
		return integracoes.Teste{}, err
	}
	cartao := strings.TrimSpace(cred["cartao_postagem"])
	apelido := "Correios"
	if k := strings.TrimSpace(cred["contrato"]); k != "" {
		apelido += " contrato " + texto.Final(k, 4) // o detalhe da integração mostra o apelido: o número inteiro não sai
	}
	return integracoes.Teste{ExtContaID: cartao, Apelido: apelido, Escopos: []string{"cotacao"}}, nil
}

// chamar faz uma chamada autenticada; com 401 pede outro token uma vez (o guardado pode ter sido revogado).
func (c *Conector) chamar(ctx context.Context, cred integracoes.Credenciais, ambiente, caminho string, corpo, saida any) error {
	for tentativa := 0; ; tentativa++ {
		tok, _, err := c.obterToken(ctx, cred, ambiente, tentativa > 0)
		if err != nil {
			return err
		}
		err = c.cli.JSON(ctx, http.MethodPost, c.cfg.base(ambiente)+caminho, tok, nil, corpo, saida)
		var e *ErroAPI
		if tentativa == 0 && errors.As(err, &e) && e.Status == 401 {
			c.esquecerToken(cred, ambiente)
			continue
		}
		return err
	}
}
