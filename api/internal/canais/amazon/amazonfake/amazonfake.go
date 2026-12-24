// Package amazonfake é a Amazon de mentira: um servidor HTTP (httptest) que fala os caminhos e os formatos do SP-API que o conector usa
// (conferidos no modelo oficial: ver o cabeçalho do pacote amazon), mais o Mundo que o adapta à suíte de contrato. Serve aos testes do
// conector e do service e ao E2E (cmd/amazonfake). Nunca é registrado em produção. O limite e a falha vêm de platform/falsos; os pedidos, de
// conector/fakeestado.
package amazonfake

import (
	"crypto/md5" //nolint:gosec // o MD5 do conteúdo é o que a Amazon pede
	"encoding/base64"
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

	"nitrous/api/internal/canais/amazon"
	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/fakeestado"
	"nitrous/api/internal/platform/falsos"
)

const (
	// AppID, ClientID e ClientSecret são os do aplicativo de mentira.
	AppID        = "amzn1.sp.solution.falso"
	ClientID     = "amzn1.application-oa2-client.falso"
	ClientSecret = "segredo-do-app-amazon-falso"
	// CodigoValido é o spapi_oauth_code que o servidor aceita.
	CodigoValido = "amazon-codigo-valido"
	// VendedorPadrao é o selling_partner_id que o código autoriza.
	VendedorPadrao = "A1B2C3D4E5F6G7"
)

// Servidor é a Amazon falsa. Os métodos de cenário podem ser chamados de qualquer goroutine.
type Servidor struct {
	*httptest.Server

	falsos.Limite        // limite de chamadas (429)
	falsos.FalhasSimples // falha e recusa programadas
	mu                   sync.Mutex
	anuncios             map[string]*conector.Anuncio
	ordemAnun            []string
	pedidos              fakeestado.Pedidos[*fakeestado.Registro]
	chaves               map[string]string // pedido -> chave da NF-e recebida
	semEnvio             map[string]bool
	chamadas             map[string]int
	porPagina            int
	seq                  int
	acessos              map[string]time.Time // token de acesso válido -> vencimento
	refreshs             map[string]string    // refresh token válido -> vendedor (o LWA não os gira)
	vend                 string
	brasil               bool // o vendedor participa do marketplace do Brasil
	vida                 time.Duration
	refreshes            int
	notas                map[string]string           // pedido -> estado da nota forçado (NOT_REQUIRED…)
	progs                map[string][]string         // pedido -> programas
	taxa                 string                      // x-amzn-RateLimit-Limit do 429
	fba                  map[string]bool             // anúncios que usam o estoque da Amazon
	dono                 map[string]string           // token de acesso -> vendedor para quem foi emitido
	ofertas              map[string][]map[string]any // sku -> purchasable_offer atual (só depois de um PATCH ou de PrecoPromocional)
	descFrete            map[string]decimal.Decimal  // pedido -> desconto de frete no primeiro item
	descontos            map[string]decimal.Decimal  // pedido -> desconto da parcela do produto no primeiro item
	promoSem             map[string]bool             // pedido -> promoção informada sem o valor do desconto
}

