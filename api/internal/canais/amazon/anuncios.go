package amazon

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/texto"
)

const (
	porPaginaAnuncios   = 20 // máximo do searchListingsItems
	maxPaginasFilhos    = 10
	dadosAnuncio        = "summaries,offers,fulfillmentAvailability,relationships"
	canalProprio        = "DEFAULT" // fulfillment_channel_code do estoque que o vendedor controla (FBM)
	caminhoListagem     = "/listings/2021-08-01/items/"
	relacaoVariacao     = "VARIATION"
	estadoComprar       = "BUYABLE"
	estadoDescobrir     = "DISCOVERABLE"
	motivoEstoqueAmazon = "Este anúncio usa o estoque da Amazon (FBA); o Nitrous só atualiza o estoque que você mesmo despacha."
)

// Na Amazon a chave do anúncio é o SKU do vendedor (leitura, estoque e preço usam sellerId + sku). Um produto com variações é um SKU
// «pai» com SKUs «filhos»; cada filho é um anúncio próprio na API. ExtID do anúncio = SKU do pai; a variação = SKU do filho; o SKU do
// Nitrous é o mesmo SKU do vendedor.
type itemAmazon struct {
	SKU     string `json:"sku"`
	Resumos []struct {
		Marketplace string   `json:"marketplaceId"`
		ASIN        string   `json:"asin"`
		Tipo        string   `json:"productType"`
		Status      []string `json:"status"`
		Titulo      string   `json:"itemName"`
	} `json:"summaries"`
	Ofertas []struct {
		Marketplace string `json:"marketplaceId"`
		Tipo        string `json:"offerType"`
		Preco       struct {
			Valor decimal.Decimal `json:"amount"`
		} `json:"price"`
	} `json:"offers"`
	Atributos struct {
		Ofertas []map[string]any `json:"purchasable_offer"`
	} `json:"attributes"`
	Disponibilidade []struct {
		Canal string `json:"fulfillmentChannelCode"`
		Qtd   int    `json:"quantity"`
	} `json:"fulfillmentAvailability"`
	Relacoes []struct {
		Marketplace string `json:"marketplaceId"`
		Lista       []struct {
			Tipo   string   `json:"type"`
			Filhos []string `json:"childSkus"`
			Pais   []string `json:"parentSkus"`
		} `json:"relationships"`
	} `json:"relationships"`
}

func (i itemAmazon) tipoDoProduto() string {
	for _, r := range i.Resumos {
		if r.Marketplace == MarketplaceBR && r.Tipo != "" {
			return r.Tipo
		}
	}
	return ""
}

// familia devolve os SKUs filhos (item pai) e os pais (item filho) da relação de variação no Brasil.
func (i itemAmazon) familia() (filhos, pais []string) {
	for _, m := range i.Relacoes {
		if m.Marketplace != MarketplaceBR {
			continue
		}
		for _, r := range m.Lista {
			if r.Tipo == relacaoVariacao {
				filhos, pais = append(filhos, r.Filhos...), append(pais, r.Pais...)
			}
		}
	}
	return
}

// estoqueProprio devolve o saldo FBM e se o anúncio tem algum canal de estoque (e se algum é o do vendedor).
func (i itemAmazon) estoqueProprio() (qtd int, temProprio bool) {
	for _, d := range i.Disponibilidade {
		if d.Canal == canalProprio {
			qtd, temProprio = d.Qtd, true
		}
	}
	return
}

func (i itemAmazon) paraNeutro() conector.Anuncio {
	out := conector.Anuncio{ExtID: i.SKU, SKU: i.SKU, Estado: "inativo"}
	for _, r := range i.Resumos {
		if r.Marketplace != MarketplaceBR {
			continue
		}
		out.Titulo = r.Titulo
		if r.ASIN != "" {
			out.Permalink = "https://www.amazon.com.br/dp/" + r.ASIN
		}
		switch {
		case slices.Contains(r.Status, estadoComprar):
			out.Estado = "ativo"
		case slices.Contains(r.Status, estadoDescobrir):
			out.Estado = "pausado"
		}
	}
	for _, o := range i.Ofertas {
		if o.Marketplace == MarketplaceBR && (o.Tipo == "B2C" || o.Tipo == "") {
			out.Preco = o.Preco.Valor
		}
	}
	out.Qtd, _ = i.estoqueProprio()
	return out
}

func (c *Conector) vendedor(cr conector.Credencial) (string, error) {
	if !reVendedor.MatchString(cr.ContaExtID) {
		return "", &conector.ErrAutenticacao{Codigo: "sem_vendedor", Msg: "A conta da Amazon não tem o vendedor identificado. Reconecte a conta."}
	}
	return cr.ContaExtID, nil
}

type buscaAnuncios struct {
	Itens     []itemAmazon `json:"items"`
	Paginacao struct {
		Proximo string `json:"nextToken"`
	} `json:"pagination"`
}

