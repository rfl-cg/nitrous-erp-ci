package shopify

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
)

// Todo produto da Shopify tem ao menos uma variação (a «padrão», Default Title). Aqui TODO produto vira um anúncio com variações: o
// vínculo, o estoque e o preço sempre falam de variação, e o pedido (que traz a variação) cai na mesma. Os ids no Nitrous são só o
// número do id global (gid://shopify/Product/123 vira 123).
//
// Estoque: a Shopify guarda o saldo por local. O Nitrous lê e grava o do local principal da loja (o primeiro ativo que atende pedidos
// online; sem nenhum assim, o primeiro). Lojas com vários locais controlam o resto por fora (PENDENCIAS.md).

const (
	porPagina          = 5  // produtos por página: o custo da consulta (produtos × variações × estoque) fica bem abaixo do teto de 1000 pontos
	variacoesPorPagina = 20 // variações por produto na página; produtos com mais variações completam com consultaVariantes
)

const campoVariacoes = `pageInfo { hasNextPage endCursor } nodes { id sku price inventoryItem { id tracked inventoryLevel(locationId: $loc) { quantities(names: ["available"]) { name quantity } } } }`

const consultaProdutos = `query Produtos($n: Int!, $c: String, $loc: ID!) {
  products(first: $n, after: $c) {
    pageInfo { hasNextPage endCursor }
    nodes { id title status onlineStoreUrl variants(first: 20) { ` + campoVariacoes + ` } }
  }
}`

const consultaProduto = `query Produto($id: ID!, $loc: ID!) {
  product(id: $id) { id title status onlineStoreUrl variants(first: 20) { ` + campoVariacoes + ` } }
}`

const consultaVariantes = `query Variantes($id: ID!, $c: String, $loc: ID!) {
  product(id: $id) { variants(first: 50, after: $c) { ` + campoVariacoes + ` } }
}`

const consultaLocais = `query Locais { locations(first: 10) { nodes { id isActive fulfillsOnlineOrders } } }`

const consultaVariacaoUnica = `query VariacaoUnica($id: ID!) {
  product(id: $id) { variants(first: 2) { nodes { id inventoryItem { id tracked } } } }
}`

const consultaVariacao = `query Variacao($id: ID!) { productVariant(id: $id) { id inventoryItem { id tracked } } }`

const mutacaoRastrear = `mutation Rastrear($id: ID!) { inventoryItemUpdate(id: $id, input: {tracked: true}) { userErrors { field message } } }`

const mutacaoEstoque = `mutation Estoque($input: InventorySetQuantitiesInput!, $chave: String!) {
  inventorySetQuantities(input: $input) @idempotent(key: $chave) { userErrors { field message } }
}`

const mutacaoPreco = `mutation Preco($produto: ID!, $variantes: [ProductVariantsBulkInput!]!) {
  productVariantsBulkUpdate(productId: $produto, variants: $variantes) { userErrors { field message } }
}`

type variacaoShop struct {
	ID    string          `json:"id"`
	SKU   string          `json:"sku"`
	Preco decimal.Decimal `json:"price"`
	Item  *struct {
		ID      string `json:"id"`
		Rastrea bool   `json:"tracked"`
		Nivel   *struct {
			Quantidades []struct {
				Nome string `json:"name"`
				Qtd  int    `json:"quantity"`
			} `json:"quantities"`
		} `json:"inventoryLevel"`
	} `json:"inventoryItem"`
}

func (v variacaoShop) qtd() int {
	if v.Item == nil || v.Item.Nivel == nil {
		return 0
	}
	for _, q := range v.Item.Nivel.Quantidades {
		if q.Nome == "available" {
			return q.Qtd
		}
	}
	return 0
}

type conexaoVariacoes struct {
	Pagina struct {
		Proxima bool   `json:"hasNextPage"`
		Cursor  string `json:"endCursor"`
	} `json:"pageInfo"`
	Nos []variacaoShop `json:"nodes"`
}

type produtoShop struct {
	ID        string           `json:"id"`
	Titulo    string           `json:"title"`
	Status    string           `json:"status"`
	URL       string           `json:"onlineStoreUrl"`
	Variacoes conexaoVariacoes `json:"variants"`
}

func (p produtoShop) paraNeutro() conector.Anuncio {
	estado := "ativo"
	switch strings.ToUpper(p.Status) {
	case "DRAFT":
		estado = "pausado"
	case "ARCHIVED":
		estado = "encerrado"
	}
	a := conector.Anuncio{ExtID: numeroDoID(p.ID), Titulo: strings.TrimSpace(p.Titulo), Permalink: p.URL, Estado: estado}
	for i, v := range p.Variacoes.Nos {
		q := v.qtd()
		a.Variacoes = append(a.Variacoes, conector.Variacao{ExtID: numeroDoID(v.ID), SKU: strings.TrimSpace(v.SKU), Qtd: q})
		a.Qtd += q
		if i == 0 || v.Preco.LessThan(a.Preco) {
			a.Preco = v.Preco
		}
	}
	if len(p.Variacoes.Nos) == 1 {
		a.SKU = strings.TrimSpace(p.Variacoes.Nos[0].SKU) // produto simples: o SKU da única variação é o do anúncio
	}
	return a
}