// Novo sobe o servidor falso (feche com Close).
func Novo() *Servidor {
	s := &Servidor{anuncios: map[string]*conector.Anuncio{}, chaves: map[string]string{}, semEnvio: map[string]bool{}, chamadas: map[string]int{}, porPagina: 2, acessos: map[string]time.Time{}, refreshs: map[string]string{}, vend: VendedorPadrao, brasil: true,
		vida: time.Hour, notas: map[string]string{}, progs: map[string][]string{}, taxa: "0.5", fba: map[string]bool{}, dono: map[string]string{}, ofertas: map[string][]map[string]any{}, descontos: map[string]decimal.Decimal{}, descFrete: map[string]decimal.Decimal{}, promoSem: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/auth/o2/token", s.token)
	mux.HandleFunc("/sellers/v1/marketplaceParticipations", s.participacoes)
	mux.HandleFunc("/listings/2021-08-01/items/", s.listagens)
	mux.HandleFunc("/orders/2026-01-01/orders", s.pedidosLista)
	mux.HandleFunc("/orders/2026-01-01/orders/", s.pedidoPorID)
	mux.HandleFunc("/fba/outbound/brazil/v0/shipments/", s.nota)
	s.Server = httptest.NewServer(mux)
	return s
}

// ---------- cenário ----------

// DefinirVendedor muda quem o código autoriza e se ele vende no Brasil.
func (s *Servidor) DefinirVendedor(id string, brasil bool) {
	s.mu.Lock()
	s.vend, s.brasil = id, brasil
	s.mu.Unlock()
}

// Vendedor devolve o selling_partner_id que o código autoriza.
func (s *Servidor) Vendedor() string { s.mu.Lock(); defer s.mu.Unlock(); return s.vend }

// ForcarNota faz o pedido ter este estado de nota (NOT_REQUIRED, PROCESSING, ERRORED…).
func (s *Servidor) ForcarNota(pedido, estado string) {
	s.mu.Lock()
	s.notas[pedido] = estado
	s.mu.Unlock()
}

// Programas define os programas do pedido (ex.: INVOICE_BY_AMAZON).
func (s *Servidor) Programas(pedido string, p ...string) {
	s.mu.Lock()
	s.progs[pedido] = p
	s.mu.Unlock()
}

// AnuncioFBA marca o anúncio como de estoque da Amazon (FBA).
func (s *Servidor) AnuncioFBA(sku string) { s.mu.Lock(); s.fba[sku] = true; s.mu.Unlock() }

// PrecoPromocional põe um discounted_price (e um plano de desconto por quantidade e uma oferta B2B) no purchasable_offer do SKU: o que um
// PATCH de preço não pode apagar.
func (s *Servidor) PrecoPromocional(sku string, valor decimal.Decimal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	preco := decimal.Zero
	if a, ok := s.anuncios[sku]; ok {
		preco = a.Preco
	}
	s.ofertas[sku] = []map[string]any{
		{"marketplace_id": amazon.MarketplaceBR, "currency": "BRL", "our_price": []any{map[string]any{"schedule": []any{map[string]any{"value_with_tax": json.Number(preco.StringFixed(2))}}}},
			"discounted_price":       []any{map[string]any{"schedule": []any{map[string]any{"value_with_tax": json.Number(valor.StringFixed(2)), "start_at": "2026-12-01T00:00:00Z", "end_at": "2026-12-31T00:00:00Z"}}}},
			"quantity_discount_plan": []any{map[string]any{"schedule": []any{map[string]any{"levels": []any{map[string]any{"lower_bound": 3, "value": json.Number("0.90")}}}}}}},
		{"marketplace_id": amazon.MarketplaceBR, "currency": "BRL", "audience": "B2B", "our_price": []any{map[string]any{"schedule": []any{map[string]any{"value_with_tax": json.Number("40.00")}}}}},
	}
}

// OfertaAtual devolve o purchasable_offer como a Amazon o guarda (nulo se nunca houve PATCH nem PrecoPromocional).
func (s *Servidor) OfertaAtual(sku string) []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ofertas[sku]
}

// DescontoNoPedido faz o primeiro item do pedido trazer um desconto (parcela do produto) e a promoção aplicada.
func (s *Servidor) DescontoNoPedido(pedido string, valor decimal.Decimal) {
	s.mu.Lock()
	s.descontos[pedido] = valor
	s.mu.Unlock()
}

// DescontoDeFrete faz o primeiro item do pedido trazer um desconto sobre o frete (detalhe SHIPPING do DISCOUNT).
func (s *Servidor) DescontoDeFrete(pedido string, valor decimal.Decimal) {
	s.mu.Lock()
	s.descFrete[pedido] = valor
	s.mu.Unlock()
}

// PromocaoSemValor faz o primeiro item do pedido trazer uma promoção sem o valor do desconto.
func (s *Servidor) PromocaoSemValor(pedido string) {
	s.mu.Lock()
	s.promoSem[pedido] = true
	s.mu.Unlock()
}

// TaxaDoPlano muda o x-amzn-RateLimit-Limit que o 429 informa (requisições por segundo).
func (s *Servidor) TaxaDoPlano(taxa string) { s.mu.Lock(); s.taxa = taxa; s.mu.Unlock() }

func (s *Servidor) Renovacoes() int { s.mu.Lock(); defer s.mu.Unlock(); return s.refreshes }

func (s *Servidor) RevogarTokens() {
	s.mu.Lock()
	s.acessos, s.refreshs = map[string]time.Time{}, map[string]string{}
	s.mu.Unlock()
}

// VencerAcessos faz todos os tokens de acesso emitidos até agora vencerem (o refresh token continua valendo).
func (s *Servidor) VencerAcessos() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.acessos {
		s.acessos[k] = time.Now().Add(-time.Minute)
	}
}

// VidaDoAcesso muda a vida dos tokens de acesso emitidos daqui para frente.
func (s *Servidor) VidaDoAcesso(d time.Duration) { s.mu.Lock(); s.vida = d; s.mu.Unlock() }

// AdicionarAnuncio cadastra (ou troca) um anúncio.
func (s *Servidor) AdicionarAnuncio(a conector.Anuncio) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.anuncios[a.ExtID]; !ok {
		s.ordemAnun = append(s.ordemAnun, a.ExtID)
	}
	cp := a
	cp.Variacoes = append([]conector.Variacao(nil), a.Variacoes...)
	s.anuncios[a.ExtID] = &cp
}

