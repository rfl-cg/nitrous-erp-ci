// Package jadlog é o conector da Jadlog (CON-03b): cotação de frete pelo «Simulador de Frete» da API do embarcador, com o token e
// o contrato da própria empresa. Só cotação: pedido, etiqueta e rastreio não entram aqui.
//
// Fonte: «Integração API JADLOG — Documento de Integração», versão 2.3 (agosto de 2025),
// https://www.jadlog.com.br/jadlog/arquivos/api_integracao.pdf, seção «Simulador de Frete»: POST /embarcador/api/frete/valor, cabeçalho
// «Authorization: <token>» (o token puro, sem «Bearer»), grupo «frete» com 1 a 3 itens por chamada, peso em kg (sempre o maior entre o
// real e o cubado), erro por item em frete[].erro e erro da chamada em «error». O que o documento deixa em aberto está marcado
// «(confirmar)». Nada aqui chama a rede nos testes: o servidor falso (falso.go) responde no lugar.
package jadlog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"nitrous/api/internal/frete"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/httpjson"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

const (
	// Provedor é o id do cartão no catálogo da Central.
	Provedor = "jadlog"

	urlProducao = "https://www.jadlog.com.br"
	rotaFrete   = "/embarcador/api/frete/valor"
	maxResp     = 1 << 20
)

// Config do conector. Cada empresa usa o próprio token e contrato (cifrados na Central); do ambiente do servidor só vem o endereço do
// servidor falso, que só existe fora de produção.
type Config struct {
	APIURL    string
	UserAgent string
	Producao  bool
	HTTP      *http.Client
}

// A documentação não descreve ambiente de testes: os dois ambientes da Central usam o mesmo endereço (confirmar com a Jadlog).
func (c Config) base() string {
	if !c.Producao && c.APIURL != "" {
		return strings.TrimRight(c.APIURL, "/")
	}
	return urlProducao
}

// Conector implementa integracoes.Conector (conexão por chaves) e integracoes.ConectorConfig (modalidades cotadas).
type Conector struct {
	cfg Config
	cli *httpjson.Cliente
}

var (
	_ integracoes.Conector       = (*Conector)(nil)
	_ integracoes.ConectorConfig = (*Conector)(nil)
)

func Novo(cfg Config) *Conector {
	cli := httpjson.Novo(httpjson.Opcoes{HTTP: cfg.HTTP, Nome: "Jadlog", UserAgent: cfg.UserAgent, Max: maxResp,
		ErroFn: func(status int, corpo []byte) error { return &ErroAPI{Status: status, Msg: mensagemDo(status, corpo)} }})
	return &Conector{cfg: cfg, cli: cli}
}

func (c *Conector) ID() string { return Provedor }

func (c *Conector) Campos() []integracoes.Campo {
	return []integracoes.Campo{
		{Nome: "token", Rotulo: "Token da API", Secreto: true, Obrigatorio: true, Ajuda: "Fornecido pela Jadlog: solicite à franquia que atende a sua empresa os dados de acesso da integração."},
		{Nome: "cnpj", Rotulo: "CNPJ do contratante", Obrigatorio: true, Ajuda: "Só os 14 números. Vincula a tabela de preços do seu contrato."},
		{Nome: "conta", Rotulo: "Conta corrente Jadlog", Ajuda: "6 números. Só se a empresa for correntista da Jadlog."},
		{Nome: "contrato", Rotulo: "Número do contrato", Ajuda: "3 números. Só se a Jadlog tiver informado um."},
	}
}

func (c *Conector) Iniciar(context.Context, integracoes.IniciarEntrada) (string, error) {
	return "", integracoes.ErrSemOAuth
}

// ErroAPI é uma recusa da Jadlog (HTTP ou o grupo «error» da resposta).
// Tipo comum em frete.ErroAPI (o Cotador o classifica sem conhecer o provedor).
type ErroAPI = frete.ErroAPI

func mensagemDo(status int, corpo []byte) string {
	switch {
	case status == 401 || status == 403:
		return "a Jadlog recusou o acesso: confira o token da API e o CNPJ"
	case status == 429:
		return "a Jadlog limitou as consultas: tente novamente em instantes"
	case status >= 500:
		return "a Jadlog está indisponível agora"
	}
	if m := erroDoCorpo(corpo); m != "" {
		return "a Jadlog recusou: " + m
	}
	return "a Jadlog recusou o pedido"
}

type grupoErro struct {
	ID        int    `json:"id"`
	Descricao string `json:"descricao"`
}

