// Package shopeefake é a Shopee de mentira: um servidor HTTP (httptest) que fala os mesmos caminhos, a mesma assinatura (HMAC-SHA256
// com a partner_key) e o mesmo formato de resposta da Open Platform v2, mais o Mundo que o adapta à suíte de contrato. Serve aos
// testes do conector e do service e, como processo (api/cmd/shopeefake), ao E2E. Nunca é registrado em produção: a API recusa as
// variáveis que apontam para ele quando NITROUS_ENV=prod.
package shopeefake

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/fakeestado"
	"nitrous/api/internal/canais/shopee"
	"nitrous/api/internal/platform/falsos"
)

const (
	// PartnerID, PartnerKey e PushKey são os do aplicativo de mentira.
	PartnerID  = "1000123"
	PartnerKey = "chave-do-parceiro-shopee-falsa"
	PushKey    = "chave-do-push-shopee-falsa"
	// PushURL é o endereço do receptor que a Shopee de mentira diz ter cadastrado no console (entra na assinatura do push).
	PushURL = "https://api.nitrous.test/v1/canais/avisos/shopee"
	// CodigoValido é o código de autorização aceito (o conector o junta ao shop_id: «code|shop_id»).
	CodigoValido = "shopee-codigo-valido"
)

// statusShopee traduz o status neutro (o do conector.PedidoCanal) para o da Shopee.
var statusShopee = map[string]string{
	"aguardando_pagamento": "UNPAID", "pago": "READY_TO_SHIP", "aguardando_nota": "INVOICE_PENDING", "pronto_envio": "PROCESSED",
	"enviado": "SHIPPED", "entregue": "COMPLETED", "em_cancelamento": "IN_CANCEL", "cancelado": "CANCELLED", "devolucao": "TO_RETURN",
}

func statusDaShopee(neutro string) string {
	if v, ok := statusShopee[neutro]; ok {
		return v
	}
	return strings.ToUpper(neutro)
}

type pedidoFalso struct{ fakeestado.Registro }

func novoPedido(p conector.PedidoCanal) *pedidoFalso { return &pedidoFalso{fakeestado.NovoRegistro(p)} }

// Servidor é o estado da Shopee falsa. Os métodos de cenário podem ser chamados de qualquer goroutine.
type Servidor struct {
	*httptest.Server

	falsos.Limite        // limite de chamadas (429)
	falsos.FalhasSimples // falha e recusa programadas
	mu                   sync.Mutex
	seq                  int
	acessos              map[string]time.Time // token de acesso válido -> vencimento
	refreshs             map[string]string    // refresh token ainda não usado -> loja
	loja                 string
	regiao               string
	anuncios             map[string]*conector.Anuncio
	ordemAnun            []string
	pedidos              fakeestado.Pedidos[*pedidoFalso]
	chamadas             map[string]int
	refreshes            int
	nfes                 map[string]string
	escrows              map[string]Escrow
	porPagina            int
	vidaToken            time.Duration
}

// Novo sobe o servidor falso (feche com Close).
func Novo() *Servidor {
	s := &Servidor{acessos: map[string]time.Time{}, refreshs: map[string]string{}, loja: "7001", regiao: "BR",
		anuncios: map[string]*conector.Anuncio{}, chamadas: map[string]int{}, nfes: map[string]string{}, escrows: map[string]Escrow{}, porPagina: 2, vidaToken: 4 * time.Hour}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/auth/token/get", s.token)
	mux.HandleFunc("/api/v2/auth/access_token/get", s.token)
	mux.HandleFunc("/api/v2/shop/get_shop_info", s.loja2("loja", s.infoLoja))
	mux.HandleFunc("/api/v2/product/get_item_list", s.loja2("item-list", s.itemList))
	mux.HandleFunc("/api/v2/product/get_item_base_info", s.loja2("item-base", s.itemBase))
	mux.HandleFunc("/api/v2/product/get_model_list", s.loja2("model-list", s.modelList))
	mux.HandleFunc("/api/v2/product/update_stock", s.loja2("update-stock", s.updateStock))
	mux.HandleFunc("/api/v2/product/update_price", s.loja2("update-price", s.updatePrice))
	mux.HandleFunc("/api/v2/order/get_order_list", s.loja2("order-list", s.orderList))
	mux.HandleFunc("/api/v2/order/get_order_detail", s.loja2("order-detail", s.orderDetail))
	mux.HandleFunc("/api/v2/payment/get_escrow_detail", s.loja2("escrow", s.escrowDetail))
	mux.HandleFunc("/api/v2/order/upload_invoice_doc", s.loja2("invoice", s.invoice))
	s.Server = httptest.NewServer(mux)
	return s
}