// AdicionarPedido cria (ou troca) um pedido; sem data de criação, vale agora.
func (s *Servidor) AdicionarPedido(p conector.PedidoCanal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pedidos.AdicionarAgora(p, fakeestado.NovoPedido)
}

// MudarStatus muda o status neutro de um pedido e marca a alteração (quem consulta «desde» o enxerga).
func (s *Servidor) MudarStatus(pedido, status string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pedidos.MudarStatus(pedido, status)
}

// Anuncio devolve uma cópia do anúncio como a Amazon o vê agora.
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

// ChaveDaNota é a chave de NF-e que a Amazon guardou para o pedido ("" se nenhuma).
func (s *Servidor) ChaveDaNota(pedido string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chaves[pedido]
}

// SemEntrega faz o pedido não ter entrega (nem envio para a nota).
func (s *Servidor) SemEntrega(pedido string) { s.mu.Lock(); s.semEnvio[pedido] = true; s.mu.Unlock() }

// Chamadas conta as chamadas recebidas por rota.
func (s *Servidor) Chamadas(rota string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chamadas[rota]
}

// ---------- servidor ----------

func erro(w http.ResponseWriter, status int, cod, msg string) {
	falsos.JSON(w, status, map[string]any{"errors": []any{map[string]any{"code": cod, "message": msg}}})
}

// autoriza confere o token e aplica os cenários de falha. Devolve false (e já respondeu) se a chamada não segue. Chame SEM o mutex.
func (s *Servidor) autoriza(w http.ResponseWriter, r *http.Request, rota string) bool {
	s.mu.Lock()
	s.chamadas[rota]++
	taxa := s.taxa
	vence, ok := s.acessos[r.Header.Get("x-amz-access-token")]
	s.mu.Unlock()
	if s.Responder(w, cabecalhosDoLimite(taxa)) {
		erro(w, http.StatusTooManyRequests, "QuotaExceeded", "You exceeded your quota for the requested resource.")
		return false
	}
	if _, falhou := s.Falhar(); falhou {
		erro(w, http.StatusServiceUnavailable, "ServiceUnavailable", "Service Unavailable")
		return false
	}
	if !ok || !vence.After(time.Now()) {
		erro(w, http.StatusUnauthorized, "Unauthorized", "Access to requested resource is denied.")
		return false
	}
	return true
}

// cabecalhosDoLimite são os do 429 da Amazon: a taxa do plano de uso sempre e o Retry-After quando há o que informar.
func cabecalhosDoLimite(taxa string) falsos.Cabecalhos {
	return func(h http.Header, espera time.Duration, cru *string, _ bool) {
		h.Set("x-amzn-RateLimit-Limit", taxa)
		switch {
		case cru != nil:
			h.Set("Retry-After", *cru)
		case espera > 0:
			h.Set("Retry-After", falsos.Segundos(espera))
		}
	}
}

func (s *Servidor) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	in := r.PostForm
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chamadas["token"]++
	lwaErro := func(status int, cod string) {
		falsos.JSON(w, status, map[string]any{"error": cod, "error_description": cod})
	}
	if in.Get("client_id") != ClientID || in.Get("client_secret") != ClientSecret {
		lwaErro(http.StatusUnauthorized, "invalid_client")
		return
	}
	dono := s.vend
	novoAcesso := func() string {
		s.seq++
		acc := fmt.Sprintf("Atza|acesso-%06d-%s", s.seq, dono)
		s.acessos[acc] = time.Now().Add(s.vida)
		s.dono[acc] = dono
		return acc
	}
	switch in.Get("grant_type") {
	case "authorization_code":
		if in.Get("code") != CodigoValido {
			lwaErro(http.StatusBadRequest, "invalid_grant")
			return
		}
		ref := "Atzr|refresh-" + s.vend
		s.refreshs[ref] = s.vend
		falsos.JSON(w, http.StatusOK, map[string]any{"access_token": novoAcesso(), "refresh_token": ref, "token_type": "bearer", "expires_in": int(s.vida.Seconds())})
	case "refresh_token":
		s.refreshes++
		d, ok := s.refreshs[in.Get("refresh_token")]
		if !ok {
			lwaErro(http.StatusBadRequest, "invalid_grant")
			return
		}
		dono = d
		falsos.JSON(w, http.StatusOK, map[string]any{"access_token": novoAcesso(), "refresh_token": in.Get("refresh_token"), "token_type": "bearer", "expires_in": int(s.vida.Seconds())})
	default:
		lwaErro(http.StatusBadRequest, "unsupported_grant_type")
	}
}

