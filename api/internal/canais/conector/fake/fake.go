// Package fake é o canal de venda de mentira: um servidor HTTP (httptest) que imita um canal com OAuth de refresh rotativo,
// anúncios, pedidos, NF-e, cota de chamadas e avisos assinados, mais o Conector que fala com ele. Serve aos testes do
// service dos canais e à suíte de contrato (pacote contrato). Nunca é registrado em produção.
package fake

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/fakeestado"
	"nitrous/api/internal/platform/falsos"
	"nitrous/api/internal/platform/num"
	psegredo "nitrous/api/internal/platform/segredo"
)

// Canal é o nome do canal falso.
const Canal = "fake"

// Segredo é o segredo com que o servidor falso assina os avisos (cabeçalho X-Fake-Assinatura, HMAC-SHA256 do corpo).
const Segredo = "segredo-do-canal-falso"

// Servidor é o estado do canal falso. Os métodos de cenário podem ser chamados a qualquer hora, de qualquer goroutine.
type Servidor struct {
	*httptest.Server

	falsos.Limite // limite de chamadas (429)
	falsos.Falhas // falha (com o status) e recusa programadas
	mu            sync.Mutex
	seq           int
	acessos       map[string]time.Time // token de acesso válido -> vencimento
	refreshs      map[string]string    // refresh token ainda não usado -> vendedor
	vendedor      string               // vendedor que o código de autorização devolve (padrão "V1")
	pessoa        string               // "PJ" ou "PF"
	vida          time.Duration        // vida do token de acesso
	anuncios      map[string]*anuncio  // id -> anúncio
	ordemAnun     []string
	pedidos       fakeestado.Pedidos[*fakeestado.Registro]
	chamadas      map[string]int
	refreshes     int
	nfes          map[string]string // pedido -> chave
	atrasoToken   time.Duration
}

type anuncio struct {
	conector.Anuncio
}

// Novo sobe o servidor falso (encerrado com t.Cleanup pelo chamador ou Close).
func Novo() *Servidor {
	s := &Servidor{acessos: map[string]time.Time{}, refreshs: map[string]string{}, vendedor: "V1", pessoa: "PJ", vida: time.Hour,
		anuncios: map[string]*anuncio{}, chamadas: map[string]int{}, nfes: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth/token", s.token)
	mux.HandleFunc("/anuncios", s.listar)
	mux.HandleFunc("/anuncios/", s.anuncioPorID)
	mux.HandleFunc("/pedidos", s.listarPedidos)
	mux.HandleFunc("/pedidos/", s.pedidoPorID)
	s.Server = httptest.NewServer(mux)
	return s
}

// ---------- cenário ----------

// DefinirVendedor muda quem o código de autorização identifica (id externo e tipo, "PJ" ou "PF").
func (s *Servidor) DefinirVendedor(id, tipo string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vendedor, s.pessoa = id, tipo
}

// VidaDoToken define quanto o token de acesso vale daqui para a frente (pode ser negativa: nasce vencido).
func (s *Servidor) VidaDoToken(d time.Duration) { s.mu.Lock(); s.vida = d; s.mu.Unlock() }

// AtrasarToken faz o endpoint de token demorar (para provar a serialização da renovação).
func (s *Servidor) AtrasarToken(d time.Duration) { s.mu.Lock(); s.atrasoToken = d; s.mu.Unlock() }

// AdicionarAnuncio cadastra (ou troca) um anúncio.
func (s *Servidor) AdicionarAnuncio(a conector.Anuncio) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.anuncios[a.ExtID]; !ok {
		s.ordemAnun = append(s.ordemAnun, a.ExtID)
	}
	s.anuncios[a.ExtID] = &anuncio{a}
}

// AdicionarPedido cadastra (ou troca) um pedido.
func (s *Servidor) AdicionarPedido(p conector.PedidoCanal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pedidos.Adicionar(p, fakeestado.NovoPedido)
}

// RevogarTokens invalida todos os tokens (acesso e renovação): o vendedor revogou o aplicativo.
func (s *Servidor) RevogarTokens() {
	s.mu.Lock()
	s.acessos, s.refreshs = map[string]time.Time{}, map[string]string{}
	s.mu.Unlock()
}

