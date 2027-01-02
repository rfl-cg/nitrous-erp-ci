package asaas

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/falsos"
	"nitrous/api/internal/platform/token"
)

// RotaWebhook é onde o Nitrous recebe os avisos do Asaas.
const RotaWebhook = "/v1/publico/cobranca/asaas"

// Falso é um Asaas de mentira, em memória, que imita o ambiente de testes (clientes, cobranças, exclusão, estorno, confirmar, vencer e
// o webhook). Nunca é montado em produção. Nada aqui fala com a rede externa: como transporte do cliente ele atende no próprio processo.
type Falso struct {
	falsos.Falhas // FalharProximas(n, status): recusa as n próximas chamadas

	mu sync.Mutex
	// Configuração (defina antes de usar).
	Chave        string
	TokenWebhook string
	// Destino recebe os avisos no próprio processo (o roteador do app). Sem ele, os avisos só ficam em Eventos.
	Destino http.Handler
	Now     func() time.Time

	Chamadas       map[string]int
	PerderResposta int // as próximas criações de cobrança são gravadas, mas a resposta é um 502

	clientes  map[string]*ClienteExterno
	cobrancas map[string]*Cobranca
	ordem     []string
	eventos   []Evento
	seq       int
}

// Evento é o corpo de um aviso como o Asaas o envia.
type Evento struct {
	ID       string    `json:"id"`
	Evento   string    `json:"event"`
	CriadoEm string    `json:"dateCreated"`
	Cobranca *Cobranca `json:"payment"`
}

func NovoFalso(chave, tokenWebhook string) *Falso {
	f := &Falso{Chave: chave, TokenWebhook: tokenWebhook, Now: time.Now}
	f.Reiniciar()
	return f
}

// Reiniciar limpa o estado (a configuração fica).
func (f *Falso) Reiniciar() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Chamadas, f.PerderResposta = map[string]int{}, 0
	f.clientes, f.cobrancas, f.ordem, f.eventos = map[string]*ClienteExterno{}, map[string]*Cobranca{}, nil, nil
	f.FalharProximas(0, 0)
}

// Contagem devolve quantas vezes a operação foi chamada.
func (f *Falso) Contagem(op string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Chamadas[op]
}

// RoundTrip faz do falso o transporte do cliente: a chamada não sai do processo.
func (f *Falso) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	if r.Body == nil {
		r.Body = io.NopCloser(bytes.NewReader(nil))
	}
	f.ServeHTTP(w, r)
	return w.Result(), nil
}

func erro(w http.ResponseWriter, status int, codigo string) {
	falsos.JSON(w, status, map[string]any{"errors": []map[string]string{{"code": codigo, "description": codigo}}})
}

// ServeHTTP atende a API. Aceita o caminho com ou sem os prefixos de montagem: o que vale é o que vem depois de «/v3».
func (f *Falso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, p, ok := strings.Cut(r.URL.Path, "/v3")
	if !ok {
		erro(w, http.StatusNotFound, "not_found")
		return
	}
	// as rotas do ambiente de testes (confirmar e vencer) servem para o E2E, que não tem a chave
	if s, sandbox := strings.CutPrefix(p, "/sandbox/payment/"); sandbox && r.Method == http.MethodPost {
		id, acao, _ := strings.Cut(s, "/")
		var err error
		switch acao {
		case "confirm":
			err = f.Confirmar(id, FormaPix)
		case "overdue":
			err = f.Vencer(id)
		default:
			err = errDesconhecida
		}
		if err != nil {
			erro(w, http.StatusNotFound, "not_found")
			return
		}
		falsos.JSON(w, http.StatusOK, map[string]any{"id": id})
		return
	}
	if r.Header.Get("access_token") != f.Chave {
		erro(w, http.StatusUnauthorized, "invalid_access_token")
		return
	}
	if status, falhou := f.Falhar(); falhou {
		erro(w, status, "falha_programada")
		return
	}
	corpo, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case p == "/customers" && r.Method == http.MethodPost:
		f.Chamadas["criar_cliente"]++
		var in NovoClienteExterno
		if json.Unmarshal(corpo, &in) != nil || in.Nome == "" || in.CpfCnpj == "" {
			erro(w, http.StatusBadRequest, "invalid_customer")
			return
		}
		c := &ClienteExterno{ID: "cus_" + token.Hex(8), CpfCnpj: in.CpfCnpj, ReferenciaExterna: in.ReferenciaExterna}
		f.clientes[c.ID] = c
		falsos.JSON(w, http.StatusOK, c)
	case p == "/customers" && r.Method == http.MethodGet:
		f.Chamadas["buscar_clientes"]++
		out := []ClienteExterno{}
		for _, c := range f.clientes {
			if d := r.URL.Query().Get("cpfCnpj"); d == "" || c.CpfCnpj == d {
				out = append(out, *c)
			}
		}
		slices.SortFunc(out, func(a, b ClienteExterno) int { return strings.Compare(a.ID, b.ID) })
		falsos.JSON(w, http.StatusOK, map[string]any{"data": out, "hasMore": false})
	case p == "/payments" && r.Method == http.MethodPost:
		f.criar(w, corpo)
	case p == "/payments" && r.Method == http.MethodGet:
		f.listar(w, r)
	case strings.HasPrefix(p, "/payments/"):
		f.uma(w, r, strings.TrimPrefix(p, "/payments/"), corpo)
	default:
		erro(w, http.StatusNotFound, "not_found")
	}
}