func (c *Conector) buscar(ctx context.Context, cr conector.Credencial, q url.Values) (buscaAnuncios, error) {
	var out buscaAnuncios
	vend, err := c.vendedor(cr)
	if err != nil {
		return out, err
	}
	q.Set("marketplaceIds", MarketplaceBR)
	q.Set("includedData", dadosAnuncio)
	q.Set("pageSize", "20")
	err = c.get(ctx, cr, caminhoListagem+url.PathEscape(vend)+"?"+q.Encode(), &out)
	return out, err
}

// variacoes lê os SKUs filhos do pai numa busca só por variationParentSku (todas as páginas).
func (c *Conector) variacoes(ctx context.Context, cr conector.Credencial, pai string) ([]conector.Variacao, error) {
	var out []conector.Variacao
	token := ""
	for pag := 0; pag < maxPaginasFilhos; pag++ {
		q := url.Values{"variationParentSku": {pai}}
		if token != "" {
			q.Set("pageToken", token)
		}
		b, err := c.buscar(ctx, cr, q)
		if err != nil {
			return nil, err
		}
		for _, f := range b.Itens {
			qtd, _ := f.estoqueProprio()
			out = append(out, conector.Variacao{ExtID: f.SKU, SKU: f.SKU, Qtd: qtd})
		}
		if token = b.Paginacao.Proximo; token == "" {
			break
		}
	}
	return out, nil
}

// completar acrescenta as variações aos itens que são pai e tira da lista os filhos (eles aparecem dentro do pai).
func (c *Conector) completar(ctx context.Context, cr conector.Credencial, itens []itemAmazon, soPais bool) ([]conector.Anuncio, error) {
	var out []conector.Anuncio
	for _, it := range itens {
		filhos, pais := it.familia()
		if soPais && len(pais) > 0 {
			continue
		}
		a := it.paraNeutro()
		if len(filhos) > 0 {
			vs, err := c.variacoes(ctx, cr, it.SKU)
			if err != nil {
				return nil, err
			}
			a.Variacoes, a.Qtd = vs, 0
		}
		out = append(out, a)
	}
	return out, nil
}

// ListarAnuncios percorre os SKUs do vendedor (searchListingsItems); o cursor é o nextToken da Amazon. Só os SKUs que o vendedor
// despacha e os pais de variação entram: o filho vem dentro do pai. O searchListingsItems pagina até 1000 SKUs (limite da Amazon).
func (c *Conector) ListarAnuncios(ctx context.Context, cr conector.Credencial, cursor string) (conector.Pagina[conector.Anuncio], error) {
	q := url.Values{}
	if cursor != "" {
		q.Set("pageToken", cursor)
	}
	b, err := c.buscar(ctx, cr, q)
	if err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	itens, err := c.completar(ctx, cr, b.Itens, true)
	if err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	return conector.Pagina[conector.Anuncio]{Itens: itens, Proximo: b.Paginacao.Proximo}, nil
}

func (c *Conector) item(ctx context.Context, cr conector.Credencial, sku, dados string) (itemAmazon, error) {
	var it itemAmazon
	vend, err := c.vendedor(cr)
	if err != nil {
		return it, err
	}
	if !conector.IDSeguro(strings.ReplaceAll(sku, ".", "-")) {
		return it, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "SKU sem identificação na Amazon."}
	}
	q := url.Values{"marketplaceIds": {MarketplaceBR}, "includedData": {dados}}
	err = c.get(ctx, cr, caminhoListagem+url.PathEscape(vend)+"/"+url.PathEscape(sku)+"?"+q.Encode(), &it)
	if it.SKU == "" {
		it.SKU = sku
	}
	return it, err
}

// ObterAnuncios busca cada SKU (getListingsItem); o que sumiu (404) ou não é da conta (403) não vem.
func (c *Conector) ObterAnuncios(ctx context.Context, cr conector.Credencial, ids []string) ([]conector.Anuncio, error) {
	var out []conector.Anuncio
	for _, id := range ids {
		if strings.TrimSpace(id) == "" {
			continue
		}
		it, err := c.item(ctx, cr, id, dadosAnuncio)
		if err != nil {
			if r, ok := err.(*conector.ErrRegra); ok && (r.Codigo == "nao_encontrado" || r.Codigo == "proibido") {
				continue
			}
			return nil, err
		}
		as, err := c.completar(ctx, cr, []itemAmazon{it}, false)
		if err != nil {
			return nil, err
		}
		out = append(out, as...)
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
		return "", &conector.ErrRegra{Codigo: "anuncio", Msg: "Anúncio sem identificação na Amazon."}
	}
	return sku, nil
}

type operacao struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Valor []any  `json:"value"`
}

