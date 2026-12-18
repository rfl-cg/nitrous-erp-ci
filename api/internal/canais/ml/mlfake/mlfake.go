// Package mlfake é o Mercado Livre de mentira: um servidor HTTP (httptest) que fala os mesmos caminhos e formatos de resposta
// da API real (os exemplos em testdata/ são a referência do formato), mais o Mundo que o adapta à suíte de contrato. Serve aos
// testes do conector e do service. Nunca é registrado em produção.
package mlfake

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/fakeestado"
	"nitrous/api/internal/platform/falsos"
)

//go:embed testdata/*.json
var fixtures embed.FS

// Fixture devolve um exemplo de resposta do Mercado Livre guardado em testdata (os testes comparam o conector com eles).
func Fixture(nome string) []byte {
	b, err := fixtures.ReadFile("testdata/" + nome)
	if err != nil {
		panic(err)
	}
	return b
}

const (
	// ClientID e ClientSecret são os do aplicativo de mentira.
	ClientID     = "1234567890123456"
	ClientSecret = "segredo-do-app-ml-falso"
	// CodigoValido é o código de autorização que o servidor aceita.
	CodigoValido = "TG-codigo-valido"
)

// Servidor é o estado do Mercado Livre falso. Os métodos de cenário podem ser chamados de qualquer goroutine.
type Servidor struct {
	*httptest.Server

	falsos.Limite        // limite de chamadas (429)
	falsos.FalhasSimples // falha e recusa programadas
	mu                   sync.Mutex
	seq                  int
	acessos              map[string]time.Time // token de acesso válido -> vencimento
	refreshs             map[string]string    // refresh token ainda não usado -> vendedor
	vendedor             string
	tipo                 string // "PJ", "PF" ou "" (sem identificação)
	anuncios             map[string]*conector.Anuncio
	ordemAnun            []string
	pedidos              fakeestado.Pedidos[*fakeestado.Registro]
	semEnvio             map[string]bool
	semCobr              map[string]bool
	chamadas             map[string]int
	refreshes            int
	nfes                 map[string]string // pedido -> chave
	ultimaQ              map[string]string // rota -> última query string
	porPagina            int
	publicacao           *estadoPub
	etq                  etiquetasFake  // CV-10: estado do envio e das etiquetas (etiquetas.go)
	perg                 *perguntasFake // CV-09 (perguntas.go)
}

// Novo sobe o servidor falso (feche com Close).
func Novo() *Servidor {
	s := &Servidor{acessos: map[string]time.Time{}, refreshs: map[string]string{}, vendedor: "1001", tipo: "PJ",
		anuncios: map[string]*conector.Anuncio{}, semEnvio: map[string]bool{}, semCobr: map[string]bool{},
		chamadas: map[string]int{}, nfes: map[string]string{}, ultimaQ: map[string]string{}, porPagina: 2, perg: novasPerguntas()}
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth/token", s.token)
	mux.HandleFunc("/users/me", s.usersMe)
	mux.HandleFunc("/users/", s.itemsSearch)
	mux.HandleFunc("/items", s.multiget)
	mux.HandleFunc("/items/", s.putItem)
	mux.HandleFunc("/orders/search", s.ordersSearch)
	mux.HandleFunc("/orders/", s.orderPorID)
	mux.HandleFunc("/shipments/", s.invoiceData)
	mux.HandleFunc("/categories/", s.categoriaRota)
	mux.HandleFunc("/sites/MLB/domain_discovery/search", s.domainDiscovery)
	mux.HandleFunc("/sites/MLB/listing_prices", s.listingPrices)
	mux.HandleFunc("/pictures/items/upload", s.upload)
	mux.HandleFunc("/shipment_labels", s.shipmentLabels)
	s.registrarPerguntas(mux)
	s.Server = httptest.NewServer(mux)
	return s
}

// ---------- cenário ----------

// DefinirVendedor muda quem o código identifica (id numérico em texto; tipo «PJ», «PF» ou vazio).
func (s *Servidor) DefinirVendedor(id, tipo string) {
	s.mu.Lock()
	s.vendedor, s.tipo = id, tipo
	s.mu.Unlock()
}

