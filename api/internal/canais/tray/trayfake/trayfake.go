// Package trayfake é a Tray de mentira: um servidor HTTP (httptest) que fala os mesmos caminhos, o mesmo formato de resposta (números como
// texto, listas embrulhadas em «Product», «Order», «Variant»), a mesma troca de token (com refresh que gira) e o mesmo aviso (formulário,
// sem assinatura) da Tray, mais o Mundo que o adapta à suíte de contrato. Serve aos testes do conector e do service e, como processo
// (api/cmd/trayfake), ao E2E. Nunca é registrado em produção: a API recusa as variáveis que apontam para ele quando NITROUS_ENV=prod.
//
// A API de uma loja fica em /{servidor da loja}/web_api/…, como o conector a monta com NITROUS_TRAY_BASE_URL.
package trayfake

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
	"nitrous/api/internal/canais/tray"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/falsos"
)

const (
	// ConsumerKey e ConsumerSecret são os do aplicativo de mentira.
	ConsumerKey    = "tray-consumer-key-falsa"
	ConsumerSecret = "segredo-do-aplicativo-tray-falso"
	// AvisosSegredo é o segredo-base de que o Nitrous tira a chave de cada conta (…/avisos/tray?conta=…&chave=…).
	AvisosSegredo = "segredo-base-dos-avisos-da-tray-falsa-0123456789"
	// CodigoValido é o código de autorização aceito (o conector o junta ao servidor da API: «code|servidor»).
	CodigoValido = "tray-codigo-valido"
	// LojaPadrao é o endereço da loja de mentira e IDPadrao, o id dela na Tray.
	LojaPadrao = "loja-teste.commercesuite.com.br"
	IDPadrao   = "391250"
)

type produtoFalso struct {
	a conector.Anuncio
}

type pedidoFalso struct {
	p        conector.PedidoCanal
	desconto decimal.Decimal
}

// Canal é o fakeestado.Item: a Tray não marca a hora da alteração (não tem Tocar).
func (f *pedidoFalso) Canal() *conector.PedidoCanal { return &f.p }

func novoPedido(p conector.PedidoCanal) *pedidoFalso { return &pedidoFalso{p: p} }

// Servidor é a Tray falsa.
type Servidor struct {
	falsos.Limite        // limite de chamadas (429)
	falsos.FalhasSimples // falha e recusa programadas
	*httptest.Server
	mu sync.Mutex

	loja      string // id da loja que o código autoriza
	produtos  map[string]*produtoFalso
	ordemProd []string
	pedidos   fakeestado.Pedidos[*pedidoFalso]

	acessos   map[string]bool
	refreshes map[string]bool
	seq       int
	chamadas  map[string]int

	revogado bool
}

func Novo() *Servidor {
	s := &Servidor{loja: IDPadrao, produtos: map[string]*produtoFalso{}, acessos: map[string]bool{}, refreshes: map[string]bool{}, chamadas: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.servir))
	return s
}

// DefinirLoja troca o id da loja que o código autoriza.
func (s *Servidor) DefinirLoja(id string) { s.mu.Lock(); s.loja = id; s.mu.Unlock() }

func (s *Servidor) Loja() string { s.mu.Lock(); defer s.mu.Unlock(); return s.loja }

// Chamadas conta as chamadas por operação (auth, produtos, variacoes, pedidos, pedido, atualizar).
func (s *Servidor) Chamadas(op string) int { s.mu.Lock(); defer s.mu.Unlock(); return s.chamadas[op] }

func (s *Servidor) AdicionarAnuncio(a conector.Anuncio) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.produtos[a.ExtID]; !ok {
		s.ordemProd = append(s.ordemProd, a.ExtID)
	}
	if a.Estado == "" {
		a.Estado = "ativo"
	}
	s.produtos[a.ExtID] = &produtoFalso{a: a}
}

func (s *Servidor) AdicionarPedido(p conector.PedidoCanal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pedidos.AdicionarAgora(p, novoPedido)
}

// DefinirDesconto põe um desconto no pedido (o conector o rateia entre os itens).
func (s *Servidor) DefinirDesconto(pedido string, d decimal.Decimal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.pedidos.Obter(pedido); ok {
		p.desconto = d
	}
}

// MudarStatus troca o status neutro de um pedido (a Tray o mostra com o nome do status da loja).
func (s *Servidor) MudarStatus(pedido, status string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pedidos.MudarStatus(pedido, status)
}

