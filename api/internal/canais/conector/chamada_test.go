package conector

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func esperaDe(t *testing.T, cab http.Header, padrao time.Duration, reset string) time.Duration {
	t.Helper()
	var l *ErrLimite
	if !errors.As(ErroLimite(cab, padrao, reset), &l) {
		t.Fatal("esperava ErrLimite")
	}
	return l.Espera
}

func TestErroLimite(t *testing.T) {
	h := func(k, v string) http.Header { return http.Header{k: {v}} }
	casos := map[string]struct {
		cab   http.Header
		reset string
		quer  time.Duration
	}{
		"sem cabeçalho usa o padrão":        {http.Header{}, "", 7 * time.Second},
		"Retry-After inteiro":               {h("Retry-After", "3"), "", 3 * time.Second},
		"Retry-After fracionário":           {h("Retry-After", "1.5"), "", 1500 * time.Millisecond},
		"reset em ms vence Retry-After":     {http.Header{"X-Rate-Limit-Reset": {"2500"}, "Retry-After": {"9"}}, "X-Rate-Limit-Reset", 2500 * time.Millisecond},
		"reset ignorado sem nome":           {h("X-Rate-Limit-Reset", "2500"), "", 7 * time.Second},
		"reset inválido cai no Retry-After": {http.Header{"X-Rate-Limit-Reset": {"abc"}, "Retry-After": {"4"}}, "X-Rate-Limit-Reset", 4 * time.Second},
		"NaN":                               {h("Retry-After", "NaN"), "", 7 * time.Second},
		"Inf":                               {h("Retry-After", "Inf"), "", 7 * time.Second},
		"-Inf":                              {h("Retry-After", "-Inf"), "", 7 * time.Second},
		"negativo":                          {h("Retry-After", "-5"), "", 7 * time.Second},
		"zero":                              {h("Retry-After", "0"), "", 7 * time.Second},
		"Retry-After enorme é cortado":      {h("Retry-After", "99999999"), "", time.Hour},
		"1e308 é cortado":                   {h("Retry-After", "1e308"), "", time.Hour},
		"reset enorme é cortado":            {h("X-Rate-Limit-Reset", "2000000000"), "X-Rate-Limit-Reset", time.Hour},
		"reset que estoura Duration":        {h("X-Rate-Limit-Reset", "9999999999999"), "X-Rate-Limit-Reset", time.Hour},
	}
	for nome, c := range casos {
		if got := esperaDe(t, c.cab, 7*time.Second, c.reset); got != c.quer {
			t.Errorf("%s: %v, esperava %v", nome, got, c.quer)
		}
	}
	if got := esperaDe(t, http.Header{}, 5*time.Hour, ""); got != time.Hour {
		t.Errorf("o padrão também é cortado: %v", got)
	}
}

func TestTraduzirStatus(t *testing.T) {
	lim := func() error { return &ErrLimite{Espera: time.Second} }
	var (
		l   *ErrLimite
		ind *ErrIndisponivel
		aut *ErrAutenticacao
		reg *ErrRegra
	)
	if err := TraduzirStatus("Tray", 200, nil, lim); err != nil {
		t.Fatal(err)
	}
	if err := TraduzirStatus("Tray", 429, nil, lim); !errors.As(err, &l) {
		t.Fatal(err)
	}
	for _, st := range []int{500, 503} {
		if err := TraduzirStatus("Tray", st, nil, lim); !errors.As(err, &ind) || !strings.Contains(ind.Msg, "A Tray") {
			t.Fatal(err)
		}
	}
	if err := TraduzirStatus("Tray", 401, nil, lim); !errors.As(err, &aut) || aut.Codigo != "token_invalido" {
		t.Fatal(err)
	}
	for st, cod := range map[int]string{403: "proibido", 404: "nao_encontrado", 400: "recusado", 422: "recusado"} {
		if err := TraduzirStatus("Tray", st, nil, lim); !errors.As(err, &reg) || reg.Codigo != cod {
			t.Fatalf("%d: %v", st, err)
		}
	}
	// mensagem do canal: primeiro campo preenchido, cortada, sem eco do corpo bruto
	err := TraduzirStatus("Nuvemshop", 422, []byte(`{"description":"","message":"SKU duplicado","token":"segredo"}`), lim, "description", "message")
	if !errors.As(err, &reg) || !strings.Contains(reg.Msg, "SKU duplicado") || strings.Contains(reg.Msg, "segredo") {
		t.Fatalf("mensagem: %v", err)
	}
	err = TraduzirStatus("Tray", 400, []byte(`{"message":"`+strings.Repeat("x", 500)+`"}`), lim, "message")
	if !errors.As(err, &reg) || len(reg.Msg) > 230 {
		t.Fatalf("corte: %v", err)
	}
	if err := TraduzirStatus("Tray", 400, []byte("não é json"), lim, "message"); !errors.As(err, &reg) || !strings.Contains(reg.Msg, "pedido recusado") {
		t.Fatal(err)
	}
}

