// Package magalufake é o Magalu de mentira: um servidor HTTP (httptest) que fala os caminhos e os formatos que o conector assume
// (a documentação pública não traz os corpos: ver o cabeçalho do pacote magalu), mais o Mundo que o adapta à suíte de contrato.
// Serve aos testes do conector e do service e ao E2E (cmd/magalufake). Nunca é registrado em produção.
package magalufake

import (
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

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/fakeestado"
	"nitrous/api/internal/canais/magalu"
	"nitrous/api/internal/platform/falsos"
)

const (
	// ClientID, ClientSecret e SegredoWebhook são os do aplicativo de mentira.
	ClientID       = "magalu-client-falso"
	ClientSecret   = "segredo-do-app-magalu-falso"
	SegredoWebhook = "segredo-do-webhook-magalu-falso"
	// CodigoValido é o código de autorização que o servidor aceita.
	CodigoValido = "magalu-codigo-valido"
)

// Servidor é o Magalu falso. Os métodos de cenário podem ser chamados de qualquer goroutine.
type Servidor struct {
	*httptest.Server

	falsos.Limite        // limite de chamadas (429)
	falsos.FalhasSimples // falha e recusa programadas
	mu                   sync.Mutex
	seq                  int
	acessos              map[string]time.Time // token de acesso válido -> vencimento
	refreshs             map[string]bool      // refresh token ainda não usado
	tenant               string
	tipo                 string // "PJ", "PF" ou "" (sem identificação)
	anuncios             map[string]*conector.Anuncio
	ordemAnun            []string
	pedidos              fakeestado.Pedidos[*fakeestado.Registro]
	semEnvio             map[string]bool
	chamadas             map[string]int
	refreshes            int
	nfes                 map[string]string // pedido -> chave
	porPagina            int
	vida                 time.Duration
}

// Novo sobe o servidor falso (feche com Close).
func Novo() *Servidor {
	s := &Servidor{acessos: map[string]time.Time{}, refreshs: map[string]bool{}, tenant: "mg-1001", tipo: "PJ",
		anuncios: map[string]*conector.Anuncio{}, semEnvio: map[string]bool{},
		chamadas: map[string]int{}, nfes: map[string]string{}, porPagina: 2, vida: 2 * time.Hour}
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth/token", s.token)
	mux.HandleFunc("/seller/v1/me", s.me)
	mux.HandleFunc("/seller/v1/portfolios/skus", s.skus)
	mux.HandleFunc("/seller/v1/portfolios/skus/", s.sku)
	mux.HandleFunc("/seller/v1/portfolios/stocks/", s.atualiza)
	mux.HandleFunc("/seller/v1/portfolios/prices/", s.atualiza)
	mux.HandleFunc("/seller/v1/orders", s.pedidosLista)
	mux.HandleFunc("/seller/v1/orders/", s.pedidoPorCodigo)
	mux.HandleFunc("/seller/v1/deliveries/", s.nota)
	s.Server = httptest.NewServer(mux)
	return s
}

// ---------- cenário ----------

// DefinirLoja muda quem o código identifica (id da loja; tipo «PJ», «PF» ou vazio).
func (s *Servidor) DefinirLoja(tenant, tipo string) {
	s.mu.Lock()
	s.tenant, s.tipo = tenant, tipo
	s.mu.Unlock()
}

// SemEntrega faz o pedido não ter entrega (sem id de entrega).
func (s *Servidor) SemEntrega(pedido string) { s.mu.Lock(); s.semEnvio[pedido] = true; s.mu.Unlock() }