func (f *Falso) criar(w http.ResponseWriter, corpo []byte) {
	f.Chamadas["criar_cobranca"]++
	var in NovaCobranca
	v := decimal.Zero
	if json.Unmarshal(corpo, &in) == nil {
		v, _ = decimal.NewFromString(in.Valor.String())
	}
	if f.clientes[in.Cliente] == nil || !v.IsPositive() || in.Vencimento == "" {
		erro(w, http.StatusBadRequest, "invalid_payment")
		return
	}
	f.seq++
	id := "pay_" + strconv.Itoa(f.seq) + token.Hex(6)
	c := &Cobranca{ID: id, Cliente: in.Cliente, Status: StatusPendente, Forma: in.Forma, Valor: v, Vencimento: in.Vencimento,
		ReferenciaExterna: in.ReferenciaExterna, Link: "https://sandbox.asaas.com/i/" + id, LinkBoleto: "https://sandbox.asaas.com/b/pdf/" + id}
	f.cobrancas[id] = c
	f.ordem = append(f.ordem, id)
	if f.PerderResposta > 0 {
		f.PerderResposta--
		erro(w, http.StatusBadGateway, "resposta_perdida")
		return
	}
	falsos.JSON(w, http.StatusOK, c)
}

func (f *Falso) listar(w http.ResponseWriter, r *http.Request) {
	f.Chamadas["listar_cobrancas"]++
	q := r.URL.Query()
	out := []Cobranca{}
	for _, id := range f.ordem {
		c := f.cobrancas[id]
		if c.Excluida || (q.Get("externalReference") != "" && c.ReferenciaExterna != q.Get("externalReference")) ||
			(q.Get("customer") != "" && c.Cliente != q.Get("customer")) || (q.Get("status") != "" && c.Status != q.Get("status")) ||
			(q.Get("paymentDate[ge]") != "" && c.PagoEm < q.Get("paymentDate[ge]")) {
			continue
		}
		out = append(out, *c)
	}
	de, _ := strconv.Atoi(q.Get("offset"))
	de = min(max(de, 0), len(out))
	ate := min(de+100, len(out))
	falsos.JSON(w, http.StatusOK, map[string]any{"data": out[de:ate], "hasMore": ate < len(out)})
}