// «errors» da Shopify vem como texto ou como lista (de textos ou de objetos com «message»); as outras formas caem no genérico.
func TestTraduzirStatusLeMensagemEmLista(t *testing.T) {
	lim := func() error { return &ErrLimite{Espera: time.Second} }
	casos := map[string]string{
		`{"errors":[{"message":""},{"message":"Preço inválido"}]}`: "A Shopify recusou: Preço inválido",
		`{"errors":["Preço inválido"]}`:                            "A Shopify recusou: Preço inválido",
		`{"errors":"Preço inválido"}`:                              "A Shopify recusou: Preço inválido",
		`{"errors":{"title":["x"]}}`:                               "A Shopify recusou: pedido recusado",
		`{"errors":[]}`:                                            "A Shopify recusou: pedido recusado",
	}
	for corpo, quer := range casos {
		var reg *ErrRegra
		err := TraduzirStatus("Shopify", 422, []byte(corpo), lim, "errors", "message")
		if !errors.As(err, &reg) || reg.Codigo != "recusado" || reg.Msg != quer {
			t.Fatalf("%s: %v (queria %q)", corpo, err, quer)
		}
	}
}

func TestPaginaDoCursor(t *testing.T) {
	for in, quer := range map[string]int{"": 1, "1": 1, "42": 42, "100000": 100000} {
		if n, err := PaginaDoCursor(in); err != nil || n != quer {
			t.Fatalf("%q: %d %v", in, n, err)
		}
	}
	for _, ruim := range []string{"0", "-1", "abc", "100001", "1.5", " 2"} {
		var reg *ErrRegra
		if _, err := PaginaDoCursor(ruim); !errors.As(err, &reg) || reg.Codigo != "cursor" {
			t.Fatalf("%q: %v", ruim, err)
		}
	}
}

func TestRecursoClienteSeparaAsLevasDePedidos(t *testing.T) {
	um := RecursoCliente("55", "", []json.RawMessage{json.RawMessage(`2001`)})
	dois := RecursoCliente("55", "", []json.RawMessage{json.RawMessage(`"2002"`), json.RawMessage(`2001`)})
	if um == dois {
		t.Fatal("levas diferentes de pedidos do mesmo consumidor precisam de recursos diferentes")
	}
	if RecursoCliente("55", "", []json.RawMessage{json.RawMessage(`2001`), json.RawMessage(`"2002"`)}) != dois {
		t.Fatal("a mesma leva (em qualquer ordem e formato) é o mesmo recurso")
	}
	if RecursoCliente("55", "9", nil) != "cliente:55:9" {
		t.Fatal("sem pedidos o recurso continua o de antes")
	}
}