// local devolve o local de estoque do Nitrous na loja (guardado por alguns minutos).
func (c *Conector) local(ctx context.Context, cr conector.Credencial) (string, error) {
	c.mu.Lock()
	l, ok := c.locais[cr.ContaExtID]
	c.mu.Unlock()
	if ok && c.agora().Before(l.ate) {
		return l.id, nil
	}
	var d struct {
		Locais struct {
			Nos []struct {
				ID     string `json:"id"`
				Ativo  bool   `json:"isActive"`
				Online bool   `json:"fulfillsOnlineOrders"`
			} `json:"nodes"`
		} `json:"locations"`
	}
	if err := c.graphql(ctx, cr, "Locais", consultaLocais, nil, 10, &d); err != nil {
		return "", err
	}
	escolhido := ""
	for _, n := range d.Locais.Nos {
		if n.Ativo && n.Online {
			escolhido = n.ID
			break
		}
		if escolhido == "" && n.Ativo {
			escolhido = n.ID
		}
	}
	if escolhido == "" {
		return "", &conector.ErrRegra{Codigo: "sem_local", Msg: "A loja da Shopify não tem um local de estoque ativo."}
	}
	c.mu.Lock()
	c.locais[cr.ContaExtID] = localCache{id: escolhido, ate: c.agora().Add(validadeLoc)}
	c.mu.Unlock()
	return escolhido, nil
}

// completarVariacoes busca as variações que não couberam na página do produto.
func (c *Conector) completarVariacoes(ctx context.Context, cr conector.Credencial, p *produtoShop, loc string) error {
	for pag := 0; p.Variacoes.Pagina.Proxima && pag < 40; pag++ {
		var d struct {
			Produto *struct {
				Variacoes conexaoVariacoes `json:"variants"`
			} `json:"product"`
		}
		if err := c.graphql(ctx, cr, "Variantes", consultaVariantes, map[string]any{"id": p.ID, "c": p.Variacoes.Pagina.Cursor, "loc": loc}, 250, &d); err != nil {
			return err
		}
		if d.Produto == nil {
			return nil
		}
		p.Variacoes.Nos = append(p.Variacoes.Nos, d.Produto.Variacoes.Nos...)
		p.Variacoes.Pagina = d.Produto.Variacoes.Pagina
	}
	return nil
}

// ListarAnuncios percorre os produtos da loja (o cursor é o endCursor da Shopify).
func (c *Conector) ListarAnuncios(ctx context.Context, cr conector.Credencial, cursor string) (conector.Pagina[conector.Anuncio], error) {
	if len(cursor) > 400 {
		return conector.Pagina[conector.Anuncio]{}, &conector.ErrRegra{Codigo: "cursor", Msg: "Cursor inválido."}
	}
	loc, err := c.local(ctx, cr)
	if err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	var cur any
	if cursor != "" {
		cur = cursor
	}
	var d struct {
		Produtos struct {
			Pagina struct {
				Proxima bool   `json:"hasNextPage"`
				Cursor  string `json:"endCursor"`
			} `json:"pageInfo"`
			Nos []produtoShop `json:"nodes"`
		} `json:"products"`
	}
	if err := c.graphql(ctx, cr, "Produtos", consultaProdutos, map[string]any{"n": porPagina, "c": cur, "loc": loc}, 500, &d); err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	out := conector.Pagina[conector.Anuncio]{}
	for _, p := range d.Produtos.Nos {
		if err := c.completarVariacoes(ctx, cr, &p, loc); err != nil {
			return conector.Pagina[conector.Anuncio]{}, err
		}
		out.Itens = append(out.Itens, p.paraNeutro())
	}
	if d.Produtos.Pagina.Proxima && len(d.Produtos.Nos) > 0 {
		out.Proximo = d.Produtos.Pagina.Cursor
	}
	return out, nil
}

// ObterAnuncios lê os produtos pelo id. O que sumiu não vem.
func (c *Conector) ObterAnuncios(ctx context.Context, cr conector.Credencial, ids []string) ([]conector.Anuncio, error) {
	var out []conector.Anuncio
	if len(ids) == 0 {
		return out, nil
	}
	loc, err := c.local(ctx, cr)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if !conector.IDSeguro(id) {
			continue
		}
		var d struct {
			Produto *produtoShop `json:"product"`
		}
		if err := c.graphql(ctx, cr, "Produto", consultaProduto, map[string]any{"id": globalID("Product", id), "loc": loc}, 100, &d); err != nil {
			return nil, err
		}
		if d.Produto == nil {
			continue
		}
		if err := c.completarVariacoes(ctx, cr, d.Produto, loc); err != nil {
			return nil, err
		}
		out = append(out, d.Produto.paraNeutro())
	}
	return out, nil
}

type itemEstoque struct {
	Variacao string
	Item     string
	Rastrea  bool
}