// ---------- cenário ----------

// DefinirLoja muda a loja que o código identifica e a região (BR por padrão).
func (s *Servidor) DefinirLoja(id, regiao string) {
	s.mu.Lock()
	s.loja = id
	if regiao != "" {
		s.regiao = regiao
	}
	s.mu.Unlock()
}

func (s *Servidor) Loja() string { s.mu.Lock(); defer s.mu.Unlock(); return s.loja }

// Chamadas conta as chamadas por rota («token», «loja», «item-list», «item-base», «model-list», «update-stock», «update-price», «order-list», «order-detail», «invoice»).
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

// AdicionarPedido cria (ou troca) um pedido; o instante de atualização é o de criação, quando informado.
func (s *Servidor) AdicionarPedido(p conector.PedidoCanal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pedidos.AdicionarAgora(p, novoPedido)
}

// MudarStatus muda o status (neutro ou da Shopee) de um pedido já existente e marca a hora da alteração.
func (s *Servidor) MudarStatus(pedido, status string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pedidos.MudarStatus(pedido, status)
}

func (s *Servidor) RevogarTokens() {
	s.mu.Lock()
	s.acessos, s.refreshs = map[string]time.Time{}, map[string]string{}
	s.mu.Unlock()
}

// VencerAcessos faz todos os tokens de acesso emitidos até agora vencerem (os refresh tokens continuam valendo).
func (s *Servidor) VencerAcessos() {
	s.mu.Lock()
	for k := range s.acessos {
		s.acessos[k] = time.Now().Add(-time.Second)
	}
	s.mu.Unlock()
}

// VidaDoAcesso muda a vida dos tokens de acesso emitidos daqui para frente.
func (s *Servidor) VidaDoAcesso(d time.Duration) { s.mu.Lock(); s.vidaToken = d; s.mu.Unlock() }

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

// Escrow é o detalhe de pagamento de um pedido (o que a Shopee desconta e libera). Valores positivos, como o conector os lê.
type Escrow struct {
	Liquido, Comissao, Servico, Transacao, FreteReal, DescontoFrete, FretePagoComprador, FreteReverso decimal.Decimal
	LiberadoEm                                                                                        time.Time // zero = ainda não liberado
}

// DefinirEscrow guarda o detalhe de pagamento que a Shopee de mentira devolve para o pedido.
func (s *Servidor) DefinirEscrow(pedido string, e Escrow) {
	s.mu.Lock()
	s.escrows[pedido] = e
	s.mu.Unlock()
}

func (s *Servidor) escrowDetail(w http.ResponseWriter, r *http.Request, _ []byte) {
	sn := r.URL.Query().Get("order_sn")
	if _, ok := s.pedidos.Obter(sn); !ok {
		erro(w, http.StatusOK, "error_not_found", "order not found")
		return
	}
	e := s.escrows[sn]
	renda := map[string]any{"escrow_amount": e.Liquido.String(), "commission_fee": e.Comissao.String(), "service_fee": e.Servico.String(), "seller_transaction_fee": e.Transacao.String(),
		"actual_shipping_fee": e.FreteReal.String(), "shopee_shipping_rebate": e.DescontoFrete.String(), "buyer_paid_shipping_fee": e.FretePagoComprador.String(), "reverse_shipping_fee": e.FreteReverso.String()}
	resp := map[string]any{"order_sn": sn, "order_income": renda}
	if !e.LiberadoEm.IsZero() {
		resp["escrow_release_time"] = e.LiberadoEm.Unix()
	}
	ok(w, resp)
}

func (s *Servidor) ChaveDaNota(pedido string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nfes[pedido]
}

// ---------- servidor ----------

func erro(w http.ResponseWriter, status int, codigo, msg string) {
	falsos.JSON(w, status, map[string]any{"request_id": "req-falso", "error": codigo, "message": msg})
}

