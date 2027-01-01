// Package nuvemshopfake é a Nuvemshop de mentira: um servidor HTTP (httptest) que fala os mesmos caminhos, o mesmo formato de resposta e a
// mesma assinatura de avisos (x-linkedstore-hmac-sha256) da API da Nuvemshop, mais o Mundo que o adapta à suíte de contrato. Serve aos
// testes do conector e do service e, como processo (api/cmd/nuvemshopfake), ao E2E. Nunca é registrado em produção: a API recusa as
// variáveis que apontam para ele quando NITROUS_ENV=prod.
package nuvemshopfake

import (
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
	"nitrous/api/internal/canais/nuvemshop"
	"nitrous/api/internal/platform/falsos"
)

const (
	// AppID e ClientSecret são os do aplicativo de mentira.
	AppID        = "9001"
	ClientSecret = "segredo-do-aplicativo-nuvemshop-falso"
	// AvisosURL é o endereço do receptor de avisos que o conector cadastra em cada loja.
	AvisosURL = "https://api.nitrous.test/v1/canais/avisos/nuvemshop"
	// CodigoValido é o código de autorização aceito.
	CodigoValido = "nuvemshop-codigo-valido"
	// Versao é o trecho da versão no caminho da API (como em https://api.nuvemshop.com.br/2025-03/...).
	Versao = "2025-03"
	// UserAgent esperado: a Nuvemshop de verdade responde 400 sem ele.
	escopos = "read_orders,write_orders,read_products,write_products,read_customers"
)

type variacaoFalsa struct {
	ID    string
	SKU   string
	Qtd   int
	Preco decimal.Decimal
}

type produtoFalso struct {
	ID        string
	Titulo    string
	Estado    string
	Implicita bool // semeado sem variações: tem uma variação única, que o Anuncio() esconde
	Vars      []*variacaoFalsa
}

type pedidoFalso struct {
	fakeestado.Registro
	Desconto decimal.Decimal // desconto do pedido (cupom); o subtotal continua sendo o das mercadorias
}

func novoPedido(p conector.PedidoCanal) *pedidoFalso {
	return &pedidoFalso{Registro: fakeestado.NovoRegistro(p)}
}

type webhookFalso struct{ Evento, URL string }

// Servidor é o estado da Nuvemshop falsa. Os métodos de cenário podem ser chamados de qualquer goroutine.
type Servidor struct {
	*httptest.Server

	falsos.LimiteComReset // limite de chamadas (429)
	falsos.FalhasSimples  // falha e recusa programadas
	mu                    sync.Mutex
	seq                   int
	tokens                map[string]string // token válido -> loja
	loja                  string
	documento             string
	produtos              map[string]*produtoFalso
	ordemProd             []string
	pedidos               fakeestado.Pedidos[*pedidoFalso]
	webhooks              []webhookFalso
	chamadas              map[string]int
	porPagina             int
	semAgente             int
	escopos               string
	restante              int // x-rate-limit-remaining devolvido em toda resposta da loja; negativo = sem o cabeçalho
}

// Novo sobe o servidor falso (feche com Close).
func Novo() *Servidor {
	s := &Servidor{tokens: map[string]string{}, loja: "7001", documento: "11222333000181", produtos: map[string]*produtoFalso{},
		chamadas: map[string]int{}, porPagina: 2, escopos: escopos, restante: -1}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /apps/authorize/token", s.token)
	base := "/" + Versao + "/{loja}"
	mux.HandleFunc("GET "+base+"/store", s.api("loja", s.infoLoja))
	mux.HandleFunc("GET "+base+"/products", s.api("produtos", s.listaProdutos))
	mux.HandleFunc("GET "+base+"/products/{id}", s.api("produto", s.umProduto))
	mux.HandleFunc("GET "+base+"/products/{id}/variants", s.api("variacoes", s.variacoes))
	mux.HandleFunc("PATCH "+base+"/products/{id}/variants", s.api("atualizar", s.atualizar))
	mux.HandleFunc("GET "+base+"/orders", s.api("pedidos", s.listaPedidos))
	mux.HandleFunc("GET "+base+"/orders/{id}", s.api("pedido", s.umPedido))
	mux.HandleFunc("GET "+base+"/webhooks", s.api("webhooks", s.listaWebhooks))
	mux.HandleFunc("POST "+base+"/webhooks", s.api("webhook-novo", s.novoWebhook))
	s.Server = httptest.NewServer(mux)
	return s
}