func erroDoCorpo(corpo []byte) string {
	var e struct {
		Error *grupoErro `json:"error"`
	}
	if json.Unmarshal(corpo, &e) == nil && e.Error != nil {
		return limpa(e.Error.Descricao)
	}
	return ""
}

func limpa(s string) string {
	s = strings.TrimSpace(s)
	s = texto.LimitarBytes(s, 200)
	return s
}

func faltaCampo(cred integracoes.Credenciais) error {
	if cred["token"] == "" || len(br.Digits(cred["cnpj"])) != 14 {
		return errors.New("informe o token da API e o CNPJ (14 números)")
	}
	return nil
}

// Testar confere as chaves com uma cotação mínima (a API não tem rota só de teste): token ou contrato recusados voltam como erro; um
// trecho que a Jadlog não atende não é problema de credencial.
func (c *Conector) Testar(ctx context.Context, cred integracoes.Credenciais, _ string) (integracoes.Teste, error) {
	if err := faltaCampo(cred); err != nil {
		return integracoes.Teste{}, err
	}
	it := itemFrete{CEPOri: "01310100", CEPDes: "01310100", Peso: 1, Modalidade: 3}
	if _, err := c.chamar(ctx, cred, []itemFrete{it}); err != nil {
		return integracoes.Teste{}, err
	}
	cnpj := br.Digits(cred["cnpj"])
	// o detalhe da integração mostra o apelido: CNPJ e contrato saem só com o final
	apelido := "Jadlog CNPJ " + texto.Final(cnpj, 4)
	if k := strings.TrimSpace(cred["contrato"]); k != "" {
		apelido += " contrato " + texto.Final(k, 4)
	}
	return integracoes.Teste{ExtContaID: cnpj, Apelido: apelido, Escopos: []string{"cotacao"}}, nil
}

// itemFrete é um item do grupo «frete» (pedido e resposta).
type itemFrete struct {
	CEPOri     string     `json:"cepori"`
	CEPDes     string     `json:"cepdes"`
	Frap       *string    `json:"frap"`
	Peso       float64    `json:"peso"`
	CNPJ       string     `json:"cnpj"`
	Conta      *string    `json:"conta"`
	Contrato   *string    `json:"contrato"`
	Modalidade int        `json:"modalidade"`
	TpEntrega  string     `json:"tpentrega"`
	TpSeguro   string     `json:"tpseguro"`
	VlDeclar   float64    `json:"vldeclarado"`
	VlColeta   float64    `json:"vlcoleta"`
	VlTotal    *float64   `json:"vltotal,omitempty"`
	Prazo      int        `json:"prazo,omitempty"`
	Erro       *grupoErro `json:"erro,omitempty"`
}

// chamar envia até 3 itens (limite do documento) e devolve os itens da resposta. O token vai puro no cabeçalho Authorization. Os
// dados do contrato (CNPJ, conta, contrato) são preenchidos aqui, a partir das credenciais.
func (c *Conector) chamar(ctx context.Context, cred integracoes.Credenciais, itens []itemFrete) ([]itemFrete, error) {
	if err := faltaCampo(cred); err != nil {
		return nil, err
	}
	cnpj := br.Digits(cred["cnpj"])
	for i := range itens {
		itens[i].CNPJ = cnpj
		itens[i].TpEntrega, itens[i].TpSeguro = "D", "N"
		if v := strings.TrimSpace(cred["conta"]); v != "" {
			itens[i].Conta = &v
		}
		if v := strings.TrimSpace(cred["contrato"]); v != "" {
			itens[i].Contrato = &v
		}
	}
	var out struct {
		Frete []itemFrete `json:"frete"`
		Error *grupoErro  `json:"error"`
	}
	if err := c.cli.JSON(ctx, http.MethodPost, c.cfg.base()+rotaFrete, "", nil, map[string]any{"frete": itens}, &out, "Authorization", cred["token"]); err != nil {
		return nil, err
	}
	if out.Error != nil {
		return nil, &ErroAPI{Status: 400, Msg: "a Jadlog recusou: " + limpa(out.Error.Descricao)}
	}
	return out.Frete, nil
}

// hash identifica a conta no cache sem guardar o segredo.
func (c *Conector) hash(cred integracoes.Credenciais) string {
	return token.HashHex(strings.Join([]string{cred["token"], cred["cnpj"], cred["conta"], cred["contrato"], c.cfg.base()}, "\x00"))
}