func (s *Servidor) RevogarTokens() { s.mu.Lock(); s.revogado = true; s.mu.Unlock() }
func (s *Servidor) Anuncio(id string) (conector.Anuncio, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.produtos[id]
	if !ok {
		return conector.Anuncio{}, false
	}
	a := p.a
	a.Variacoes = append([]conector.Variacao(nil), p.a.Variacoes...)
	return a, true
}

// ---------- HTTP ----------

func erro(w http.ResponseWriter, status int, msg string) {
	falsos.JSON(w, status, map[string]any{"code": status, "message": msg, "causes": []string{}})
}

func dec(d decimal.Decimal) string { return d.StringFixed(2) }

func (s *Servidor) servir(w http.ResponseWriter, r *http.Request) {
	// /{servidor}/web_api/{resto}
	partes := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 3)
	if len(partes) < 3 || partes[1] != "web_api" {
		erro(w, http.StatusNotFound, "caminho desconhecido")
		return
	}
	resto := "/" + partes[2]
	s.mu.Lock()
	defer s.mu.Unlock()
	if resto == "/auth" {
		s.chamadas["auth"]++
		s.auth(w, r)
		return
	}
	if !s.acessos[r.URL.Query().Get("access_token")] || s.revogado {
		erro(w, http.StatusUnauthorized, "Access token inválido ou expirado")
		return
	}
	if s.Responder(w, falsos.RetryAfter(falsos.Segundos)) {
		erro(w, http.StatusTooManyRequests, "limite de chamadas")
		return
	}
	if _, falhou := s.Falhar(); falhou {
		erro(w, http.StatusInternalServerError, "falha interna")
		return
	}
	escrita := r.Method == http.MethodPut || r.Method == http.MethodPost
	if escrita {
		if m := s.Recusada(); m != "" {
			erro(w, http.StatusBadRequest, m)
			return
		}
	}
	switch {
	case r.Method == http.MethodGet && resto == "/products":
		s.listaProdutos(w, r)
	case r.Method == http.MethodGet && resto == "/products/variants":
		s.listaVariacoes(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(resto, "/products/"):
		s.umProduto(w, strings.TrimPrefix(resto, "/products/"))
	case r.Method == http.MethodPut && strings.HasPrefix(resto, "/products/variants/"):
		s.atualizarVariacao(w, r, strings.TrimPrefix(resto, "/products/variants/"))
	case r.Method == http.MethodPut && strings.HasPrefix(resto, "/products/"):
		s.atualizarProduto(w, r, strings.TrimPrefix(resto, "/products/"))
	case r.Method == http.MethodGet && resto == "/orders":
		s.listaPedidos(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(resto, "/orders/") && strings.HasSuffix(resto, "/complete"):
		s.umPedido(w, strings.TrimSuffix(strings.TrimPrefix(resto, "/orders/"), "/complete"))
	default:
		erro(w, http.StatusNotFound, "recurso desconhecido")
	}
}

func (s *Servidor) emitir(w http.ResponseWriter) {
	s.seq++
	acesso, refresh := fmt.Sprintf("tray-acesso-%04d", s.seq), fmt.Sprintf("tray-refresh-%04d", s.seq)
	s.acessos[acesso], s.refreshes[refresh] = true, true
	agora := time.Now().In(br.Local())
	falsos.JSON(w, http.StatusOK, map[string]any{"message": "Success", "code": 200, "access_token": acesso, "refresh_token": refresh,
		"date_expiration_access_token": agora.Add(3 * time.Hour).Format("2006-01-02 15:04:05"), "date_expiration_refresh_token": agora.Add(30 * 24 * time.Hour).Format("2006-01-02 15:04:05"),
		"date_activated": agora.Format("2006-01-02"), "api_host": "https://" + LojaPadrao + "/web_api", "store_id": s.loja})
}

func (s *Servidor) auth(w http.ResponseWriter, r *http.Request) {
	if s.revogado {
		erro(w, http.StatusUnauthorized, "autorização revogada")
		return
	}
	if r.Method == http.MethodGet {
		rt := r.URL.Query().Get("refresh_token")
		if !s.refreshes[rt] {
			erro(w, http.StatusUnauthorized, "refresh token inválido")
			return
		}
		delete(s.refreshes, rt) // o refresh token gira: o antigo morre
		s.emitir(w)
		return
	}
	b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	f, _ := url.ParseQuery(string(b))
	if f.Get("consumer_key") != ConsumerKey || f.Get("consumer_secret") != ConsumerSecret || f.Get("code") != CodigoValido {
		erro(w, http.StatusUnauthorized, "código inválido")
		return
	}
	s.emitir(w)
}

func (s *Servidor) paginar(r *http.Request, n int) (de, ate, pag, limite int) {
	limite, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	if limite < 1 || limite > 50 {
		limite = 30
	}
	pag, _ = strconv.Atoi(r.URL.Query().Get("page"))
	if pag < 1 {
		pag = 1
	}
	de = min((pag-1)*limite, n)
	ate = min(de+limite, n)
	return
}

func paging(total, pag, limite int) map[string]any {
	return map[string]any{"total": total, "page": pag, "offset": (pag - 1) * limite, "limit": limite, "maxLimit": 50}
}

func disponivel(a conector.Anuncio) string {
	if a.Estado == "pausado" || a.Estado == "encerrado" {
		return "0"
	}
	return "1"
}

func temVariacao(a conector.Anuncio) string {
	if len(a.Variacoes) > 0 {
		return "1"
	}
	return "0"
}

func produtoJSON(a conector.Anuncio) map[string]any {
	return map[string]any{"Product": map[string]any{"id": a.ExtID, "name": a.Titulo, "price": dec(a.Preco), "stock": strconv.Itoa(a.Qtd), "available": disponivel(a),
		"reference": a.SKU, "has_variation": temVariacao(a), "url": map[string]any{"http": "http://" + LojaPadrao + "/produto/" + a.ExtID, "https": "https://" + LojaPadrao + "/produto/" + a.ExtID}}}
}

func (s *Servidor) listaProdutos(w http.ResponseWriter, r *http.Request) {
	s.chamadas["produtos"]++
	de, ate, pag, limite := s.paginar(r, len(s.ordemProd))
	lista := []any{}
	for _, id := range s.ordemProd[de:ate] {
		lista = append(lista, produtoJSON(s.produtos[id].a))
	}
	if len(s.ordemProd) > 0 && de >= len(s.ordemProd) {
		erro(w, http.StatusNotFound, "página inexistente")
		return
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"paging": paging(len(s.ordemProd), pag, limite), "Products": lista})
}

