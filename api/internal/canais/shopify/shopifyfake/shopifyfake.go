// Package shopifyfake é a Shopify de mentira: um servidor HTTP (httptest) que fala os mesmos caminhos, o mesmo formato de resposta, a
// mesma troca de token (expirável, com refresh que gira) e a mesma assinatura de avisos (X-Shopify-Hmac-SHA256, base64) da Shopify, mais
// o Mundo que o adapta à suíte de contrato. Serve aos testes do conector e do service e, como processo (api/cmd/shopifyfake), ao E2E.
// Nunca é registrado em produção: a API recusa as variáveis que apontam para ele quando NITROUS_ENV=prod.
//
// A GraphQL é atendida por nome de operação (operationName), não por interpretação da consulta: o conector sempre nomeia as suas.
package shopifyfake

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/fakeestado"
	"nitrous/api/internal/canais/shopify"
	"nitrous/api/internal/platform/falsos"
	psegredo "nitrous/api/internal/platform/segredo"
)

const (
	// ClientID e ClientSecret são os do aplicativo de mentira.
	ClientID     = "shopify-client-id-falso"
	ClientSecret = "segredo-do-aplicativo-shopify-falso"
	// AvisosURL é o endereço do receptor de avisos que o conector cadastra em cada loja.
	AvisosURL = "https://api.nitrous.test/v1/canais/avisos/shopify"
	// CodigoValido é o código de autorização aceito (o conector o junta à loja: «code|loja»).
	CodigoValido = "shopify-codigo-valido"
	// LojaPadrao é a loja que o código autoriza.
	LojaPadrao = "loja-teste.myshopify.com"
	// Local é o id global do único local de estoque da loja falsa.
	Local = "gid://shopify/Location/1"

	escopos = "read_orders,write_products,write_inventory,read_locations"
)

type variacaoFalsa struct {
	ID      string
	SKU     string
	Qtd     int
	Preco   decimal.Decimal
	Rastrea bool
}

type produtoFalso struct {
	ID        string
	Titulo    string
	Estado    string
	Implicita bool
	Vars      []*variacaoFalsa
}

type pedidoFalso struct {
	fakeestado.Registro
	Desconto  decimal.Decimal
	Atributos map[string]string
}

func novoPedido(p conector.PedidoCanal) *pedidoFalso {
	return &pedidoFalso{Registro: fakeestado.NovoRegistro(p)}
}

type avisoFalso struct{ Topico, URI string }

// Servidor é o estado da Shopify falsa. Os métodos de cenário podem ser chamados de qualquer goroutine.
type Servidor struct {
	*httptest.Server

	falsos.Limite        // limite de chamadas (429)
	falsos.FalhasSimples // falha e recusa programadas
	mu                   sync.Mutex
	seq                  int
	tokens               map[string]string // token de acesso -> loja
	refresh              map[string]string // refresh token (uso único) -> loja
	loja                 string
	moeda                string
	produtos             map[string]*produtoFalso
	ordemProd            []string
	pedidos              fakeestado.Pedidos[*pedidoFalso]
	avisos               []avisoFalso
	throttle             int // próximas chamadas respondem 200 com erro THROTTLED
	chamadas             map[string]int
	porPagina            int
	variPorPag           int
	escopos              string
	baldeMax             float64
	baldeDisp            float64
	baldeTaxa            float64
	chaves               []string
}

// Novo sobe o servidor falso (feche com Close).
func Novo() *Servidor {
	s := &Servidor{tokens: map[string]string{}, refresh: map[string]string{}, loja: LojaPadrao, moeda: "BRL", produtos: map[string]*produtoFalso{},
		chamadas: map[string]int{}, porPagina: 2, variPorPag: 20, escopos: escopos, baldeMax: 1000, baldeDisp: 1000, baldeTaxa: 50}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /{loja}/admin/oauth/access_token", s.token)
	mux.HandleFunc("POST /{loja}/admin/api/{versao}/graphql.json", s.graphql)
	s.Server = httptest.NewServer(mux)
	return s
}

// ---------- cenário ----------