// SemCobranca faz /orders/{id}/billing_info do pedido responder 404 (o comprador não informou o documento).
func (s *Servidor) SemCobranca(pedido string) { s.mu.Lock(); s.semCobr[pedido] = true; s.mu.Unlock() }

// SemEnvio faz o pedido não ter envio do Mercado Envios (shipping.id nulo).
func (s *Servidor) SemEnvio(pedido string) { s.mu.Lock(); s.semEnvio[pedido] = true; s.mu.Unlock() }

// Chamadas conta as chamadas por rota («token», «users-me», «items-search», «multiget», «put-item», «orders-search», «order», «invoice»).
func (s *Servidor) Chamadas(rota string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chamadas[rota]
}

// UltimaConsulta devolve a query string da última chamada da rota.
func (s *Servidor) UltimaConsulta(rota string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ultimaQ[rota]
}

func (s *Servidor) Renovacoes() int { s.mu.Lock(); defer s.mu.Unlock(); return s.refreshes }

func (s *Servidor) AdicionarAnuncio(a conector.Anuncio) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.anuncios[a.ExtID]; !ok {
		s.ordemAnun = append(s.ordemAnun, a.ExtID)
	}
	cp := a
	s.anuncios[a.ExtID] = &cp
}

func (s *Servidor) AdicionarPedido(p conector.PedidoCanal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pedidos.Adicionar(p, fakeestado.NovoPedido)
}

func (s *Servidor) RevogarTokens() {
	s.mu.Lock()
	s.acessos, s.refreshs = map[string]time.Time{}, map[string]string{}
	s.mu.Unlock()
}

func (s *Servidor) Anuncio(id string) (conector.Anuncio, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.anuncios[id]
	if !ok {
		return conector.Anuncio{}, false
	}
	cp := *a
	cp.Variacoes = append([]conector.Variacao(nil), a.Variacoes...)
	return cp, true
}

func (s *Servidor) ChaveDaNota(pedido string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nfes[pedido]
}

// ---------- servidor ----------

func erroML(w http.ResponseWriter, status int, erro, msg string) {
	falsos.JSON(w, status, map[string]any{"message": msg, "error": erro, "status": status, "cause": []any{}})
}

// autoriza confere o token e aplica os cenários de falha. Devolve false (e já respondeu) se a chamada não segue.
func (s *Servidor) autoriza(w http.ResponseWriter, r *http.Request, rota string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chamadas[rota]++
	s.ultimaQ[rota] = r.URL.RawQuery
	if s.Responder(w, falsos.RetryAfter(falsos.Segundos)) {
		erroML(w, http.StatusTooManyRequests, "too_many_requests", "Too Many Requests")
		return false
	}
	if _, falhou := s.Falhar(); falhou {
		erroML(w, http.StatusServiceUnavailable, "service_unavailable", "Service Unavailable")
		return false
	}
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if vence, ok := s.acessos[tok]; !ok || !vence.After(time.Now()) {
		falsos.JSON(w, http.StatusUnauthorized, map[string]any{"message": "invalid_token", "error": "not_found", "status": 401})
		return false
	}
	return true
}

func (s *Servidor) novoPar(vendedor string) map[string]any {
	s.seq++
	acc := fmt.Sprintf("APP_USR-%s-%06d-hash%d-%s", ClientID, s.seq, s.seq, vendedor)
	ref := fmt.Sprintf("TG-%06d-%s", s.seq, vendedor)
	s.acessos[acc] = time.Now().Add(6 * time.Hour)
	s.refreshs[ref] = vendedor
	var tok map[string]any
	_ = json.Unmarshal(Fixture("oauth_token.json"), &tok) // o formato é o do exemplo
	tok["access_token"], tok["refresh_token"] = acc, ref
	if n, err := strconv.ParseInt(vendedor, 10, 64); err == nil {
		tok["user_id"] = n
	} else {
		tok["user_id"] = vendedor
	}
	return tok
}

