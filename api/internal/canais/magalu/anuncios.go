package magalu

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
)

// No Magalu o código do SKU é a chave de tudo (leitura, estoque e preço usam /{sku}). Um produto com variações aparece como um
// SKU «pai» com a lista de SKUs filhos (confirmar o formato real). ExtID do anúncio = código do SKU; o SKU do Nitrous vem do
// código de referência do vendedor, ou do próprio código do SKU quando não há outro.
type skuMagalu struct {
	SKU        string          `json:"sku"`
	Referencia string          `json:"reference_code"`
	Titulo     string          `json:"title"`
	Status     string          `json:"status"`
	Link       string          `json:"url"`
	Preco      decimal.Decimal `json:"price"`
	Estoque    int             `json:"stock"`
	Variacoes  []struct {
		SKU        string `json:"sku"`
		Referencia string `json:"reference_code"`
		Estoque    int    `json:"stock"`
	} `json:"variations"`
}

var estadosAnuncio = map[string]string{
	"active": "ativo", "enabled": "ativo", "inactive": "inativo", "disabled": "pausado", "paused": "pausado",
	"blocked": "inativo", "under_review": "em_revisao", "pending": "em_revisao", "closed": "encerrado",
}

func estadoAnuncio(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if v, ok := estadosAnuncio[s]; ok {
		return v
	}
	return s
}

func refOuSKU(ref, sku string) string {
	if strings.TrimSpace(ref) != "" {
		return strings.TrimSpace(ref)
	}
	return strings.TrimSpace(sku)
}

func (s skuMagalu) paraNeutro() conector.Anuncio {
	out := conector.Anuncio{ExtID: s.SKU, Titulo: s.Titulo, Permalink: s.Link, SKU: refOuSKU(s.Referencia, s.SKU), Estado: estadoAnuncio(s.Status), Preco: s.Preco, Qtd: s.Estoque}
	for _, v := range s.Variacoes {
		out.Variacoes = append(out.Variacoes, conector.Variacao{ExtID: v.SKU, SKU: refOuSKU(v.Referencia, v.SKU), Qtd: v.Estoque})
	}
	return out
}

// ListarAnuncios percorre os SKUs do vendedor por deslocamento (offset): o cursor é o deslocamento da próxima página.
func (c *Conector) ListarAnuncios(ctx context.Context, cr conector.Credencial, cursor string) (conector.Pagina[conector.Anuncio], error) {
	offset := 0
	if cursor != "" {
		var err error
		if offset, err = strconv.Atoi(cursor); err != nil || offset < 0 {
			return conector.Pagina[conector.Anuncio]{}, &conector.ErrRegra{Codigo: "cursor", Msg: "Cursor de anúncios inválido."}
		}
	}
	var busca struct {
		Itens []skuMagalu `json:"items"`
		Meta  struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	q := url.Values{"limit": {strconv.Itoa(porPaginaAnuncios)}, "offset": {strconv.Itoa(offset)}}
	if err := c.get(ctx, cr, "/seller/v1/portfolios/skus?"+q.Encode(), &busca); err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	out := conector.Pagina[conector.Anuncio]{}
	for _, s := range busca.Itens {
		out.Itens = append(out.Itens, s.paraNeutro())
	}
	if prox := offset + len(busca.Itens); len(busca.Itens) > 0 && prox < busca.Meta.Total {
		out.Proximo = strconv.Itoa(prox)
	}
	return out, nil
}

// ObterAnuncios busca cada SKU (GET /portfolios/skus/{sku}); o que sumiu (404) ou não é da loja (403) não vem.
func (c *Conector) ObterAnuncios(ctx context.Context, cr conector.Credencial, ids []string) ([]conector.Anuncio, error) {
	var out []conector.Anuncio
	for _, id := range ids {
		if strings.TrimSpace(id) == "" {
			continue
		}
		var s skuMagalu
		err := c.get(ctx, cr, "/seller/v1/portfolios/skus/"+url.PathEscape(id), &s)
		if err != nil {
			if r, ok := err.(*conector.ErrRegra); ok && (r.Codigo == "nao_encontrado" || r.Codigo == "proibido") {
				continue
			}
			return nil, err
		}
		if s.SKU == "" {
			s.SKU = id
		}
		out = append(out, s.paraNeutro())
	}
	return out, nil
}

// alvoSKU: a variação é um SKU próprio; sem variação, o do anúncio.
func alvoSKU(a conector.Alvo) (string, error) {
	sku := strings.TrimSpace(a.VariacaoExtID)
	if sku == "" {
		sku = strings.TrimSpace(a.AnuncioExtID)
	}
	if sku == "" {
		return "", &conector.ErrRegra{Codigo: "anuncio", Msg: "Anúncio sem identificação no Magalu."}
	}
	return url.PathEscape(sku), nil
}

// AtualizarEstoque muda o saldo do SKU (PATCH /portfolios/stocks/{sku}; o Magalu responde 202 e aplica em seguida).
func (c *Conector) AtualizarEstoque(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, qtd int) error {
	sku, err := alvoSKU(alvo)
	if err != nil {
		return err
	}
	return c.enviar(ctx, cr, "PATCH", "/seller/v1/portfolios/stocks/"+sku, map[string]any{"quantity": max(qtd, 0)})
}

// AtualizarPreco muda o preço do SKU (PATCH /portfolios/prices/{sku}).
func (c *Conector) AtualizarPreco(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, preco decimal.Decimal) error {
	sku, err := alvoSKU(alvo)
	if err != nil {
		return err
	}
	return c.enviar(ctx, cr, "PATCH", "/seller/v1/portfolios/prices/"+sku, map[string]any{"price": conector.JSONNumero(preco.Round(2).StringFixed(2))})
}