// DefinirLoja muda a loja que o código identifica.
func (s *Servidor) DefinirLoja(dominio string) { s.mu.Lock(); s.loja = dominio; s.mu.Unlock() }

// DefinirMoeda muda a moeda da loja (o conector só aceita BRL).
func (s *Servidor) DefinirMoeda(m string) { s.mu.Lock(); s.moeda = m; s.mu.Unlock() }

// DefinirEscopos muda as permissões que a autorização concede (separadas por vírgula).
func (s *Servidor) DefinirEscopos(e string) { s.mu.Lock(); s.escopos = e; s.mu.Unlock() }

// DefinirBalde muda o balde de pontos informado em extensions.cost.throttleStatus de toda resposta.
func (s *Servidor) DefinirBalde(maximo, disponivel, taxa float64) {
	s.mu.Lock()
	s.baldeMax, s.baldeDisp, s.baldeTaxa = maximo, disponivel, taxa
	s.mu.Unlock()
}

// ThrottleProximas faz as n próximas chamadas GraphQL responderem 200 com o erro THROTTLED (como a Shopify faz).
func (s *Servidor) ThrottleProximas(n int) { s.mu.Lock(); s.throttle = n; s.mu.Unlock() }

// VariacoesPorPagina limita as variações devolvidas por produto (o resto vem pela consulta de continuação).
func (s *Servidor) VariacoesPorPagina(n int) { s.mu.Lock(); s.variPorPag = n; s.mu.Unlock() }

func (s *Servidor) Loja() string { s.mu.Lock(); defer s.mu.Unlock(); return s.loja }

// Chamadas conta as chamadas por operação («token», «Produtos», «Estoque», «Aviso»…).
func (s *Servidor) Chamadas(op string) int { s.mu.Lock(); defer s.mu.Unlock(); return s.chamadas[op] }

// Avisos devolve as assinaturas de webhook cadastradas («TOPICO uri»).
func (s *Servidor) Avisos() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, w := range s.avisos {
		out = append(out, w.Topico+" "+w.URI)
	}
	return out
}

// ChavesIdempotencia devolve as chaves @idempotent recebidas nas atualizações de estoque.
func (s *Servidor) ChavesIdempotencia() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.chaves...)
}

// DesligarRastreio faz o controle de estoque da variação começar desligado (o conector liga antes de gravar).
func (s *Servidor) DesligarRastreio(produto, variacao string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.produtos[produto]; ok {
		for _, v := range p.Vars {
			if v.ID == variacao {
				v.Rastrea = false
			}
		}
	}
}

func (s *Servidor) AdicionarAnuncio(a conector.Anuncio) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := &produtoFalso{ID: a.ExtID, Titulo: a.Titulo, Estado: a.Estado}
	if len(a.Variacoes) == 0 {
		p.Implicita = true
		p.Vars = []*variacaoFalsa{{ID: a.ExtID + "00", SKU: a.SKU, Qtd: a.Qtd, Preco: a.Preco, Rastrea: true}}
	}
	for _, v := range a.Variacoes {
		p.Vars = append(p.Vars, &variacaoFalsa{ID: v.ExtID, SKU: v.SKU, Qtd: v.Qtd, Preco: a.Preco, Rastrea: true})
	}
	if _, ok := s.produtos[a.ExtID]; !ok {
		s.ordemProd = append(s.ordemProd, a.ExtID)
	}
	s.produtos[a.ExtID] = p
}

// AdicionarPedido cria (ou troca) um pedido; o instante de atualização é o de criação, quando informado.
func (s *Servidor) AdicionarPedido(p conector.PedidoCanal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pedidos.AdicionarAgora(p, novoPedido)
}

// DefinirDesconto põe um desconto (cupom) no pedido: o total das mercadorias cai.
func (s *Servidor) DefinirDesconto(pedido string, d decimal.Decimal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.pedidos.Obter(pedido); ok {
		p.Desconto = d
	}
}

// DefinirAtributo põe um atributo no pedido (documento do cliente: «cpf», «cnpj»).
func (s *Servidor) DefinirAtributo(pedido, chave, valor string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.pedidos.Obter(pedido); ok {
		if p.Atributos == nil {
			p.Atributos = map[string]string{}
		}
		p.Atributos[chave] = valor
	}
}

