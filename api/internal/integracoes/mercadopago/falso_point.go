package mercadopago

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/falsos"
	"nitrous/api/internal/platform/num"
)

// Maquininha Point do Mercado Pago de mentira (MP-04): terminais e ordens. Nenhuma maquininha real existe aqui.

// Terminais do falso: um no modo integrado e um fora dele.
const (
	TerminalFalso       = "PAX_A910__SBX0000001"
	TerminalFalsoAvulso = "NEWLAND_N950__SBX0000002"
)

type ordemFalsa struct {
	ID, Ref, Usuario, Terminal, Status, Detalhe, PagID, PagamentoID, Meio, Chave string
	Valor                                                                        decimal.Decimal
	Parcelas                                                                     int
}

func (o *ordemFalsa) json() map[string]any {
	v := json.Number(o.Valor.StringFixed(2))
	pg := map[string]any{"id": o.PagID, "amount": v, "status": o.Status, "status_detail": o.Detalhe}
	if o.Status == "processed" || o.Status == "refunded" {
		pg["paid_amount"], pg["reference_id"] = v, o.PagamentoID
		pg["payment_method"] = map[string]any{"type": o.Meio, "installments": o.Parcelas}
	}
	return map[string]any{"id": o.ID, "type": "point", "status": o.Status, "status_detail": o.Detalhe, "external_reference": o.Ref,
		"config":       map[string]any{"point": map[string]any{"terminal_id": o.Terminal}},
		"transactions": map[string]any{"payments": []any{pg}}}
}

func (f *Falso) modoDe(user, terminal string) string {
	if m := f.terminais[user+"|"+terminal]; m != "" {
		return m
	}
	if terminal == TerminalFalso {
		return ModoIntegrado
	}
	return "STANDALONE"
}

