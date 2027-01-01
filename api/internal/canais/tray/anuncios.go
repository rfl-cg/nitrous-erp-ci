package tray

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
)

// Um produto da Tray é simples (o estoque e o preço ficam nele) ou tem variações (cada uma com estoque e preço próprios, lidas em
// /products/variants). O produto simples vira um anúncio sem variações (Alvo sem variação: PUT /products/{id}); o com variações vira um
// anúncio com variações (PUT /products/variants/{id}). O pedido traz product_id e variant_id (zero ou vazio no produto simples).
//
// Estoque: a Tray guarda o saldo no produto ou na variação. Lojas com vários centros de distribuição (MultiCD) controlam o saldo por centro;
// o Nitrous grava o campo stock e não mexe nos centros (PENDENCIAS.md).

const (
	porPagina          = 25 // produtos por página: cada produto com variação custa mais uma chamada (variações), e a cota é de 180 por minuto
	variacoesPorPagina = 50 // máximo da Tray por página
	maxPaginasVariacao = 10
)

type variacaoTray struct {
	ID         conector.IDFlex `json:"id"`
	Produto    conector.IDFlex `json:"product_id"`
	Preco      valor           `json:"price"`
	Estoque    inteiro         `json:"stock"`
	Referencia string          `json:"reference"`
}

type produtoTray struct {
	ID          conector.IDFlex `json:"id"`
	Nome        string          `json:"name"`
	Preco       valor           `json:"price"`
	Estoque     inteiro         `json:"stock"`
	Disponivel  string          `json:"available"`
	Referencia  string          `json:"reference"`
	TemVariacao string          `json:"has_variation"`
	URL         permalink       `json:"url"`
}

func (p produtoTray) comVariacoes() bool {
	return strings.TrimSpace(p.TemVariacao) == "1" || strings.EqualFold(strings.TrimSpace(p.TemVariacao), "true")
}

func (p produtoTray) paraNeutro(vs []variacaoTray) conector.Anuncio {
	estado := "ativo"
	if d := strings.TrimSpace(p.Disponivel); d == "0" || strings.EqualFold(d, "false") {
		estado = "pausado"
	}
	a := conector.Anuncio{ExtID: string(p.ID), Titulo: strings.TrimSpace(p.Nome), Permalink: string(p.URL), Estado: estado, Preco: p.Preco.d}
	if !p.comVariacoes() && len(vs) == 0 {
		a.SKU, a.Qtd = strings.TrimSpace(p.Referencia), int(p.Estoque)
		return a
	}
	for i, v := range vs {
		a.Variacoes = append(a.Variacoes, conector.Variacao{ExtID: string(v.ID), SKU: strings.TrimSpace(v.Referencia), Qtd: int(v.Estoque)})
		a.Qtd += int(v.Estoque)
		preco := v.Preco.d
		if !preco.IsPositive() {
			preco = p.Preco.d // variação sem preço próprio usa o do produto
		}
		if i == 0 || preco.LessThan(a.Preco) {
			a.Preco = preco
		}
	}
	return a
}

// variacoes lê todas as variações de um produto.
func (c *Conector) variacoes(ctx context.Context, cr conector.Credencial, produto string) ([]variacaoTray, error) {
	var out []variacaoTray
	for pag := 1; pag <= maxPaginasVariacao; pag++ {
		var env struct {
			Paging    pagina `json:"paging"`
			Variantes []struct {
				V variacaoTray `json:"Variant"`
			} `json:"Variants"`
		}
		q := url.Values{"product_id": {produto}, "limit": {strconv.Itoa(variacoesPorPagina)}, "page": {strconv.Itoa(pag)}}
		r, err := c.enviar(ctx, cr, http.MethodGet, "/products/variants", q, nil)
		if err != nil {
			return nil, err
		}
		if r.status == http.StatusNotFound { // a Tray responde 404 quando o produto não tem variação
			return out, nil
		}
		if err := traduzir(r); err != nil {
			return nil, err
		}
		if err := lerCorpo(r.corpo, &env); err != nil {
			return nil, err
		}
		for _, v := range env.Variantes {
			out = append(out, v.V)
		}
		if !env.Paging.temProxima(len(env.Variantes), variacoesPorPagina) || len(env.Variantes) == 0 {
			break
		}
	}
	return out, nil
}