// ---------- cenário ----------

// DefinirLoja muda a loja que o código identifica e o documento dela (CNPJ ou CPF; vazio mantém).
func (s *Servidor) DefinirLoja(id, documento string) {
	s.mu.Lock()
	s.loja = id
	if documento != "" {
		s.documento = documento
	}
	s.mu.Unlock()
}

// DefinirEscopos muda as permissões que a autorização concede (separadas por vírgula).
func (s *Servidor) DefinirEscopos(e string) { s.mu.Lock(); s.escopos = e; s.mu.Unlock() }

// DefinirRestante faz toda resposta da loja informar x-rate-limit-remaining = n (negativo desliga o cabeçalho).
func (s *Servidor) DefinirRestante(n int) { s.mu.Lock(); s.restante = n; s.mu.Unlock() }

func (s *Servidor) Loja() string { s.mu.Lock(); defer s.mu.Unlock(); return s.loja }

// Chamadas conta as chamadas por rota («token», «loja», «produtos», «produto», «variacoes», «atualizar», «pedidos», «pedido», «webhooks», «webhook-novo»).
func (s *Servidor) Chamadas(rota string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chamadas[rota]
}

// SemUserAgent conta as chamadas que chegaram sem o cabeçalho User-Agent (a Nuvemshop de verdade responde 400).
func (s *Servidor) SemUserAgent() int { s.mu.Lock(); defer s.mu.Unlock(); return s.semAgente }

// Webhooks devolve os webhooks cadastrados («evento url»).
func (s *Servidor) Webhooks() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, w := range s.webhooks {
		out = append(out, w.Evento+" "+w.URL)
	}
	return out
}

func (s *Servidor) AdicionarAnuncio(a conector.Anuncio) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := &produtoFalso{ID: a.ExtID, Titulo: a.Titulo, Estado: a.Estado}
	if len(a.Variacoes) == 0 {
		p.Implicita = true
		p.Vars = []*variacaoFalsa{{ID: a.ExtID + "00", SKU: a.SKU, Qtd: a.Qtd, Preco: a.Preco}}
	}
	for _, v := range a.Variacoes {
		p.Vars = append(p.Vars, &variacaoFalsa{ID: v.ExtID, SKU: v.SKU, Qtd: v.Qtd, Preco: a.Preco})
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

// DefinirDesconto põe um desconto (cupom) no pedido: o subtotal não muda e o total cai.
func (s *Servidor) DefinirDesconto(pedido string, d decimal.Decimal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.pedidos.Obter(pedido); ok {
		p.Desconto = d
	}
}

// MudarStatus muda o status (neutro) de um pedido já existente e marca a hora da alteração.
func (s *Servidor) MudarStatus(pedido, status string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pedidos.MudarStatus(pedido, status)
}

func (s *Servidor) RevogarTokens() {
	s.mu.Lock()
	s.tokens = map[string]string{}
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

func erro(w http.ResponseWriter, status int, codigo, desc string) {
	falsos.JSON(w, status, map[string]any{"code": status, "message": codigo, "description": desc})
}

func numero(id string) any {
	if n, err := strconv.ParseInt(id, 10, 64); err == nil {
		return n
	}
	return id
}

// token atende a troca do código: cada token novo derruba o anterior da loja (como na Nuvemshop de verdade).
func (s *Servidor) token(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chamadas["token"]++
	var in struct {
		ClientID, ClientSecret, GrantType, Code string
	}
	var raw map[string]string
	b, _ := io.ReadAll(r.Body)
	if json.Unmarshal(b, &raw) != nil {
		erro(w, http.StatusBadRequest, "invalid_request", "corpo inválido")
		return
	}
	in.ClientID, in.ClientSecret, in.GrantType, in.Code = raw["client_id"], raw["client_secret"], raw["grant_type"], raw["code"]
	if in.ClientID != AppID || in.ClientSecret != ClientSecret || in.GrantType != "authorization_code" || in.Code != CodigoValido {
		falsos.JSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "The authorization code is invalid"})
		return
	}
	for t, l := range s.tokens {
		if l == s.loja {
			delete(s.tokens, t)
		}
	}
	s.seq++
	acc := fmt.Sprintf("nsa-%06d-%s", s.seq, s.loja)
	s.tokens[acc] = s.loja
	uid, _ := strconv.ParseInt(s.loja, 10, 64)
	falsos.JSON(w, http.StatusOK, map[string]any{"access_token": acc, "token_type": "bearer", "scope": s.escopos, "user_id": uid})
}

