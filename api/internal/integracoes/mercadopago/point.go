package mercadopago

// Maquininha Point (MP-04), API Orders. Fontes lidas em 21/12/2026 (developers.mercadopago.com.br, versão .md das páginas):
// reference/in-person-payments/point/{orders/{create-order,get-order,cancel-order,refund-order},terminals/{get-terminals,
// update-operation-mode}} e docs/mp-point/{payment-processing,configure-terminal,notifications,resources/status-order-transaction}.

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// ModoIntegrado é o modo em que o terminal recebe cobranças pela API.
const ModoIntegrado = "PDV"

// Terminal é uma maquininha da conta.
type Terminal struct {
	ID   string `json:"id"`
	Loja string `json:"store_id"`
	PDV  string `json:"external_pos_id"`
	Modo string `json:"operating_mode"`
}

// ListarTerminais traz as maquininhas da conta (GET /terminals/v1/list, de 50 em 50, até 500).
func (c *Conector) ListarTerminais(ctx context.Context, token string) ([]Terminal, error) {
	var todos []Terminal
	for desde := 0; desde < 500; desde += 50 {
		var r struct {
			Data struct {
				Terminais []Terminal `json:"terminals"`
			} `json:"data"`
		}
		q := url.Values{"limit": {"50"}, "offset": {strconv.Itoa(desde)}}
		if err := c.chamar(ctx, token, http.MethodGet, "/terminals/v1/list", q, nil, &r); err != nil {
			return nil, err
		}
		todos = append(todos, r.Data.Terminais...)
		if len(r.Data.Terminais) < 50 {
			break
		}
	}
	return todos, nil
}

// AtivarModoIntegrado põe o terminal em PDV (PATCH /terminals/v1/setup). Muda o aparelho: só por pedido de uma pessoa.
func (c *Conector) AtivarModoIntegrado(ctx context.Context, token, terminal string) error {
	corpo := map[string]any{"terminals": []map[string]any{{"id": terminal, "operating_mode": ModoIntegrado}}}
	return c.chamar(ctx, token, http.MethodPatch, "/terminals/v1/setup", nil, corpo, nil)
}

// NovaOrdem é a cobrança que vai para a maquininha.
type NovaOrdem struct {
	Referencia string // external_reference: o id da cobrança no Nitrous (até 64, sem dado pessoal)
	Terminal   string
	Valor      decimal.Decimal
	Descricao  string
	Chave      string // X-Idempotency-Key: reenviar não cria outra ordem
}

// Ordem é o que o Mercado Pago diz de uma ordem Point. Sem dado de cartão.
type Ordem struct {
	ID, Tipo, Status, Detalhe, Referencia, Terminal string
	PagID, PagStatus, PagDetalhe                    string
	PagamentoID                                     string // id do pagamento em /v1/payments (reference_id) (confirmar)
	Valor, Pago                                     decimal.Decimal
	Meio                                            string // credit_card, debit_card, voucher_card, bank_transfer, qr…
	Parcelas                                        int
}

type ordemJSON struct {
	ID         string `json:"id"`
	Tipo       string `json:"type"`
	Status     string `json:"status"`
	Detalhe    string `json:"status_detail"`
	Referencia string `json:"external_reference"`
	Config     struct {
		Point struct {
			Terminal string `json:"terminal_id"`
		} `json:"point"`
	} `json:"config"`
	Transacoes struct {
		Pagamentos []struct {
			ID         string          `json:"id"`
			Valor      decimal.Decimal `json:"amount"`
			Pago       decimal.Decimal `json:"paid_amount"`
			Status     string          `json:"status"`
			Detalhe    string          `json:"status_detail"`
			Referencia string          `json:"reference_id"`
			Ref        struct {
				ID string `json:"id"`
			} `json:"reference"`
			Meio struct {
				Tipo     string `json:"type"`
				Parcelas int    `json:"installments"`
			} `json:"payment_method"`
		} `json:"payments"`
	} `json:"transactions"`
}