func (s *Servidor) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chamadas["token"]++
	if r.PostForm.Get("client_id") != ClientID || r.PostForm.Get("client_secret") != ClientSecret {
		erroML(w, http.StatusBadRequest, "invalid_client", "invalid client")
		return
	}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		if r.PostForm.Get("code") != CodigoValido || r.PostForm.Get("redirect_uri") == "" {
			falsos.JSON(w, http.StatusBadRequest, Fixture("oauth_erro_invalid_grant.json"))
			return
		}
		falsos.JSON(w, http.StatusOK, s.novoPar(s.vendedor))
	case "refresh_token":
		s.refreshes++
		ref := r.PostForm.Get("refresh_token")
		v, ok := s.refreshs[ref]
		if !ok {
			falsos.JSON(w, http.StatusBadRequest, Fixture("oauth_erro_invalid_grant.json"))
			return
		}
		delete(s.refreshs, ref) // o refresh token só vale uma vez
		falsos.JSON(w, http.StatusOK, s.novoPar(v))
	default:
		erroML(w, http.StatusBadRequest, "unsupported_grant_type", "unsupported grant type")
	}
}

func (s *Servidor) usersMe(w http.ResponseWriter, r *http.Request) {
	if !s.autoriza(w, r, "users-me") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var u map[string]any
	switch s.tipo {
	case "PF":
		_ = json.Unmarshal(Fixture("users_me_pf.json"), &u)
	case "PJ":
		_ = json.Unmarshal(Fixture("users_me_pj.json"), &u)
	default: // sem identificação: a conta não diz se é PF ou PJ
		_ = json.Unmarshal(Fixture("users_me_pj.json"), &u)
		delete(u, "identification")
		delete(u, "company")
	}
	if n, err := strconv.ParseInt(s.vendedor, 10, 64); err == nil {
		u["id"] = n
	} else {
		u["id"] = s.vendedor
	}
	u["nickname"] = "LOJA." + s.vendedor
	falsos.JSON(w, http.StatusOK, u)
}

// ---------- anúncios ----------

func statusML(estado string) string {
	for ml, n := range map[string]string{"active": "ativo", "paused": "pausado", "closed": "encerrado", "under_review": "em_revisao", "inactive": "inativo"} {
		if n == estado {
			return ml
		}
	}
	return estado
}

func numOuTexto(s string) any {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	return s
}

func preco(d decimal.Decimal) json.Number { return json.Number(d.String()) }

// itemJSON monta o anúncio no formato do Mercado Livre (o SKU do item vai em seller_custom_field; o da variação, no atributo
// SELLER_SKU, para o conector provar as duas formas).
func itemJSON(a *conector.Anuncio) map[string]any {
	o := map[string]any{"id": a.ExtID, "title": a.Titulo, "price": preco(a.Preco), "available_quantity": a.Qtd, "status": statusML(a.Estado),
		"permalink": a.Permalink, "attributes": []any{}, "variations": []any{}}
	switch {
	case a.Marcador != "":
		o["seller_custom_field"] = a.Marcador
		if a.SKU != "" {
			o["attributes"] = []any{map[string]any{"id": "SELLER_SKU", "value_name": a.SKU}}
		}
	case a.SKU != "":
		o["seller_custom_field"] = a.SKU
	default:
		o["seller_custom_field"] = nil
	}
	vs := []any{}
	for _, v := range a.Variacoes {
		attrs := []any{}
		if v.SKU != "" {
			attrs = append(attrs, map[string]any{"id": "SELLER_SKU", "value_name": v.SKU})
		}
		vs = append(vs, map[string]any{"id": numOuTexto(v.ExtID), "price": preco(a.Preco), "available_quantity": v.Qtd, "seller_custom_field": nil, "attributes": attrs})
	}
	o["variations"] = vs
	return o
}