// ---------- consulta ----------

func (s *Servidor) Chamadas(rota string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chamadas[rota]
}
func (s *Servidor) Renovacoes() int { s.mu.Lock(); defer s.mu.Unlock(); return s.refreshes }
func (s *Servidor) Anuncio(id string) (conector.Anuncio, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.anuncios[id]
	if !ok {
		return conector.Anuncio{}, false
	}
	return a.Anuncio, true
}
func (s *Servidor) ChaveDaNota(pedido string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nfes[pedido]
}

// Assinar devolve o cabeçalho de assinatura de um corpo de aviso.
func Assinar(corpo []byte) string {
	return psegredo.HMACHex([]byte(Segredo), corpo)
}

// ---------- servidor ----------

func (s *Servidor) conta(rota string) { s.chamadas[rota]++ }

// autoriza confere o token e aplica os cenários de falha. Devolve false (e já respondeu) se a chamada não segue.
func (s *Servidor) autoriza(w http.ResponseWriter, r *http.Request, rota string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conta(rota)
	if s.Responder(w, falsos.RetryAfter(falsos.Segundos)) {
		http.Error(w, `{"erro":"limite"}`, http.StatusTooManyRequests)
		return false
	}
	if status, falhou := s.Falhar(); falhou {
		http.Error(w, `{"erro":"indisponivel"}`, status)
		return false
	}
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	vence, ok := s.acessos[tok]
	if !ok || !vence.After(time.Now()) {
		http.Error(w, `{"erro":"token invalido"}`, http.StatusUnauthorized)
		return false
	}
	return true
}

func (s *Servidor) novoPar(vendedor string) map[string]any {
	s.seq++
	acc, ref := fmt.Sprintf("acc-%d", s.seq), fmt.Sprintf("ref-%d", s.seq)
	s.acessos[acc] = time.Now().Add(s.vida)
	s.refreshs[ref] = vendedor
	return map[string]any{"access_token": acc, "refresh_token": ref, "expires_in": int(s.vida.Seconds()), "user_id": vendedor, "tipo": s.pessoa, "apelido": "Loja " + vendedor, "scope": "orders items"}
}