// MudarStatus muda o status (neutro) de um pedido já existente e marca a hora da alteração.
func (s *Servidor) MudarStatus(pedido, status string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pedidos.MudarStatus(pedido, status)
}

// RevogarTokens apaga os tokens de acesso e de renovação (o vendedor desinstalou o aplicativo).
func (s *Servidor) RevogarTokens() {
	s.mu.Lock()
	s.tokens, s.refresh = map[string]string{}, map[string]string{}
	s.mu.Unlock()
}

// Anuncio devolve o produto como o canal o vê agora (no formato neutro).
func (s *Servidor) Anuncio(id string) (conector.Anuncio, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.produtos[id]
	if !ok {
		return conector.Anuncio{}, false
	}
	a := conector.Anuncio{ExtID: p.ID, Titulo: p.Titulo, Estado: p.Estado}
	if p.Implicita {
		v := p.Vars[0]
		a.SKU, a.Qtd, a.Preco = v.SKU, v.Qtd, v.Preco
		return a, true
	}
	for _, v := range p.Vars {
		a.Variacoes = append(a.Variacoes, conector.Variacao{ExtID: v.ID, SKU: v.SKU, Qtd: v.Qtd})
		a.Preco = v.Preco
	}
	return a, true
}

// ---------- servidor ----------

// token atende a troca do código (expiring=1 obrigatório, como para apps novos) e a renovação (o refresh token gira).
func (s *Servidor) token(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chamadas["token"]++
	b, _ := io.ReadAll(r.Body)
	f, err := url.ParseQuery(string(b))
	if err != nil || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		falsos.JSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request"})
		return
	}
	loja := r.PathValue("loja")
	if f.Get("client_id") != ClientID || f.Get("client_secret") != ClientSecret {
		falsos.JSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_client"})
		return
	}
	if f.Get("grant_type") == "refresh_token" {
		l, ok := s.refresh[f.Get("refresh_token")]
		if !ok || l != loja {
			falsos.JSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_request"})
			return
		}
		delete(s.refresh, f.Get("refresh_token"))
		s.emitir(w, loja)
		return
	}
	if f.Get("code") != CodigoValido || f.Get("expiring") != "1" || loja != s.loja {
		falsos.JSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request", "error_description": "invalid code"})
		return
	}
	s.emitir(w, loja)
}

func (s *Servidor) emitir(w http.ResponseWriter, loja string) {
	s.seq++
	acc, ref := fmt.Sprintf("shpat_%06d_%s", s.seq, strings.TrimSuffix(loja, ".myshopify.com")), fmt.Sprintf("shprt_%06d_%s", s.seq, strings.TrimSuffix(loja, ".myshopify.com"))
	s.tokens[acc], s.refresh[ref] = loja, loja
	falsos.JSON(w, http.StatusOK, map[string]any{"access_token": acc, "scope": s.escopos, "expires_in": 3600, "refresh_token": ref, "refresh_token_expires_in": 7776000})
}

type pedidoGraphQL struct {
	Query         string         `json:"query"`
	OperationName string         `json:"operationName"`
	Variables     map[string]any `json:"variables"`
}

func (s *Servidor) extensoes() map[string]any {
	return map[string]any{"cost": map[string]any{"requestedQueryCost": 10, "actualQueryCost": 8, "throttleStatus": map[string]any{
		"maximumAvailable": s.baldeMax, "currentlyAvailable": s.baldeDisp, "restoreRate": s.baldeTaxa}}}
}

// segundosComFracao formata o Retry-After como a Shopify: segundos com fração (ex.: 1.5).
func segundosComFracao(d time.Duration) string { return strconv.FormatFloat(d.Seconds(), 'f', -1, 64) }

