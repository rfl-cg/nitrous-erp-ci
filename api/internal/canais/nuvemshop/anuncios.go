package nuvemshop

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
)

// Um produto da Nuvemshop sempre tem ao menos uma variação (a «padrão», sem valores). Aqui TODO produto vira um anúncio com variações:
// o vínculo, o estoque e o preço sempre falam de variação, e o pedido (que sempre traz variant_id) cai na mesma variação.

type variacaoNuvem struct {
	ID       idFlex          `json:"id"`
	Produto  idFlex          `json:"product_id"`
	SKU      string          `json:"sku"`
	Preco    decimal.Decimal `json:"price"`
	Promo    decimal.Decimal `json:"promotional_price"`
	Estoque  *int            `json:"stock"` // nulo = estoque ilimitado (stock_management falso)
	Gerencia *bool           `json:"stock_management"`
}

type produtoNuvem struct {
	ID        idFlex          `json:"id"`
	Nome      lingua          `json:"name"`
	Publicado *bool           `json:"published"`
	URL       string          `json:"canonical_url"`
	Variacoes []variacaoNuvem `json:"variants"`
}

func (p produtoNuvem) paraNeutro() conector.Anuncio {
	estado := "ativo"
	if p.Publicado != nil && !*p.Publicado {
		estado = "pausado"
	}
	a := conector.Anuncio{ExtID: string(p.ID), Titulo: p.Nome.texto(), Permalink: p.URL, Estado: estado}
	for i, v := range p.Variacoes {
		q := 0 // estoque ilimitado aparece como zero: o vendedor não controla saldo ali
		if v.Estoque != nil {
			q = *v.Estoque
		}
		a.Variacoes = append(a.Variacoes, conector.Variacao{ExtID: string(v.ID), SKU: strings.TrimSpace(v.SKU), Qtd: q})
		a.Qtd += q
		if i == 0 || v.Preco.LessThan(a.Preco) {
			a.Preco = v.Preco
		}
	}
	if len(p.Variacoes) == 1 {
		a.SKU = strings.TrimSpace(p.Variacoes[0].SKU) // produto simples: o SKU da única variação é o do anúncio
	}
	return a
}

// ListarAnuncios percorre os produtos da loja por página (o cursor é o número da próxima página).
func (c *Conector) ListarAnuncios(ctx context.Context, cr conector.Credencial, cursor string) (conector.Pagina[conector.Anuncio], error) {
	pag, err := conector.PaginaDoCursor(cursor)
	if err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	r, err := c.enviar(ctx, cr, http.MethodGet, caminhoProdutos, url.Values{"page": {strconv.Itoa(pag)}, "per_page": {strconv.Itoa(porPagina)}}, nil)
	if err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	// uma página além do fim vem como 404 em algumas versões da API: é lista vazia
	if r.status == http.StatusNotFound && pag > 1 {
		return conector.Pagina[conector.Anuncio]{}, nil
	}
	if err := traduzir(r); err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	var prods []produtoNuvem
	if err := jsonLer(r.corpo, &prods); err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	out := conector.Pagina[conector.Anuncio]{}
	for _, p := range prods {
		out.Itens = append(out.Itens, p.paraNeutro())
	}
	if temProxima(r.cab) && len(prods) > 0 {
		out.Proximo = strconv.Itoa(pag + 1)
	}
	return out, nil
}

// ObterAnuncios lê os produtos pelo id. O que sumiu (404) não vem.
func (c *Conector) ObterAnuncios(ctx context.Context, cr conector.Credencial, ids []string) ([]conector.Anuncio, error) {
	var out []conector.Anuncio
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if !conector.IDSeguro(id) {
			continue
		}
		r, err := c.enviar(ctx, cr, http.MethodGet, caminhoProdutos+"/"+id, nil, nil)
		if err != nil {
			return nil, err
		}
		if r.status == http.StatusNotFound {
			continue
		}
		if err := traduzir(r); err != nil {
			return nil, err
		}
		var p produtoNuvem
		if err := jsonLer(r.corpo, &p); err != nil {
			return nil, err
		}
		out = append(out, p.paraNeutro())
	}
	return out, nil
}

// variacaoAlvo devolve o id da variação a atualizar. Sem variação informada, vale a única do produto (o service sempre informa).
func (c *Conector) variacaoAlvo(ctx context.Context, cr conector.Credencial, alvo conector.Alvo) (produto, variacao string, err error) {
	produto, variacao = strings.TrimSpace(alvo.AnuncioExtID), strings.TrimSpace(alvo.VariacaoExtID)
	if !conector.IDSeguro(produto) {
		return "", "", &conector.ErrRegra{Codigo: "anuncio", Msg: "Anúncio sem identificação na Nuvemshop."}
	}
	if variacao != "" {
		if !conector.IDSeguro(variacao) {
			return "", "", &conector.ErrRegra{Codigo: "variacao", Msg: "Variação sem identificação na Nuvemshop."}
		}
		return produto, variacao, nil
	}
	var vs []variacaoNuvem
	if err := c.chamar(ctx, cr, http.MethodGet, caminhoProdutos+"/"+produto+"/variants", nil, nil, &vs); err != nil {
		return "", "", err
	}
	if len(vs) != 1 {
		return "", "", &conector.ErrRegra{Codigo: "variacao", Msg: "O produto tem várias variações: indique qual atualizar."}
	}
	return produto, string(vs[0].ID), nil
}

// atualizar muda uma variação (PATCH em lote de um item só: só atualiza o que existe, nunca cria nem apaga).
func (c *Conector) atualizar(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, campo string, valor any) error {
	produto, variacao, err := c.variacaoAlvo(ctx, cr, alvo)
	if err != nil {
		return err
	}
	return c.chamar(ctx, cr, http.MethodPatch, caminhoProdutos+"/"+produto+"/variants", nil, []map[string]any{{"id": conector.IDJSON(variacao), campo: valor}}, nil)
}

// AtualizarEstoque muda o estoque da variação (a Nuvemshop passa a controlar o saldo dela).
func (c *Conector) AtualizarEstoque(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, qtd int) error {
	return c.atualizar(ctx, cr, alvo, "stock", max(qtd, 0))
}

// AtualizarPreco muda o preço de tabela (price) da variação; o preço promocional da loja não é tocado.
func (c *Conector) AtualizarPreco(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, preco decimal.Decimal) error {
	return c.atualizar(ctx, cr, alvo, "price", preco.Round(2).StringFixed(2))
}