func ok(w http.ResponseWriter, resposta any) {
	falsos.JSON(w, http.StatusOK, map[string]any{"request_id": "req-falso", "error": "", "message": "", "response": resposta})
}

// cenarioDeFalha aplica limite, queda e recusa antes de qualquer API da loja. Devolve true se já respondeu.
func (s *Servidor) cenarioDeFalha(w http.ResponseWriter) bool {
	if s.Responder(w, falsos.RetryAfter(falsos.Segundos)) {
		erro(w, http.StatusTooManyRequests, "error_too_many_request", "Too many requests")
		return true
	}
	if _, falhou := s.Falhar(); falhou {
		erro(w, http.StatusServiceUnavailable, "error_server", "Service unavailable")
		return true
	}
	return false
}

// token atende as duas APIs de token: assinatura pública (partner_id + caminho + timestamp).
func (s *Servidor) token(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chamadas["token"]++
	q := r.URL.Query()
	ts, _ := strconv.ParseInt(q.Get("timestamp"), 10, 64)
	if q.Get("partner_id") != PartnerID || q.Get("sign") != shopee.Assinar(PartnerKey, shopee.BasePublica(1000123, r.URL.Path, ts)) {
		erro(w, http.StatusOK, "error_sign", "Wrong sign.")
		return
	}
	if d := time.Since(time.Unix(ts, 0)); d > 5*time.Minute || d < -5*time.Minute {
		erro(w, http.StatusOK, "error_param", "timestamp fora da janela")
		return
	}
	var in struct {
		Code      string `json:"code"`
		Refresh   string `json:"refresh_token"`
		ShopID    int64  `json:"shop_id"`
		PartnerID int64  `json:"partner_id"`
	}
	b, _ := io.ReadAll(r.Body)
	if json.Unmarshal(b, &in) != nil || strconv.FormatInt(in.PartnerID, 10) != PartnerID {
		erro(w, http.StatusOK, "error_param", "Invalid body.")
		return
	}
	loja := strconv.FormatInt(in.ShopID, 10)
	if strings.HasSuffix(r.URL.Path, "/token/get") {
		if in.Code != CodigoValido || loja != s.loja {
			erro(w, http.StatusOK, "error_auth", "Invalid code.")
			return
		}
	} else {
		s.refreshes++
		l, achou := s.refreshs[in.Refresh]
		if !achou || l != loja {
			erro(w, http.StatusOK, "error_auth", "Invalid refresh_token.")
			return
		}
		delete(s.refreshs, in.Refresh) // o refresh token só vale uma vez
	}
	s.seq++
	acc := fmt.Sprintf("shpa-%06d-%s", s.seq, loja)
	ref := fmt.Sprintf("shpr-%06d-%s", s.seq, loja)
	s.acessos[acc] = time.Now().Add(s.vidaToken)
	s.refreshs[ref] = loja
	falsos.JSON(w, http.StatusOK, map[string]any{"request_id": "req-falso", "error": "", "message": "", "access_token": acc, "refresh_token": ref,
		"expire_in": int(s.vidaToken.Seconds()), "shop_id_list": []int64{in.ShopID}, "merchant_id_list": []int64{}})
}

// loja2 envolve uma API da loja: confere a assinatura (partner_id + caminho + timestamp + access_token + shop_id), o token e o
// cenário de falha, e chama o tratador com o mutex travado.
func (s *Servidor) loja2(rota string, tratar func(w http.ResponseWriter, r *http.Request, corpo []byte)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.chamadas[rota]++
		if s.cenarioDeFalha(w) {
			return
		}
		q := r.URL.Query()
		ts, _ := strconv.ParseInt(q.Get("timestamp"), 10, 64)
		acc, shop := q.Get("access_token"), q.Get("shop_id")
		if q.Get("partner_id") != PartnerID || q.Get("sign") != shopee.Assinar(PartnerKey, shopee.BaseLoja(1000123, r.URL.Path, ts, acc, shop)) {
			erro(w, http.StatusOK, "error_sign", "Wrong sign.")
			return
		}
		if vence, achou := s.acessos[acc]; !achou || !vence.After(time.Now()) || shop != s.loja {
			erro(w, http.StatusOK, "error_auth", "Invalid access_token.")
			return
		}
		b, _ := io.ReadAll(r.Body)
		tratar(w, r, b)
	}
}

