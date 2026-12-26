// Package httpjson é o cliente HTTP+JSON comum dos conectores genéricos da Central (Mercado Pago, Melhor Envio, Magalu…): monta a
// chamada (corpo JSON, Bearer, cabeçalhos fixos e extras), limita o tamanho da resposta, converte recusa HTTP em erro do provedor
// (ErroFn) e decodifica o JSON. Cada conector só informa o endereço, o nome para as mensagens e como lê o erro do provedor.
package httpjson

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"nitrous/api/internal/platform/rede"
	"time"
)

// ErroRede é a falha de rede da chamada: a mensagem é a do produto (sem detalhes do transporte), e a causa continua
// acessível por errors.Is/As (o prazo estourado, context.DeadlineExceeded, vira «demorou» no frete).
type ErroRede struct {
	Msg   string
	Causa error
}

func (e ErroRede) Error() string { return e.Msg }
func (e ErroRede) Unwrap() error { return e.Causa }

// Cliente é configurado uma vez por conector.
type Cliente struct {
	HTTP *http.Client // nil = cliente com timeout de 25 s, sem seguir redirecionamento
	Nome string       // nome do provedor nas mensagens («Mercado Pago»)
	// Cabecalhos vão em toda chamada (ex.: User-Agent).
	Cabecalhos map[string]string
	// Max é o maior corpo de resposta lido (padrão 4 MB).
	Max int64
	// ErroFn transforma uma resposta com status >= 300 no erro do provedor (com status e mensagem sem segredo). Nil = erro genérico.
	ErroFn func(status int, corpo []byte) error
}

// UserAgentPadrao é o User-Agent que o Nitrous manda aos provedores quando o conector não escolhe outro.
const UserAgentPadrao = "Nitrous ERP"

// Opcoes é o que um conector informa só dele ao criar o cliente com Novo.
type Opcoes struct {
	HTTP      *http.Client // nil = cliente padrão (25 s, sem seguir redirecionamento)
	Nome      string       // nome do provedor nas mensagens
	UserAgent string       // vazio = UserAgentPadrao
	Max       int64        // maior corpo de resposta lido (0 = 4 MB)
	ErroFn    func(status int, corpo []byte) error
}

// Novo monta o Cliente de um conector: cliente HTTP padrão quando o chamador não passa um, User-Agent padrão quando vazio.
func Novo(o Opcoes) *Cliente {
	ua := o.UserAgent
	if ua == "" {
		ua = UserAgentPadrao
	}
	return &Cliente{HTTP: o.HTTP, Nome: o.Nome, Max: o.Max, ErroFn: o.ErroFn, Cabecalhos: map[string]string{"User-Agent": ua}}
}

// clientePadrao é o cliente de 25 s que não segue redirecionamento: um 3xx do provedor volta como resposta (e vira o erro dele)
// em vez de levar a chamada, com as credenciais, a outro endereço.
func clientePadrao() *http.Client {
	return &http.Client{Timeout: 25 * time.Second, CheckRedirect: rede.SemRedirecionar}
}

func (c *Cliente) http() *http.Client {
	if c.HTTP == nil {
		c.HTTP = clientePadrao()
	}
	return c.HTTP
}

// Bruto faz a chamada e devolve o corpo. url já completo (base + caminho); token vazio = sem Authorization; extras são pares
// nome, valor de cabeçalhos.
func (c *Cliente) Bruto(ctx context.Context, metodo, endereco, token string, query url.Values, corpo any, extras ...string) ([]byte, error) {
	if len(query) > 0 {
		endereco += "?" + query.Encode()
	}
	var rd io.Reader
	if corpo != nil {
		b, err := json.Marshal(corpo)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, endereco, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range c.Cabecalhos {
		req.Header.Set(k, v)
	}
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(extras); i += 2 {
		req.Header.Set(extras[i], extras[i+1])
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, ErroRede{Msg: "não foi possível falar com o " + c.Nome, Causa: err}
	}
	defer resp.Body.Close()
	max := c.Max
	if max <= 0 {
		max = 4 << 20
	}
	b, err := rede.LerResposta(resp, max)
	if errors.Is(err, rede.ErrCorpoGrande) {
		return nil, errors.New("resposta do " + c.Nome + " grande demais")
	}
	if err != nil {
		return nil, errors.New("resposta do " + c.Nome + " interrompida")
	}
	if resp.StatusCode >= 300 {
		if c.ErroFn != nil {
			return nil, c.ErroFn(resp.StatusCode, b)
		}
		return nil, errors.New("o " + c.Nome + " recusou o pedido")
	}
	return b, nil
}

// JSON faz a chamada e decodifica a resposta em saida (pode ser nil).
func (c *Cliente) JSON(ctx context.Context, metodo, endereco, token string, query url.Values, corpo, saida any, extras ...string) error {
	b, err := c.Bruto(ctx, metodo, endereco, token, query, corpo, extras...)
	if err != nil {
		return err
	}
	if saida != nil && len(b) > 0 {
		if err := json.Unmarshal(b, saida); err != nil {
			return errors.New("resposta do " + c.Nome + " ilegível")
		}
	}
	return nil
}