func (s *Servidor) participacoes(w http.ResponseWriter, r *http.Request) {
	if !s.autoriza(w, r, "participacoes") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id, pais := "ATVPDKIKX0DER", "US" // quem não vende no Brasil só tem o marketplace dos Estados Unidos
	if s.brasil {
		id, pais = amazon.MarketplaceBR, "BR"
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"payload": []any{map[string]any{
		"marketplace": map[string]any{"id": id, "countryCode": pais, "name": "Amazon " + pais}, "storeName": "LOJA " + s.vend,
		"participation": map[string]any{"isParticipating": true, "hasSuspendedListings": false}}}})
}

// ---------- anúncios (Listings Items API 2021-08-01) ----------

func dinheiroJSON(d decimal.Decimal) map[string]any {
	return map[string]any{"amount": d.StringFixed(2), "currencyCode": "BRL"}
}

func statusAnuncio(estado string) []string {
	switch estado {
	case "ativo":
		return []string{"BUYABLE", "DISCOVERABLE"}
	case "pausado":
		return []string{"DISCOVERABLE"}
	}
	return []string{}
}

// itemJSON monta um item da listagem. O estoque do Mundo é o do vendedor (DEFAULT) ou o da Amazon (fba).
func itemJSON(sku, titulo, link, estado string, preco decimal.Decimal, qtd int, filhos []string, pai string, fba bool, ofertas []map[string]any) map[string]any {
	asin := "B0" + strings.ToUpper(strings.ReplaceAll(sku, "-", ""))
	if i := strings.LastIndex(link, "/dp/"); i >= 0 {
		asin = link[i+4:]
	}
	canal := "DEFAULT"
	if fba {
		canal = "AMAZON_NA"
	}
	o := map[string]any{"sku": sku,
		"summaries":               []any{map[string]any{"marketplaceId": amazon.MarketplaceBR, "asin": asin, "productType": "PRODUCT", "status": statusAnuncio(estado), "itemName": titulo}},
		"offers":                  []any{map[string]any{"marketplaceId": amazon.MarketplaceBR, "offerType": "B2C", "price": dinheiroJSON(preco)}},
		"fulfillmentAvailability": []any{map[string]any{"fulfillmentChannelCode": canal, "quantity": qtd}}}
	if ofertas == nil {
		ofertas = []map[string]any{{"marketplace_id": amazon.MarketplaceBR, "currency": "BRL", "our_price": []any{map[string]any{"schedule": []any{map[string]any{"value_with_tax": json.Number(preco.StringFixed(2))}}}}}}
	}
	o["attributes"] = map[string]any{"purchasable_offer": ofertas}
	rel := map[string]any{"type": "VARIATION"}
	switch {
	case len(filhos) > 0:
		rel["childSkus"] = filhos
	case pai != "":
		rel["parentSkus"] = []string{pai}
	}
	if len(rel) > 1 {
		o["relationships"] = []any{map[string]any{"marketplaceId": amazon.MarketplaceBR, "relationships": []any{rel}}}
	}
	return o
}

// itens devolve todos os itens da listagem (pais, avulsos e filhos) na ordem semeada, com o pai de cada um. Chame com o mutex travado.
func (s *Servidor) itens() (lista []map[string]any, paiDe map[string]string) {
	paiDe = map[string]string{}
	for _, id := range s.ordemAnun {
		a := s.anuncios[id]
		var filhos []string
		for _, v := range a.Variacoes {
			filhos = append(filhos, v.ExtID)
			paiDe[v.ExtID] = a.ExtID
		}
		lista = append(lista, itemJSON(a.ExtID, a.Titulo, a.Permalink, a.Estado, a.Preco, a.Qtd, filhos, "", s.fba[a.ExtID], s.ofertas[a.ExtID]))
		for _, v := range a.Variacoes {
			lista = append(lista, itemJSON(v.ExtID, a.Titulo+" "+v.ExtID, "", a.Estado, a.Preco, v.Qtd, nil, a.ExtID, false, s.ofertas[v.ExtID]))
		}
	}
	return lista, paiDe
}

