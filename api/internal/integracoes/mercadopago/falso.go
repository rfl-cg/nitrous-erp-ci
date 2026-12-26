package mercadopago

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/url"
	"nitrous/api/internal/platform/falsos"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/token"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"
)

// Falso é um Mercado Pago de mentira, em memória, para os testes Go e o E2E: fala o mesmo HTTP do real (OAuth, usuários,
// preferências, pagamentos, relatório de liberações) e entrega avisos assinados. Nunca é montado em produção (a configuração
// recusa NITROUS_MP_FALSO lá). Nada aqui fala com a rede externa.
type Falso struct {
	mu sync.Mutex
	// Configuração (defina antes de usar).
	ClientID      string
	ClientSecret  string
	WebhookSecret string
	// EntregarEm troca o endereço (esquema e host) onde os avisos são entregues. Dentro do contêiner do E2E, o endereço público
	// da API (porta do host) não existe; este aponta para a porta interna. Vazio = usa a notification_url como veio.
	EntregarEm string
	// Base é o caminho onde o falso está montado (ex.: «/v1/teste/mp»); usado nas URLs que ele devolve (checkout, retorno).
	Base string
	// BaseURL é o endereço externo do falso (esquema e host), para o link de pagamento abrir no navegador.
	BaseURL string

	Chamadas map[string]int
	Falha    int // se > 0, toda chamada da API responde com este status (indisponibilidade)

	codigos      map[string]string // code -> state
	tokens       map[string]string // access -> usuário
	refresh      map[string]string // refresh -> usuário
	prefs        map[string]*prefFalsa
	pagamentos   map[string]*pagFalso
	relatorios   map[string][]byte
	ordemRel     []string
	Extras       []LinhaFalsa // linhas de liberação que não vêm de um pagamento (saque, venda do Mercado Livre…)
	cfgRelat     bool
	proximoPag   int64
	UsuarioFixo  string // se preenchido, toda autorização é da mesma conta (testes de reconexão); vazio = uma conta por autorização
	ExpirarToken bool   // o próximo access_token vence já (testa a renovação)

	// Point (MP-04)
	PointAviso     string // endereço único dos avisos de ordem (no real, o cadastrado na aplicação)
	PerderResposta int    // as próximas criações de ordem são gravadas, mas a resposta é um 502 (testa o reenvio)
	falhasCriacao  []string
	segurar        chan struct{}
	ordens         map[string]*ordemFalsa
	chavesOrdem    map[string]string // usuário|chave -> id
	terminais      map[string]string // usuário|terminal -> modo
}

type prefFalsa struct {
	ID, Ref, Titulo, NotificationURL, Usuario string
	Valor                                     decimal.Decimal
}

type pagFalso struct {
	ID, Ref, PrefID, Status, Detalhe, Metodo, Usuario string
	Valor, Reembolsado, Taxa                          decimal.Decimal
	Aprovado, Libera                                  time.Time
}

// LinhaFalsa é uma linha do relatório de liberações do falso.
type LinhaFalsa struct {
	Data                     time.Time
	OrigemID, Ref, Tipo, Des string
	Credito, Debito          decimal.Decimal
}

func NovoFalso(clientID, clientSecret, webhookSecret string) *Falso {
	f := &Falso{ClientID: clientID, ClientSecret: clientSecret, WebhookSecret: webhookSecret}
	f.Reiniciar()
	return f
}

// Reiniciar limpa o estado (a configuração fica).
func (f *Falso) Reiniciar() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Chamadas, f.Falha, f.Extras, f.cfgRelat, f.ExpirarToken = map[string]int{}, 0, nil, false, false
	f.codigos, f.tokens, f.refresh = map[string]string{}, map[string]string{}, map[string]string{}
	f.prefs, f.pagamentos, f.relatorios, f.ordemRel = map[string]*prefFalsa{}, map[string]*pagFalso{}, map[string][]byte{}, nil
	f.ordens, f.chavesOrdem, f.terminais, f.PerderResposta = map[string]*ordemFalsa{}, map[string]string{}, map[string]string{}, 0
	f.falhasCriacao, f.segurar = nil, nil
}