func (s *Servidor) graphql(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := io.ReadAll(r.Body)
	var in pedidoGraphQL
	if json.Unmarshal(b, &in) != nil || in.OperationName == "" {
		falsos.JSON(w, http.StatusBadRequest, map[string]any{"errors": []any{map[string]any{"message": "corpo inválido"}}})
		return
	}
	s.chamadas[in.OperationName]++
	if s.Responder(w, falsos.RetryAfter(segundosComFracao)) {
		falsos.JSON(w, http.StatusTooManyRequests, map[string]any{"errors": "Throttled"})
		return
	}
	if _, falhou := s.Falhar(); falhou {
		falsos.JSON(w, http.StatusServiceUnavailable, map[string]any{"errors": "Service Unavailable"})
		return
	}
	loja := r.PathValue("loja")
	if l, ok := s.tokens[r.Header.Get("X-Shopify-Access-Token")]; !ok || l != loja || loja != s.loja {
		falsos.JSON(w, http.StatusUnauthorized, map[string]any{"errors": "[API] Invalid API key or access token (unrecognized login or wrong password)"})
		return
	}
	if s.throttle > 0 {
		s.throttle--
		ext := s.extensoes()
		ext["cost"].(map[string]any)["requestedQueryCost"] = 600
		falsos.JSON(w, http.StatusOK, map[string]any{"errors": []any{map[string]any{"message": "Throttled", "extensions": map[string]any{"code": "THROTTLED", "documentation": "https://shopify.dev/api/usage/rate-limits"}}}, "extensions": ext})
		return
	}
	dados, erro := s.operacao(in)
	if erro != "" {
		falsos.JSON(w, http.StatusOK, map[string]any{"errors": []any{map[string]any{"message": erro, "extensions": map[string]any{"code": "BAD_REQUEST"}}}, "extensions": s.extensoes()})
		return
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"data": dados, "extensions": s.extensoes()})
}

func gid(tipo, id string) string { return "gid://shopify/" + tipo + "/" + id }
func num(g string) string {
	if i := strings.LastIndex(g, "/"); i >= 0 {
		return g[i+1:]
	}
	return g
}

func (s *Servidor) userErros(msg string) map[string]any {
	return map[string]any{"userErrors": []any{map[string]any{"field": []string{"input"}, "message": msg}}}
}