func (s *Servidor) listagens(w http.ResponseWriter, r *http.Request) {
	partes := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/listings/2021-08-01/items/"), "/"), "/")
	rota := "busca"
	if len(partes) == 2 {
		rota = "item"
	}
	if len(partes) > 2 || !s.autoriza(w, r, rota) {
		if len(partes) > 2 {
			http.NotFound(w, r)
		}
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if partes[0] != s.dono[r.Header.Get("x-amz-access-token")] {
		erro(w, http.StatusForbidden, "Unauthorized", "seller not allowed")
		return
	}
	if r.URL.Query().Get("marketplaceIds") != amazon.MarketplaceBR {
		erro(w, http.StatusBadRequest, "InvalidInput", "marketplaceIds must be "+amazon.MarketplaceBR)
		return
	}
	switch {
	case len(partes) == 1 && r.Method == http.MethodGet:
		s.busca(w, r)
	case len(partes) == 2 && r.Method == http.MethodGet:
		lista, _ := s.itens()
		for _, it := range lista {
			if it["sku"] == partes[1] {
				falsos.JSON(w, http.StatusOK, it)
				return
			}
		}
		erro(w, http.StatusNotFound, "NOT_FOUND", "listing not found")
	case len(partes) == 2 && r.Method == http.MethodPatch:
		s.atualiza(w, r, partes[1])
	default:
		http.NotFound(w, r)
	}
}

// busca é o searchListingsItems: pageToken «t<deslocamento>», pageSize e variationParentSku. Mutex travado.
func (s *Servidor) busca(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lista, paiDe := s.itens()
	if pai := q.Get("variationParentSku"); pai != "" {
		var filhos []map[string]any
		for _, it := range lista {
			if paiDe[it["sku"].(string)] == pai {
				filhos = append(filhos, it)
			}
		}
		lista = filhos
	}
	ini := 0
	if t := q.Get("pageToken"); t != "" {
		ini, _ = strconv.Atoi(strings.TrimPrefix(t, "t"))
	}
	por := s.porPagina
	if l, err := strconv.Atoi(q.Get("pageSize")); err == nil && l > 0 {
		por = min(por, l)
	}
	fim := min(ini+por, len(lista))
	itens := []map[string]any{}
	if ini < len(lista) {
		itens = lista[ini:fim]
	}
	pag := map[string]any{}
	if fim < len(lista) {
		pag["nextToken"] = "t" + strconv.Itoa(fim)
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"numberOfResults": len(lista), "pagination": pag, "items": itens})
}

// atualiza é o patchListingsItems: fulfillment_availability (estoque DEFAULT) e purchasable_offer (preço). Mutex travado.
func (s *Servidor) atualiza(w http.ResponseWriter, r *http.Request, sku string) {
	var alvoA *conector.Anuncio
	alvoV := -1
	for _, a := range s.anuncios {
		if a.ExtID == sku {
			alvoA = a
		}
		for i := range a.Variacoes {
			if a.Variacoes[i].ExtID == sku {
				alvoA, alvoV = a, i
			}
		}
	}
	if alvoA == nil {
		erro(w, http.StatusNotFound, "NOT_FOUND", "listing not found")
		return
	}
	b, _ := io.ReadAll(r.Body)
	var in struct {
		Tipo    string `json:"productType"`
		Patches []struct {
			Op    string            `json:"op"`
			Path  string            `json:"path"`
			Valor []json.RawMessage `json:"value"`
		} `json:"patches"`
	}
	if json.Unmarshal(b, &in) != nil || in.Tipo != "PRODUCT" || len(in.Patches) == 0 {
		erro(w, http.StatusBadRequest, "InvalidInput", "productType and patches are required")
		return
	}
	resposta := func(status string, problemas []any) {
		falsos.JSON(w, http.StatusOK, map[string]any{"sku": sku, "status": status, "submissionId": "sub-" + sku, "issues": problemas})
	}
	if motivo := s.Recusada(); motivo != "" {
		resposta("INVALID", []any{map[string]any{"code": "90000", "severity": "ERROR", "message": motivo}})
		return
	}
	for _, p := range in.Patches {
		if len(p.Valor) < 1 {
			resposta("INVALID", []any{map[string]any{"code": "90001", "severity": "ERROR", "message": "value is required"}})
			return
		}
		switch strings.TrimPrefix(p.Path, "/attributes/") {
		case "fulfillment_availability":
			if len(p.Valor) != 1 {
				resposta("INVALID", []any{map[string]any{"code": "90002", "severity": "ERROR", "message": "invalid fulfillment_availability"}})
				return
			}
			var v struct {
				Canal string `json:"fulfillment_channel_code"`
				Qtd   *int   `json:"quantity"`
			}
			if json.Unmarshal(p.Valor[0], &v) != nil || v.Canal != "DEFAULT" || v.Qtd == nil || *v.Qtd < 0 {
				resposta("INVALID", []any{map[string]any{"code": "90002", "severity": "ERROR", "message": "invalid fulfillment_availability"}})
				return
			}
			if alvoV >= 0 {
				alvoA.Variacoes[alvoV].Qtd = *v.Qtd
			} else {
				alvoA.Qtd = *v.Qtd
			}
		case "purchasable_offer":
			var entradas []map[string]any
			var preco *decimal.Decimal
			for _, raw := range p.Valor {
				var e map[string]any
				if json.Unmarshal(raw, &e) != nil || e["marketplace_id"] != amazon.MarketplaceBR || e["currency"] != "BRL" {
					resposta("INVALID", []any{map[string]any{"code": "90003", "severity": "ERROR", "message": "invalid purchasable_offer"}})
					return
				}
				entradas = append(entradas, e)
				if aud, _ := e["audience"].(string); aud != "" && aud != "ALL" {
					continue
				}
				var v struct {
					Preco []struct {
						Agenda []struct {
							Valor json.Number `json:"value_with_tax"`
						} `json:"schedule"`
					} `json:"our_price"`
				}
				b, _ := json.Marshal(e)
				if json.Unmarshal(b, &v) != nil || len(v.Preco) != 1 || len(v.Preco[0].Agenda) != 1 {
					resposta("INVALID", []any{map[string]any{"code": "90003", "severity": "ERROR", "message": "invalid our_price"}})
					return
				}
				d, err := decimal.NewFromString(v.Preco[0].Agenda[0].Valor.String())
				if err != nil {
					resposta("INVALID", []any{map[string]any{"code": "90003", "severity": "ERROR", "message": "invalid price"}})
					return
				}
				preco = &d
			}
			if preco == nil {
				resposta("INVALID", []any{map[string]any{"code": "90003", "severity": "ERROR", "message": "missing our_price"}})
				return
			}
			alvoA.Preco = *preco
			s.ofertas[sku] = entradas // o PATCH «replace» troca o atributo inteiro: o que não vier some
		default:
			resposta("INVALID", []any{map[string]any{"code": "90004", "severity": "ERROR", "message": "unsupported attribute " + p.Path}})
			return
		}
	}
	resposta("ACCEPTED", []any{})
}

