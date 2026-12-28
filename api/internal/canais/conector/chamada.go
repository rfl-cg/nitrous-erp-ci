package conector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
	"strconv"
	"strings"
	"time"
)

// Chamada HTTP e tradução de falhas que os conectores de loja própria (Nuvemshop, Shopify, Tray) e os de marketplace (Mercado Livre, Shopee, Magalu, Amazon) compartilham (regra 8). Cada conector
// monta a requisição com os seus cabeçalhos de autenticação e usa estas peças para executar, ler o limite de chamadas e traduzir o status.
// Nada aqui devolve o corpo bruto, a URL nem o token em mensagem de erro.

// frases junta o artigo ao nome do canal nas mensagens: «a Tray», «à Tray», «da Tray»; masculino, «o Mercado Livre», «ao», «do».
type frases struct{ com, a, de string }

func dizer(nome string, masculino bool) frases {
	if masculino {
		return frases{com: "o " + nome, a: "ao " + nome, de: "do " + nome}
	}
	return frases{com: "a " + nome, a: "à " + nome, de: "da " + nome}
}

// NovaRequisicao monta a requisição JSON/forma de um conector. nome é o nome do canal nas mensagens («Tray»); tipo vale só quando há corpo.
func NovaRequisicao(ctx context.Context, nome, userAgent, metodo, destino string, corpo []byte, tipo string) (*http.Request, error) {
	return novaRequisicao(ctx, dizer(nome, false), userAgent, metodo, destino, corpo, tipo)
}

// novaRequisicao: userAgent vazio não põe o cabeçalho (vale o padrão do Go).
func novaRequisicao(ctx context.Context, f frases, userAgent, metodo, destino string, corpo []byte, tipo string) (*http.Request, error) {
	var rd io.Reader
	if corpo != nil {
		rd = bytes.NewReader(corpo)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, destino, rd)
	if err != nil {
		return nil, &ErrIndisponivel{Msg: "Não foi possível preparar a chamada " + f.a + "."}
	}
	req.Header.Set("Accept", "application/json")
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	if corpo != nil {
		req.Header.Set("Content-Type", tipo)
	}
	return req, nil
}

// Executar envia a requisição e lê a resposta até limiteCorpo bytes (resposta de sucesso maior é recusada, nunca cortada; recusa com
// corpo maior volta sem corpo, para o status ser traduzido como sempre). O erro do cliente HTTP traz a URL (com o token, em alguns canais):
// nunca vai adiante, só a mensagem genérica.
func Executar(ctx context.Context, cliente *http.Client, nome string, req *http.Request, limiteCorpo int64) (status int, corpo []byte, cab http.Header, err error) {
	return executar(ctx, cliente, dizer(nome, false), req, limiteCorpo, "")
}

// executar: msgGrande vazia usa a mensagem padrão de resposta grande demais.
func executar(ctx context.Context, cliente *http.Client, f frases, req *http.Request, limiteCorpo int64, msgGrande string) (status int, corpo []byte, cab http.Header, err error) {
	resp, err := cliente.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, nil, ctx.Err()
		}
		return 0, nil, nil, &ErrIndisponivel{Msg: "Não foi possível comunicar com " + f.com + " agora."}
	}
	defer resp.Body.Close()
	b, err := rede.LerResposta(resp, limiteCorpo)
	if errors.Is(err, rede.ErrCorpoGrande) {
		if msgGrande == "" {
			msgGrande = "A resposta " + f.de + " veio grande demais."
		}
		return 0, nil, nil, &ErrIndisponivel{Msg: msgGrande}
	}
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, nil, ctx.Err()
		}
		return 0, nil, nil, &ErrIndisponivel{Msg: "A resposta " + f.de + " foi interrompida."}
	}
	return resp.StatusCode, b, resp.Header, nil
}

// Pedido descreve uma chamada ao canal (Mercado Livre, Shopee, Magalu, Amazon). Cab leva a autenticação e o que mais o canal exigir.
// Os demais campos, zerados, mantêm o padrão.
type Pedido struct {
	Metodo, URL, Tipo string
	Cab               map[string]string
	Corpo             []byte
	Limite            int64  // teto do corpo lido (0 = 4 MiB)
	MsgGrande         string // mensagem quando a resposta passa do teto
	Masculino         bool   // nome do canal no masculino («o Mercado Livre»)
	SemUserAgent      bool   // não se identifica como Nitrous-ERP: vai o padrão do Go
}

// Resposta é o que o conector lê de uma chamada: status, corpo (limitado) e cabeçalhos.
type Resposta struct {
	Status int
	Corpo  []byte
	Cab    http.Header
}

const limiteCorpoResposta = 4 << 20