// operacao atende uma operação GraphQL pelo nome; devolve o «data» ou um erro de protocolo.
func (s *Servidor) operacao(in pedidoGraphQL) (any, string) {
	v := in.Variables
	str := func(k string) string { x, _ := v[k].(string); return x }
	switch in.OperationName {
	case "Loja":
		return map[string]any{"shop": map[string]any{"name": "LOJA SHOPIFY " + s.loja, "currencyCode": s.moeda, "myshopifyDomain": s.loja}}, ""
	case "Locais":
		return map[string]any{"locations": map[string]any{"nodes": []any{map[string]any{"id": Local, "isActive": true, "fulfillsOnlineOrders": true}}}}, ""
	case "Avisos":
		nos := []any{}
		for _, a := range s.avisos {
			nos = append(nos, map[string]any{"topic": a.Topico, "uri": a.URI})
		}
		return map[string]any{"webhookSubscriptions": map[string]any{"nodes": nos}}, ""
	case "Aviso":
		sub, _ := v["sub"].(map[string]any)
		uri, _ := sub["uri"].(string)
		topico := str("topic")
		if !strings.HasPrefix(uri, "https://") {
			return map[string]any{"webhookSubscriptionCreate": s.userErros("Address is invalid")}, ""
		}
		for _, a := range s.avisos {
			if a.Topico == topico && a.URI == uri {
				return map[string]any{"webhookSubscriptionCreate": s.userErros("Address for this topic has already been taken")}, ""
			}
		}
		s.avisos = append(s.avisos, avisoFalso{topico, uri})
		return map[string]any{"webhookSubscriptionCreate": map[string]any{"userErrors": []any{}}}, ""
	case "Produtos":
		return s.listaProdutos(v), ""
	case "Produto":
		p, ok := s.produtos[num(str("id"))]
		if !ok {
			return map[string]any{"product": nil}, ""
		}
		return map[string]any{"product": s.produtoJSON(p, 0)}, ""
	case "Variantes":
		p, ok := s.produtos[num(str("id"))]
		if !ok {
			return map[string]any{"product": nil}, ""
		}
		de := 0
		if c := str("c"); strings.HasPrefix(c, "v:") {
			de, _ = strconv.Atoi(c[2:])
		}
		return map[string]any{"product": map[string]any{"variants": s.variacoesJSON(p, de, min(50, len(p.Vars)-de))}}, ""
	case "VariacaoUnica":
		p, ok := s.produtos[num(str("id"))]
		if !ok {
			return map[string]any{"product": nil}, ""
		}
		nos := []any{}
		for i, va := range p.Vars {
			if i < 2 {
				nos = append(nos, map[string]any{"id": gid("ProductVariant", va.ID), "inventoryItem": map[string]any{"id": gid("InventoryItem", va.ID), "tracked": va.Rastrea}})
			}
		}
		return map[string]any{"product": map[string]any{"variants": map[string]any{"nodes": nos}}}, ""
	case "Variacao":
		id := num(str("id"))
		for _, p := range s.produtos {
			for _, va := range p.Vars {
				if va.ID == id {
					return map[string]any{"productVariant": map[string]any{"id": gid("ProductVariant", va.ID), "inventoryItem": map[string]any{"id": gid("InventoryItem", va.ID), "tracked": va.Rastrea}}}, ""
				}
			}
		}
		return map[string]any{"productVariant": nil}, ""
	case "Rastrear":
		id := num(str("id"))
		for _, p := range s.produtos {
			for _, va := range p.Vars {
				if va.ID == id {
					va.Rastrea = true
				}
			}
		}
		return map[string]any{"inventoryItemUpdate": map[string]any{"userErrors": []any{}}}, ""
	case "Estoque":
		if !strings.Contains(in.Query, "@idempotent") || str("chave") == "" {
			return nil, "inventorySetQuantities exige @idempotent(key:)"
		}
		if m := s.Recusada(); m != "" {
			return map[string]any{"inventorySetQuantities": s.userErros(m)}, ""
		}
		entrada, _ := v["input"].(map[string]any)
		qs, _ := entrada["quantities"].([]any)
		if len(qs) != 1 || entrada["name"] != "available" {
			return map[string]any{"inventorySetQuantities": s.userErros("quantities inválidas")}, ""
		}
		q, _ := qs[0].(map[string]any)
		if _, tem := q["changeFromQuantity"]; !tem {
			return nil, "changeFromQuantity é obrigatório"
		}
		va := s.variacao(num(fmt.Sprint(q["inventoryItemId"])))
		qtd, _ := q["quantity"].(float64)
		if va == nil || q["locationId"] != Local {
			return map[string]any{"inventorySetQuantities": s.userErros("item ou local inexistente")}, ""
		}
		if !va.Rastrea {
			return map[string]any{"inventorySetQuantities": s.userErros("The item is not stocked at the location")}, ""
		}
		va.Qtd = int(qtd)
		s.chaves = append(s.chaves, str("chave"))
		return map[string]any{"inventorySetQuantities": map[string]any{"userErrors": []any{}}}, ""
	case "Preco":
		if m := s.Recusada(); m != "" {
			return map[string]any{"productVariantsBulkUpdate": s.userErros(m)}, ""
		}
		p := s.produtos[num(str("produto"))]
		lista, _ := v["variantes"].([]any)
		if p == nil || len(lista) == 0 {
			return map[string]any{"productVariantsBulkUpdate": s.userErros("Product does not exist")}, ""
		}
		for _, it := range lista {
			m, _ := it.(map[string]any)
			va := s.variacao(num(fmt.Sprint(m["id"])))
			pr, _ := m["price"].(string)
			d, err := decimal.NewFromString(pr)
			if va == nil || err != nil {
				return map[string]any{"productVariantsBulkUpdate": s.userErros("Variant or price invalid")}, ""
			}
			va.Preco = d
		}
		return map[string]any{"productVariantsBulkUpdate": map[string]any{"userErrors": []any{}}}, ""
	case "Pedidos":
		return s.listaPedidos(v)
	case "Pedido":
		p, ok := s.pedidos.Obter(num(str("id")))
		if !ok {
			return map[string]any{"order": nil}, ""
		}
		return map[string]any{"order": s.pedidoJSON(p, true)}, ""
	}
	return nil, "operação desconhecida: " + in.OperationName
}