// ---------- pedidos (Orders API 2026-01-01) ----------

var fulfillmentDe = map[string]string{"pago": "UNSHIPPED", "confirmado": "UNSHIPPED", "pago_parcial": "UNSHIPPED", "pronto_envio": "UNSHIPPED",
	"aguardando_pagamento": "PENDING", "cancelado": "CANCELLED", "invalido": "CANCELLED", "enviado": "SHIPPED", "entregue": "SHIPPED", "devolucao": "SHIPPED"}

// atualizadoEm é o instante da última alteração do pedido. Mutex travado.
func (s *Servidor) atualizadoEm(pedido string) time.Time {
	p, ok := s.pedidos.Obter(pedido)
	if !ok {
		return time.Time{}
	}
	return p.Atualizado
}

// pedidoJSON monta o pedido com as seções pedidas em includedData. Mutex travado.
func (s *Servidor) pedidoJSON(p conector.PedidoCanal, dados map[string]bool) map[string]any {
	st := fulfillmentDe[p.Status]
	if st == "" {
		st = strings.ToUpper(p.Status)
	}
	o := map[string]any{"orderId": p.ExtID, "createdTime": p.CriadoEm.UTC().Format(time.RFC3339), "lastUpdatedTime": s.atualizadoEm(p.ExtID).UTC().Format(time.RFC3339),
		"salesChannel": map[string]any{"channelName": "AMAZON", "marketplaceId": amazon.MarketplaceBR}}
	if pr := s.progs[p.ExtID]; len(pr) > 0 {
		o["programs"] = pr
	}
	itens := []any{}
	for n, i := range p.Itens {
		it := map[string]any{"orderItemId": "I" + strconv.Itoa(n+1), "quantityOrdered": i.Qtd,
			"product": map[string]any{"title": i.Titulo, "sellerSku": i.SKU, "price": map[string]any{"unitPrice": dinheiroJSON(i.Preco)}}}
		if dados["PROCEEDS"] {
			bruto := i.Preco.Mul(decimal.NewFromInt(int64(i.Qtd)))
			quebras := []any{map[string]any{"type": "ITEM", "subtotal": dinheiroJSON(bruto)}}
			d, temD := s.descontos[p.ExtID]
			f, temF := s.descFrete[p.ExtID]
			if (temD || temF) && n == 0 {
				var det []any
				total := decimal.Zero
				if temD {
					det, total = append(det, map[string]any{"subtype": "ITEM", "value": dinheiroJSON(d.Neg())}), total.Add(d)
				}
				if temF {
					det, total = append(det, map[string]any{"subtype": "SHIPPING", "value": dinheiroJSON(f.Neg())}), total.Add(f)
				}
				quebras = append(quebras, map[string]any{"type": "DISCOUNT", "subtotal": dinheiroJSON(total.Neg()), "detailedBreakdowns": det})
			}
			it["proceeds"] = map[string]any{"breakdowns": quebras}
		}
		if _, ok := s.descontos[p.ExtID]; dados["PROMOTION"] && n == 0 && (ok || s.promoSem[p.ExtID]) {
			it["promotion"] = map[string]any{"breakdowns": []any{map[string]any{"promotionId": "PROMO-1"}}}
		}
		if p.MotivoCancel != "" && n == 0 {
			it["cancellation"] = map[string]any{"cancellationExecution": map[string]any{"cancelledBy": "BUYER", "cancelReason": p.MotivoCancel}}
		}
		itens = append(itens, it)
	}
	o["orderItems"] = itens
	if dados["BUYER"] {
		nome := p.Cliente.Nome
		if nome == "" {
			nome = p.Comprador
		}
		o["buyer"] = map[string]any{"buyerName": nome, "buyerEmail": p.Cliente.Email}
	}
	if dados["RECIPIENT"] {
		e := p.Cliente.Endereco
		o["recipient"] = map[string]any{"deliveryAddress": map[string]any{"name": p.Cliente.Nome, "addressLine1": e.Logradouro + ", " + e.Numero, "city": e.Cidade, "stateOrRegion": e.UF,
			"postalCode": e.CEP, "countryCode": "BR", "phone": p.Cliente.Telefone,
			"extendedFields": map[string]any{"streetName": e.Logradouro, "streetNumber": e.Numero, "complement": e.Complemento, "neighborhood": e.Bairro}}}
	}
	if dados["PROCEEDS"] {
		o["proceeds"] = map[string]any{"breakdowns": []any{map[string]any{"type": "SHIPPING", "subtotal": dinheiroJSON(p.Frete)}}}
	}
	if dados["FULFILLMENT"] {
		o["fulfillment"] = map[string]any{"fulfillmentStatus": st, "fulfilledBy": "MERCHANT"}
		if !s.semEnvio[p.ExtID] {
			o["fulfillmentOrders"] = []any{map[string]any{"fulfillmentOrderId": "S" + p.ExtID}}
		}
	}
	if dados["PACKAGES"] && p.Status == "entregue" {
		o["packages"] = []any{map[string]any{"packageReferenceId": "K1", "packageStatus": map[string]any{"status": "DELIVERED"}}}
	}
	if dados["TAX"] {
		estado := "NOT_FOUND"
		if s.chaves[p.ExtID] != "" {
			estado = "ACCEPTED"
		}
		if f := s.notas[p.ExtID]; f != "" {
			estado = f
		}
		tax := map[string]any{"taxInvoicing": map[string]any{"invoiceStatus": estado}}
		if p.Cliente.Documento != "" {
			tipo := "CPF"
			if p.Cliente.Tipo == "PJ" {
				tipo = "CNPJ"
			}
			tax["taxRegistrations"] = []any{map[string]any{"entityType": "BUYER", "taxRegistrationType": tipo, "taxRegistrationNumber": p.Cliente.Documento}}
		}
		o["tax"] = tax
	}
	return o
}