func (s *Servidor) itemsSearch(w http.ResponseWriter, r *http.Request) {
	// /users/{id}/items/search
	partes := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/users/"), "/"), "/")
	if len(partes) != 3 || partes[1] != "items" || partes[2] != "search" {
		http.NotFound(w, r)
		return
	}
	if !s.autoriza(w, r, "items-search") {
		return
	}
	if r.URL.Query().Get("seller_custom_field") != "" {
		s.buscaPorSKU(w, r, partes[0])
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if partes[0] != s.vendedor || r.URL.Query().Get("search_type") != "scan" {
		erroML(w, http.StatusBadRequest, "bad_request", "invalid search")
		return
	}
	ini := 0
	if sc := r.URL.Query().Get("scroll_id"); sc != "" {
		n, err := strconv.Atoi(strings.TrimPrefix(sc, "scroll-"))
		if err != nil {
			erroML(w, http.StatusBadRequest, "bad_request", "invalid scroll_id")
			return
		}
		ini = n
	}
	fim := min(ini+s.porPagina, len(s.ordemAnun))
	ids := []string{}
	if ini < len(s.ordemAnun) {
		ids = append(ids, s.ordemAnun[ini:fim]...)
	}
	var out map[string]any
	_ = json.Unmarshal(Fixture("items_search_scan.json"), &out)
	out["seller_id"], out["results"], out["scroll_id"] = partes[0], ids, "scroll-"+strconv.Itoa(fim)
	out["paging"] = map[string]any{"limit": 20, "total": len(s.ordemAnun)}
	falsos.JSON(w, http.StatusOK, out)
}

func (s *Servidor) multiget(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		s.criarItem(w, r)
		return
	}
	if !s.autoriza(w, r, "multiget") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := strings.Split(r.URL.Query().Get("ids"), ",")
	if len(ids) > 20 {
		erroML(w, http.StatusBadRequest, "bad_request", "too many ids (max 20)")
		return
	}
	out := []any{}
	for _, id := range ids {
		if a, ok := s.anuncios[id]; ok {
			out = append(out, map[string]any{"code": 200, "body": itemJSON(a)})
		} else {
			out = append(out, map[string]any{"code": 404, "body": map[string]any{"message": "Item with id " + id + " not found", "error": "not_found", "status": 404, "cause": []any{}}})
		}
	}
	falsos.JSON(w, http.StatusOK, out)
}