// aplicar faz o PATCH do anúncio (Listings Items API). O productType vem do próprio anúncio. A Amazon responde 200 com status
// ACCEPTED ou INVALID (com os problemas); INVALID vira ErrRegra com o primeiro erro.
func (c *Conector) aplicar(ctx context.Context, cr conector.Credencial, sku, dados string, ops func(it itemAmazon) ([]operacao, error)) error {
	it, err := c.item(ctx, cr, sku, dados)
	if err != nil {
		return err
	}
	tipo := it.tipoDoProduto()
	if tipo == "" {
		return &conector.ErrRegra{Codigo: "tipo_produto", Msg: "A Amazon não informou o tipo do produto deste anúncio."}
	}
	patches, err := ops(it)
	if err != nil {
		return err
	}
	vend, _ := c.vendedor(cr)
	r, err := c.chamar(ctx, cr, "PATCH", caminhoListagem+url.PathEscape(vend)+"/"+url.PathEscape(sku)+"?"+url.Values{"marketplaceIds": {MarketplaceBR}, "issueLocale": {"pt_BR"}}.Encode(),
		map[string]any{"productType": tipo, "patches": patches})
	if err != nil {
		return err
	}
	if err := traduzir(r); err != nil {
		return err
	}
	var resp struct {
		Status    string `json:"status"`
		Problemas []struct {
			Gravidade string `json:"severity"`
			Mensagem  string `json:"message"`
		} `json:"issues"`
	}
	_ = json.Unmarshal(r.Corpo, &resp) //json:ok resposta da Amazon: a chamada já teve sucesso; só procuramos o status INVALID
	if resp.Status == "INVALID" {
		msg := "pedido recusado"
		for _, p := range resp.Problemas {
			if p.Gravidade == "ERROR" && strings.TrimSpace(p.Mensagem) != "" {
				msg = strings.TrimSpace(p.Mensagem)
				break
			}
		}
		return &conector.ErrRegra{Codigo: "recusado", Msg: "A Amazon recusou: " + texto.LimitarBytes(msg, 200)}
	}
	return nil
}

// AtualizarEstoque muda o saldo do SKU no estoque do vendedor (fulfillment_availability DEFAULT). SKU de FBA não é atualizado.
func (c *Conector) AtualizarEstoque(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, qtd int) error {
	sku, err := alvoSKU(alvo)
	if err != nil {
		return err
	}
	return c.aplicar(ctx, cr, sku, "summaries,fulfillmentAvailability", func(it itemAmazon) ([]operacao, error) {
		if _, proprio := it.estoqueProprio(); !proprio && len(it.Disponibilidade) > 0 {
			return nil, &conector.ErrRegra{Codigo: "fba", Msg: motivoEstoqueAmazon}
		}
		return []operacao{{Op: "replace", Path: "/attributes/fulfillment_availability", Valor: []any{map[string]any{"fulfillment_channel_code": canalProprio, "quantity": max(qtd, 0)}}}}, nil
	})
}

// AtualizarPreco muda o preço do SKU (purchasable_offer, our_price, em reais, com impostos).
func (c *Conector) AtualizarPreco(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, preco decimal.Decimal) error {
	sku, err := alvoSKU(alvo)
	if err != nil {
		return err
	}
	return c.aplicar(ctx, cr, sku, "summaries,attributes", func(it itemAmazon) ([]operacao, error) {
		return []operacao{{Op: "replace", Path: "/attributes/purchasable_offer", Valor: ofertaComPreco(it.Atributos.Ofertas, preco)}}, nil
	})
}

// ofertaComPreco devolve o purchasable_offer atual com só o our_price da oferta ao consumidor (B2C) trocado: o PATCH «replace» troca o
// atributo inteiro, então o preço promocional (discounted_price), o plano de desconto por quantidade, as ofertas B2B (audience) e o que
// mais o anúncio tiver voltam como estavam. Sem oferta B2C, cria uma.
func ofertaComPreco(atuais []map[string]any, preco decimal.Decimal) []any {
	novo := []any{map[string]any{"schedule": []any{map[string]any{"value_with_tax": conector.JSONNumero(preco.Round(2).StringFixed(2))}}}}
	out := make([]any, 0, len(atuais)+1)
	trocou := false
	for _, o := range atuais {
		cp := make(map[string]any, len(o)+2)
		for k, v := range o {
			cp[k] = v
		}
		if m, _ := cp["marketplace_id"].(string); !trocou && m == MarketplaceBR && ofertaB2C(cp) {
			cp["currency"], cp["our_price"], trocou = "BRL", novo, true
		}
		out = append(out, cp)
	}
	if !trocou {
		out = append(out, map[string]any{"marketplace_id": MarketplaceBR, "currency": "BRL", "our_price": novo})
	}
	return out
}

// ofertaB2C: a oferta sem audience (ou para todos) é a do consumidor; a de audience «B2B» é a de empresas.
func ofertaB2C(o map[string]any) bool {
	switch a := o["audience"].(type) {
	case nil:
		return true
	case string:
		return a == "" || strings.EqualFold(a, "ALL")
	}
	return false
}