// cabecalhosDoLimite escreve os cabeçalhos do 429 da Nuvemshop: o balde (X-Rate-Limit-Limit e X-Rate-Limit-Remaining) e a espera em
// milissegundos no X-Rate-Limit-Reset. O valor bruto vai no reset (LimitarProximasComReset) ou, sem o reset, no Retry-After
// (LimitarProximasCom), para provar que o conector cai nele.
func cabecalhosDoLimite(h http.Header, espera time.Duration, cru *string, reset bool) {
	h.Set("X-Rate-Limit-Limit", "40")
	h.Set("X-Rate-Limit-Remaining", "0")
	switch {
	case cru == nil:
		h.Set("X-Rate-Limit-Reset", strconv.Itoa(int(espera.Milliseconds())))
	case reset:
		h.Set("X-Rate-Limit-Reset", *cru)
	default:
		h.Set("Retry-After", *cru)
	}
}

// api envolve uma API da loja: exige User-Agent e token, aplica o cenário de falha e chama o tratador com o mutex travado.
func (s *Servidor) api(rota string, tratar func(w http.ResponseWriter, r *http.Request, corpo []byte)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.chamadas[rota]++
		if strings.TrimSpace(r.UserAgent()) == "" || strings.HasPrefix(r.UserAgent(), "Go-http-client") {
			s.semAgente++
			erro(w, http.StatusBadRequest, "bad_request", "User-Agent obrigatório")
			return
		}
		if s.Responder(w, cabecalhosDoLimite) {
			erro(w, http.StatusTooManyRequests, "Too Many Requests", "limite de chamadas")
			return
		}
		if _, falhou := s.Falhar(); falhou {
			erro(w, http.StatusServiceUnavailable, "Service Unavailable", "indisponível")
			return
		}
		tk := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer"), "bearer"))
		loja := r.PathValue("loja")
		if l, ok := s.tokens[tk]; !ok || l != loja || loja != s.loja {
			erro(w, http.StatusUnauthorized, "Unauthorized", "Invalid access token")
			return
		}
		if s.restante >= 0 {
			w.Header().Set("X-Rate-Limit-Remaining", strconv.Itoa(s.restante))
		}
		b, _ := io.ReadAll(r.Body)
		tratar(w, r, b)
	}
}

func (s *Servidor) infoLoja(w http.ResponseWriter, _ *http.Request, _ []byte) {
	falsos.JSON(w, http.StatusOK, map[string]any{"id": numero(s.loja), "name": map[string]string{"pt": "LOJA NUVEMSHOP " + s.loja}, "business_name": "Empresa Teste Ltda", "business_id": s.documento})
}

// ---------- produtos ----------

func (p *produtoFalso) json() map[string]any {
	vars := []any{}
	for _, v := range p.Vars {
		preco := v.Preco.StringFixed(2)
		vars = append(vars, map[string]any{"id": numero(v.ID), "product_id": numero(p.ID), "sku": v.SKU, "price": preco, "promotional_price": nil, "stock_management": true, "stock": v.Qtd})
	}
	return map[string]any{"id": numero(p.ID), "name": map[string]string{"pt": p.Titulo}, "published": p.Estado != "pausado", "canonical_url": "https://loja-falsa.example/produtos/" + p.ID, "variants": vars}
}