func (s *Servidor) putItem(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/items/")
	if r.Method == http.MethodGet {
		if !s.autoriza(w, r, "get-item") {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		a, ok := s.anuncios[id]
		if !ok {
			erroML(w, http.StatusNotFound, "not_found", "Item with id "+id+" not found")
			return
		}
		falsos.JSON(w, http.StatusOK, itemJSON(a))
		return
	}
	if r.Method != http.MethodPut {
		http.NotFound(w, r)
		return
	}
	if !s.autoriza(w, r, "put-item") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.anuncios[id]
	if !ok {
		erroML(w, http.StatusNotFound, "not_found", "Item with id "+id+" not found")
		return
	}
	if motivo := s.Recusada(); motivo != "" {
		var e map[string]any
		_ = json.Unmarshal(Fixture("item_put_erro_preco.json"), &e)
		e["cause"] = []any{map[string]any{"type": "error", "code": "item.invalid", "message": motivo}}
		falsos.JSON(w, http.StatusBadRequest, e)
		return
	}
	b, _ := io.ReadAll(r.Body)
	var in struct {
		Qtd       *int             `json:"available_quantity"`
		Preco     *json.Number     `json:"price"`
		Variacoes []map[string]any `json:"variations"`
	}
	if err := json.Unmarshal(b, &in); err != nil {
		erroML(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	if in.Qtd != nil {
		a.Qtd = *in.Qtd
	}
	if in.Preco != nil {
		p, err := decimal.NewFromString(in.Preco.String())
		if err != nil {
			erroML(w, http.StatusBadRequest, "bad_request", "invalid price")
			return
		}
		a.Preco = p
	}
	enviadas := map[string]bool{}
	for _, v := range in.Variacoes {
		vid := fmt.Sprint(v["id"])
		if f, isF := v["id"].(float64); isF {
			vid = strconv.FormatInt(int64(f), 10)
		}
		achou := false
		for i := range a.Variacoes {
			if a.Variacoes[i].ExtID != vid {
				continue
			}
			achou = true
			enviadas[vid] = true
			if q, ok := v["available_quantity"].(float64); ok {
				a.Variacoes[i].Qtd = int(q)
			}
			if p, ok := v["price"].(float64); ok {
				a.Preco = decimal.NewFromFloat(p)
			}
		}
		if !achou {
			erroML(w, http.StatusBadRequest, "validation_error", "variation "+vid+" not found")
			return
		}
	}
	if len(in.Variacoes) > 0 { // como o Mercado Livre: a variação que fica fora do PUT é apagada
		var mantidas []conector.Variacao
		for _, v := range a.Variacoes {
			if enviadas[v.ExtID] {
				mantidas = append(mantidas, v)
			}
		}
		a.Variacoes = mantidas
	}
	falsos.JSON(w, http.StatusOK, itemJSON(a))
}

// ---------- pedidos ----------

var statusPedidoML = map[string]string{"pago": "paid", "confirmado": "confirmed", "aguardando_pagamento": "payment_required", "pago_parcial": "partially_paid", "cancelado": "cancelled", "invalido": "invalid"}

func (s *Servidor) pedidoJSON(p conector.PedidoCanal) map[string]any {
	var o map[string]any
	_ = json.Unmarshal(Fixture("order.json"), &o) // o formato é o do exemplo
	st := p.Status
	if v, ok := statusPedidoML[st]; ok {
		st = v
	}
	o["id"], o["status"], o["total_amount"] = numOuTexto(p.ExtID), st, preco(p.Total)
	o["date_created"] = p.CriadoEm.UTC().Format("2006-01-02T15:04:05.000-07:00")
	o["last_updated"] = o["date_created"]
	if p.ExtPackID != "" {
		o["pack_id"] = numOuTexto(p.ExtPackID)
	} else {
		o["pack_id"] = nil
	}
	o["buyer"] = map[string]any{"id": 555000111, "nickname": p.Comprador}
	itens := []any{}
	for _, i := range p.Itens {
		var vid any
		if i.VariacaoExtID != "" {
			vid = numOuTexto(i.VariacaoExtID)
		}
		itens = append(itens, map[string]any{"item": map[string]any{"id": i.AnuncioExtID, "title": "Item " + i.AnuncioExtID, "variation_id": vid, "seller_sku": i.SKU, "seller_custom_field": nil},
			"quantity": i.Qtd, "unit_price": preco(i.Preco), "full_unit_price": preco(i.Preco), "sale_fee": preco(taxaPorUnidade(p, i))})
	}
	o["order_items"] = itens
	var pagId any = 8000001
	if len(p.PagamentoIDs) > 0 {
		pagId = numOuTexto(p.PagamentoIDs[0])
	}
	pg := map[string]any{"id": pagId, "status": "approved", "transaction_amount": preco(p.Total), "total_paid_amount": preco(p.Total.Add(p.Frete)), "shipping_cost": preco(p.Frete)}
	if !p.PagoEm.IsZero() {
		pg["date_approved"] = p.PagoEm.UTC().Format("2006-01-02T15:04:05.000-07:00")
	}
	o["payments"] = []any{pg}
	if p.MotivoCancel != "" {
		o["cancel_detail"] = map[string]any{"reason": p.MotivoCancel}
	}
	if s.semEnvio[p.ExtID] {
		o["shipping"] = map[string]any{"id": nil}
	} else {
		o["shipping"] = map[string]any{"id": numOuTexto("S" + p.ExtID)}
	}
	return o
}

// taxaPorUnidade reparte a comissão do pedido pelas unidades (proporcional ao valor da linha) para o sale_fee.
func taxaPorUnidade(p conector.PedidoCanal, i conector.ItemPedido) decimal.Decimal {
	if !p.Comissao.IsPositive() || !p.Total.IsPositive() || i.Qtd == 0 {
		return decimal.Zero
	}
	linha := i.Preco.Mul(decimal.NewFromInt(int64(i.Qtd)))
	return p.Comissao.Mul(linha).Div(p.Total).Div(decimal.NewFromInt(int64(i.Qtd))).Round(4)
}

func (s *Servidor) ordersSearch(w http.ResponseWriter, r *http.Request) {
	if !s.autoriza(w, r, "orders-search") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	q := r.URL.Query()
	if q.Get("seller") != s.vendedor {
		erroML(w, http.StatusBadRequest, "bad_request", "invalid seller")
		return
	}
	var desde time.Time
	if v := q.Get("order.date_last_updated.from"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			erroML(w, http.StatusBadRequest, "bad_request", "invalid date")
			return
		}
		desde = t
	}
	var todos []conector.PedidoCanal
	for _, id := range s.pedidos.Ordem() {
		if p, _ := s.pedidos.Obter(id); !p.CriadoEm.Before(desde) {
			todos = append(todos, p.PedidoCanal)
		}
	}
	ini, _ := strconv.Atoi(q.Get("offset"))
	por := min(s.porPagina, 50)
	fim := min(ini+por, len(todos))
	res := []any{}
	if ini < len(todos) {
		for _, p := range todos[ini:fim] {
			res = append(res, s.pedidoJSON(p))
		}
	}
	var out map[string]any
	_ = json.Unmarshal(Fixture("orders_search.json"), &out)
	out["results"] = res
	out["paging"] = map[string]any{"total": len(todos), "offset": ini, "limit": 50}
	falsos.JSON(w, http.StatusOK, out)
}

func (s *Servidor) orderPorID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/orders/")
	if strings.HasSuffix(id, "/billing_info") && r.Method == http.MethodGet {
		s.cobranca(w, r, strings.TrimSuffix(id, "/billing_info"))
		return
	}
	if id == "" || strings.Contains(id, "/") || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	if !s.autoriza(w, r, "order") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pedidos.Obter(id)
	if !ok {
		erroML(w, http.StatusNotFound, "not_found", "Order not found")
		return
	}
	falsos.JSON(w, http.StatusOK, s.pedidoJSON(p.PedidoCanal))
}

// GET /orders/{id}/billing_info: documento e nome de quem recebe a nota (formato do exemplo da documentação; confirmar no portal).
func (s *Servidor) cobranca(w http.ResponseWriter, r *http.Request, id string) {
	if !s.autoriza(w, r, "billing") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pedidos.Obter(id)
	if !ok || s.semCobr[id] || p.Cliente.Documento == "" {
		erroML(w, http.StatusNotFound, "not_found", "Billing info not found")
		return
	}
	tipo := "CPF"
	extras := []any{}
	if p.Cliente.Tipo == "PJ" {
		tipo = "CNPJ"
		extras = append(extras, map[string]string{"type": "BUSINESS_NAME", "value": p.Cliente.Nome})
	} else {
		nome, sobre, _ := strings.Cut(p.Cliente.Nome, " ")
		extras = append(extras, map[string]string{"type": "FIRST_NAME", "value": nome}, map[string]string{"type": "LAST_NAME", "value": sobre})
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"billing_info": map[string]any{"doc_type": tipo, "doc_number": p.Cliente.Documento}, "additional_info": extras})
}

