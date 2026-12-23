package ml

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
)

// Campos pedidos no multiget: o suficiente para o espelho do anúncio, sem as fotos e descrições.
const camposAnuncio = "id,title,price,available_quantity,status,permalink,seller_custom_field,attributes,variations"

type atributoML struct {
	ID        string  `json:"id"`
	ValueName *string `json:"value_name"`
}

type variacaoML struct {
	ID                idFlex       `json:"id"`
	Qtd               int          `json:"available_quantity"`
	SellerCustomField *string      `json:"seller_custom_field"`
	Atributos         []atributoML `json:"attributes"`
}

type anuncioML struct {
	ID                string          `json:"id"`
	Titulo            string          `json:"title"`
	Preco             decimal.Decimal `json:"price"`
	Qtd               int             `json:"available_quantity"`
	Status            string          `json:"status"`
	Permalink         string          `json:"permalink"`
	SellerCustomField *string         `json:"seller_custom_field"`
	Atributos         []atributoML    `json:"attributes"`
	Variacoes         []variacaoML    `json:"variations"`
}

// skuDe: o SKU do vendedor está em seller_custom_field e, nos anúncios novos, no atributo SELLER_SKU.
func skuDe(campo *string, attrs []atributoML) string {
	if campo != nil && strings.TrimSpace(*campo) != "" {
		return strings.TrimSpace(*campo)
	}
	for _, a := range attrs {
		if a.ID == "SELLER_SKU" && a.ValueName != nil && strings.TrimSpace(*a.ValueName) != "" {
			return strings.TrimSpace(*a.ValueName)
		}
	}
	return ""
}

var estadosAnuncio = map[string]string{
	"active": "ativo", "paused": "pausado", "closed": "encerrado", "under_review": "em_revisao",
	"inactive": "inativo", "payment_required": "pagamento_pendente", "not_yet_active": "inativo",
}

func estadoAnuncio(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if v, ok := estadosAnuncio[s]; ok {
		return v
	}
	return s
}

func (a anuncioML) paraNeutro() conector.Anuncio {
	out := conector.Anuncio{ExtID: a.ID, Titulo: a.Titulo, Permalink: a.Permalink, SKU: skuDe(a.SellerCustomField, a.Atributos),
		Estado: estadoAnuncio(a.Status), Preco: a.Preco, Qtd: a.Qtd}
	if a.SellerCustomField != nil && strings.HasPrefix(strings.TrimSpace(*a.SellerCustomField), conector.PrefixoMarcador) {
		out.Marcador = strings.TrimSpace(*a.SellerCustomField)
		out.SKU = skuDe(nil, a.Atributos)
	}
	for _, v := range a.Variacoes {
		out.Variacoes = append(out.Variacoes, conector.Variacao{ExtID: string(v.ID), SKU: skuDe(v.SellerCustomField, v.Atributos), Qtd: v.Qtd})
	}
	return out
}

// ListarAnuncios percorre os anúncios do vendedor com a busca «scan» (sem o teto de 1000 do offset): o cursor é o scroll_id.
// A lista traz só ids; o conector completa cada página com o multiget. A última página vem vazia.
func (c *Conector) ListarAnuncios(ctx context.Context, cr conector.Credencial, cursor string) (conector.Pagina[conector.Anuncio], error) {
	id, err := c.vendedor(ctx, cr)
	if err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	q := url.Values{"search_type": {"scan"}, "limit": {"20"}}
	if cursor != "" {
		q.Set("scroll_id", cursor)
	}
	var busca struct {
		Resultados []string `json:"results"`
		ScrollID   string   `json:"scroll_id"`
	}
	if err := c.get(ctx, cr, "/users/"+url.PathEscape(id)+"/items/search?"+q.Encode(), &busca); err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	if len(busca.Resultados) == 0 {
		return conector.Pagina[conector.Anuncio]{}, nil
	}
	itens, err := c.ObterAnuncios(ctx, cr, busca.Resultados)
	if err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	return conector.Pagina[conector.Anuncio]{Itens: itens, Proximo: busca.ScrollID}, nil
}