func dadosPedidos(q string) map[string]bool {
	m := map[string]bool{}
	for _, d := range strings.Split(q, ",") {
		m[strings.TrimSpace(d)] = true
	}
	return m
}

// pedidosLista é o searchOrders: exige lastUpdatedAfter (ou o paginationToken «p<deslocamento>@<desde>») e filtra FBM.
func (s *Servidor) pedidosLista(w http.ResponseWriter, r *http.Request) {
	if !s.autoriza(w, r, "pedidos") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	q := r.URL.Query()
	ini, desdeTxt, dadosTxt := 0, q.Get("lastUpdatedAfter"), q.Get("includedData")
	if t := q.Get("paginationToken"); t != "" {
		partes := strings.SplitN(strings.TrimPrefix(t, "p"), "@", 3)
		for len(partes) < 3 {
			partes = append(partes, "")
		}
		ini, _ = strconv.Atoi(partes[0])
		desdeTxt, dadosTxt = partes[1], partes[2]
		if len(q) != 1 { // com o paginationToken nenhum outro parâmetro vale
			erro(w, http.StatusBadRequest, "InvalidInput", "paginationToken must be the only parameter")
			return
		}
	} else if q.Get("marketplaceIds") != amazon.MarketplaceBR || q.Get("fulfilledBy") != "MERCHANT" {
		erro(w, http.StatusBadRequest, "InvalidInput", "marketplaceIds and fulfilledBy are required")
		return
	}
	dados := dadosPedidos(dadosTxt)
	desde, err := time.Parse(time.RFC3339, desdeTxt)
	if err != nil {
		erro(w, http.StatusBadRequest, "InvalidInput", "lastUpdatedAfter is required (ISO 8601)")
		return
	}
	var todos []conector.PedidoCanal
	for _, id := range s.pedidos.Ordem() {
		if p, _ := s.pedidos.Obter(id); !p.Atualizado.Before(desde) {
			todos = append(todos, p.PedidoCanal)
		}
	}
	fim := min(ini+s.porPagina, len(todos))
	itens := []any{}
	if ini < len(todos) {
		for _, p := range todos[ini:fim] {
			itens = append(itens, s.pedidoJSON(p, dados))
		}
	}
	pag := map[string]any{}
	if fim < len(todos) {
		pag["nextToken"] = "p" + strconv.Itoa(fim) + "@" + desdeTxt + "@" + dadosTxt
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"orders": itens, "pagination": pag})
}