// paginar devolve o trecho da página pedida e põe o cabeçalho Link quando há próxima.
func (s *Servidor) paginar(w http.ResponseWriter, r *http.Request, total int) (de, ate int) {
	pag, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if pag < 1 {
		pag = 1
	}
	de = (pag - 1) * s.porPagina
	ate = min(de+s.porPagina, total)
	if de > total {
		de = total
	}
	if ate < total {
		prox := *r.URL
		q := prox.Query()
		q.Set("page", strconv.Itoa(pag+1))
		prox.RawQuery = q.Encode()
		w.Header().Set("Link", fmt.Sprintf(`<%s>; rel="next"`, prox.String()))
	}
	return de, ate
}

func (s *Servidor) listaProdutos(w http.ResponseWriter, r *http.Request, _ []byte) {
	de, ate := s.paginar(w, r, len(s.ordemProd))
	out := []any{}
	for _, id := range s.ordemProd[de:ate] {
		out = append(out, s.produtos[id].json())
	}
	falsos.JSON(w, http.StatusOK, out)
}

func (s *Servidor) umProduto(w http.ResponseWriter, r *http.Request, _ []byte) {
	p, ok := s.produtos[r.PathValue("id")]
	if !ok {
		erro(w, http.StatusNotFound, "Not Found", "produto não existe")
		return
	}
	falsos.JSON(w, http.StatusOK, p.json())
}

func (s *Servidor) variacoes(w http.ResponseWriter, r *http.Request, _ []byte) {
	p, ok := s.produtos[r.PathValue("id")]
	if !ok {
		erro(w, http.StatusNotFound, "Not Found", "produto não existe")
		return
	}
	falsos.JSON(w, http.StatusOK, p.json()["variants"])
}

func (s *Servidor) atualizar(w http.ResponseWriter, r *http.Request, corpo []byte) {
	p, ok := s.produtos[r.PathValue("id")]
	if !ok {
		erro(w, http.StatusNotFound, "Not Found", "produto não existe")
		return
	}
	var itens []struct {
		ID    any     `json:"id"`
		Stock *int    `json:"stock"`
		Price *string `json:"price"`
	}
	if json.Unmarshal(corpo, &itens) != nil || len(itens) == 0 {
		erro(w, http.StatusUnprocessableEntity, "Unprocessable Entity", "corpo inválido")
		return
	}
	if motivo := s.Recusada(); motivo != "" {
		erro(w, http.StatusUnprocessableEntity, "Unprocessable Entity", motivo)
		return
	}
	for _, it := range itens {
		id := fmt.Sprint(it.ID)
		if f, isF := it.ID.(float64); isF {
			id = strconv.FormatInt(int64(f), 10)
		}
		var alvo *variacaoFalsa
		for _, v := range p.Vars {
			if v.ID == id {
				alvo = v
			}
		}
		if alvo == nil {
			erro(w, http.StatusUnprocessableEntity, "Unprocessable Entity", "variação não existe")
			return
		}
		if it.Stock != nil {
			alvo.Qtd = *it.Stock
		}
		if it.Price != nil {
			d, err := decimal.NewFromString(*it.Price)
			if err != nil {
				erro(w, http.StatusUnprocessableEntity, "Unprocessable Entity", "preço inválido")
				return
			}
			alvo.Preco = d
		}
	}
	falsos.JSON(w, http.StatusOK, p.json()["variants"])
}

// ---------- pedidos ----------

// estados traduz o status neutro para (status, payment_status, shipping_status) da Nuvemshop.
func estados(neutro string) (string, string, string) {
	switch neutro {
	case "aguardando_pagamento":
		return "open", "pending", "unpacked"
	case "confirmado":
		return "open", "authorized", "unpacked"
	case "pago_parcial":
		return "open", "partially_paid", "unpacked"
	case "pronto_envio":
		return "open", "paid", "packed"
	case "enviado":
		return "open", "paid", "shipped"
	case "entregue":
		return "closed", "paid", "delivered"
	case "cancelado":
		return "cancelled", "voided", "unpacked"
	case "invalido":
		return "open", "abandoned", "unpacked"
	case "devolucao":
		return "closed", "refunded", "delivered"
	}
	return "open", "paid", "unpacked" // pago e os status que só a Shopee conhece
}