// ROB-41: resposta acima do teto vira ErrIndisponivel «grande demais», nunca corpo cortado que o parse acusaria como JSON ruim.
func TestExecutarRecusaRespostaAcimaDoTeto(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := 10
		if r.URL.Path != "/no-limite" {
			n = 11 // teto+1
		}
		if r.URL.Path == "/recusa-grande" {
			w.WriteHeader(http.StatusUnauthorized)
		}
		_, _ = w.Write([]byte(strings.Repeat("x", n)))
	}))
	defer srv.Close()
	ctx := context.Background()
	chamar := func(caminho string) (int, []byte, error) {
		req, err := NovaRequisicao(ctx, "Tray", "ua", http.MethodGet, srv.URL+caminho, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		status, corpo, _, err := Executar(ctx, srv.Client(), "Tray", req, 10)
		return status, corpo, err
	}
	if status, corpo, err := chamar("/no-limite"); err != nil || status != http.StatusOK || len(corpo) != 10 {
		t.Fatalf("no limite exato: %d %d %v", status, len(corpo), err)
	}
	_, corpo, err := chamar("/grande")
	var ind *ErrIndisponivel
	if !errors.As(err, &ind) || ind.Msg != "A resposta da Tray veio grande demais." || corpo != nil {
		t.Fatalf("acima do teto: %v (corpo %d bytes)", err, len(corpo))
	}
	// recusa com corpo acima do teto: vale o status (401 continua pedindo reconexão), sem o corpo
	if status, corpo, err := chamar("/recusa-grande"); err != nil || status != http.StatusUnauthorized || corpo != nil {
		t.Fatalf("recusa acima do teto: %d %d %v", status, len(corpo), err)
	}
}

// Os parâmetros do Pedido (CON-05a): o padrão se identifica como Nitrous-ERP; Mercado Livre e Shopee mantêm o User-Agent do Go,
// o Content-Type sem corpo, o teto e a mensagem próprios e o artigo no masculino.
func TestFazerParametros(t *testing.T) {
	var cab http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cab = r.Header.Clone()
		_, _ = w.Write([]byte("123456"))
	}))
	defer srv.Close()
	ctx := context.Background()
	p := Pedido{Metodo: http.MethodGet, URL: srv.URL}
	if _, err := Fazer(ctx, srv.Client(), "Tray", p); err != nil || cab.Get("User-Agent") != "Nitrous-ERP" || cab.Get("Content-Type") != "" {
		t.Fatalf("padrão: %v %v", err, cab)
	}
	p.SemUserAgent, p.Cab = true, map[string]string{"Content-Type": "application/json"}
	if _, err := Fazer(ctx, srv.Client(), "Shopee", p); err != nil || !strings.HasPrefix(cab.Get("User-Agent"), "Go-http-client/") || cab.Get("Content-Type") != "application/json" {
		t.Fatalf("parâmetros: %v %v", err, cab)
	}
	p.Limite, p.Masculino = 5, true
	if _, err := Fazer(ctx, srv.Client(), "Mercado Livre", p); err == nil || err.Error() != (&ErrIndisponivel{Msg: "A resposta do Mercado Livre veio grande demais."}).Error() {
		t.Fatalf("teto: %v", err)
	}
	p.MsgGrande = "grande"
	if _, err := Fazer(ctx, srv.Client(), "Mercado Livre", p); err == nil || err.Error() != (&ErrIndisponivel{Msg: "grande"}).Error() {
		t.Fatalf("mensagem própria: %v", err)
	}
	srv.Close()
	if _, err := Fazer(ctx, srv.Client(), "Mercado Livre", p); err == nil || err.Error() != (&ErrIndisponivel{Msg: "Não foi possível comunicar com o Mercado Livre agora."}).Error() {
		t.Fatalf("transporte: %v", err)
	}
	p.URL = "://"
	if _, err := Fazer(ctx, srv.Client(), "Mercado Livre", p); err == nil || err.Error() != (&ErrIndisponivel{Msg: "Não foi possível preparar a chamada ao Mercado Livre."}).Error() {
		t.Fatalf("preparo: %v", err)
	}
}