func (s *Servidor) pedidoPorID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/orders/2026-01-01/orders/")
	if id == "" || strings.Contains(id, "/") || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	if !s.autoriza(w, r, "pedido") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pedidos.Obter(id)
	if !ok {
		erro(w, http.StatusNotFound, "NOT_FOUND", "Order not found")
		return
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"order": s.pedidoJSON(p.PedidoCanal, dadosPedidos(r.URL.Query().Get("includedData")))})
}

// nota é o submitInvoice da Shipment Invoicing API: o XML em base64 e o MD5 dele. Chave repetida em outro pedido é recusada (400).
func (s *Servidor) nota(w http.ResponseWriter, r *http.Request) {
	partes := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/fba/outbound/brazil/v0/shipments/"), "/"), "/")
	if len(partes) != 2 || partes[1] != "invoice" || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	if !s.autoriza(w, r, "nota") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var in struct {
		Conteudo string `json:"InvoiceContent"`
		Mercado  string `json:"MarketplaceId"`
		MD5      string `json:"ContentMD5Value"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		erro(w, http.StatusBadRequest, "InvalidInput", "invalid body")
		return
	}
	xml, err := base64.StdEncoding.DecodeString(in.Conteudo)
	if err != nil {
		erro(w, http.StatusBadRequest, "InvalidInput", "InvoiceContent must be base64")
		return
	}
	if soma := md5.Sum(xml); in.MD5 != base64.StdEncoding.EncodeToString(soma[:]) { //nolint:gosec
		erro(w, http.StatusBadRequest, "InvalidInput", "ContentMD5Value does not match the content")
		return
	}
	chave := conector.ChaveNoXML(xml)
	pedido := strings.TrimPrefix(partes[0], "S")
	if _, ok := s.pedidos.Obter(pedido); !ok || chave == "" {
		erro(w, http.StatusBadRequest, "InvalidInput", "shipment not found or invoice without access key")
		return
	}
	for outro, ch := range s.chaves {
		if ch == chave && outro != pedido {
			erro(w, http.StatusBadRequest, "InvalidInput", "invoice access key already used by another shipment")
			return
		}
	}
	s.chaves[pedido] = chave
	falsos.JSON(w, http.StatusOK, map[string]any{})
}

// ---------- Mundo (suíte de contrato) ----------

type Mundo struct{ *Servidor }

func NovoMundo() *Mundo { return &Mundo{Novo()} }

// SemearAnuncios e SemearPedidos: o canal passa a ter exatamente estes.
func (m *Mundo) SemearAnuncios(as []conector.Anuncio) {
	fakeestado.Semear(&m.mu, func() { m.anuncios, m.ordemAnun = map[string]*conector.Anuncio{}, nil }, m.AdicionarAnuncio, as)
}
func (m *Mundo) SemearPedidos(ps []conector.PedidoCanal) {
	fakeestado.Semear(&m.mu, m.pedidos.Zerar, m.AdicionarPedido, ps)
}

// O código do contrato leva o selling_partner_id depois da barra, como o conector o recebe do service.
func (m *Mundo) Codigo() string         { return CodigoValido + "|" + m.Servidor.Vendedor() }
func (m *Mundo) CodigoInvalido() string { return "amazon-codigo-ruim|" + m.Servidor.Vendedor() }
func (m *Mundo) Vendedor() conector.ContaExterna {
	return conector.ContaExterna{ID: m.Servidor.Vendedor(), Tipo: "PJ"}
}

// RefreshFixo e SemAvisos dizem à suíte de contrato como a Amazon difere dos outros canais.
func (m *Mundo) RefreshFixo() bool { return true }
func (m *Mundo) SemAvisos() bool   { return true }
func (m *Mundo) SKUEhOID() bool    { return true }

func (m *Mundo) Aviso(string, string, string, string) ([]byte, http.Header) {
	return []byte(`{"notificationType":"ORDER_STATUS_CHANGE"}`), http.Header{}
}
func (m *Mundo) AvisoAdulterado() ([]byte, http.Header) { return []byte("lixo"), http.Header{} }
func (m *Mundo) Fechar()                                { m.Server.Close() }