// GET /shipments/{id}: endereço de entrega.
func (s *Servidor) envio(w http.ResponseWriter, r *http.Request, id string) {
	if !s.autoriza(w, r, "shipment") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pedidos.Obter(strings.TrimPrefix(id, "S"))
	if !ok {
		erroML(w, http.StatusNotFound, "not_found", "Shipment not found")
		return
	}
	e := p.Cliente.Endereco
	falsos.JSON(w, http.StatusOK, map[string]any{"id": numOuTexto(id), "status": s.etq.status(id), "substatus": s.etq.substatus(id), "receiver_address": map[string]any{"receiver_name": p.Cliente.Nome, "receiver_phone": p.Cliente.Telefone, "zip_code": e.CEP,
		"street_name": e.Logradouro, "street_number": e.Numero, "comment": e.Complemento, "neighborhood": map[string]any{"name": e.Bairro}, "city": map[string]any{"name": e.Cidade}, "state": map[string]any{"id": "BR-" + e.UF}},
		"costs": map[string]any{"senders": preco(p.FreteVendedor)}})
}

// POST /shipments/{id}/invoice_data?siteId=MLB com o XML da NF-e.
func (s *Servidor) invoiceData(w http.ResponseWriter, r *http.Request) {
	partes := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/shipments/"), "/"), "/")
	if len(partes) == 1 && r.Method == http.MethodGet {
		s.envio(w, r, partes[0])
		return
	}
	if len(partes) != 2 || partes[1] != "invoice_data" || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	if !s.autoriza(w, r, "invoice") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.URL.Query().Get("siteId") != "MLB" || !strings.Contains(r.Header.Get("Content-Type"), "xml") {
		erroML(w, http.StatusBadRequest, "bad_request", "siteId and an XML body are required")
		return
	}
	b, _ := io.ReadAll(r.Body)
	if !strings.HasPrefix(strings.TrimSpace(string(b)), "<?xml") {
		erroML(w, http.StatusBadRequest, "invalid_xml", "the XML must start with the XML declaration")
		return
	}
	chave := conector.ChaveNoXML(b)
	if chave == "" {
		erroML(w, http.StatusBadRequest, "invalid_xml", "fiscal key not found in the XML")
		return
	}
	pedido := strings.TrimPrefix(partes[0], "S")
	for ped, ch := range s.nfes {
		if ch == chave && ped != pedido {
			falsos.JSON(w, http.StatusBadRequest, Fixture("invoice_erro_chave_duplicada.json"))
			return
		}
	}
	s.nfes[pedido] = chave
	falsos.JSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

// ---------- Mundo (suíte de contrato) ----------

type Mundo struct{ *Servidor }

func NovoMundo() *Mundo { return &Mundo{Novo()} }

func (m *Mundo) Codigo() string         { return CodigoValido }
func (m *Mundo) CodigoInvalido() string { return "TG-codigo-ruim" }
func (m *Mundo) Vendedor() conector.ContaExterna {
	m.mu.Lock()
	defer m.mu.Unlock()
	return conector.ContaExterna{ID: m.vendedor, Tipo: m.tipo}
}
func (m *Mundo) SemearAnuncios(as []conector.Anuncio) {
	fakeestado.Semear(&m.mu, func() { m.anuncios, m.ordemAnun = map[string]*conector.Anuncio{}, nil }, m.AdicionarAnuncio, as)
}
func (m *Mundo) SemearPedidos(ps []conector.PedidoCanal) {
	fakeestado.Semear(&m.mu, m.pedidos.Zerar, m.AdicionarPedido, ps)
}
func (m *Mundo) ChaveDaNota(p string) string { return m.Servidor.ChaveDaNota(p) }

// Aviso monta a notificação do Mercado Livre (formato de testdata/notificacao_*.json).
func (m *Mundo) Aviso(extConta, topico, recurso, id string) ([]byte, http.Header) {
	var n map[string]any
	nome, caminho := "orders_v2", "/orders/"
	if topico == "anuncios" {
		nome, caminho = "items", "/items/"
	} else if topico != "pedidos" {
		nome, caminho = topico, "/"+topico+"/"
	}
	_ = json.Unmarshal(Fixture("notificacao_orders_v2.json"), &n)
	n["topic"], n["resource"], n["_id"] = nome, caminho+recurso, id
	n["user_id"] = numOuTexto(extConta)
	app, _ := strconv.ParseInt(ClientID, 10, 64)
	n["application_id"] = app
	b, _ := json.Marshal(n)
	return b, http.Header{}
}

// AvisoAdulterado é uma notificação de outro aplicativo (o Mercado Livre não assina o corpo; o application_id é o que dá para conferir).
func (m *Mundo) AvisoAdulterado() ([]byte, http.Header) {
	var n map[string]any
	_ = json.Unmarshal(Fixture("notificacao_orders_v2.json"), &n)
	n["application_id"] = 999
	b, _ := json.Marshal(n)
	return b, http.Header{}
}
func (m *Mundo) Fechar() { m.Server.Close() }