func (s *Servidor) umProduto(w http.ResponseWriter, id string) {
	s.chamadas["produto"]++
	p, ok := s.produtos[id]
	if !ok {
		erro(w, http.StatusNotFound, "produto não encontrado")
		return
	}
	falsos.JSON(w, http.StatusOK, produtoJSON(p.a))
}

func (s *Servidor) listaVariacoes(w http.ResponseWriter, r *http.Request) {
	s.chamadas["variacoes"]++
	p, ok := s.produtos[r.URL.Query().Get("product_id")]
	if !ok || len(p.a.Variacoes) == 0 {
		erro(w, http.StatusNotFound, "sem variações")
		return
	}
	de, ate, pag, limite := s.paginar(r, len(p.a.Variacoes))
	lista := []any{}
	for _, v := range p.a.Variacoes[de:ate] {
		lista = append(lista, map[string]any{"Variant": map[string]any{"id": v.ExtID, "product_id": p.a.ExtID, "price": dec(p.a.Preco), "stock": strconv.Itoa(v.Qtd), "reference": v.SKU}})
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"paging": paging(len(p.a.Variacoes), pag, limite), "Variants": lista})
}

func corpoDe(r *http.Request, chave string) map[string]any {
	var in map[string]map[string]any
	b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if json.Unmarshal(b, &in) != nil {
		return nil
	}
	return in[chave]
}

func inteiroDe(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		return int(x), true
	case string:
		n, err := strconv.Atoi(x)
		return n, err == nil
	}
	return 0, false
}

func (s *Servidor) atualizarProduto(w http.ResponseWriter, r *http.Request, id string) {
	s.chamadas["atualizar"]++
	p, ok := s.produtos[id]
	c := corpoDe(r, "Product")
	if !ok || c == nil {
		erro(w, http.StatusNotFound, "produto não encontrado")
		return
	}
	if v, tem := c["stock"]; tem {
		n, _ := inteiroDe(v)
		p.a.Qtd = n
	}
	if v, tem := c["price"]; tem {
		if d, err := decimal.NewFromString(fmt.Sprint(v)); err == nil {
			p.a.Preco = d
		}
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"message": "Saved", "id": id, "code": 200})
}