func (s *Servidor) variacao(id string) *variacaoFalsa {
	for _, p := range s.produtos {
		for _, va := range p.Vars {
			if va.ID == id {
				return va
			}
		}
	}
	return nil
}

// ---------- produtos ----------

func (s *Servidor) variacoesJSON(p *produtoFalso, de, n int) map[string]any {
	nos := []any{}
	ate := min(de+n, len(p.Vars))
	for _, va := range p.Vars[de:ate] {
		nos = append(nos, map[string]any{"id": gid("ProductVariant", va.ID), "sku": va.SKU, "price": va.Preco.StringFixed(2), "inventoryItem": map[string]any{
			"id": gid("InventoryItem", va.ID), "tracked": va.Rastrea, "inventoryLevel": map[string]any{"quantities": []any{map[string]any{"name": "available", "quantity": va.Qtd}}}}})
	}
	return map[string]any{"pageInfo": map[string]any{"hasNextPage": ate < len(p.Vars), "endCursor": "v:" + strconv.Itoa(ate)}, "nodes": nos}
}

func (s *Servidor) produtoJSON(p *produtoFalso, _ int) map[string]any {
	status := map[string]string{"pausado": "DRAFT", "encerrado": "ARCHIVED"}[p.Estado]
	if status == "" {
		status = "ACTIVE"
	}
	return map[string]any{"id": gid("Product", p.ID), "title": p.Titulo, "status": status, "onlineStoreUrl": "https://loja-falsa.example/products/" + p.ID, "variants": s.variacoesJSON(p, 0, s.variPorPag)}
}

func cursorIndice(v map[string]any) int {
	c, _ := v["c"].(string)
	i, _ := strconv.Atoi(strings.TrimPrefix(c, "i:"))
	return i
}

func (s *Servidor) listaProdutos(v map[string]any) map[string]any {
	de := cursorIndice(v)
	ate := min(de+s.porPagina, len(s.ordemProd))
	if de > len(s.ordemProd) {
		de = len(s.ordemProd)
	}
	nos := []any{}
	for _, id := range s.ordemProd[de:ate] {
		nos = append(nos, s.produtoJSON(s.produtos[id], 0))
	}
	return map[string]any{"products": map[string]any{"pageInfo": map[string]any{"hasNextPage": ate < len(s.ordemProd), "endCursor": "i:" + strconv.Itoa(ate)}, "nodes": nos}}
}

// ---------- pedidos ----------

// estados traduz o status neutro para (financeiro, envio, cancelado) da Shopify.
func estados(neutro string) (string, string, bool) {
	switch neutro {
	case "aguardando_pagamento":
		return "PENDING", "UNFULFILLED", false
	case "confirmado":
		return "AUTHORIZED", "UNFULFILLED", false
	case "pago_parcial":
		return "PARTIALLY_PAID", "UNFULFILLED", false
	case "pronto_envio":
		return "PAID", "IN_PROGRESS", false
	case "enviado", "entregue":
		return "PAID", "FULFILLED", false
	case "cancelado":
		return "VOIDED", "UNFULFILLED", true
	case "invalido":
		return "EXPIRED", "UNFULFILLED", false
	case "devolucao":
		return "REFUNDED", "FULFILLED", false
	}
	return "PAID", "UNFULFILLED", false // pago e os status que só a Shopee conhece
}

func dinheiroJSON(d decimal.Decimal) map[string]any {
	return map[string]any{"shopMoney": map[string]any{"amount": d.StringFixed(2), "currencyCode": "BRL"}}
}