const formatoDataHoraLoja = "2006-01-02T15:04:05-0700"

func (s *Servidor) pedidoJSON(p *pedidoFalso) map[string]any {
	itens := []any{}
	var sub decimal.Decimal
	for _, i := range p.Itens {
		sub = sub.Add(i.Preco.Mul(decimal.NewFromInt(int64(i.Qtd))))
		var variacao any = nil
		if i.VariacaoExtID != "" {
			variacao = numero(i.VariacaoExtID)
		} else if pr, ok := s.produtos[i.AnuncioExtID]; ok && len(pr.Vars) > 0 {
			variacao = numero(pr.Vars[0].ID)
		}
		itens = append(itens, map[string]any{"id": numero("9" + i.AnuncioExtID), "product_id": numero(i.AnuncioExtID), "variant_id": variacao, "name": i.Titulo, "sku": i.SKU, "quantity": i.Qtd, "price": i.Preco.StringFixed(2)})
	}
	status, pag, envio := estados(p.Status)
	c := p.Cliente
	m := map[string]any{"id": numero(p.ExtID), "number": 100, "status": status, "payment_status": pag, "shipping_status": envio,
		"contact_name": c.Nome, "contact_email": c.Email, "contact_phone": c.Telefone, "contact_identification": c.Documento,
		"subtotal": sub.StringFixed(2), "discount": p.Desconto.StringFixed(2), "total": decimal.Max(sub.Sub(p.Desconto), decimal.Zero).Add(p.Frete).StringFixed(2), "shipping_cost_customer": p.Frete.StringFixed(2),
		"created_at": p.CriadoEm.UTC().Format(formatoDataHoraLoja), "updated_at": p.Atualizado.UTC().Format(formatoDataHoraLoja), "cancel_reason": nil, "products": itens,
		"shipping_tracking_number": p.ExtEnvioID,
		"shipping_address": map[string]any{"name": c.Nome, "address": c.Endereco.Logradouro, "number": c.Endereco.Numero, "floor": c.Endereco.Complemento, "locality": c.Endereco.Bairro,
			"city": c.Endereco.Cidade, "province": nomeEstado(c.Endereco.UF), "zipcode": c.Endereco.CEP, "country": "BR", "phone": c.Telefone}}
	if !p.PagoEm.IsZero() {
		m["paid_at"] = p.PagoEm.UTC().Format(formatoDataHoraLoja)
	}
	if status == "cancelled" {
		m["cancel_reason"] = "customer"
	}
	return m
}

// nomeEstado devolve o nome do estado como a Nuvemshop o guarda em province («São Paulo»); sigla desconhecida segue como veio.
func nomeEstado(uf string) string {
	nomes := map[string]string{"SP": "São Paulo", "RJ": "Rio de Janeiro", "MG": "Minas Gerais", "PR": "Paraná", "RS": "Rio Grande do Sul", "SC": "Santa Catarina", "BA": "Bahia", "GO": "Goiás", "ES": "Espírito Santo"}
	if n, ok := nomes[strings.ToUpper(uf)]; ok {
		return n
	}
	return uf
}

func (s *Servidor) listaPedidos(w http.ResponseWriter, r *http.Request, _ []byte) {
	var desde time.Time
	if v := r.URL.Query().Get("updated_at_min"); v != "" {
		t, err := time.Parse(formatoDataHoraLoja, v)
		if err != nil {
			erro(w, http.StatusUnprocessableEntity, "Unprocessable Entity", "updated_at_min inválido")
			return
		}
		desde = t
	}
	var ids []*pedidoFalso
	for _, id := range s.pedidos.Ordem() {
		if p, _ := s.pedidos.Obter(id); !p.Atualizado.Before(desde) {
			ids = append(ids, p)
		}
	}
	if len(ids) == 0 {
		erro(w, http.StatusNotFound, "Not Found", "Last page is 0")
		return
	}
	de, ate := s.paginar(w, r, len(ids))
	out := []any{}
	for _, p := range ids[de:ate] {
		out = append(out, s.pedidoJSON(p))
	}
	falsos.JSON(w, http.StatusOK, out)
}