// apiPoint atende as rotas da Point; o chamador já autenticou e segura o f.mu.
func (f *Falso) apiPoint(w http.ResponseWriter, r *http.Request, user string) bool {
	p := r.URL.Path
	switch {
	case p == "/terminals/v1/list" && r.Method == http.MethodGet:
		f.conta("terminais")
		l := []map[string]any{}
		for _, t := range []string{TerminalFalso, TerminalFalsoAvulso} {
			l = append(l, map[string]any{"id": t, "store_id": "1", "external_pos_id": "CAIXA01", "operating_mode": f.modoDe(user, t)})
		}
		falsos.JSON(w, http.StatusOK, map[string]any{"data": map[string]any{"terminals": l}})
	case p == "/terminals/v1/setup" && r.Method == http.MethodPatch:
		f.conta("terminal_modo")
		var in struct {
			Terminais []struct {
				ID   string `json:"id"`
				Modo string `json:"operating_mode"`
			} `json:"terminals"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in) //json:ok corpo torto não muda nada no falso
		for _, t := range in.Terminais {
			f.terminais[user+"|"+t.ID] = t.Modo
		}
		falsos.JSON(w, http.StatusOK, map[string]any{"terminals": in.Terminais})
	case p == "/v1/orders" && r.Method == http.MethodGet:
		f.conta("buscar_ordens")
		l := []any{}
		for _, o := range f.ordens {
			if o.Usuario == user && o.Ref == r.URL.Query().Get("external_reference") {
				l = append(l, o.json())
			}
		}
		falsos.JSON(w, http.StatusOK, map[string]any{"data": l})
	case p == "/v1/orders" && r.Method == http.MethodPost:
		f.criarOrdem(w, r, user)
	case strings.HasPrefix(p, "/v1/orders/"):
		resto := strings.TrimPrefix(p, "/v1/orders/")
		id, acao, _ := strings.Cut(resto, "/")
		o := f.ordens[id]
		if o == nil || o.Usuario != user {
			falsos.JSON(w, http.StatusNotFound, map[string]string{"message": "order not found"})
			return true
		}
		switch {
		case acao == "" && r.Method == http.MethodGet:
			f.conta("obter_ordem")
			falsos.JSON(w, http.StatusOK, o.json())
		case acao == "cancel" && r.Method == http.MethodPost:
			f.conta("cancelar_ordem")
			if o.Status != "created" && o.Status != "at_terminal" {
				falsos.JSON(w, http.StatusConflict, map[string]string{"message": "cannot_cancel_order"})
				return true
			}
			o.Status, o.Detalhe = "canceled", "canceled"
			falsos.JSON(w, http.StatusOK, o.json())
		default:
			falsos.JSON(w, http.StatusNotFound, map[string]string{"message": "rota desconhecida do falso"})
		}
	default:
		return false
	}
	return true
}

func (f *Falso) criarOrdem(w http.ResponseWriter, r *http.Request, user string) {
	f.conta("criar_ordem")
	var in struct {
		Ref        string `json:"external_reference"`
		Transacoes struct {
			Pagamentos []struct {
				Valor decimal.Decimal `json:"amount"`
			} `json:"payments"`
		} `json:"transactions"`
		Config struct {
			Point struct {
				Terminal string `json:"terminal_id"`
			} `json:"point"`
		} `json:"config"`
	}
	chave := r.Header.Get("X-Idempotency-Key")
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil || chave == "" || len(in.Transacoes.Pagamentos) != 1 ||
		!in.Transacoes.Pagamentos[0].Valor.IsPositive() {
		falsos.JSON(w, http.StatusBadRequest, map[string]string{"message": "ordem inválida"})
		return
	}
	if seg := f.segurar; seg != nil { // criação lenta: só o primeiro pedido fica preso, sem travar o resto do falso
		f.segurar = nil
		f.mu.Unlock()
		<-seg
		f.mu.Lock()
	}
	modo := ""
	if len(f.falhasCriacao) > 0 {
		modo, f.falhasCriacao = f.falhasCriacao[0], f.falhasCriacao[1:]
	}
	if fr, ok := falhasCriacao[modo]; ok { // o pedido não vira ordem
		falsos.JSON(w, fr.status, map[string]any{"errors": []map[string]string{{"code": fr.codigo, "message": fr.codigo}}})
		return
	}
	term := in.Config.Point.Terminal
	o := f.ordens[f.chavesOrdem[user+"|"+chave]]
	if o == nil {
		if f.modoDe(user, term) != ModoIntegrado {
			falsos.JSON(w, http.StatusForbidden, map[string]string{"message": "forbidden_checking_terminal_owner"})
			return
		}
		for _, x := range f.ordens {
			if x.Usuario == user && x.Terminal == term && (x.Status == "created" || x.Status == "at_terminal") {
				falsos.JSON(w, http.StatusConflict, map[string]any{"errors": []map[string]string{{"code": "already_queued_order_for_terminal", "message": "There is an order queued for the terminal."}}})
				return
			}
		}
		o = &ordemFalsa{ID: "ORD" + strings.ToUpper(aleatorio(13)), PagID: "PAY" + strings.ToUpper(aleatorio(13)), Ref: in.Ref, Usuario: user, Terminal: term,
			Status: "created", Detalhe: "created", Chave: chave, Valor: in.Transacoes.Pagamentos[0].Valor, Parcelas: 1, Meio: "credit_card"}
		f.ordens[o.ID] = o
		f.chavesOrdem[user+"|"+chave] = o.ID
	}
	if f.PerderResposta > 0 || modo == "perdida" {
		f.PerderResposta = max(f.PerderResposta-1, 0)
		falsos.JSON(w, http.StatusBadGateway, map[string]string{"message": "resposta perdida"})
		return
	}
	falsos.JSON(w, http.StatusCreated, o.json())
}

// falhasCriacao são as respostas de erro que a criação de ordem pode simular (sem criar a ordem).
var falhasCriacao = map[string]struct {
	status int
	codigo string
}{
	"nao_chegou":    {http.StatusBadGateway, "bad_gateway"},
	"erro500":       {http.StatusInternalServerError, "idempotency_validation_failed"},
	"limite":        {http.StatusTooManyRequests, "too_many_requests"},
	"travada":       {http.StatusLocked, "resource_locked"},
	"chave_usada":   {http.StatusConflict, "idempotency_key_already_used"},
	"sem_permissao": {http.StatusForbidden, "forbidden_checking_terminal_owner"},
	"recusa":        {http.StatusBadRequest, "property_value"},
}

// SimularCriacao enfileira o que acontece com as próximas criações de ordem: uma chave de falhasCriacao, ou «perdida» (a ordem é
// criada, a resposta não chega).
func (f *Falso) SimularCriacao(modos ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.falhasCriacao = append(f.falhasCriacao, modos...)
}

// SegurarCriacao prende a próxima criação de ordem até a função devolvida ser chamada (envio ainda em voo).
func (f *Falso) SegurarCriacao() func() {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := make(chan struct{})
	f.segurar = c
	return sync.OnceFunc(func() { close(c) })
}

// Indisponivel faz toda a API responder com o status (0 = volta ao normal).
func (f *Falso) Indisponivel(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Falha = status
}

// AcaoOrdem é o que a «maquininha» faz com a ordem da cobrança (external_reference).
type AcaoOrdem struct {
	Referencia string `json:"referencia"`
	Acao       string `json:"acao"`  // pagar, recusar, expirar, reembolsar, reembolsar_parcial (Valor), contestar, sumir (a ordem passa a responder 404), simular
	Valor      string `json:"valor"` // força um valor diferente do pedido (testa a conferência)
	Meio       string `json:"meio"`
	Parcelas   int    `json:"parcelas"`
	Taxa       string `json:"taxa"`
	Libera     string `json:"libera"` // AAAA-MM-DD; vazio = hoje
	Entregar   *bool  `json:"entregar"`
}

// Maquininha executa a ação e, por padrão, entrega o aviso de ordem. Devolve o id da ordem e o status HTTP do aviso.
func (f *Falso) Maquininha(a AcaoOrdem) (string, int) {
	f.mu.Lock()
	var o *ordemFalsa
	for _, x := range f.ordens {
		if x.Ref == a.Referencia {
			o = x
		}
	}
	if o == nil {
		f.mu.Unlock()
		return "", 0
	}
	if v := num.DecOuZero(a.Valor); v.IsPositive() && a.Acao != "reembolsar_parcial" {
		o.Valor = v
	}
	if a.Meio != "" {
		o.Meio = a.Meio
	}
	if a.Parcelas > 0 {
		o.Parcelas = a.Parcelas
	}
	switch a.Acao {
	case "pagar":
		o.Status, o.Detalhe = "processed", "accredited"
		f.proximoPag++
		o.PagamentoID = strconv.FormatInt(900000000+f.proximoPag, 10)
		libera := time.Now()
		if t, ok := br.DataISOEm(a.Libera, br.Fuso); ok {
			libera = t.Add(12 * time.Hour)
		}
		f.pagamentos[o.PagamentoID] = &pagFalso{ID: o.PagamentoID, Ref: o.Ref, Status: "approved", Detalhe: "accredited", Metodo: o.Meio, Usuario: o.Usuario,
			Valor: o.Valor, Taxa: num.DecOuZero(a.Taxa), Aprovado: time.Now(), Libera: libera}
	case "recusar":
		o.Status, o.Detalhe = "failed", "rejected_by_issuer"
	case "expirar":
		o.Status, o.Detalhe = "expired", "expired"
	case "reembolsar_parcial":
		o.Detalhe = "partially_refunded"
		if pg := f.pagamentos[o.PagamentoID]; pg != nil {
			pg.Reembolsado = num.DecOuZero(a.Valor)
		}
	case "sumir":
		delete(f.ordens, o.ID)
	case "contestar":
		if pg := f.pagamentos[o.PagamentoID]; pg != nil {
			pg.Status = "charged_back"
		}
	case "reembolsar":
		o.Status, o.Detalhe = "refunded", "refunded"
		if pg := f.pagamentos[o.PagamentoID]; pg != nil {
			pg.Status, pg.Reembolsado = "refunded", pg.Valor
		}
	}
	id, ref, status, user := o.ID, o.Ref, o.Status, o.Usuario
	aviso := f.PointAviso
	f.mu.Unlock()
	if a.Entregar != nil && !*a.Entregar {
		return id, 0
	}
	return id, f.AvisarOrdem(aviso, id, ref, status, user, "")
}

// AvisarOrdem faz o POST do aviso de ordem, assinado como o Mercado Pago. segredo vazio = o certo.
func (f *Falso) AvisarOrdem(endereco, ordem, ref, status, usuario, segredo string) int {
	u, err := url.Parse(endereco)
	if err != nil || endereco == "" {
		return 0
	}
	if f.EntregarEm != "" {
		if base, err := url.Parse(f.EntregarEm); err == nil {
			u.Scheme, u.Host = base.Scheme, base.Host
		}
	}
	q := u.Query()
	q.Set("data.id", ordem)
	q.Set("type", "order")
	u.RawQuery = q.Encode()
	corpo, _ := json.Marshal(map[string]any{"action": "order." + status, "type": "order", "user_id": usuario, "data": map[string]string{"id": ordem, "external_reference": ref}})
	req, err := http.NewRequest(http.MethodPost, u.String(), bytes.NewReader(corpo))
	if err != nil {
		return 0
	}
	if segredo == "" {
		segredo = f.WebhookSecret
	}
	rid := aleatorio(8)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-request-id", rid)
	req.Header.Set("x-signature", Assinar(segredo, rid, ordem, time.Now()))
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode
}

func (f *Falso) rotaPoint(w http.ResponseWriter, r *http.Request) {
	var in AcaoOrdem
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in) //json:ok rota de teste do falso
	if in.Acao == "simular" {                                      // referencia = o que as próximas criações fazem (ver SimularCriacao)
		f.SimularCriacao(in.Referencia)
		falsos.JSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	id, st := f.Maquininha(in)
	if id == "" {
		falsos.JSON(w, http.StatusNotFound, map[string]string{"message": "ordem não encontrada"})
		return
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"ordem": id, "aviso": st})
}