func (s *Servidor) pedidoJSON(p *pedidoFalso, completo bool) map[string]any {
	itens := []any{}
	var sub decimal.Decimal
	for _, i := range p.Itens {
		sub = sub.Add(i.Preco.Mul(decimal.NewFromInt(int64(i.Qtd))))
		var variacao any
		if i.VariacaoExtID != "" {
			variacao = map[string]any{"id": gid("ProductVariant", i.VariacaoExtID)}
		} else if pr, ok := s.produtos[i.AnuncioExtID]; ok && len(pr.Vars) > 0 {
			variacao = map[string]any{"id": gid("ProductVariant", pr.Vars[0].ID)}
		}
		itens = append(itens, map[string]any{"title": i.Titulo, "sku": i.SKU, "quantity": i.Qtd, "originalUnitPriceSet": dinheiroJSON(i.Preco), "variant": variacao,
			"product": map[string]any{"id": gid("Product", i.AnuncioExtID)}})
	}
	fin, envio, cancelado := estados(p.Status)
	m := map[string]any{"id": gid("Order", p.ExtID), "name": "#" + p.ExtID, "createdAt": p.CriadoEm.UTC().Format(time.RFC3339), "processedAt": p.CriadoEm.UTC().Format(time.RFC3339),
		"cancelledAt": nil, "cancelReason": nil, "displayFinancialStatus": fin, "displayFulfillmentStatus": envio,
		"totalDiscountsSet": dinheiroJSON(p.Desconto), "totalShippingPriceSet": dinheiroJSON(p.Frete),
		"totalPriceSet": dinheiroJSON(decimal.Max(sub.Sub(p.Desconto), decimal.Zero).Add(p.Frete)), "lineItems": map[string]any{"nodes": itens}, "fulfillments": []any{}}
	if p.ExtEnvioID != "" {
		m["fulfillments"] = []any{map[string]any{"trackingInfo": []any{map[string]any{"number": p.ExtEnvioID}}}}
	}
	if !p.PagoEm.IsZero() {
		m["processedAt"] = p.PagoEm.UTC().Format(time.RFC3339)
	}
	if cancelado {
		m["cancelledAt"], m["cancelReason"] = p.Atualizado.UTC().Format(time.RFC3339), "CUSTOMER"
	}
	if completo {
		c := p.Cliente
		attrs := []any{}
		keys := make([]string, 0, len(p.Atributos))
		for k := range p.Atributos {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			attrs = append(attrs, map[string]any{"key": k, "value": p.Atributos[k]})
		}
		if c.Documento != "" {
			attrs = append(attrs, map[string]any{"key": "CPF", "value": c.Documento})
		}
		m["email"], m["phone"], m["customAttributes"] = c.Email, c.Telefone, attrs
		m["customer"] = map[string]any{"displayName": c.Nome}
		m["shippingAddress"] = map[string]any{"name": c.Nome, "address1": strings.TrimSpace(c.Endereco.Logradouro + ", " + c.Endereco.Numero), "address2": c.Endereco.Complemento,
			"city": c.Endereco.Cidade, "provinceCode": c.Endereco.UF, "zip": c.Endereco.CEP, "phone": c.Telefone}
	}
	return m
}

func (s *Servidor) listaPedidos(v map[string]any) (any, string) {
	var desde time.Time
	if q, _ := v["q"].(string); q != "" {
		q = strings.Trim(strings.TrimPrefix(q, "updated_at:>="), "'")
		t, err := time.Parse(time.RFC3339, q)
		if err != nil {
			return nil, "query inválida"
		}
		desde = t
	}
	var ids []*pedidoFalso
	for _, id := range s.pedidos.Ordem() {
		if p, _ := s.pedidos.Obter(id); !p.Atualizado.Before(desde) {
			ids = append(ids, p)
		}
	}
	de := min(cursorIndice(v), len(ids))
	ate := min(de+s.porPagina, len(ids))
	nos := []any{}
	for _, p := range ids[de:ate] {
		nos = append(nos, s.pedidoJSON(p, false))
	}
	return map[string]any{"orders": map[string]any{"pageInfo": map[string]any{"hasNextPage": ate < len(ids), "endCursor": "i:" + strconv.Itoa(ate)}, "nodes": nos}}, ""
}

// ---------- Mundo (suíte de contrato) ----------

type Mundo struct{ *Servidor }