func aleatorio(n int) string { return token.Hex(n) }

func (f *Falso) conta(op string) {
	f.Chamadas[op]++
}

// Contagem devolve quantas vezes a operação foi chamada.
func (f *Falso) Contagem(op string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Chamadas[op]
}

func (f *Falso) usuarioDe(r *http.Request) (string, bool) {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if u, ok := f.tokens[tok]; ok {
		return u, true
	}
	if strings.HasPrefix(tok, "TEST-") || strings.HasPrefix(tok, "APP_USR-") { // token colado (opção avançada)
		return "7" + strconv.Itoa(len(tok)*1000+int(tok[len(tok)-1])), true
	}
	return "", false
}

// ServeHTTP atende a API do falso. O caminho recebido já vem sem o prefixo de montagem (use http.StripPrefix).
func (f *Falso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	if f.Falha > 0 {
		st := f.Falha
		f.mu.Unlock()
		falsos.JSON(w, st, map[string]string{"message": "indisponível"})
		return
	}
	f.mu.Unlock()
	switch p := r.URL.Path; {
	case p == "/authorization" && r.Method == http.MethodGet:
		f.autorizar(w, r)
	case p == "/oauth/token" && r.Method == http.MethodPost:
		f.token(w, r)
	case p == "/_pagar" && r.Method == http.MethodPost:
		f.rotaPagar(w, r)
	case p == "/_reembolsar" && r.Method == http.MethodPost:
		f.rotaReembolsar(w, r)
	case p == "/_point" && r.Method == http.MethodPost:
		f.rotaPoint(w, r)
	case p == "/_liberacao" && r.Method == http.MethodPost:
		f.rotaLiberacao(w, r)
	case strings.HasPrefix(p, "/checkout/") && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><title>Mercado Pago (simulado)</title><h1>Mercado Pago (simulado)</h1><p>Pagamento %s</p>", url.PathEscape(strings.TrimPrefix(p, "/checkout/")))
	default:
		f.api(w, r)
	}
}