func (s *Servidor) infoLoja(w http.ResponseWriter, _ *http.Request, _ []byte) {
	falsos.JSON(w, http.StatusOK, map[string]any{"request_id": "req-falso", "error": "", "message": "", "shop_name": "LOJA SHOPEE " + s.loja, "region": s.regiao, "status": "NORMAL"})
}

// ---------- produtos ----------

func numero(id string) any {
	if n, err := strconv.ParseInt(id, 10, 64); err == nil {
		return n
	}
	return id
}

func statusItem(estado string) string {
	for k, v := range map[string]string{"NORMAL": "ativo", "UNLIST": "pausado", "REVIEWING": "em_revisao", "BANNED": "inativo", "SELLER_DELETE": "encerrado"} {
		if v == estado {
			return k
		}
	}
	return "NORMAL"
}

func estoqueJSON(qtd int) map[string]any {
	return map[string]any{"summary_info": map[string]any{"total_reserved_stock": 0, "total_available_stock": qtd}, "seller_stock": []any{map[string]any{"location_id": "BRZ", "stock": qtd}}}
}

func precoJSON(p decimal.Decimal) []any {
	f, _ := p.Float64()
	return []any{map[string]any{"currency": "BRL", "original_price": f, "current_price": f}}
}

func (s *Servidor) itemList(w http.ResponseWriter, r *http.Request, _ []byte) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	tam, _ := strconv.Atoi(q.Get("page_size"))
	if tam <= 0 || tam > s.porPagina {
		tam = s.porPagina
	}
	var visiveis []string
	for _, id := range s.ordemAnun {
		if e := s.anuncios[id].Estado; e == "ativo" || e == "pausado" {
			visiveis = append(visiveis, id)
		}
	}
	itens := []any{}
	for i := offset; i < len(visiveis) && i < offset+tam; i++ {
		itens = append(itens, map[string]any{"item_id": numero(visiveis[i]), "item_status": statusItem(s.anuncios[visiveis[i]].Estado), "update_time": time.Now().Unix()})
	}
	prox := offset + len(itens)
	ok(w, map[string]any{"item": itens, "total_count": len(visiveis), "has_next_page": prox < len(visiveis), "next_offset": prox})
}

func (s *Servidor) itemBase(w http.ResponseWriter, r *http.Request, _ []byte) {
	itens := []any{}
	for _, id := range strings.Split(r.URL.Query().Get("item_id_list"), ",") {
		a, achou := s.anuncios[strings.TrimSpace(id)]
		if !achou {
			continue
		}
		m := map[string]any{"item_id": numero(a.ExtID), "item_name": a.Titulo, "item_sku": a.SKU, "item_status": statusItem(a.Estado), "has_model": len(a.Variacoes) > 0,
			"price_info": precoJSON(a.Preco), "stock_info_v2": estoqueJSON(a.Qtd)}
		itens = append(itens, m)
	}
	ok(w, map[string]any{"item_list": itens})
}

func (s *Servidor) modelList(w http.ResponseWriter, r *http.Request, _ []byte) {
	a, achou := s.anuncios[r.URL.Query().Get("item_id")]
	if !achou {
		erro(w, http.StatusOK, "error_param", "item not found")
		return
	}
	ms := []any{}
	for _, v := range a.Variacoes {
		ms = append(ms, map[string]any{"model_id": numero(v.ExtID), "model_sku": v.SKU, "model_status": "MODEL_NORMAL", "price_info": precoJSON(a.Preco), "stock_info_v2": estoqueJSON(v.Qtd)})
	}
	ok(w, map[string]any{"tier_variation": []any{}, "model": ms})
}

func (s *Servidor) recusa(w http.ResponseWriter) bool {
	motivo := s.Recusada()
	if motivo == "" {
		return false
	}
	ok(w, map[string]any{"success_list": []any{}, "failure_list": []any{map[string]any{"model_id": 0, "failed_reason": motivo}}})
	return true
}

func idDe(v any) string {
	switch t := v.(type) {
	case float64:
		return strconv.FormatInt(int64(t), 10)
	case string:
		return t
	}
	return ""
}