func (j ordemJSON) ordem() (Ordem, error) {
	if j.ID == "" || j.Status == "" {
		return Ordem{}, errors.New("o Mercado Pago não devolveu a cobrança")
	}
	o := Ordem{ID: j.ID, Tipo: j.Tipo, Status: j.Status, Detalhe: j.Detalhe, Referencia: j.Referencia, Terminal: j.Config.Point.Terminal}
	if len(j.Transacoes.Pagamentos) > 0 {
		p := j.Transacoes.Pagamentos[0]
		o.PagID, o.PagStatus, o.PagDetalhe, o.Valor, o.Pago = p.ID, p.Status, p.Detalhe, p.Valor, p.Pago
		o.PagamentoID, o.Meio, o.Parcelas = p.Referencia, p.Meio.Tipo, p.Meio.Parcelas
		if o.PagamentoID == "" {
			o.PagamentoID = p.Ref.ID
		}
	}
	return o, nil
}

// CriarOrdem manda a cobrança para a maquininha (POST /v1/orders). A ordem vence em 15 minutos.
func (c *Conector) CriarOrdem(ctx context.Context, token string, n NovaOrdem) (Ordem, error) {
	corpo := map[string]any{
		"type":               "point",
		"external_reference": n.Referencia,
		"expiration_time":    "PT15M",
		"description":        n.Descricao,
		"transactions":       map[string]any{"payments": []map[string]any{{"amount": n.Valor.StringFixed(2)}}},
		"config":             map[string]any{"point": map[string]any{"terminal_id": n.Terminal}},
	}
	var j ordemJSON
	if err := c.chamar(ctx, token, http.MethodPost, "/v1/orders", nil, corpo, &j, "X-Idempotency-Key", n.Chave); err != nil {
		return Ordem{}, err
	}
	return j.ordem()
}

func idSeguro(id string) error {
	if id == "" || len(id) > 64 || strings.ContainsAny(id, "/?#% .") {
		return errors.New("identificador de cobrança inválido")
	}
	return nil
}

// ObterOrdem consulta a ordem (GET /v1/orders/{id}): a única fonte para marcar pago.
func (c *Conector) ObterOrdem(ctx context.Context, token, id string) (Ordem, error) {
	if err := idSeguro(id); err != nil {
		return Ordem{}, err
	}
	var j ordemJSON
	if err := c.chamar(ctx, token, http.MethodGet, "/v1/orders/"+id, nil, nil, &j); err != nil {
		return Ordem{}, err
	}
	return j.ordem()
}

// BuscarOrdens procura ordens pela referência (GET /v1/orders). A referência oficial só documenta esta busca para ordens «online»:
// para a Point é tentativa (confirmar). Achar vale; não achar NÃO prova que a ordem não existe.
func (c *Conector) BuscarOrdens(ctx context.Context, token, referencia string, de, ate time.Time) ([]string, error) {
	var r struct {
		Dados []struct {
			ID         string `json:"id"`
			Tipo       string `json:"type"`
			Referencia string `json:"external_reference"`
		} `json:"data"`
	}
	q := url.Values{"external_reference": {referencia}, "begin_date": {de.UTC().Format(time.RFC3339)}, "end_date": {ate.UTC().Format(time.RFC3339)}}
	if err := c.chamar(ctx, token, http.MethodGet, "/v1/orders", q, nil, &r); err != nil {
		return nil, err
	}
	var ids []string
	for _, o := range r.Dados {
		if o.Referencia == referencia && (o.Tipo == "" || o.Tipo == "point") && o.ID != "" {
			ids = append(ids, o.ID)
		}
	}
	return ids, nil
}

// CancelarOrdem pede o cancelamento. Com a ordem já na maquininha a resposta é assíncrona (202): vale o que a consulta disser.
func (c *Conector) CancelarOrdem(ctx context.Context, token, id, chave string) error {
	if err := idSeguro(id); err != nil {
		return err
	}
	return c.chamar(ctx, token, http.MethodPost, "/v1/orders/"+id+"/cancel", nil, nil, nil,
		"X-Idempotency-Key", chave, "x-allow-cancelable-status", "at_terminal")
}