func (s *Servidor) atualizarVariacao(w http.ResponseWriter, r *http.Request, id string) {
	s.chamadas["atualizar"]++
	c := corpoDe(r, "Variant")
	for _, p := range s.produtos {
		for i, v := range p.a.Variacoes {
			if v.ExtID != id || c == nil {
				continue
			}
			if x, tem := c["stock"]; tem {
				n, _ := inteiroDe(x)
				p.a.Variacoes[i].Qtd = n
			}
			if x, tem := c["price"]; tem {
				if d, err := decimal.NewFromString(fmt.Sprint(x)); err == nil {
					p.a.Preco = d // as variações da Tray falsa dividem o preço do anúncio
				}
			}
			falsos.JSON(w, http.StatusOK, map[string]any{"message": "Saved", "id": id, "code": 200})
			return
		}
	}
	erro(w, http.StatusNotFound, "variação não encontrada")
}

// nomeDoStatus é o nome que a loja de mentira dá a cada status neutro.
func nomeDoStatus(neutro string) string {
	switch neutro {
	case "aguardando_pagamento":
		return "Aguardando pagamento"
	case "pago", "confirmado":
		return "Pago"
	case "pago_parcial":
		return "Pago parcialmente"
	case "pronto_envio":
		return "A ENVIAR"
	case "enviado":
		return "ENVIADO"
	case "entregue":
		return "ENTREGUE"
	case "cancelado":
		return "CANCELADO"
	case "devolucao":
		return "Devolvido"
	case "invalido":
		return "Pagamento recusado"
	}
	return neutro
}

func (s *Servidor) listaPedidos(w http.ResponseWriter, r *http.Request) {
	s.chamadas["pedidos"]++
	ids := s.pedidos.Ordem()
	criado := func(id string) time.Time { f, _ := s.pedidos.Obter(id); return f.p.CriadoEm }
	sort.SliceStable(ids, func(i, j int) bool { return criado(ids[i]).After(criado(ids[j])) }) // modified_desc
	de, ate, pag, limite := s.paginar(r, len(ids))
	lista := []any{}
	for _, id := range ids[de:ate] {
		f, _ := s.pedidos.Obter(id)
		p := f.p
		lista = append(lista, map[string]any{"Order": map[string]any{"id": p.ExtID, "status": nomeDoStatus(p.Status), "date": brt(p.CriadoEm).Format("2006-01-02"),
			"modified": brt(p.CriadoEm).Format("2006-01-02 15:04:05"), "total": dec(p.Total), "ProductsSold": []any{}}})
	}
	if len(ids) > 0 && de >= len(ids) {
		erro(w, http.StatusNotFound, "página inexistente")
		return
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"paging": paging(len(ids), pag, limite), "Orders": lista})
}

func brt(t time.Time) time.Time { return t.In(br.Local()) }

func (s *Servidor) umPedido(w http.ResponseWriter, id string) {
	s.chamadas["pedido"]++
	f, ok := s.pedidos.Obter(id)
	if !ok {
		erro(w, http.StatusNotFound, "pedido não encontrado")
		return
	}
	p := f.p
	itens := []any{}
	for _, i := range p.Itens {
		variante := "0"
		if i.VariacaoExtID != "" {
			variante = i.VariacaoExtID
		}
		itens = append(itens, map[string]any{"ProductsSold": map[string]any{"id": "9" + id, "product_id": i.AnuncioExtID, "variant_id": variante, "order_id": id, "name": i.Titulo,
			"reference": i.SKU, "quantity": strconv.Itoa(i.Qtd), "price": dec(i.Preco)}})
	}
	pago := "0000-00-00"
	if p.Status != "aguardando_pagamento" && p.Status != "cancelado" && p.Status != "invalido" {
		pago = brt(p.CriadoEm).Format("2006-01-02")
	}
	cl := p.Cliente
	cliente := map[string]any{"id": "77" + id, "name": cl.Nome, "cpf": "", "cnpj": "", "email": cl.Email, "phone": "", "cellphone": cl.Telefone,
		"address": cl.Endereco.Logradouro, "number": cl.Endereco.Numero, "complement": cl.Endereco.Complemento, "neighborhood": cl.Endereco.Bairro, "city": cl.Endereco.Cidade,
		"state": cl.Endereco.UF, "zip_code": cl.Endereco.CEP}
	switch len(cl.Documento) {
	case 11:
		cliente["cpf"] = cl.Documento
	case 14:
		cliente["cnpj"] = cl.Documento
	}
	total := p.Total.Add(p.Frete).Sub(f.desconto)
	falsos.JSON(w, http.StatusOK, map[string]any{"Order": map[string]any{"id": p.ExtID, "status": nomeDoStatus(p.Status), "date": brt(p.CriadoEm).Format("2006-01-02"), "hour": brt(p.CriadoEm).Format("15:04:05"),
		"modified": brt(p.CriadoEm).Format("2006-01-02 15:04:05"), "partial_total": dec(p.Total.Add(f.desconto)), "discount": dec(f.desconto), "shipment_value": dec(p.Frete),
		"total": dec(total), "payment_date": pago, "sending_code": p.ExtEnvioID, "ProductsSold": itens, "Customer": cliente}})
}