func (s *Servidor) updateStock(w http.ResponseWriter, _ *http.Request, corpo []byte) {
	var in struct {
		Item  any `json:"item_id"`
		Lista []struct {
			Modelo any `json:"model_id"`
			Estoq  []struct {
				Stock int `json:"stock"`
			} `json:"seller_stock"`
		} `json:"stock_list"`
	}
	if json.Unmarshal(corpo, &in) != nil {
		erro(w, http.StatusOK, "error_param", "Invalid body.")
		return
	}
	if s.recusa(w) {
		return
	}
	a, achou := s.anuncios[idDe(in.Item)]
	if !achou {
		erro(w, http.StatusOK, "error_param", "item not found")
		return
	}
	for _, l := range in.Lista {
		if len(l.Estoq) == 0 {
			continue
		}
		mid := idDe(l.Modelo)
		if mid == "0" || mid == "" {
			a.Qtd = l.Estoq[0].Stock
			continue
		}
		for i := range a.Variacoes {
			if a.Variacoes[i].ExtID == mid {
				a.Variacoes[i].Qtd = l.Estoq[0].Stock
			}
		}
	}
	ok(w, map[string]any{"success_list": []any{}, "failure_list": []any{}})
}

func (s *Servidor) updatePrice(w http.ResponseWriter, _ *http.Request, corpo []byte) {
	var in struct {
		Item  any `json:"item_id"`
		Lista []struct {
			Modelo any     `json:"model_id"`
			Preco  float64 `json:"original_price"`
		} `json:"price_list"`
	}
	if json.Unmarshal(corpo, &in) != nil {
		erro(w, http.StatusOK, "error_param", "Invalid body.")
		return
	}
	if s.recusa(w) {
		return
	}
	a, achou := s.anuncios[idDe(in.Item)]
	if !achou {
		erro(w, http.StatusOK, "error_param", "item not found")
		return
	}
	for _, l := range in.Lista {
		a.Preco = decimal.NewFromFloat(l.Preco)
	}
	ok(w, map[string]any{"success_list": []any{}, "failure_list": []any{}})
}

// ---------- pedidos ----------

func (s *Servidor) orderList(w http.ResponseWriter, r *http.Request, _ []byte) {
	q := r.URL.Query()
	de, _ := strconv.ParseInt(q.Get("time_from"), 10, 64)
	ate, _ := strconv.ParseInt(q.Get("time_to"), 10, 64)
	if ate-de > int64(15*24*time.Hour/time.Second) {
		erro(w, http.StatusOK, "error_param", "time range over 15 days")
		return
	}
	offset, _ := strconv.Atoi(q.Get("cursor"))
	var ids []*pedidoFalso
	for _, id := range s.pedidos.Ordem() {
		if p, _ := s.pedidos.Obter(id); p.Atualizado.Unix() >= de && p.Atualizado.Unix() <= ate {
			ids = append(ids, p)
		}
	}
	lista := []any{}
	for i := offset; i < len(ids) && i < offset+s.porPagina; i++ {
		lista = append(lista, map[string]any{"order_sn": ids[i].ExtID, "order_status": statusDaShopee(ids[i].Status)})
	}
	prox := offset + len(lista)
	resp := map[string]any{"more": prox < len(ids), "order_list": lista}
	if prox < len(ids) {
		resp["next_cursor"] = strconv.Itoa(prox)
	}
	ok(w, resp)
}