func (s *Servidor) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	s.mu.Lock()
	atraso := s.atrasoToken
	s.mu.Unlock()
	if atraso > 0 {
		time.Sleep(atraso)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conta("token")
	w.Header().Set("Content-Type", "application/json")
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		if !strings.HasPrefix(r.PostForm.Get("code"), "ok") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(s.novoPar(s.vendedor))
	case "refresh_token":
		s.refreshes++
		ref := r.PostForm.Get("refresh_token")
		v, ok := s.refreshs[ref]
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		delete(s.refreshs, ref) // o refresh token só vale uma vez
		_ = json.NewEncoder(w).Encode(s.novoPar(v))
	default:
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"unsupported_grant_type"}`))
	}
}

type anuncioJSON struct {
	ID        string         `json:"id"`
	Titulo    string         `json:"titulo"`
	Permalink string         `json:"permalink"`
	SKU       string         `json:"sku"`
	Estado    string         `json:"estado"`
	Preco     string         `json:"preco"`
	Qtd       int            `json:"qtd"`
	Variacoes []variacaoJSON `json:"variacoes,omitempty"`
}

type variacaoJSON struct {
	ID  string `json:"id"`
	SKU string `json:"sku"`
	Qtd int    `json:"qtd"`
}

func paraJSON(a conector.Anuncio) anuncioJSON {
	o := anuncioJSON{ID: a.ExtID, Titulo: a.Titulo, Permalink: a.Permalink, SKU: a.SKU, Estado: a.Estado, Preco: a.Preco.String(), Qtd: a.Qtd}
	for _, v := range a.Variacoes {
		o.Variacoes = append(o.Variacoes, variacaoJSON{v.ExtID, v.SKU, v.Qtd})
	}
	return o
}

func (s *Servidor) listar(w http.ResponseWriter, r *http.Request) {
	if !s.autoriza(w, r, "listar-anuncios") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	const por = 2
	ini, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
	fim := min(ini+por, len(s.ordemAnun))
	out := struct {
		Itens   []anuncioJSON `json:"itens"`
		Proximo string        `json:"proximo"`
	}{Itens: []anuncioJSON{}}
	for _, id := range s.ordemAnun[min(ini, len(s.ordemAnun)):fim] {
		out.Itens = append(out.Itens, paraJSON(s.anuncios[id].Anuncio))
	}
	if fim < len(s.ordemAnun) {
		out.Proximo = strconv.Itoa(fim)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (s *Servidor) anuncioPorID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/anuncios/")
	id, acao, _ := strings.Cut(rest, "/")
	rota := "anuncio"
	if acao != "" {
		rota = "anuncio-" + acao
	}
	if !s.autoriza(w, r, rota) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.anuncios[id]
	if !ok {
		http.Error(w, `{"erro":"nao encontrado"}`, http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if acao == "" {
		_ = json.NewEncoder(w).Encode(paraJSON(a.Anuncio))
		return
	}
	if motivo := s.Recusada(); motivo != "" {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]string{"codigo": "regra", "motivo": motivo})
		return
	}
	var corpo struct {
		Variacao string `json:"variacao"`
		Qtd      *int   `json:"qtd"`
		Preco    string `json:"preco"`
	}
	if err := json.NewDecoder(r.Body).Decode(&corpo); err != nil {
		http.Error(w, `{"erro":"corpo"}`, http.StatusBadRequest)
		return
	}
	switch acao {
	case "estoque":
		if corpo.Qtd == nil {
			http.Error(w, `{"erro":"qtd"}`, http.StatusBadRequest)
			return
		}
		if corpo.Variacao == "" {
			a.Qtd = *corpo.Qtd
		}
		for i := range a.Variacoes {
			if a.Variacoes[i].ExtID == corpo.Variacao {
				a.Variacoes[i].Qtd = *corpo.Qtd
			}
		}
	case "preco":
		p, err := decimal.NewFromString(corpo.Preco)
		if err != nil {
			http.Error(w, `{"erro":"preco"}`, http.StatusBadRequest)
			return
		}
		a.Preco = p
	default:
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type pedidoJSON struct {
	ID        string       `json:"id"`
	Pacote    string       `json:"pacote"`
	Status    string       `json:"status"`
	CriadoEm  time.Time    `json:"criado_em"`
	Total     string       `json:"total"`
	Comprador string       `json:"comprador"`
	Itens     []itemPedido `json:"itens"`
	Detalhe   *detalhe     `json:"detalhe,omitempty"` // só em ObterPedido (a lista traz o resumo)
}

// detalhe é o que só o pedido individual traz: comprador, endereço, frete e tarifas (CV-05).
type detalhe struct {
	Envio         string    `json:"envio"`
	Nome          string    `json:"nome"`
	Documento     string    `json:"documento"`
	Tipo          string    `json:"tipo"`
	Email         string    `json:"email"`
	Telefone      string    `json:"telefone"`
	CEP           string    `json:"cep"`
	Logradouro    string    `json:"logradouro"`
	Numero        string    `json:"numero"`
	Complemento   string    `json:"complemento"`
	Bairro        string    `json:"bairro"`
	Cidade        string    `json:"cidade"`
	UF            string    `json:"uf"`
	Frete         string    `json:"frete"`
	FreteVendedor string    `json:"frete_vendedor"`
	Comissao      string    `json:"comissao"`
	TarifaFixa    string    `json:"tarifa_fixa"`
	PagoEm        time.Time `json:"pago_em"`
	MotivoCancel  string    `json:"motivo_cancelamento"`
}

type itemPedido struct {
	Anuncio  string `json:"anuncio"`
	Variacao string `json:"variacao"`
	SKU      string `json:"sku"`
	Titulo   string `json:"titulo"`
	Qtd      int    `json:"qtd"`
	Preco    string `json:"preco"`
}

func pedidoParaJSON(p conector.PedidoCanal) pedidoJSON {
	o := pedidoJSON{ID: p.ExtID, Pacote: p.ExtPackID, Status: p.Status, CriadoEm: p.CriadoEm, Total: p.Total.String(), Comprador: p.Comprador}
	for _, i := range p.Itens {
		o.Itens = append(o.Itens, itemPedido{i.AnuncioExtID, i.VariacaoExtID, i.SKU, i.Titulo, i.Qtd, i.Preco.String()})
	}
	return o
}

func (s *Servidor) listarPedidos(w http.ResponseWriter, r *http.Request) {
	if !s.autoriza(w, r, "listar-pedidos") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	const por = 2
	desde, _ := time.Parse(time.RFC3339, r.URL.Query().Get("desde"))
	var todos []pedidoJSON
	for _, id := range s.pedidos.Ordem() {
		if p, _ := s.pedidos.Obter(id); !p.CriadoEm.Before(desde) {
			todos = append(todos, pedidoParaJSON(p.PedidoCanal))
		}
	}
	ini, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
	fim := min(ini+por, len(todos))
	out := struct {
		Itens   []pedidoJSON `json:"itens"`
		Proximo string       `json:"proximo"`
	}{Itens: []pedidoJSON{}}
	if ini < len(todos) {
		out.Itens = todos[ini:fim]
	}
	if fim < len(todos) {
		out.Proximo = strconv.Itoa(fim)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (s *Servidor) pedidoPorID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/pedidos/")
	id, acao, _ := strings.Cut(rest, "/")
	rota := "pedido"
	if acao != "" {
		rota = "pedido-" + acao
	}
	if !s.autoriza(w, r, rota) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	reg, ok := s.pedidos.Obter(id)
	if !ok {
		http.Error(w, `{"erro":"nao encontrado"}`, http.StatusNotFound)
		return
	}
	p := reg.PedidoCanal
	w.Header().Set("Content-Type", "application/json")
	switch {
	case acao == "" && r.Method == http.MethodGet:
		o := pedidoParaJSON(p)
		c, e := p.Cliente, p.Cliente.Endereco
		o.Detalhe = &detalhe{Envio: p.ExtEnvioID, Nome: c.Nome, Documento: c.Documento, Tipo: c.Tipo, Email: c.Email, Telefone: c.Telefone, CEP: e.CEP, Logradouro: e.Logradouro, Numero: e.Numero,
			Complemento: e.Complemento, Bairro: e.Bairro, Cidade: e.Cidade, UF: e.UF, Frete: p.Frete.String(), FreteVendedor: p.FreteVendedor.String(), Comissao: p.Comissao.String(),
			TarifaFixa: p.TarifaFixa.String(), PagoEm: p.PagoEm, MotivoCancel: p.MotivoCancel}
		_ = json.NewEncoder(w).Encode(o)
	case acao == "nfe" && r.Method == http.MethodPost:
		var corpo struct {
			Chave string `json:"chave"`
			XML   string `json:"xml"`
		}
		if err := json.NewDecoder(r.Body).Decode(&corpo); err != nil || corpo.Chave == "" || corpo.XML == "" {
			http.Error(w, `{"erro":"corpo"}`, http.StatusBadRequest)
			return
		}
		for ped, ch := range s.nfes {
			if ch == corpo.Chave && ped != id {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = json.NewEncoder(w).Encode(map[string]string{"codigo": "duplicated_fiscal_key", "motivo": "Esta nota já foi enviada para outro pedido."})
				return
			}
		}
		s.nfes[id] = corpo.Chave
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

// ---------- conector ----------

// Conector fala com o Servidor falso pelo contrato dos canais.
type Conector struct {
	base    string
	cliente *http.Client
}

// NovoConector liga o conector ao servidor; cliente nil usa o cliente seguro (rede local liberada, como em teste).
func NovoConector(s *Servidor, cliente *http.Client) *Conector {
	if cliente == nil {
		cliente = conector.NovoClienteHTTP(false, 10*time.Second)
	}
	return &Conector{base: s.URL, cliente: cliente}
}

func (c *Conector) Canal() string { return Canal }
func (c *Conector) Recursos() conector.Recursos {
	return conector.Recursos{Anuncios: true, Estoque: true, Preco: true, Pedidos: true, NFe: true}
}
func (c *Conector) Limite() conector.Limite {
	return conector.Limite{Chamadas: 50, Janela: time.Second}
}

func (c *Conector) URLAutorizacao(state, retorno string) string {
	return c.base + "/autorizar?" + url.Values{"state": {state}, "redirect_uri": {retorno}}.Encode()
}

func (c *Conector) TrocarCodigo(ctx context.Context, code, retorno string) (conector.Credencial, conector.ContaExterna, error) {
	var out struct {
		Acesso    string `json:"access_token"`
		Renovacao string `json:"refresh_token"`
		Expira    int    `json:"expires_in"`
		UserID    string `json:"user_id"`
		Tipo      string `json:"tipo"`
		Apelido   string `json:"apelido"`
		Escopo    string `json:"scope"`
	}
	if err := c.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {retorno}}, &out); err != nil {
		return conector.Credencial{}, conector.ContaExterna{}, err
	}
	return conector.Credencial{Acesso: out.Acesso, Renovacao: out.Renovacao, ExpiraEm: time.Now().Add(time.Duration(out.Expira) * time.Second)},
		conector.ContaExterna{ID: out.UserID, Apelido: out.Apelido, Tipo: out.Tipo, Escopos: strings.Fields(out.Escopo)}, nil
}

func (c *Conector) Renovar(ctx context.Context, cr conector.Credencial) (conector.Credencial, error) {
	var out struct {
		Acesso    string `json:"access_token"`
		Renovacao string `json:"refresh_token"`
		Expira    int    `json:"expires_in"`
	}
	if err := c.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {cr.Renovacao}}, &out); err != nil {
		return conector.Credencial{}, err
	}
	return conector.Credencial{Acesso: out.Acesso, Renovacao: out.Renovacao, ExpiraEm: time.Now().Add(time.Duration(out.Expira) * time.Second)}, nil
}

func (c *Conector) token(ctx context.Context, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.cliente.Do(req)
	if err != nil {
		return &conector.ErrIndisponivel{Msg: "não foi possível falar com o canal"}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusBadRequest:
		return &conector.ErrAutenticacao{Codigo: "invalid_grant", Msg: "O canal recusou a autorização. Conecte a conta novamente."}
	case resp.StatusCode >= 500:
		return &conector.ErrIndisponivel{Msg: "o canal está indisponível no momento"}
	case resp.StatusCode != http.StatusOK:
		return &conector.ErrIndisponivel{Msg: "resposta inesperada do canal"}
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// chamar faz uma chamada autenticada e traduz o status para os erros do contrato.
func (c *Conector) chamar(ctx context.Context, cr conector.Credencial, metodo, caminho string, corpo, saida any) error {
	var rd *strings.Reader
	if corpo != nil {
		b, _ := json.Marshal(corpo)
		rd = strings.NewReader(string(b))
	} else {
		rd = strings.NewReader("")
	}
	req, err := http.NewRequestWithContext(ctx, metodo, c.base+caminho, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cr.Acesso)
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.cliente.Do(req)
	if err != nil {
		return &conector.ErrIndisponivel{Msg: "não foi possível falar com o canal"}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return &conector.ErrAutenticacao{Codigo: "token_invalido", Msg: "O canal recusou o acesso da conta."}
	case resp.StatusCode == http.StatusTooManyRequests:
		return conector.ErroLimite(resp.Header, time.Second, "")
	case resp.StatusCode == http.StatusUnprocessableEntity:
		var r struct{ Codigo, Motivo string }
		_ = json.NewDecoder(resp.Body).Decode(&r)
		return &conector.ErrRegra{Codigo: r.Codigo, Msg: r.Motivo}
	case resp.StatusCode == http.StatusNotFound:
		return &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "O canal não encontrou o registro."}
	case resp.StatusCode >= 500:
		return &conector.ErrIndisponivel{Msg: "o canal está indisponível no momento"}
	case resp.StatusCode/100 != 2:
		return &conector.ErrRegra{Codigo: "recusado", Msg: "O canal recusou o pedido."}
	}
	if saida == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(saida)
}

func deJSON(a anuncioJSON) conector.Anuncio {
	p := num.DecOuZero(a.Preco)
	o := conector.Anuncio{ExtID: a.ID, Titulo: a.Titulo, Permalink: a.Permalink, SKU: a.SKU, Estado: a.Estado, Preco: p, Qtd: a.Qtd}
	for _, v := range a.Variacoes {
		o.Variacoes = append(o.Variacoes, conector.Variacao{ExtID: v.ID, SKU: v.SKU, Qtd: v.Qtd})
	}
	return o
}

func (c *Conector) ListarAnuncios(ctx context.Context, cr conector.Credencial, cursor string) (conector.Pagina[conector.Anuncio], error) {
	var r struct {
		Itens   []anuncioJSON `json:"itens"`
		Proximo string        `json:"proximo"`
	}
	if err := c.chamar(ctx, cr, http.MethodGet, "/anuncios?cursor="+url.QueryEscape(cursor), nil, &r); err != nil {
		return conector.Pagina[conector.Anuncio]{}, err
	}
	out := conector.Pagina[conector.Anuncio]{Proximo: r.Proximo}
	for _, a := range r.Itens {
		out.Itens = append(out.Itens, deJSON(a))
	}
	return out, nil
}

func (c *Conector) ObterAnuncios(ctx context.Context, cr conector.Credencial, ids []string) ([]conector.Anuncio, error) {
	var out []conector.Anuncio
	for _, id := range ids {
		var a anuncioJSON
		err := c.chamar(ctx, cr, http.MethodGet, "/anuncios/"+url.PathEscape(id), nil, &a)
		if regra, ok := conector.Regra(err); ok && regra.Codigo == "nao_encontrado" {
			continue // anúncio que sumiu não vem na lista
		}
		if err != nil {
			return nil, err
		}
		out = append(out, deJSON(a))
	}
	return out, nil
}

func (c *Conector) AtualizarEstoque(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, qtd int) error {
	return c.chamar(ctx, cr, http.MethodPut, "/anuncios/"+url.PathEscape(alvo.AnuncioExtID)+"/estoque", map[string]any{"variacao": alvo.VariacaoExtID, "qtd": qtd}, nil)
}

func (c *Conector) AtualizarPreco(ctx context.Context, cr conector.Credencial, alvo conector.Alvo, preco decimal.Decimal) error {
	return c.chamar(ctx, cr, http.MethodPut, "/anuncios/"+url.PathEscape(alvo.AnuncioExtID)+"/preco", map[string]any{"variacao": alvo.VariacaoExtID, "preco": preco.String()}, nil)
}

func dePedido(p pedidoJSON) conector.PedidoCanal {
	t := num.DecOuZero(p.Total)
	o := conector.PedidoCanal{ExtID: p.ID, ExtPackID: p.Pacote, Status: p.Status, CriadoEm: p.CriadoEm, Total: t, Comprador: p.Comprador}
	for _, i := range p.Itens {
		pr := num.DecOuZero(i.Preco)
		o.Itens = append(o.Itens, conector.ItemPedido{AnuncioExtID: i.Anuncio, VariacaoExtID: i.Variacao, SKU: i.SKU, Titulo: i.Titulo, Qtd: i.Qtd, Preco: pr})
	}
	if d := p.Detalhe; d != nil {
		dec := num.DecOuZero
		o.Detalhado, o.ExtEnvioID = true, d.Envio
		o.Cliente = conector.CompradorCanal{Nome: d.Nome, Documento: d.Documento, Tipo: d.Tipo, Email: d.Email, Telefone: d.Telefone,
			Endereco: conector.EnderecoCanal{CEP: d.CEP, Logradouro: d.Logradouro, Numero: d.Numero, Complemento: d.Complemento, Bairro: d.Bairro, Cidade: d.Cidade, UF: d.UF}}
		o.Frete, o.FreteVendedor, o.Comissao, o.TarifaFixa, o.PagoEm, o.MotivoCancel = dec(d.Frete), dec(d.FreteVendedor), dec(d.Comissao), dec(d.TarifaFixa), d.PagoEm, d.MotivoCancel
	}
	return o
}

func (c *Conector) ListarPedidos(ctx context.Context, cr conector.Credencial, desde time.Time, cursor string) (conector.Pagina[conector.PedidoCanal], error) {
	var r struct {
		Itens   []pedidoJSON `json:"itens"`
		Proximo string       `json:"proximo"`
	}
	q := url.Values{"desde": {desde.UTC().Format(time.RFC3339)}, "cursor": {cursor}}
	if err := c.chamar(ctx, cr, http.MethodGet, "/pedidos?"+q.Encode(), nil, &r); err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	out := conector.Pagina[conector.PedidoCanal]{Proximo: r.Proximo}
	for _, p := range r.Itens {
		out.Itens = append(out.Itens, dePedido(p))
	}
	return out, nil
}

func (c *Conector) ObterPedido(ctx context.Context, cr conector.Credencial, id string) (conector.PedidoCanal, error) {
	var p pedidoJSON
	if err := c.chamar(ctx, cr, http.MethodGet, "/pedidos/"+url.PathEscape(id), nil, &p); err != nil {
		return conector.PedidoCanal{}, err
	}
	return dePedido(p), nil
}

func (c *Conector) EnviarNFe(ctx context.Context, cr conector.Credencial, pedidoExtID, chave string, xml []byte) error {
	return c.chamar(ctx, cr, http.MethodPost, "/pedidos/"+url.PathEscape(pedidoExtID)+"/nfe", map[string]string{"chave": chave, "xml": string(xml)}, nil)
}

// LerAviso confere a assinatura HMAC (X-Fake-Assinatura) e lê {"vendedor","topico","recurso","id"}.
func (c *Conector) LerAviso(corpo []byte, cab http.Header) ([]conector.Aviso, error) {
	if !hmac.Equal([]byte(cab.Get("X-Fake-Assinatura")), []byte(Assinar(corpo))) {
		return nil, conector.ErrAvisoInvalido
	}
	var n struct{ Vendedor, Topico, Recurso, ID string }
	if err := json.Unmarshal(corpo, &n); err != nil || n.Vendedor == "" || n.Topico == "" {
		return nil, conector.ErrAvisoInvalido
	}
	a := conector.Aviso{ExtContaID: n.Vendedor, Topico: n.Topico, Recurso: n.Recurso}
	if n.ID != "" {
		a.ChaveDedupe = "id:" + n.ID
	}
	return []conector.Aviso{a}, nil
}

// Mundo adapta o Servidor ao contrato.Mundo, para a suíte de contrato e os testes do service.
type Mundo struct{ *Servidor }

func NovoMundo() *Mundo { return &Mundo{Novo()} }

func (m *Mundo) Codigo() string         { return "ok-codigo" }
func (m *Mundo) CodigoInvalido() string { return "ruim" }
func (m *Mundo) Vendedor() conector.ContaExterna {
	m.mu.Lock()
	defer m.mu.Unlock()
	return conector.ContaExterna{ID: m.vendedor, Tipo: m.pessoa}
}
func (m *Mundo) SemearAnuncios(as []conector.Anuncio) {
	fakeestado.Semear(&m.mu, func() { m.anuncios, m.ordemAnun = map[string]*anuncio{}, nil }, m.AdicionarAnuncio, as)
}
func (m *Mundo) SemearPedidos(ps []conector.PedidoCanal) {
	fakeestado.Semear(&m.mu, m.pedidos.Zerar, m.AdicionarPedido, ps)
}
func (m *Mundo) ChaveDaNota(p string) string { return m.Servidor.ChaveDaNota(p) }
func (m *Mundo) FalharProximas(n int)        { m.Servidor.FalharProximas(n, http.StatusServiceUnavailable) }
func (m *Mundo) Aviso(extConta, topico, recurso, id string) ([]byte, http.Header) {
	corpo, _ := json.Marshal(map[string]string{"vendedor": extConta, "topico": topico, "recurso": recurso, "id": id})
	return corpo, http.Header{"X-Fake-Assinatura": {Assinar(corpo)}}
}
func (m *Mundo) AvisoAdulterado() ([]byte, http.Header) {
	corpo, _ := json.Marshal(map[string]string{"vendedor": "V1", "topico": "pedidos", "recurso": "P1"})
	return corpo, http.Header{"X-Fake-Assinatura": {"00ff"}}
}
func (m *Mundo) Fechar() { m.Server.Close() }