// ListarAnuncios percorre os produtos da loja por página (o cursor é o número da próxima página).
func (c *Conector) ListarAnuncios(ctx context.Context, cr conector.Credencial, cursor string) (conector.Pagina[conector.Anuncio], error) {
	pag, err := conector.PaginaDoCursor(cursor)
	if err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	var env struct {
		Paging   pagina `json:"paging"`
		Produtos []struct {
			P produtoTray `json:"Product"`
		} `json:"Products"`
	}
	r, err := c.enviar(ctx, cr, http.MethodGet, "/products", url.Values{"limit": {strconv.Itoa(porPagina)}, "page": {strconv.Itoa(pag)}, "sort": {"id_asc"}}, nil)
	if err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	if r.status == http.StatusNotFound && pag > 1 { // uma página além do fim: lista vazia
		return conector.Pagina[conector.Anuncio]{}, nil
	}
	if err := traduzir(r); err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	if err := lerCorpo(r.corpo, &env); err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	out := conector.Pagina[conector.Anuncio]{}
	for _, x := range env.Produtos {
		var vs []variacaoTray
		if x.P.comVariacoes() && conector.IDSeguro(string(x.P.ID)) {
			if vs, err = c.variacoes(ctx, cr, string(x.P.ID)); err != nil {
				return conector.Pagina[conector.Anuncio]{}, err
			}
		}
		out.Itens = append(out.Itens, x.P.paraNeutro(vs))
	}
	if env.Paging.temProxima(len(env.Produtos), porPagina) && len(env.Produtos) > 0 {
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
		r, err := c.enviar(ctx, cr, http.MethodGet, "/products/"+id, nil, nil)
		if err != nil {
			return nil, err
		}
		if r.status == http.StatusNotFound {
			continue
		}
		if err := traduzir(r); err != nil {
			return nil, err
		}
		var env struct {
			P *produtoTray `json:"Product"`
		}
		if err := lerCorpo(r.corpo, &env); err != nil {
			return nil, err
		}
		if env.P == nil || env.P.ID == "" {
			continue
		}
		var vs []variacaoTray
		if env.P.comVariacoes() {
			if vs, err = c.variacoes(ctx, cr, id); err != nil {
				return nil, err
			}
		}
		out = append(out, env.P.paraNeutro(vs))
	}
	return out, nil
}

// atualizar muda o produto (sem variação no alvo) ou a variação. Só atualiza o que existe: a Tray nunca cria nem apaga aqui.
func (c *Conector) atualizar(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, campo string, valor any) error {
	produto, variacao := strings.TrimSpace(alvo.AnuncioExtID), strings.TrimSpace(alvo.VariacaoExtID)
	if !conector.IDSeguro(produto) {
		return &conector.ErrRegra{Codigo: "anuncio", Msg: "Anúncio sem identificação na Tray."}
	}
	if variacao != "" {
		if !conector.IDSeguro(variacao) {
			return &conector.ErrRegra{Codigo: "variacao", Msg: "Variação sem identificação na Tray."}
		}
		return c.chamar(ctx, cr, http.MethodPut, "/products/variants/"+variacao, nil, map[string]any{"Variant": map[string]any{campo: valor}}, nil)
	}
	return c.chamar(ctx, cr, http.MethodPut, "/products/"+produto, nil, map[string]any{"Product": map[string]any{campo: valor}}, nil)
}

// AtualizarEstoque muda o estoque do produto ou da variação.
func (c *Conector) AtualizarEstoque(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, qtd int) error {
	return c.atualizar(ctx, cr, alvo, "stock", max(qtd, 0))
}

// AtualizarPreco muda o preço de tabela (price); o preço promocional da loja não é tocado.
func (c *Conector) AtualizarPreco(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, preco decimal.Decimal) error {
	return c.atualizar(ctx, cr, alvo, "price", preco.Round(2).StringFixed(2))
}
