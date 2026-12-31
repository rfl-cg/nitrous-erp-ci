package shopee

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/texto"
)

// APIs de produto: https://open.shopee.com/documents/v2/v2.product.get_item_list?module=89&type=1 (confirmar os campos no portal).
const (
	caminhoListaItens  = "/api/v2/product/get_item_list"
	caminhoBaseItens   = "/api/v2/product/get_item_base_info"
	caminhoModelos     = "/api/v2/product/get_model_list"
	caminhoAtualEstoq  = "/api/v2/product/update_stock"
	caminhoAtualPrecos = "/api/v2/product/update_price"
)

type estoqueShopee struct {
	Resumo struct {
		Disponivel *int `json:"total_available_stock"`
	} `json:"summary_info"`
	Vendedor []struct {
		Qtd int `json:"stock"`
	} `json:"seller_stock"`
}

// qtd: o estoque do vendedor (soma dos locais) e, sem ele, o disponível do resumo.
func (e estoqueShopee) qtd() int {
	if len(e.Vendedor) > 0 {
		t := 0
		for _, s := range e.Vendedor {
			t += s.Qtd
		}
		return t
	}
	if e.Resumo.Disponivel != nil {
		return *e.Resumo.Disponivel
	}
	return 0
}

type precoShopee []struct {
	Atual    decimal.Decimal `json:"current_price"`
	Original decimal.Decimal `json:"original_price"`
}

func (p precoShopee) valor() decimal.Decimal {
	if len(p) == 0 {
		return decimal.Zero
	}
	if p[0].Atual.IsPositive() {
		return p[0].Atual
	}
	return p[0].Original
}

type itemShopee struct {
	ID       idFlex        `json:"item_id"`
	Nome     string        `json:"item_name"`
	SKU      string        `json:"item_sku"`
	Status   string        `json:"item_status"`
	TemModel bool          `json:"has_model"`
	Preco    precoShopee   `json:"price_info"`
	Estoque  estoqueShopee `json:"stock_info_v2"`
}

type modeloShopee struct {
	ID      idFlex        `json:"model_id"`
	SKU     string        `json:"model_sku"`
	Preco   precoShopee   `json:"price_info"`
	Estoque estoqueShopee `json:"stock_info_v2"`
}

var estadosAnuncio = map[string]string{
	"NORMAL": "ativo", "UNLIST": "pausado", "REVIEWING": "em_revisao", "BANNED": "inativo", "SELLER_DELETE": "encerrado", "SHOPEE_DELETE": "encerrado",
}

func estadoAnuncio(s string) string {
	if v, ok := estadosAnuncio[strings.ToUpper(strings.TrimSpace(s))]; ok {
		return v
	}
	return strings.ToLower(strings.TrimSpace(s))
}

// ListarAnuncios percorre os produtos da loja (NORMAL e UNLIST) por deslocamento: o cursor é o offset da próxima página. A lista
// traz só ids; o conector completa cada página com a leitura em lote.
func (c *Conector) ListarAnuncios(ctx context.Context, cr conector.Credencial, cursor string) (conector.Pagina[conector.Anuncio], error) {
	offset := 0
	if cursor != "" {
		var err error
		if offset, err = strconv.Atoi(cursor); err != nil || offset < 0 {
			return conector.Pagina[conector.Anuncio]{}, &conector.ErrRegra{Codigo: "cursor", Msg: "Cursor de anúncios inválido."}
		}
	}
	var lista struct {
		Itens []struct {
			ID idFlex `json:"item_id"`
		} `json:"item"`
		TemMais    bool `json:"has_next_page"`
		ProxOffset int  `json:"next_offset"`
	}
	q := url.Values{"offset": {strconv.Itoa(offset)}, "page_size": {strconv.Itoa(porPaginaAnuncios)}, "item_status": {"NORMAL", "UNLIST"}}
	if err := c.chamar(ctx, cr, http.MethodGet, caminhoListaItens, q, nil, &lista); err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	if len(lista.Itens) == 0 {
		return conector.Pagina[conector.Anuncio]{}, nil
	}
	ids := make([]string, 0, len(lista.Itens))
	for _, i := range lista.Itens {
		ids = append(ids, string(i.ID))
	}
	itens, err := c.ObterAnuncios(ctx, cr, ids)
	if err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	out := conector.Pagina[conector.Anuncio]{Itens: itens}
	if lista.TemMais {
		prox := lista.ProxOffset
		if prox <= offset {
			prox = offset + len(lista.Itens)
		}
		out.Proximo = strconv.Itoa(prox)
	}
	return out, nil
}