// resolver devolve a variação e o item de estoque do alvo. Sem variação informada, vale a única do produto (o service sempre informa).
func (c *Conector) resolver(ctx context.Context, cr conector.Credencial, alvo conector.Alvo) (produto string, it itemEstoque, err error) {
	produto = strings.TrimSpace(alvo.AnuncioExtID)
	variacao := strings.TrimSpace(alvo.VariacaoExtID)
	if !conector.IDSeguro(produto) {
		return "", it, &conector.ErrRegra{Codigo: "anuncio", Msg: "Anúncio sem identificação na Shopify."}
	}
	if variacao != "" {
		if !conector.IDSeguro(variacao) {
			return "", it, &conector.ErrRegra{Codigo: "variacao", Msg: "Variação sem identificação na Shopify."}
		}
		var d struct {
			Variacao *struct {
				ID   string `json:"id"`
				Item struct {
					ID      string `json:"id"`
					Rastrea bool   `json:"tracked"`
				} `json:"inventoryItem"`
			} `json:"productVariant"`
		}
		if err := c.graphql(ctx, cr, "Variacao", consultaVariacao, map[string]any{"id": globalID("ProductVariant", variacao)}, 5, &d); err != nil {
			return "", it, err
		}
		if d.Variacao == nil {
			return "", it, &conector.ErrRegra{Codigo: "variacao", Msg: "A Shopify não encontrou a variação."}
		}
		return produto, itemEstoque{Variacao: variacao, Item: d.Variacao.Item.ID, Rastrea: d.Variacao.Item.Rastrea}, nil
	}
	var d struct {
		Produto *struct {
			Variacoes struct {
				Nos []struct {
					ID   string `json:"id"`
					Item struct {
						ID      string `json:"id"`
						Rastrea bool   `json:"tracked"`
					} `json:"inventoryItem"`
				} `json:"nodes"`
			} `json:"variants"`
		} `json:"product"`
	}
	if err := c.graphql(ctx, cr, "VariacaoUnica", consultaVariacaoUnica, map[string]any{"id": globalID("Product", produto)}, 10, &d); err != nil {
		return "", it, err
	}
	if d.Produto == nil {
		return "", it, &conector.ErrRegra{Codigo: "anuncio", Msg: "A Shopify não encontrou o produto."}
	}
	if len(d.Produto.Variacoes.Nos) != 1 {
		return "", it, &conector.ErrRegra{Codigo: "variacao", Msg: "O produto tem várias variações: indique qual atualizar."}
	}
	v := d.Produto.Variacoes.Nos[0]
	return produto, itemEstoque{Variacao: numeroDoID(v.ID), Item: v.Item.ID, Rastrea: v.Item.Rastrea}, nil
}

// AtualizarEstoque grava o saldo da variação no local principal (liga o controle de estoque do item quando estava desligado). A chave
// de idempotência é sorteada a cada atualização (a 2026-04 em diante exige o @idempotent).
func (c *Conector) AtualizarEstoque(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, qtd int) error {
	_, it, err := c.resolver(ctx, cr, alvo)
	if err != nil {
		return err
	}
	loc, err := c.local(ctx, cr)
	if err != nil {
		return err
	}
	if !it.Rastrea {
		var s struct {
			R struct {
				Erros []userErro `json:"userErrors"`
			} `json:"inventoryItemUpdate"`
		}
		if err := c.graphql(ctx, cr, "Rastrear", mutacaoRastrear, map[string]any{"id": it.Item}, 10, &s); err != nil {
			return err
		}
		if err := erroDoUsuario(s.R.Erros); err != nil {
			return err
		}
	}
	entrada := map[string]any{"name": "available", "reason": "correction", "quantities": []map[string]any{
		{"inventoryItemId": it.Item, "locationId": loc, "quantity": max(qtd, 0), "changeFromQuantity": nil}}}
	var s struct {
		R struct {
			Erros []userErro `json:"userErrors"`
		} `json:"inventorySetQuantities"`
	}
	if err := c.graphql(ctx, cr, "Estoque", mutacaoEstoque, map[string]any{"input": entrada, "chave": uuid.NewString()}, 10, &s); err != nil {
		return err
	}
	return erroDoUsuario(s.R.Erros)
}

// AtualizarPreco muda o preço (price) da variação; o «comparar com» da loja não é tocado.
func (c *Conector) AtualizarPreco(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, preco decimal.Decimal) error {
	produto, it, err := c.resolver(ctx, cr, alvo)
	if err != nil {
		return err
	}
	var s struct {
		R struct {
			Erros []userErro `json:"userErrors"`
		} `json:"productVariantsBulkUpdate"`
	}
	vars := map[string]any{"produto": globalID("Product", produto), "variantes": []map[string]any{{"id": globalID("ProductVariant", it.Variacao), "price": preco.Round(2).StringFixed(2)}}}
	if err := c.graphql(ctx, cr, "Preco", mutacaoPreco, vars, 10, &s); err != nil {
		return err
	}
	return erroDoUsuario(s.R.Erros)
}