func (s *Servidor) umPedido(w http.ResponseWriter, r *http.Request, _ []byte) {
	p, ok := s.pedidos.Obter(r.PathValue("id"))
	if !ok {
		erro(w, http.StatusNotFound, "Not Found", "pedido não existe")
		return
	}
	falsos.JSON(w, http.StatusOK, s.pedidoJSON(p))
}

// ---------- webhooks ----------

func (s *Servidor) listaWebhooks(w http.ResponseWriter, _ *http.Request, _ []byte) {
	out := []any{}
	for i, h := range s.webhooks {
		out = append(out, map[string]any{"id": i + 1, "event": h.Evento, "url": h.URL})
	}
	falsos.JSON(w, http.StatusOK, out)
}

func (s *Servidor) novoWebhook(w http.ResponseWriter, _ *http.Request, corpo []byte) {
	var in struct{ Event, URL string }
	if json.Unmarshal(corpo, &in) != nil || !strings.HasPrefix(in.URL, "https://") || in.Event == "" {
		erro(w, http.StatusUnprocessableEntity, "Unprocessable Entity", "evento ou URL inválidos")
		return
	}
	for _, h := range s.webhooks {
		if h.Evento == in.Event && h.URL == in.URL {
			erro(w, http.StatusUnprocessableEntity, "Unprocessable Entity", "webhook já cadastrado")
			return
		}
	}
	s.webhooks = append(s.webhooks, webhookFalso{in.Event, in.URL})
	falsos.JSON(w, http.StatusCreated, map[string]any{"id": len(s.webhooks), "event": in.Event, "url": in.URL})
}

// ---------- Mundo (suíte de contrato) ----------

type Mundo struct{ *Servidor }

func NovoMundo() *Mundo { return &Mundo{Novo()} }

func (m *Mundo) Codigo() string         { return CodigoValido }
func (m *Mundo) CodigoInvalido() string { return "codigo-ruim" }
func (m *Mundo) Vendedor() conector.ContaExterna {
	return conector.ContaExterna{ID: m.Loja(), Tipo: "PJ"}
}
func (m *Mundo) SemearAnuncios(as []conector.Anuncio) {
	fakeestado.Semear(&m.mu, func() { m.produtos, m.ordemProd = map[string]*produtoFalso{}, nil }, m.AdicionarAnuncio, as)
}
func (m *Mundo) SemearPedidos(ps []conector.PedidoCanal) {
	fakeestado.Semear(&m.mu, m.pedidos.Zerar, m.AdicionarPedido, ps)
}

// ChaveDaNota: a Nuvemshop não recebe a nota.
func (m *Mundo) ChaveDaNota(string) string { return "" }

// Aviso monta um webhook de pedido assinado como a Nuvemshop assina.
func (m *Mundo) Aviso(extConta, _ string, recurso, _ string) ([]byte, http.Header) {
	return Aviso(extConta, "order/created", recurso, ClientSecret)
}

// AvisoAdulterado é um aviso assinado com outro segredo.
func (m *Mundo) AvisoAdulterado() ([]byte, http.Header) {
	return Aviso(m.Loja(), "order/created", "P1", "outro-segredo")
}
func (m *Mundo) Fechar() { m.Server.Close() }

// Aviso monta o corpo e o cabeçalho de um webhook da Nuvemshop assinado com o segredo dado.
func Aviso(loja, evento, id, segredo string) ([]byte, http.Header) {
	b, _ := json.Marshal(map[string]any{"store_id": numero(loja), "event": evento, "id": numero(id)})
	return b, http.Header{"X-Linkedstore-Hmac-Sha256": {nuvemshop.AssinaturaAviso(segredo, b)}}
}

// AvisoCorpo assina um corpo qualquer (os webhooks de privacidade têm outro formato) como a Nuvemshop assina.
func AvisoCorpo(corpo []byte, segredo string) http.Header {
	return http.Header{"X-Linkedstore-Hmac-Sha256": {nuvemshop.AssinaturaAviso(segredo, corpo)}}
}