// ObterAnuncios lê os produtos pelo base_info (até 50 por chamada) e, nos que têm modelos (variações), pelo get_model_list. O que
// sumiu não vem.
func (c *Conector) ObterAnuncios(ctx context.Context, cr conector.Credencial, ids []string) ([]conector.Anuncio, error) {
	var out []conector.Anuncio
	for ini := 0; ini < len(ids); ini += porPaginaAnuncios {
		lote := seguros(ids[ini:min(ini+porPaginaAnuncios, len(ids))]) // id fora do formato nem vai à chamada
		if len(lote) == 0 {
			continue
		}
		var resp struct {
			Itens []itemShopee `json:"item_list"`
		}
		if err := c.chamar(ctx, cr, http.MethodGet, caminhoBaseItens, url.Values{"item_id_list": {strings.Join(lote, ",")}}, nil, &resp); err != nil {
			return nil, err
		}
		for _, it := range resp.Itens {
			a := conector.Anuncio{ExtID: string(it.ID), Titulo: it.Nome, SKU: strings.TrimSpace(it.SKU), Estado: estadoAnuncio(it.Status),
				Permalink: "https://shopee.com.br/product/" + cr.ContaExtID + "/" + string(it.ID), Preco: it.Preco.valor(), Qtd: it.Estoque.qtd()}
			if it.TemModel {
				var m struct {
					Modelos []modeloShopee `json:"model"`
				}
				if err := c.chamar(ctx, cr, http.MethodGet, caminhoModelos, url.Values{"item_id": {string(it.ID)}}, nil, &m); err != nil {
					return nil, err
				}
				a.Qtd, a.Preco = 0, decimal.Zero
				for i, v := range m.Modelos {
					a.Variacoes = append(a.Variacoes, conector.Variacao{ExtID: string(v.ID), SKU: strings.TrimSpace(v.SKU), Qtd: v.Estoque.qtd()})
					a.Qtd += v.Estoque.qtd()
					if p := v.Preco.valor(); i == 0 || p.LessThan(a.Preco) {
						a.Preco = p
					}
				}
			}
			out = append(out, a)
		}
	}
	return out, nil
}

// alvoJSON valida o alvo e devolve o id do produto e o do modelo (0 = produto sem variações).
func alvoJSON(alvo conector.Alvo) (any, any, error) {
	item := strings.TrimSpace(alvo.AnuncioExtID)
	if !conector.IDSeguro(item) {
		return nil, nil, &conector.ErrRegra{Codigo: "anuncio", Msg: "Anúncio sem identificação na Shopee."}
	}
	var modelo any = 0
	if v := strings.TrimSpace(alvo.VariacaoExtID); v != "" {
		if !conector.IDSeguro(v) {
			return nil, nil, &conector.ErrRegra{Codigo: "variacao", Msg: "Variação sem identificação na Shopee."}
		}
		modelo = conector.IDJSON(v)
	}
	return conector.IDJSON(item), modelo, nil
}

// atualizarLista confere a lista de falhas que update_stock e update_price devolvem junto do sucesso.
func (c *Conector) atualizar(ctx context.Context, cr conector.Credencial, caminho string, corpo map[string]any) error {
	var resp struct {
		Falhas []struct {
			Motivo string `json:"failed_reason"`
		} `json:"failure_list"`
	}
	if err := c.chamar(ctx, cr, http.MethodPost, caminho, nil, corpo, &resp); err != nil {
		return err
	}
	if len(resp.Falhas) > 0 {
		msg := strings.TrimSpace(resp.Falhas[0].Motivo)
		if msg == "" {
			msg = "pedido recusado"
		}
		msg = texto.LimitarBytes(msg, 200)
		return &conector.ErrRegra{Codigo: "recusado", Msg: "A Shopee recusou: " + msg}
	}
	return nil
}

// AtualizarEstoque muda o estoque do vendedor do produto (ou só do modelo indicado).
func (c *Conector) AtualizarEstoque(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, qtd int) error {
	item, modelo, err := alvoJSON(alvo)
	if err != nil {
		return err
	}
	return c.atualizar(ctx, cr, caminhoAtualEstoq, map[string]any{"item_id": item,
		"stock_list": []map[string]any{{"model_id": modelo, "seller_stock": []map[string]any{{"stock": max(qtd, 0)}}}}})
}

// AtualizarPreco muda o preço de tabela (original_price) do produto ou do modelo.
func (c *Conector) AtualizarPreco(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, preco decimal.Decimal) error {
	item, modelo, err := alvoJSON(alvo)
	if err != nil {
		return err
	}
	p, _ := preco.Round(2).Float64()
	return c.atualizar(ctx, cr, caminhoAtualPrecos, map[string]any{"item_id": item,
		"price_list": []map[string]any{{"model_id": modelo, "original_price": p}}})
}

func seguros(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if conector.IDSeguro(id) {
			out = append(out, id)
		}
	}
	return out
}