func (f *Falso) autorizar(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f.mu.Lock()
	f.conta("autorizar")
	if q.Get("client_id") != f.ClientID || q.Get("redirect_uri") == "" {
		f.mu.Unlock()
		http.Error(w, "aplicativo inválido", http.StatusBadRequest)
		return
	}
	code := "cod-" + aleatorio(8)
	f.codigos[code] = "7" + fmt.Sprintf("%06d", crc32.ChecksumIEEE([]byte(q.Get("state")))%1000000) // uma conta do Mercado Pago por autorização (por empresa)
	if f.UsuarioFixo != "" {
		f.codigos[code] = f.UsuarioFixo
	}
	f.mu.Unlock()
	u, err := url.Parse(q.Get("redirect_uri"))
	if err != nil {
		http.Error(w, "redirect_uri inválida", http.StatusBadRequest)
		return
	}
	qq := u.Query()
	qq.Set("code", code)
	qq.Set("state", q.Get("state"))
	u.RawQuery = qq.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (f *Falso) token(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.conta("token")
	if in["client_id"] != f.ClientID || in["client_secret"] != f.ClientSecret {
		falsos.JSON(w, http.StatusUnauthorized, map[string]string{"message": "invalid_client"})
		return
	}
	usuario := ""
	switch in["grant_type"] {
	case "authorization_code":
		if _, ok := f.codigos[in["code"]]; !ok {
			falsos.JSON(w, http.StatusBadRequest, map[string]string{"message": "invalid_grant"})
			return
		}
		usuario = f.codigos[in["code"]]
		delete(f.codigos, in["code"])
	case "refresh_token":
		u, ok := f.refresh[in["refresh_token"]]
		if !ok {
			falsos.JSON(w, http.StatusBadRequest, map[string]string{"message": "invalid_grant"})
			return
		}
		delete(f.refresh, in["refresh_token"])
		usuario = u
	default:
		falsos.JSON(w, http.StatusBadRequest, map[string]string{"message": "unsupported_grant_type"})
		return
	}
	acc, ref := "APP_USR-"+aleatorio(12), "TG-"+aleatorio(12)
	f.tokens[acc], f.refresh[ref] = usuario, usuario
	exp := int64(15552000)
	if f.ExpirarToken {
		exp = 60
	}
	uid, _ := strconv.ParseInt(usuario, 10, 64)
	falsos.JSON(w, http.StatusOK, map[string]any{"access_token": acc, "refresh_token": ref, "token_type": "Bearer", "expires_in": exp, "user_id": uid, "scope": "offline_access read write"})
}

func (f *Falso) api(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	user, ok := f.usuarioDe(r)
	if !ok {
		f.conta("sem_autorizacao")
		f.mu.Unlock()
		falsos.JSON(w, http.StatusUnauthorized, map[string]string{"message": "invalid access token"})
		return
	}
	defer f.mu.Unlock()
	p := r.URL.Path
	if f.apiPoint(w, r, user) {
		return
	}
	switch {
	case p == "/users/me" && r.Method == http.MethodGet:
		f.conta("users_me")
		id, _ := strconv.ParseInt(user, 10, 64)
		falsos.JSON(w, http.StatusOK, map[string]any{"id": id, "nickname": "LOJATESTE" + user[len(user)-3:], "email": "vendedor@nitrous.test", "first_name": "Vendedor"})
	case p == "/checkout/preferences" && r.Method == http.MethodPost:
		f.conta("preferencia")
		var in struct {
			Items []struct {
				Title string          `json:"title"`
				Preco decimal.Decimal `json:"unit_price"`
			} `json:"items"`
			Ref string `json:"external_reference"`
			URL string `json:"notification_url"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil || len(in.Items) == 0 || !in.Items[0].Preco.IsPositive() {
			falsos.JSON(w, http.StatusBadRequest, map[string]string{"message": "items inválidos"})
			return
		}
		for _, x := range f.prefs { // idempotência por external_reference + chave
			if x.Ref == in.Ref && r.Header.Get("X-Idempotency-Key") != "" {
				falsos.JSON(w, http.StatusCreated, f.respostaPref(x))
				return
			}
		}
		x := &prefFalsa{ID: user + "-" + aleatorio(6), Ref: in.Ref, Titulo: in.Items[0].Title, NotificationURL: in.URL, Valor: in.Items[0].Preco, Usuario: user}
		f.prefs[x.ID] = x
		falsos.JSON(w, http.StatusCreated, f.respostaPref(x))
	case strings.HasPrefix(p, "/v1/payments/search") && r.Method == http.MethodGet:
		f.conta("buscar_pagamentos")
		ref := r.URL.Query().Get("external_reference")
		res := []map[string]any{}
		ids := make([]string, 0)
		for id := range f.pagamentos {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			if pg := f.pagamentos[id]; pg.Ref == ref {
				res = append(res, pg.json())
			}
		}
		falsos.JSON(w, http.StatusOK, map[string]any{"results": res, "paging": map[string]int{"total": len(res)}})
	case strings.HasPrefix(p, "/v1/payments/") && r.Method == http.MethodGet:
		f.conta("obter_pagamento")
		pg, ok := f.pagamentos[strings.TrimPrefix(p, "/v1/payments/")]
		if !ok {
			falsos.JSON(w, http.StatusNotFound, map[string]string{"message": "Payment not found"})
			return
		}
		falsos.JSON(w, http.StatusOK, pg.json())
	case p == "/v1/account/release_report/config":
		f.conta("relatorio_config")
		if r.Method == http.MethodGet {
			if !f.cfgRelat {
				falsos.JSON(w, http.StatusNotFound, map[string]string{"message": "config not found"})
				return
			}
			falsos.JSON(w, http.StatusOK, map[string]any{"file_name_prefix": "nitrous-liberacoes"})
			return
		}
		f.cfgRelat = true
		falsos.JSON(w, http.StatusCreated, map[string]any{"file_name_prefix": "nitrous-liberacoes"})
	case p == "/v1/account/release_report" && r.Method == http.MethodPost:
		f.conta("relatorio_gerar")
		nome := fmt.Sprintf("nitrous-liberacoes-%s-%d.csv", user, len(f.ordemRel)+1)
		f.relatorios[nome] = f.csv(user)
		f.ordemRel = append(f.ordemRel, nome)
		falsos.JSON(w, http.StatusAccepted, map[string]any{"id": len(f.ordemRel), "status": "processing"})
	case p == "/v1/account/release_report/list" && r.Method == http.MethodGet:
		f.conta("relatorio_listar")
		out := []map[string]any{}
		for i := len(f.ordemRel) - 1; i >= 0; i-- {
			if !strings.Contains(f.ordemRel[i], "-"+user+"-") {
				continue
			}
			out = append(out, map[string]any{"file_name": f.ordemRel[i], "begin_date": "2026-01-01T00:00:00Z", "end_date": "2026-12-31T23:59:59Z"})
		}
		falsos.JSON(w, http.StatusOK, out)
	case strings.HasPrefix(p, "/v1/account/release_report/") && r.Method == http.MethodGet:
		f.conta("relatorio_baixar")
		nome := strings.TrimPrefix(p, "/v1/account/release_report/")
		b, ok := f.relatorios[nome]
		if !ok || !strings.Contains(nome, "-"+user+"-") {
			falsos.JSON(w, http.StatusNotFound, map[string]string{"message": "file not found"})
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		_, _ = w.Write(b)
	default:
		falsos.JSON(w, http.StatusNotFound, map[string]string{"message": "rota desconhecida do falso"})
	}
}

func (f *Falso) respostaPref(x *prefFalsa) map[string]any {
	base := strings.TrimRight(f.BaseURL, "/") + f.Base
	return map[string]any{"id": x.ID, "init_point": base + "/checkout/" + x.ID, "sandbox_init_point": base + "/checkout/" + x.ID + "?sandbox=1"}
}

func (pg *pagFalso) json() map[string]any {
	fee := []map[string]any{}
	if pg.Taxa.IsPositive() {
		fee = append(fee, map[string]any{"type": "mercadopago_fee", "amount": json.Number(pg.Taxa.StringFixed(2))})
	}
	id, _ := strconv.ParseInt(pg.ID, 10, 64)
	m := map[string]any{"id": id, "status": pg.Status, "status_detail": pg.Detalhe, "transaction_amount": json.Number(pg.Valor.StringFixed(2)),
		"transaction_amount_refunded": json.Number(pg.Reembolsado.StringFixed(2)), "external_reference": pg.Ref, "payment_type_id": pg.Metodo, "fee_details": fee}
	if !pg.Libera.IsZero() {
		m["money_release_date"] = pg.Libera.Format("2006-01-02T15:04:05.000-07:00")
	}
	if !pg.Aprovado.IsZero() {
		m["date_approved"] = pg.Aprovado.Format("2006-01-02T15:04:05.000-07:00")
	}
	return m
}

func (f *Falso) csv(user string) []byte {
	var b bytes.Buffer
	b.WriteString(strings.Join(ColunasRelatorio, ";") + "\n")
	b.WriteString("2026-01-01T00:00:00Z;;;initial_available_balance;;0.00;0.00;;;\n")
	ids := make([]string, 0)
	for id := range f.pagamentos {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		pg := f.pagamentos[id]
		if pg.Aprovado.IsZero() || pg.Usuario != user {
			continue
		}
		liquido := pg.Valor.Sub(pg.Taxa)
		fmt.Fprintf(&b, "%s;%s;%s;release;payment;%s;0.00;%s;%s;%s\n", pg.Aprovado.UTC().Format(time.RFC3339), pg.ID, pg.Ref, liquido.StringFixed(2), pg.Valor.StringFixed(2), pg.Taxa.StringFixed(2), pg.Metodo)
		if pg.Reembolsado.IsPositive() {
			fmt.Fprintf(&b, "%s;%s;%s;refund;refund;0.00;%s;%s;0.00;%s\n", pg.Aprovado.UTC().Format(time.RFC3339), pg.ID, pg.Ref, pg.Reembolsado.StringFixed(2), pg.Reembolsado.StringFixed(2), pg.Metodo)
		}
	}
	for _, e := range f.Extras {
		fmt.Fprintf(&b, "%s;%s;%s;%s;%s;%s;%s;%s;0.00;\n", e.Data.UTC().Format(time.RFC3339), e.OrigemID, e.Ref, e.Tipo, e.Des, e.Credito.StringFixed(2), e.Debito.StringFixed(2), e.Credito.Add(e.Debito).StringFixed(2))
	}
	return b.Bytes()
}

// ---------- controle (testes e E2E) ----------

// PagarPreferencia aprova um pagamento da preferência com o valor dado (zero = o valor da preferência) e entrega o aviso
// assinado. Devolve o id do pagamento.
func (f *Falso) PagarPreferencia(prefID string, valor decimal.Decimal, entregar bool) (string, error) {
	f.mu.Lock()
	x, ok := f.prefs[prefID]
	if !ok {
		f.mu.Unlock()
		return "", fmt.Errorf("preferência desconhecida")
	}
	if valor.IsZero() {
		valor = x.Valor
	}
	f.proximoPag++
	pg := &pagFalso{Usuario: x.Usuario, ID: strconv.FormatInt(1000000+f.proximoPag*7+int64(len(f.pagamentos)), 10), Ref: x.Ref, PrefID: x.ID, Status: "approved", Detalhe: "accredited", Metodo: "pix",
		Valor: valor, Taxa: valor.Mul(decimal.RequireFromString("0.0099")).Round(2), Aprovado: time.Now()}
	f.pagamentos[pg.ID] = pg
	alvo := x.NotificationURL
	f.mu.Unlock()
	if entregar {
		f.Entregar(alvo, pg.ID)
	}
	return pg.ID, nil
}

// PagarPorReferencia é PagarPreferencia achando a preferência pelo external_reference.
func (f *Falso) PagarPorReferencia(ref string, valor decimal.Decimal, entregar bool) (string, error) {
	f.mu.Lock()
	var id string
	for _, x := range f.prefs {
		if x.Ref == ref {
			id = x.ID
		}
	}
	f.mu.Unlock()
	if id == "" {
		return "", fmt.Errorf("nenhuma preferência com a referência %s", ref)
	}
	return f.PagarPreferencia(id, valor, entregar)
}

// Reembolsar devolve parte (ou tudo) de um pagamento aprovado e avisa.
func (f *Falso) Reembolsar(pagID string, valor decimal.Decimal, entregar bool) error {
	f.mu.Lock()
	pg, ok := f.pagamentos[pagID]
	if !ok {
		f.mu.Unlock()
		return fmt.Errorf("pagamento desconhecido")
	}
	pg.Reembolsado = pg.Reembolsado.Add(valor)
	if pg.Reembolsado.GreaterThanOrEqual(pg.Valor) {
		pg.Status, pg.Detalhe = "refunded", "refunded"
	}
	alvo := f.prefs[pg.PrefID].NotificationURL
	f.mu.Unlock()
	if entregar {
		f.Entregar(alvo, pg.ID)
	}
	return nil
}

// DefinirStatus força o status do pagamento (cancelled, rejected, charged_back…).
func (f *Falso) DefinirStatus(pagID, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if pg := f.pagamentos[pagID]; pg != nil {
		pg.Status = status
	}
}

// Entregar faz o POST do aviso, assinado como o Mercado Pago (query data.id e type, cabeçalhos x-signature e x-request-id).
// Devolve o status HTTP recebido (0 se não conseguiu entregar).
func (f *Falso) Entregar(notificationURL, pagID string) int {
	return f.EntregarCom(notificationURL, pagID, "")
}

// EntregarCom é Entregar com um segredo próprio (aviso forjado: segredo errado).
func (f *Falso) EntregarCom(notificationURL, pagID, segredo string) int {
	return f.avisar(notificationURL, "payment", pagID, segredo, map[string]any{"action": "payment.updated", "api_version": "v1", "data": map[string]string{"id": pagID}, "date_created": time.Now().UTC().Format(time.RFC3339),
		"id": time.Now().UnixNano() % 1e9, "live_mode": false, "type": "payment", "user_id": "7000001"})
}

// avisar faz o POST assinado de um aviso (pagamento ou ordem da maquininha). segredo vazio = o certo.
func (f *Falso) avisar(endereco, tipo, id, segredo string, aviso map[string]any) int {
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
	q.Set("data.id", id)
	q.Set("type", tipo)
	u.RawQuery = q.Encode()
	corpo, _ := json.Marshal(aviso)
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
	req.Header.Set("x-signature", Assinar(segredo, rid, id, time.Now()))
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode
}

// AdicionarLiberacao acrescenta uma linha ao relatório (por exemplo, o repasse de uma venda do Mercado Livre).
func (f *Falso) AdicionarLiberacao(l LinhaFalsa) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Extras = append(f.Extras, l)
}

func (f *Falso) rotaPagar(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Preferencia string `json:"preferencia"`
		Referencia  string `json:"referencia"`
		Valor       string `json:"valor"`
		Entregar    *bool  `json:"entregar"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
	valor := num.DecOuZero(in.Valor)
	entregar := in.Entregar == nil || *in.Entregar
	var id string
	var err error
	if in.Preferencia != "" {
		id, err = f.PagarPreferencia(in.Preferencia, valor, entregar)
	} else {
		id, err = f.PagarPorReferencia(in.Referencia, valor, entregar)
	}
	if err != nil {
		falsos.JSON(w, http.StatusNotFound, map[string]string{"message": err.Error()})
		return
	}
	falsos.JSON(w, http.StatusOK, map[string]string{"pagamento_id": id})
}

func (f *Falso) rotaReembolsar(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Pagamento string `json:"pagamento_id"`
		Valor     string `json:"valor"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
	valor := num.DecOuZero(in.Valor)
	if err := f.Reembolsar(in.Pagamento, valor, true); err != nil {
		falsos.JSON(w, http.StatusNotFound, map[string]string{"message": err.Error()})
		return
	}
	falsos.JSON(w, http.StatusOK, map[string]string{"ok": "true"})
}

func (f *Falso) rotaLiberacao(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OrigemID, Referencia, Descricao, Tipo string
		Credito, Debito                       string
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
	c := num.DecOuZero(in.Credito)
	d := num.DecOuZero(in.Debito)
	if in.Tipo == "" {
		in.Tipo = "release"
	}
	f.AdicionarLiberacao(LinhaFalsa{Data: time.Now(), OrigemID: in.OrigemID, Ref: in.Referencia, Tipo: in.Tipo, Des: in.Descricao, Credito: c, Debito: d})
	falsos.JSON(w, http.StatusOK, map[string]string{"ok": "true"})
}

// NotificacaoDe devolve a notification_url da preferência da cobrança (external_reference).
func (f *Falso) NotificacaoDe(ref string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, x := range f.prefs {
		if x.Ref == ref {
			return x.NotificationURL
		}
	}
	return ""
}

// RevogarRenovacoes faz o Mercado Pago recusar qualquer refresh_token (autorização revogada pelo vendedor).
func (f *Falso) RevogarRenovacoes() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refresh = map[string]string{}
}