// ObterAnuncios busca os anúncios pelo multiget (até 20 por chamada); o que sumiu (404) ou não é do vendedor (403) não vem.
func (c *Conector) ObterAnuncios(ctx context.Context, cr conector.Credencial, ids []string) ([]conector.Anuncio, error) {
	var out []conector.Anuncio
	for ini := 0; ini < len(ids); ini += porPaginaAnuncios {
		lote := ids[ini:min(ini+porPaginaAnuncios, len(ids))]
		var resp []struct {
			Codigo int             `json:"code"`
			Corpo  json.RawMessage `json:"body"` // nos erros o corpo é outro objeto (status numérico): só lê no 200
		}
		q := url.Values{"ids": {strings.Join(lote, ",")}, "attributes": {camposAnuncio}}
		if err := c.get(ctx, cr, "/items?"+q.Encode(), &resp); err != nil {
			return nil, err
		}
		for _, r := range resp {
			switch {
			case r.Codigo == 200:
				var a anuncioML
				if err := json.Unmarshal(r.Corpo, &a); err != nil {
					return nil, &conector.ErrIndisponivel{Msg: "Resposta inesperada do Mercado Livre."}
				}
				out = append(out, a.paraNeutro())
			case r.Codigo == 404 || r.Codigo == 403 || r.Codigo == 410:
				continue
			case r.Codigo == 429:
				return nil, &conector.ErrLimite{Espera: esperaPadraoLimite}
			case r.Codigo >= 500:
				return nil, indisponivel()
			}
		}
	}
	return out, nil
}

// AtualizarEstoque muda available_quantity do anúncio, ou só da variação indicada (a variação vai sozinha em variations[]).
// Conta com estoque em vários depósitos (User Products) usa outro endpoint: ver docs §2.1 (confirmar).
func (c *Conector) AtualizarEstoque(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, qtd int) error {
	qtd = max(qtd, 0)
	if alvo.VariacaoExtID != "" {
		return c.atualizarVariacao(ctx, cr, alvo, "available_quantity", qtd)
	}
	return c.atualizarItem(ctx, cr, alvo.AnuncioExtID, map[string]any{"available_quantity": qtd})
}

// AtualizarPreco muda o preço do anúncio, ou só o da variação indicada.
func (c *Conector) AtualizarPreco(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, preco decimal.Decimal) error {
	p := jsonNumero(preco.Round(2).StringFixed(2))
	if alvo.VariacaoExtID != "" {
		return c.atualizarVariacao(ctx, cr, alvo, "price", p)
	}
	return c.atualizarItem(ctx, cr, alvo.AnuncioExtID, map[string]any{"price": p})
}

// atualizarVariacao altera um campo de UMA variação. O Mercado Livre apaga as variações que ficam de fora de um PUT com
// variations[] (guias de variações e de sincronização); por isso a chamada leva TODAS as variações do anúncio, só com o id,
// e o campo novo apenas na variação alvo. Os ids vêm de uma leitura logo antes (sem valores antigos: nada é sobrescrito).
func (c *Conector) atualizarVariacao(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, campo string, valor any) error {
	if strings.TrimSpace(alvo.AnuncioExtID) == "" {
		return &conector.ErrRegra{Codigo: "anuncio", Msg: "Anúncio sem identificação no Mercado Livre."}
	}
	var atual struct {
		Variacoes []struct {
			ID idFlex `json:"id"`
		} `json:"variations"`
	}
	if err := c.get(ctx, cr, "/items/"+url.PathEscape(alvo.AnuncioExtID)+"?"+url.Values{"attributes": {"id,variations"}}.Encode(), &atual); err != nil {
		return err
	}
	var vars []map[string]any
	achou := false
	for _, v := range atual.Variacoes {
		item := map[string]any{"id": conector.IDJSON(string(v.ID))}
		if string(v.ID) == alvo.VariacaoExtID {
			item[campo] = valor
			achou = true
		}
		vars = append(vars, item)
	}
	if !achou {
		return &conector.ErrRegra{Codigo: "variacao", Msg: "O Mercado Livre não tem esta variação no anúncio."}
	}
	return c.atualizarItem(ctx, cr, alvo.AnuncioExtID, map[string]any{"variations": vars})
}

func (c *Conector) atualizarItem(ctx context.Context, cr conector.Credencial, item string, corpo map[string]any) error {
	if strings.TrimSpace(item) == "" {
		return &conector.ErrRegra{Codigo: "anuncio", Msg: "Anúncio sem identificação no Mercado Livre."}
	}
	return c.enviarJSON(ctx, cr, "PUT", "/items/"+url.PathEscape(item), corpo)
}