// Fazer monta a requisição (NovaRequisicao), acrescenta os cabeçalhos e executa (Executar): é o atalho dos conectores que devolvem a
// resposta inteira ao tradutor de erros deles.
func Fazer(ctx context.Context, cli *http.Client, nome string, p Pedido) (Resposta, error) {
	f := dizer(nome, p.Masculino)
	ua := "Nitrous-ERP"
	if p.SemUserAgent {
		ua = ""
	}
	req, err := novaRequisicao(ctx, f, ua, p.Metodo, p.URL, p.Corpo, p.Tipo)
	if err != nil {
		return Resposta{}, err
	}
	for k, v := range p.Cab {
		req.Header.Set(k, v)
	}
	limite := p.Limite
	if limite == 0 {
		limite = limiteCorpoResposta
	}
	status, corpo, cab, err := executar(ctx, cli, f, req, limite, p.MsgGrande)
	return Resposta{Status: status, Corpo: corpo, Cab: cab}, err
}

// Indisponivel é a falha de servidor (5xx) do canal.
func Indisponivel(nome string) error {
	return &ErrIndisponivel{Msg: "A " + nome + " está indisponível no momento."}
}

// esperaMaxima limita qualquer espera pedida pelo canal: um Retry-After absurdo (ou Inf/NaN) não pode travar a fila por horas.
const esperaMaxima = time.Hour

// ErroLimite devolve a espera pedida pelo canal: o cabeçalho resetMs (milissegundos, opcional; vazio ignora), depois Retry-After
// (segundos) e, sem eles, padrao. Valor inválido (NaN, infinito, zero, negativo) é ignorado e a espera nunca passa de uma hora.
func ErroLimite(cab http.Header, padrao time.Duration, resetMs string) error {
	espera := padrao
	if ms, err := strconv.Atoi(strings.TrimSpace(cab.Get(resetMs))); resetMs != "" && err == nil && ms > 0 {
		espera = time.Duration(min(int64(ms), int64(esperaMaxima/time.Millisecond))) * time.Millisecond
	} else if s, err := strconv.ParseFloat(strings.TrimSpace(cab.Get("Retry-After")), 64); err == nil && !math.IsNaN(s) && !math.IsInf(s, 0) && s > 0 {
		espera = time.Duration(min(s, esperaMaxima.Seconds()) * float64(time.Second))
	}
	return &ErrLimite{Espera: min(espera, esperaMaxima)}
}

// TraduzirStatus converte o status HTTP numa das falhas do contrato. aoLimitar devolve o erro de 429; campos são as chaves JSON do corpo
// de onde sai a mensagem do canal nas recusas 4xx (cortada em 200 caracteres).
func TraduzirStatus(nome string, status int, corpo []byte, aoLimitar func() error, campos ...string) error {
	switch {
	case status == http.StatusTooManyRequests:
		return aoLimitar()
	case status >= 500:
		return Indisponivel(nome)
	case status == http.StatusUnauthorized:
		return &ErrAutenticacao{Codigo: "token_invalido", Msg: "A " + nome + " recusou o acesso da loja. Reconecte a conta."}
	case status == http.StatusForbidden:
		return &ErrRegra{Codigo: "proibido", Msg: "A " + nome + " não permitiu esta operação para a loja (confira as permissões do aplicativo)."}
	case status == http.StatusNotFound:
		return &ErrRegra{Codigo: "nao_encontrado", Msg: "A " + nome + " não encontrou o recurso."}
	case status >= 400:
		var e map[string]json.RawMessage
		_ = json.Unmarshal(corpo, &e)
		msg := ""
		for _, k := range campos {
			if s := mensagemDoCampo(e[k]); s != "" {
				msg = s
				break
			}
		}
		if msg == "" {
			msg = "pedido recusado"
		}
		msg = texto.LimitarBytes(msg, 200)
		return &ErrRegra{Codigo: "recusado", Msg: "A " + nome + " recusou: " + msg}
	}
	return nil
}

// mensagemDoCampo tira o texto de um campo de erro do corpo: texto puro, ou lista de textos/objetos com «message» (o formato de
// «errors» da Shopify); a primeira mensagem não vazia vale. Outra forma (objeto, número) dá vazio.
func mensagemDoCampo(bruto json.RawMessage) string {
	var s string
	if json.Unmarshal(bruto, &s) == nil {
		return strings.TrimSpace(s)
	}
	var itens []json.RawMessage
	if json.Unmarshal(bruto, &itens) != nil {
		return ""
	}
	for _, it := range itens {
		var obj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(it, &obj) == nil && strings.TrimSpace(obj.Message) != "" {
			return strings.TrimSpace(obj.Message)
		}
		if json.Unmarshal(it, &s) == nil && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// PaginaDoCursor lê o cursor (número da página, a partir de 1) dos conectores que paginam por número.
func PaginaDoCursor(cursor string) (int, error) {
	if cursor == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(cursor)
	if err != nil || n < 1 || n > 100000 {
		return 0, &ErrRegra{Codigo: "cursor", Msg: "Cursor inválido."}
	}
	return n, nil
}