func (s *Servidor) pedidoJSON(p *pedidoFalso) map[string]any {
	itens := []any{}
	for _, i := range p.Itens {
		f, _ := i.Preco.Float64()
		it := map[string]any{"item_id": numero(i.AnuncioExtID), "item_name": i.Titulo, "item_sku": i.SKU, "model_id": 0, "model_sku": "", "model_quantity_purchased": i.Qtd,
			"model_original_price": f, "model_discounted_price": f}
		if i.VariacaoExtID != "" {
			it["model_id"], it["model_sku"] = numero(i.VariacaoExtID), i.SKU
		}
		itens = append(itens, it)
	}
	total, _ := p.Total.Add(p.Frete).Float64()
	c := p.Cliente
	m := map[string]any{"order_sn": p.ExtID, "order_status": statusDaShopee(p.Status), "create_time": p.CriadoEm.Unix(), "update_time": p.Atualizado.Unix(),
		"total_amount": total, "buyer_username": p.Comprador, "item_list": itens, "cancel_reason": p.MotivoCancel,
		"recipient_address": map[string]any{"name": c.Nome, "phone": c.Telefone, "district": c.Endereco.Bairro, "city": c.Endereco.Cidade, "state": c.Endereco.UF, "zipcode": c.Endereco.CEP,
			"full_address": strings.Join(filtrar(c.Endereco.Logradouro, c.Endereco.Numero, c.Endereco.Complemento, c.Endereco.Bairro, c.Endereco.Cidade, c.Endereco.UF, c.Endereco.CEP), ", ")}}
	if c.Documento != "" {
		m["buyer_cpf_id"] = c.Documento
	}
	if !p.PagoEm.IsZero() {
		m["pay_time"] = p.PagoEm.Unix()
	}
	if p.ExtEnvioID != "" {
		m["package_list"] = []any{map[string]any{"package_number": p.ExtEnvioID}}
	}
	return m
}

func filtrar(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func (s *Servidor) orderDetail(w http.ResponseWriter, r *http.Request, _ []byte) {
	lista := []any{}
	for _, sn := range strings.Split(r.URL.Query().Get("order_sn_list"), ",") {
		if p, achou := s.pedidos.Obter(strings.TrimSpace(sn)); achou {
			lista = append(lista, s.pedidoJSON(p))
		}
	}
	ok(w, map[string]any{"order_list": lista})
}

func (s *Servidor) invoice(w http.ResponseWriter, r *http.Request, corpo []byte) {
	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		erro(w, http.StatusOK, "error_param", "multipart esperado")
		return
	}
	mr := multipart.NewReader(strings.NewReader(string(corpo)), params["boundary"])
	var sn string
	var xml []byte
	for {
		p, e := mr.NextPart()
		if e != nil {
			break
		}
		b, _ := io.ReadAll(p)
		switch p.FormName() {
		case "order_sn":
			sn = string(b)
		case "file":
			xml = b
		}
	}
	ped, achou := s.pedidos.Obter(sn)
	if !achou {
		erro(w, http.StatusOK, "error_param", "order not found")
		return
	}
	chave := conector.ChaveNoXML(xml)
	if chave == "" {
		erro(w, http.StatusOK, "error_param", "invoice xml invalid")
		return
	}
	for outro, ch := range s.nfes {
		if ch == chave && outro != ped.ExtID {
			erro(w, http.StatusOK, "error_param", "invoice access key already used by another order")
			return
		}
	}
	s.nfes[sn] = chave
	ok(w, map[string]any{})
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
	fakeestado.Semear(&m.mu, func() { m.anuncios, m.ordemAnun = map[string]*conector.Anuncio{}, nil }, m.AdicionarAnuncio, as)
}
func (m *Mundo) SemearPedidos(ps []conector.PedidoCanal) {
	fakeestado.Semear(&m.mu, m.pedidos.Zerar, m.AdicionarPedido, ps)
}

// Aviso monta um push de pedido assinado como a Shopee assina (cabeçalho Authorization).
func (m *Mundo) Aviso(extConta, topico, recurso, id string) ([]byte, http.Header) {
	return Push(extConta, recurso, "READY_TO_SHIP", time.Now().Unix(), PushKey, PushURL)
}

// AvisoAdulterado é um push assinado com outra chave.
func (m *Mundo) AvisoAdulterado() ([]byte, http.Header) {
	return Push(m.Loja(), "P1", "READY_TO_SHIP", time.Now().Unix(), "outra-chave", PushURL)
}
func (m *Mundo) Fechar() { m.Server.Close() }

// Push monta o corpo e o cabeçalho de um push de status de pedido (código 3) assinado com a chave dada.
func Push(loja, pedido, status string, hora int64, chave, urlPush string) ([]byte, http.Header) {
	n := map[string]any{"code": 3, "shop_id": numero(loja), "success": 1, "timestamp": hora,
		"data": map[string]any{"ordersn": pedido, "status": status, "update_time": hora, "completed_scenario": ""}}
	b, _ := json.Marshal(n)
	return b, http.Header{"Authorization": {shopee.AssinaturaPush(chave, urlPush, b)}}
}