// ---------- Mundo (suíte de contrato) ----------

// Mundo adapta o servidor à suíte de contrato.
type Mundo struct{ *Servidor }

func NovoMundo() *Mundo { return &Mundo{Novo()} }

func (m *Mundo) Codigo() string         { return CodigoValido + "|" + LojaPadrao }
func (m *Mundo) CodigoInvalido() string { return "codigo-ruim|" + LojaPadrao }
func (m *Mundo) Vendedor() conector.ContaExterna {
	return conector.ContaExterna{ID: m.Loja(), Tipo: "PJ"}
}
func (m *Mundo) SemearAnuncios(as []conector.Anuncio) {
	fakeestado.Semear(&m.mu, func() { m.produtos, m.ordemProd = map[string]*produtoFalso{}, nil }, m.AdicionarAnuncio, as)
}
func (m *Mundo) SemearPedidos(ps []conector.PedidoCanal) {
	fakeestado.Semear(&m.mu, m.pedidos.Zerar, m.AdicionarPedido, ps)
}

// ChaveDaNota: a Tray não recebe a nota.
func (m *Mundo) ChaveDaNota(string) string { return "" }

// Aviso monta uma notificação de pedido como a Tray a manda: formulário, sem assinatura, com a chave do Nitrous na URL cadastrada.
func (m *Mundo) Aviso(extConta, _ string, recurso, _ string) ([]byte, http.Header) {
	return Aviso(extConta, "order", "update", recurso, Consulta(extConta))
}

// AvisoAdulterado é um aviso com a chave de origem errada.
func (m *Mundo) AvisoAdulterado() ([]byte, http.Header) {
	return Aviso(m.Loja(), "order", "update", "P1", url.Values{"conta": {m.Loja()}, "chave": {"0000000000000000000000000000000000000000000000000000000000000000"}}.Encode())
}
func (m *Mundo) Fechar() { m.Server.Close() }

// Consulta é a consulta da URL de avisos cadastrada na Tray para uma conta: conta e a chave própria dela.
func Consulta(conta string) string {
	return url.Values{"conta": {conta}, "chave": {tray.ChaveDaContaCom(AvisosSegredo, conta)}}.Encode()
}

// Aviso monta o corpo (application/x-www-form-urlencoded) e o cabeçalho que o receptor do Nitrous produz com a consulta da URL de avisos
// (conector.CabecalhoConsulta) para uma notificação da Tray. consulta é a consulta da URL cadastrada (ver Consulta).
func Aviso(seller, escopo, acao, id, consulta string) ([]byte, http.Header) {
	corpo := url.Values{"seller_id": {seller}, "scope_id": {id}, "scope_name": {escopo}, "act": {acao}, "app_code": {"9999"}, "url_notification": {"https://api.nitrous.test/v1/canais/avisos/tray"}}.Encode()
	return []byte(corpo), http.Header{conector.CabecalhoConsulta: {consulta}, "Content-Type": {"application/x-www-form-urlencoded"}}
}

// Retorno monta o endereço de retorno da autorização como a Tray o devolve ao navegador: o callback recebido (que já leva o state) mais
// code, api_address, store, store_host e adm_user (sem assinatura).
func Retorno(callback, loja, storeID, code string) string {
	sep := "?"
	if strings.Contains(callback, "?") {
		sep = "&"
	}
	return callback + sep + url.Values{"code": {code}, "api_address": {"https://" + loja + "/web_api"}, "store": {storeID}, "store_host": {"https://" + loja}, "adm_user": {"roottray"}}.Encode()
}