func NovoMundo() *Mundo { return &Mundo{Novo()} }

func (m *Mundo) Codigo() string         { return CodigoValido + "|" + m.Loja() }
func (m *Mundo) CodigoInvalido() string { return "codigo-ruim|" + m.Loja() }
func (m *Mundo) Vendedor() conector.ContaExterna {
	return conector.ContaExterna{ID: m.Loja(), Tipo: "PJ"}
}
func (m *Mundo) SemearAnuncios(as []conector.Anuncio) {
	fakeestado.Semear(&m.mu, func() { m.produtos, m.ordemProd = map[string]*produtoFalso{}, nil }, m.AdicionarAnuncio, as)
}
func (m *Mundo) SemearPedidos(ps []conector.PedidoCanal) {
	fakeestado.Semear(&m.mu, m.pedidos.Zerar, m.AdicionarPedido, ps)
}

// ChaveDaNota: a Shopify não recebe a nota.
func (m *Mundo) ChaveDaNota(string) string { return "" }

// Aviso monta um webhook de pedido assinado como a Shopify assina.
func (m *Mundo) Aviso(extConta, _ string, recurso, _ string) ([]byte, http.Header) {
	return Aviso(extConta, "orders/create", recurso, ClientSecret)
}

// AvisoAdulterado é um aviso assinado com outro segredo.
func (m *Mundo) AvisoAdulterado() ([]byte, http.Header) {
	return Aviso(m.Loja(), "orders/create", "P1", "outro-segredo")
}
func (m *Mundo) Fechar() { m.Server.Close() }

var (
	entregaMu  sync.Mutex
	entregaSeq int
)

func proximaEntrega() string {
	entregaMu.Lock()
	defer entregaMu.Unlock()
	entregaSeq++
	return fmt.Sprintf("entrega-%06d", entregaSeq)
}

// Aviso monta o corpo e os cabeçalhos de um webhook de pedido da Shopify assinado com o segredo dado.
func Aviso(loja, topico, id, segredo string) ([]byte, http.Header) {
	corpo := map[string]any{"admin_graphql_api_id": gid("Order", id)}
	if n, err := strconv.ParseInt(id, 10, 64); err == nil {
		corpo["id"] = n
	} else {
		corpo["id"] = id
	}
	b, _ := json.Marshal(corpo)
	return b, AvisoCabecalhos(loja, topico, b, segredo)
}

// AvisoCabecalhos assina um corpo qualquer (os webhooks de privacidade e o app/uninstalled têm outro formato) como a Shopify assina.
func AvisoCabecalhos(loja, topico string, corpo []byte, segredo string) http.Header {
	return http.Header{shopifyHmac: {shopify.AssinaturaAviso(segredo, corpo)}, "X-Shopify-Topic": {topico}, "X-Shopify-Shop-Domain": {loja},
		"X-Shopify-Webhook-Id": {proximaEntrega()}, "X-Shopify-Api-Version": {shopify.VersaoAPI}}
}

const shopifyHmac = "X-Shopify-Hmac-Sha256"

// Retorno monta o endereço de retorno da instalação como a Shopify o devolve ao navegador: code, host, shop, state e timestamp, mais o
// hmac (hexadecimal) dos demais parâmetros ordenados.
func Retorno(retorno, loja, code, state, segredo string) string {
	q := url.Values{"code": {code}, "host": {"YWRtaW4uc2hvcGlmeS5jb20vc3RvcmUvbG9qYS10ZXN0ZQ"}, "shop": {loja}, "state": {state}, "timestamp": {strconv.FormatInt(time.Now().Unix(), 10)}}
	chaves := make([]string, 0, len(q))
	for k := range q {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	partes := make([]string, 0, len(chaves))
	for _, k := range chaves {
		partes = append(partes, k+"="+q.Get(k))
	}
	q.Set("hmac", psegredo.HMACHex([]byte(segredo), []byte(strings.Join(partes, "&"))))
	sep := "?"
	if strings.Contains(retorno, "?") {
		sep = "&"
	}
	return retorno + sep + q.Encode()
}