// Chamadas conta as chamadas por rota («token», «me», «skus», «sku», «atualiza», «pedidos», «pedido», «nota»).
func (s *Servidor) Chamadas(rota string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chamadas[rota]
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

// AdicionarPedido cria (ou troca) um pedido.
func (s *Servidor) AdicionarPedido(p conector.PedidoCanal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pedidos.AdicionarAgora(p, fakeestado.NovoPedido)
}

// MudarStatus troca o status (neutro ou do Magalu) de um pedido já existente.
func (s *Servidor) MudarStatus(pedido, status string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pedidos.MudarStatus(pedido, status)
}

func (s *Servidor) RevogarTokens() {
	s.mu.Lock()
	s.acessos, s.refreshs = map[string]time.Time{}, map[string]bool{}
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

// Loja devolve o id da loja que o código autoriza.
func (s *Servidor) Loja() string { s.mu.Lock(); defer s.mu.Unlock(); return s.tenant }

// VencerAcessos faz todos os tokens de acesso emitidos até agora vencerem (os refresh tokens continuam valendo).
func (s *Servidor) VencerAcessos() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.acessos {
		s.acessos[k] = time.Now().Add(-time.Minute)
	}
}

// VidaDoAcesso muda a vida dos tokens de acesso emitidos daqui para frente.
func (s *Servidor) VidaDoAcesso(d time.Duration) { s.mu.Lock(); s.vida = d; s.mu.Unlock() }

// ---------- servidor ----------

func erro(w http.ResponseWriter, status int, cod, msg string) {
	falsos.JSON(w, status, map[string]any{"error": cod, "message": msg})
}

// autoriza confere o token e a loja e aplica os cenários de falha. Devolve false (e já respondeu) se a chamada não segue.
func (s *Servidor) autoriza(w http.ResponseWriter, r *http.Request, rota string, comLoja bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chamadas[rota]++
	if s.Responder(w, falsos.RetryAfter(falsos.Segundos)) {
		erro(w, http.StatusTooManyRequests, "too_many_requests", "Too Many Requests")
		return false
	}
	if _, falhou := s.Falhar(); falhou {
		erro(w, http.StatusServiceUnavailable, "service_unavailable", "Service Unavailable")
		return false
	}
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if vence, ok := s.acessos[tok]; !ok || !vence.After(time.Now()) {
		erro(w, http.StatusUnauthorized, "invalid_token", "invalid token")
		return false
	}
	if comLoja && r.Header.Get("X-Tenant-Id") != s.tenant {
		erro(w, http.StatusForbidden, "forbidden", "tenant not allowed")
		return false
	}
	return true
}

func (s *Servidor) novoPar() map[string]any {
	s.seq++
	acc := fmt.Sprintf("mg-acc-%06d-%s", s.seq, s.tenant)
	ref := fmt.Sprintf("mg-ref-%06d-%s", s.seq, s.tenant)
	s.acessos[acc] = time.Now().Add(s.vida)
	s.refreshs[ref] = true
	return map[string]any{"access_token": acc, "refresh_token": ref, "token_type": "Bearer", "expires_in": int(s.vida.Seconds()), "scope": strings.Join(magalu.Escopos, " "), "created_at": time.Now().Unix()}
}

func (s *Servidor) token(w http.ResponseWriter, r *http.Request) {
	in := map[string]string{}
	if strings.Contains(r.Header.Get("Content-Type"), "json") {
		_ = json.NewDecoder(r.Body).Decode(&in)
	} else {
		_ = r.ParseForm()
		for k := range r.PostForm {
			in[k] = r.PostForm.Get(k)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chamadas["token"]++
	if in["client_id"] != ClientID || in["client_secret"] != ClientSecret {
		erro(w, http.StatusUnauthorized, "invalid_client", "invalid client")
		return
	}
	switch in["grant_type"] {
	case "authorization_code":
		if in["code"] != CodigoValido || in["redirect_uri"] == "" {
			erro(w, http.StatusBadRequest, "invalid_grant", "invalid code")
			return
		}
		falsos.JSON(w, http.StatusOK, s.novoPar())
	case "refresh_token":
		s.refreshes++
		ref := in["refresh_token"]
		if !s.refreshs[ref] {
			erro(w, http.StatusBadRequest, "invalid_grant", "invalid refresh token")
			return
		}
		delete(s.refreshs, ref) // o refresh token só vale uma vez
		falsos.JSON(w, http.StatusOK, s.novoPar())
	default:
		erro(w, http.StatusBadRequest, "unsupported_grant_type", "unsupported grant type")
	}
}

func (s *Servidor) me(w http.ResponseWriter, r *http.Request) {
	if !s.autoriza(w, r, "me", false) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	o := map[string]any{"tenant_id": s.tenant, "name": "LOJA " + s.tenant}
	switch s.tipo {
	case "PJ":
		o["document_type"] = "CNPJ"
	case "PF":
		o["document_type"] = "CPF"
	}
	falsos.JSON(w, http.StatusOK, o)
}

// ---------- SKUs ----------

func statusMagalu(estado string) string {
	for mg, n := range map[string]string{"active": "ativo", "inactive": "inativo", "paused": "pausado", "under_review": "em_revisao", "closed": "encerrado"} {
		if n == estado {
			return mg
		}
	}
	return estado
}

func preco(d decimal.Decimal) json.Number { return json.Number(d.String()) }

func skuJSON(a *conector.Anuncio) map[string]any {
	o := map[string]any{"sku": a.ExtID, "title": a.Titulo, "status": statusMagalu(a.Estado), "url": a.Permalink, "price": preco(a.Preco), "stock": a.Qtd, "variations": []any{}}
	if a.SKU != "" {
		o["reference_code"] = a.SKU
	}
	vs := []any{}
	for _, v := range a.Variacoes {
		vs = append(vs, map[string]any{"sku": v.ExtID, "reference_code": v.SKU, "stock": v.Qtd})
	}
	o["variations"] = vs
	return o
}

func (s *Servidor) skus(w http.ResponseWriter, r *http.Request) {
	if !s.autoriza(w, r, "skus", true) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	q := r.URL.Query()
	ini, _ := strconv.Atoi(q.Get("offset"))
	por := s.porPagina
	if l, err := strconv.Atoi(q.Get("limit")); err == nil && l > 0 {
		por = min(por, l)
	}
	fim := min(ini+por, len(s.ordemAnun))
	itens := []any{}
	if ini < len(s.ordemAnun) {
		for _, id := range s.ordemAnun[ini:fim] {
			itens = append(itens, skuJSON(s.anuncios[id]))
		}
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"items": itens, "meta": map[string]any{"total": len(s.ordemAnun), "offset": ini}})
}

func (s *Servidor) sku(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/seller/v1/portfolios/skus/")
	if !s.autoriza(w, r, "sku", true) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.anuncios[id]
	if !ok {
		erro(w, http.StatusNotFound, "not_found", "SKU not found")
		return
	}
	falsos.JSON(w, http.StatusOK, skuJSON(a))
}

// atualiza trata PATCH /portfolios/stocks/{sku} e /portfolios/prices/{sku}; a variação é um SKU próprio. Responde 202.
func (s *Servidor) atualiza(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		http.NotFound(w, r)
		return
	}
	partes := strings.Split(strings.TrimPrefix(r.URL.Path, "/seller/v1/portfolios/"), "/")
	if len(partes) != 2 {
		http.NotFound(w, r)
		return
	}
	if !s.autoriza(w, r, "atualiza", true) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sku := partes[1]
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
		erro(w, http.StatusNotFound, "not_found", "SKU not found")
		return
	}
	if motivo := s.Recusada(); motivo != "" {
		falsos.JSON(w, http.StatusUnprocessableEntity, map[string]any{"detail": []any{map[string]any{"loc": []string{"body", "price"}, "msg": motivo, "type": "value_error"}}})
		return
	}
	b, _ := io.ReadAll(r.Body)
	var in struct {
		Qtd   *int         `json:"quantity"`
		Preco *json.Number `json:"price"`
	}
	if json.Unmarshal(b, &in) != nil {
		erro(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	switch partes[0] {
	case "stocks":
		if in.Qtd == nil {
			falsos.JSON(w, http.StatusUnprocessableEntity, map[string]any{"detail": "quantity is required"})
			return
		}
		if alvoV >= 0 {
			alvoA.Variacoes[alvoV].Qtd = *in.Qtd
		} else {
			alvoA.Qtd = *in.Qtd
		}
	case "prices":
		if in.Preco == nil {
			falsos.JSON(w, http.StatusUnprocessableEntity, map[string]any{"detail": "price is required"})
			return
		}
		p, err := decimal.NewFromString(in.Preco.String())
		if err != nil {
			falsos.JSON(w, http.StatusUnprocessableEntity, map[string]any{"detail": "invalid price"})
			return
		}
		alvoA.Preco = p
	default:
		http.NotFound(w, r)
		return
	}
	falsos.JSON(w, http.StatusAccepted, map[string]any{"status": "accepted"})
}

// ---------- pedidos ----------

var statusPedidoMagalu = map[string]string{"pago": "approved", "confirmado": "approved", "aguardando_pagamento": "new", "pago_parcial": "new", "cancelado": "canceled", "invalido": "canceled",
	"pronto_envio": "ready_to_ship", "enviado": "shipped", "entregue": "delivered", "devolucao": "returned"}

func (s *Servidor) pedidoJSON(p conector.PedidoCanal) map[string]any {
	st := p.Status
	if v, ok := statusPedidoMagalu[st]; ok {
		st = v
	}
	o := map[string]any{"code": p.ExtID, "status": st, "created_at": p.CriadoEm.UTC().Format(time.RFC3339), "total_amount": preco(p.Total), "shipping_amount": preco(p.Frete),
		"commission_amount": preco(p.Comissao), "fixed_fee_amount": preco(p.TarifaFixa)}
	if p.ExtPackID != "" {
		o["package_code"] = p.ExtPackID
	}
	if !p.PagoEm.IsZero() {
		o["paid_at"] = p.PagoEm.UTC().Format(time.RFC3339)
	}
	if p.MotivoCancel != "" {
		o["cancel_reason"] = p.MotivoCancel
	}
	tipo := ""
	switch p.Cliente.Tipo {
	case "PJ":
		tipo = "CNPJ"
	case "PF":
		tipo = "CPF"
	}
	nome := p.Cliente.Nome
	if nome == "" {
		nome = p.Comprador
	}
	o["customer"] = map[string]any{"name": nome, "document": p.Cliente.Documento, "document_type": tipo, "email": p.Cliente.Email, "phone": p.Cliente.Telefone}
	itens := []any{}
	for _, i := range p.Itens {
		sku := i.AnuncioExtID // o «sku» do item do pedido é o código do SKU no portfólio (o mesmo da lista de SKUs)
		if sku == "" {
			sku = i.SKU
		}
		itens = append(itens, map[string]any{"sku": sku, "reference_code": i.SKU, "title": i.Titulo, "quantity": i.Qtd, "unit_price": preco(i.Preco)})
	}
	o["items"] = itens
	e := p.Cliente.Endereco
	ent := map[string]any{"seller_cost": preco(p.FreteVendedor), "address": map[string]any{"zip_code": e.CEP, "street": e.Logradouro, "number": e.Numero, "complement": e.Complemento, "district": e.Bairro, "city": e.Cidade, "state": e.UF}}
	if !s.semEnvio[p.ExtID] {
		ent["id"] = "D" + p.ExtID
	}
	o["delivery"] = ent
	return o
}

func (s *Servidor) pedidosLista(w http.ResponseWriter, r *http.Request) {
	if !s.autoriza(w, r, "pedidos", true) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	q := r.URL.Query()
	var desde time.Time
	if v := q.Get("updated_from"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			erro(w, http.StatusBadRequest, "bad_request", "invalid date")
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
	fim := min(ini+s.porPagina, len(todos))
	itens := []any{}
	if ini < len(todos) {
		for _, p := range todos[ini:fim] {
			itens = append(itens, s.pedidoJSON(p))
		}
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"items": itens, "meta": map[string]any{"total": len(todos), "offset": ini}})
}

func (s *Servidor) pedidoPorCodigo(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/seller/v1/orders/")
	if id == "" || strings.Contains(id, "/") || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	if !s.autoriza(w, r, "pedido", true) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pedidos.Obter(id)
	if !ok {
		erro(w, http.StatusNotFound, "not_found", "Order not found")
		return
	}
	falsos.JSON(w, http.StatusOK, s.pedidoJSON(p.PedidoCanal))
}

// POST /seller/v1/deliveries/{id}/invoices: chave e XML (base64) da NF-e. Chave repetida em outra entrega é recusada (422).
func (s *Servidor) nota(w http.ResponseWriter, r *http.Request) {
	partes := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/seller/v1/deliveries/"), "/"), "/")
	if len(partes) != 2 || partes[1] != "invoices" || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	if !s.autoriza(w, r, "nota", true) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var in struct {
		Chave string `json:"access_key"`
		XML   string `json:"xml"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		erro(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	xml, err := base64.StdEncoding.DecodeString(in.XML)
	if err != nil {
		falsos.JSON(w, http.StatusUnprocessableEntity, map[string]any{"detail": "xml must be base64"})
		return
	}
	if conector.ChaveNoXML(xml) != in.Chave {
		falsos.JSON(w, http.StatusUnprocessableEntity, map[string]any{"detail": "access key does not match the XML"})
		return
	}
	pedido := strings.TrimPrefix(partes[0], "D")
	for ped, ch := range s.nfes {
		if ch == in.Chave && ped != pedido {
			falsos.JSON(w, http.StatusUnprocessableEntity, map[string]any{"detail": []any{map[string]any{"msg": "invoice access key already used by another delivery"}}})
			return
		}
	}
	s.nfes[pedido] = in.Chave
	falsos.JSON(w, http.StatusCreated, map[string]any{"status": "created"})
}

// ---------- Mundo (suíte de contrato) ----------

type Mundo struct{ *Servidor }

func NovoMundo() *Mundo { return &Mundo{Novo()} }

func (m *Mundo) Codigo() string         { return CodigoValido }
func (m *Mundo) CodigoInvalido() string { return "magalu-codigo-ruim" }
func (m *Mundo) Vendedor() conector.ContaExterna {
	m.mu.Lock()
	defer m.mu.Unlock()
	return conector.ContaExterna{ID: m.tenant, Tipo: m.tipo}
}
func (m *Mundo) SemearAnuncios(as []conector.Anuncio) {
	fakeestado.Semear(&m.mu, func() { m.anuncios, m.ordemAnun = map[string]*conector.Anuncio{}, nil }, m.AdicionarAnuncio, as)
}
func (m *Mundo) SemearPedidos(ps []conector.PedidoCanal) {
	fakeestado.Semear(&m.mu, m.pedidos.Zerar, m.AdicionarPedido, ps)
}
func (m *Mundo) ChaveDaNota(p string) string { return m.Servidor.ChaveDaNota(p) }

// Aviso monta o webhook v1 do Magalu com a assinatura certa (X-Signature-256 e X-Timestamp).
func (m *Mundo) Aviso(extConta, topico, recurso, id string) ([]byte, http.Header) {
	return AvisoAssinado(SegredoWebhook, time.Now().Unix(), extConta, topico, recurso, id)
}

// AvisoAssinado monta um aviso com o segredo e a hora dados (os testes variam os dois).
func AvisoAssinado(segredo string, hora int64, extConta, topico, recurso, id string) ([]byte, http.Header) {
	nome, caminho := "order", "/seller/v1/orders/"
	if topico == "anuncios" {
		nome, caminho = "portfolio_sku", "/seller/v1/portfolios/skus/"
	} else if topico != "pedidos" {
		nome, caminho = topico, "/seller/v1/"+topico+"/"
	}
	corpo, _ := json.Marshal(map[string]any{"tenant_id": extConta, "topic": nome, "data": map[string]any{"status": "UPDATE", "params": map[string]any{"id": id}, "resource": caminho + recurso}})
	ts := strconv.FormatInt(hora, 10)
	return corpo, http.Header{"X-Timestamp": {ts}, "X-Signature-256": {magalu.Assinatura(segredo, ts, corpo)}}
}

// AvisoAdulterado é um aviso assinado com outro segredo.
func (m *Mundo) AvisoAdulterado() ([]byte, http.Header) {
	return AvisoAssinado("outro-segredo", time.Now().Unix(), m.Vendedor().ID, "pedidos", "P1", "x")
}
func (m *Mundo) Fechar() { m.Server.Close() }