// uma atende /payments/{id}[/refund|/bankSlip/refund]. Chamada com a trava.
func (f *Falso) uma(w http.ResponseWriter, r *http.Request, resto string, corpo []byte) {
	id, acao, _ := strings.Cut(resto, "/")
	c := f.cobrancas[id]
	if c == nil {
		erro(w, http.StatusNotFound, "not_found")
		return
	}
	switch {
	case acao == "" && r.Method == http.MethodGet:
		f.Chamadas["obter_cobranca"]++
		falsos.JSON(w, http.StatusOK, c)
	case acao == "" && r.Method == http.MethodDelete:
		f.Chamadas["excluir_cobranca"]++
		if c.Paga() {
			erro(w, http.StatusBadRequest, "invalid_action")
			return
		}
		c.Excluida = true
		falsos.JSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
	case acao == "refund" && r.Method == http.MethodPost:
		f.Chamadas["estornar"]++
		var in struct {
			Valor decimal.Decimal `json:"value"`
		}
		_ = json.Unmarshal(corpo, &in)
		if in.Valor.IsZero() {
			in.Valor = c.Valor.Sub(c.Estornado())
		}
		if !c.Paga() || c.Forma == FormaBoleto || in.Valor.GreaterThan(c.Valor.Sub(c.Estornado())) || (c.Forma == FormaCartao && !in.Valor.Equal(c.Valor)) {
			erro(w, http.StatusBadRequest, "invalid_action")
			return
		}
		c.Estornos = append(c.Estornos, Estorno{Status: EstornoConcluido, Valor: in.Valor})
		if c.Estornado().Equal(c.Valor) {
			c.Status = StatusEstornada
		}
		falsos.JSON(w, http.StatusOK, c)
	case acao == "bankSlip/refund" && r.Method == http.MethodPost:
		f.Chamadas["estornar_boleto"]++
		if !c.Paga() || c.Forma != FormaBoleto {
			erro(w, http.StatusBadRequest, "invalid_action")
			return
		}
		c.Status = StatusEstornoReq
		falsos.JSON(w, http.StatusOK, map[string]any{"requestUrl": "https://sandbox.asaas.com/estorno/" + id})
	default:
		erro(w, http.StatusNotFound, "not_found")
	}
}

// ---------- controle (testes e E2E) ----------

var errDesconhecida = &ErroAPI{Status: http.StatusNotFound, Codigo: "not_found"}

// PorReferencia acha a cobrança viva pela externalReference.
func (f *Falso) PorReferencia(ref string) (Cobranca, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.cobrancas {
		if c.ReferenciaExterna == ref && !c.Excluida {
			return *c, true
		}
	}
	return Cobranca{}, false
}

// Cobrancas devolve todas, na ordem de criação (as excluídas também).
func (f *Falso) Cobrancas() []Cobranca {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Cobranca, 0, len(f.ordem))
	for _, id := range f.ordem {
		out = append(out, *f.cobrancas[id])
	}
	return out
}

// Mudar altera a cobrança sem avisar (para a conciliação e para avisos fora de ordem).
func (f *Falso) Mudar(id string, fn func(*Cobranca)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.cobrancas[id]
	if c == nil {
		return errDesconhecida
	}
	fn(c)
	return nil
}

func (f *Falso) mudarEAvisar(id, evento string, fn func(*Cobranca)) error {
	if err := f.Mudar(id, fn); err != nil {
		return err
	}
	f.Avisar(evento, id)
	return nil
}

// Confirmar paga a cobrança pela forma dada e avisa.
func (f *Falso) Confirmar(id, forma string) error {
	return f.mudarEAvisar(id, "PAYMENT_RECEIVED", func(c *Cobranca) {
		c.Status, c.Forma, c.PagoEm = StatusRecebida, forma, f.Now().Format("2006-01-02")
	})
}

// Vencer marca a cobrança como vencida e avisa.
func (f *Falso) Vencer(id string) error {
	return f.mudarEAvisar(id, "PAYMENT_OVERDUE", func(c *Cobranca) { c.Status = StatusVencida })
}

// Contestar abre a contestação do cartão e avisa.
func (f *Falso) Contestar(id string) error {
	return f.mudarEAvisar(id, "PAYMENT_CHARGEBACK_REQUESTED", func(c *Cobranca) { c.Status = StatusContestada })
}

// Avisar monta um evento novo sobre a cobrança e o entrega. Devolve o evento, para os testes o repetirem com Entregar.
func (f *Falso) Avisar(evento, cobrancaID string) Evento {
	f.mu.Lock()
	ev := Evento{ID: "evt_" + token.Hex(12), Evento: evento, CriadoEm: f.Now().Format("2006-01-02 15:04:05")}
	if c := f.cobrancas[cobrancaID]; c != nil {
		copia := *c
		ev.Cobranca = &copia
	}
	f.eventos = append(f.eventos, ev)
	f.mu.Unlock()
	f.Entregar(ev)
	return ev
}

// Eventos devolve os avisos emitidos.
func (f *Falso) Eventos() []Evento {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.eventos)
}

// Entregar envia o aviso ao Destino com o token e devolve o status (0 = sem destino). Chame sem a trava.
func (f *Falso) Entregar(ev Evento) int {
	if f.Destino == nil {
		return 0
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return 0
	}
	r := httptest.NewRequest(http.MethodPost, RotaWebhook, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("asaas-access-token", f.TokenWebhook)
	w := httptest.NewRecorder()
	f.Destino.ServeHTTP(w, r)
	return w.Code
}
