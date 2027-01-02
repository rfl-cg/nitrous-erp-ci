package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"nitrous/api/internal/platform/rede"
)

// Ordem é o que a fila entrega. Não há campo de conversa: o destino vem só da configuração local, e qualquer campo a mais enviado
// pela fila é ignorado.
type Ordem struct {
	ID       string          `json:"id"`
	Texto    string          `json:"texto"`
	Codigo   string          `json:"codigo"`
	CriadaEm time.Time       `json:"criada_em"`
	Anexos   json.RawMessage `json:"anexos,omitempty"`
}

// Situações que a ponte publica na fila. «entregue» é a única que não encerra a ordem.
const (
	SituacaoEntregue   = "entregue"
	SituacaoRespondida = "respondida"
	SituacaoRecusada   = "recusada"
	SituacaoExpirada   = "expirada"
	SituacaoIncerta    = "incerta"
)

// Situacao é o que a ponte devolve à fila.
type Situacao struct {
	Estado string `json:"estado"`
	Texto  string `json:"texto,omitempty"`
}

const tetoFila = 1 << 20

// errFilaRecusou: a fila respondeu que não aceita o pedido; repetir igual não muda o resultado.
var errFilaRecusou = errors.New("a fila recusou o pedido")

var errEndereco = errors.New("endereço recusado: use HTTPS, ou HTTP somente em 127.0.0.1, sem usuário nem senha")

// conferirEndereco aceita HTTPS em qualquer destino e HTTP somente em 127.0.0.1.
func conferirEndereco(endereco string) (string, error) {
	u, err := url.Parse(endereco)
	if err != nil || u.User != nil || u.Host == "" || u.Fragment != "" {
		return "", errEndereco
	}
	if u.Scheme != "https" && (u.Scheme != "http" || u.Hostname() != "127.0.0.1") {
		return "", errEndereco
	}
	return strings.TrimRight(endereco, "/"), nil
}

// Fila é o cliente da fila de ordens: o computador sempre chama, nunca é chamado.
type Fila struct {
	base string
	http *http.Client
}

func NovaFila(endereco string) (*Fila, error) {
	base, err := conferirEndereco(endereco)
	if err != nil {
		return nil, err
	}
	return &Fila{base: base, http: rede.ClienteHostFixo(20 * time.Second)}, nil
}

// Pendentes devolve as ordens que a fila ainda não encerrou.
func (f *Fila) Pendentes(ctx context.Context) ([]Ordem, error) {
	var out struct {
		Ordens []Ordem `json:"ordens"`
	}
	err := f.pedir(ctx, http.MethodGet, "/ordens", nil, &out)
	return out.Ordens, err
}

// Publicar grava a situação de uma ordem. O id já passou por idValido.
func (f *Fila) Publicar(ctx context.Context, id string, s Situacao) error {
	corpo, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return f.pedir(ctx, http.MethodPost, "/ordens/"+url.PathEscape(id)+"/situacao", corpo, nil)
}

func (f *Fila) pedir(ctx context.Context, metodo, caminho string, corpo []byte, dst any) error {
	req, err := http.NewRequestWithContext(ctx, metodo, f.base+caminho, bytes.NewReader(corpo))
	if err != nil {
		return errEndereco
	}
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := f.http.Do(req)
	if err != nil {
		return errors.New("a fila não respondeu")
	}
	defer res.Body.Close()
	if c := res.StatusCode; c >= 400 && c < 500 && c != http.StatusRequestTimeout && c != http.StatusTooManyRequests {
		return fmt.Errorf("a fila respondeu %d: %w", c, errFilaRecusou)
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("a fila respondeu %d", res.StatusCode)
	}
	if dst == nil {
		return nil
	}
	return rede.LerJSON(res.Body, tetoFila, dst)
}
