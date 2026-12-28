package gestaoclick

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func semEspera(context.Context, time.Duration) error { return nil }

func TestClientePaginaECabecalhos(t *testing.T) {
	var vistos atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vistos.Add(1)
		if r.Header.Get("access-token") != "a" || r.Header.Get("secret-access-token") != "b" {
			w.WriteHeader(401)
			w.Write([]byte(`{"code":401,"status":"error","data":{"mensagem":"Access Token não informado!"}}`))
			return
		}
		if r.URL.Query().Get("limite") != "100" {
			t.Errorf("limite: %s", r.URL.RawQuery)
		}
		if r.URL.Query().Get("pagina") == "1" {
			w.Write([]byte(`{"code":200,"status":"success","meta":{"total_registros":3,"pagina_atual":1,"limite_por_pagina":2,"proxima_pagina":"2"},"data":[{"id":"1","nome":"A","ativo":1},{"id":2,"nome":null}]}`))
			return
		}
		w.Write([]byte(`{"code":200,"status":"success","meta":{"total_registros":"3","pagina_atual":"2","limite_por_pagina":"2","proxima_pagina":null},"data":{"itens":[{"id":"3"}]}}`))
	}))
	defer srv.Close()
	c := Novo(Credenciais{"a", "b"}, Opcoes{BaseURL: srv.URL, Intervalo: -1, Dormir: semEspera})
	p, err := c.Listar(context.Background(), "clientes", nil, 1, 500)
	if err != nil || len(p.Itens) != 2 || !p.Proxima || p.Meta.TotalRegistros != 3 {
		t.Fatalf("página 1: %+v %v", p, err)
	}
	var x Pessoa
	if err := Decodificar(p.Itens[1], &x); err != nil || x.ID != "2" || x.Nome != "" {
		t.Fatalf("tolerância: %+v %v", x, err)
	}
	p, err = c.Listar(context.Background(), "clientes", nil, 2, 100)
	if err != nil || len(p.Itens) != 1 || p.Proxima {
		t.Fatalf("página 2: %+v %v", p, err)
	}
	ruim := Novo(Credenciais{"x", "y"}, Opcoes{BaseURL: srv.URL, Intervalo: -1, Dormir: semEspera})
	_, err = ruim.Listar(context.Background(), "clientes", nil, 1, 100)
	if !errors.Is(err, ErrCredenciais) || strings.Contains(err.Error(), "x") && strings.Contains(err.Error(), "y\"") {
		t.Fatalf("401: %v", err)
	}
}

func TestClienteRespeitaLimiteEPoe429(t *testing.T) {
	var n atomic.Int64
	var esperas []time.Duration
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) <= 2 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(429)
			w.Write([]byte(`{"code":429,"status":"error","data":{"mensagem":"O limite de requisicoes foi atingido"}}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"code": 200, "status": "success", "data": []map[string]any{{"id": "10", "nome": "Luxus"}}})
	}))
	defer srv.Close()
	c := Novo(Credenciais{"a", "b"}, Opcoes{BaseURL: srv.URL, Intervalo: -1, Dormir: func(_ context.Context, d time.Duration) error { esperas = append(esperas, d); return nil }})
	lojas, err := c.Lojas(context.Background())
	if err != nil || len(lojas) != 1 || lojas[0].Nome != "Luxus" {
		t.Fatalf("lojas: %v %v", lojas, err)
	}
	if len(esperas) != 2 || esperas[0] != 7*time.Second {
		t.Fatalf("Retry-After não respeitado: %v", esperas)
	}
	// sempre 429: desiste com ErrLimite
	n.Store(-100)
	_, err = c.Lojas(context.Background())
	if !errors.Is(err, ErrLimite) {
		t.Fatalf("esperava ErrLimite: %v", err)
	}
}

func TestClienteIntervaloMinimo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"status":"success","data":[]}`))
	}))
	defer srv.Close()
	c := Novo(Credenciais{"a", "b"}, Opcoes{BaseURL: srv.URL, Intervalo: 40 * time.Millisecond})
	ini := time.Now()
	for i := 0; i < 4; i++ {
		if _, err := c.Lojas(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(ini); d < 120*time.Millisecond {
		t.Fatalf("o intervalo mínimo não foi respeitado: %v", d)
	}
}

func TestErrosPorStatus(t *testing.T) {
	for status, quer := range map[int]error{402: ErrPlano, 403: ErrPermissao, 404: ErrNaoEncontrado, 500: ErrIndisponivel} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
		c := Novo(Credenciais{"a", "b"}, Opcoes{BaseURL: srv.URL, Intervalo: -1, Tentativas: 2, Dormir: semEspera})
		_, err := c.Listar(context.Background(), "vendas", nil, 1, 10)
		srv.Close()
		if !errors.Is(err, quer) {
			t.Fatalf("%d: %v", status, err)
		}
	}
}

// Regra do Rafael (25/12/2026): o GestãoClick é só leitura. Nenhum outro método sai do cliente, nem com o http.Client de quem chama.
func TestClienteSoLe(t *testing.T) {
	var metodos []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		metodos = append(metodos, r.Method)
		mu.Unlock()
		w.Write([]byte(`{"code":200,"status":"success","data":[{"id":"1","nome":"Loja"}]}`))
	}))
	defer srv.Close()
	meu := &http.Client{}
	c := Novo(Credenciais{"a", "b"}, Opcoes{BaseURL: srv.URL, Intervalo: -1, Dormir: semEspera, HTTP: meu})
	ctx := context.Background()
	if _, err := c.Listar(ctx, "clientes", nil, 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Obter(ctx, "produtos", "1", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Lojas(ctx); err != nil {
		t.Fatal(err)
	}
	if meu.Transport != nil {
		t.Error("o http.Client de quem chamou foi alterado")
	}
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions} {
		req, err := http.NewRequestWithContext(ctx, m, srv.URL+"/clientes", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		if res, err := c.op.HTTP.Do(req); !errors.Is(err, ErrSomenteLeitura) {
			t.Errorf("%s passou: %v %v", m, res, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(metodos) != 3 {
		t.Errorf("o servidor recebeu %v", metodos)
	}
	for _, m := range metodos {
		if m != http.MethodGet {
			t.Errorf("método %s", m)
		}
	}
}

// /compras embrulha cada registro em {"Compra": {…}}; /relatorios/estoque pagina sem proxima_pagina.
func TestClienteDesembrulhaEPaginaRelatorio(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/compras":
			w.Write([]byte(`{"code":200,"status":"success","data":[{"Compra":{"id":"9","codigo":"1"}},{"id":"10","contatos":[{"contato":{}}]}]}`))
		case r.URL.Query().Get("pagina") == "1":
			w.Write([]byte(`{"code":200,"status":"success","meta":{"total_registros":3,"pagina":1,"limite":2,"total_paginas":2},"data":{"itens":[{"produto_id":"1"},{"produto_id":"2"}]}}`))
		default:
			w.Write([]byte(`{"code":200,"status":"success","meta":{"total_registros":3,"pagina":2,"limite":2,"total_paginas":2},"data":{"itens":[{"produto_id":"3"}]}}`))
		}
	}))
	defer srv.Close()
	c := Novo(Credenciais{"a", "b"}, Opcoes{BaseURL: srv.URL, Intervalo: -1, Dormir: semEspera})
	p, err := c.Listar(context.Background(), "compras", nil, 1, 100)
	if err != nil || len(p.Itens) != 2 {
		t.Fatalf("%+v %v", p, err)
	}
	var a, b Compra
	if err := Decodificar(p.Itens[0], &a); err != nil || a.ID != "9" {
		t.Errorf("compra embrulhada: %+v %v", a, err)
	}
	if err := Decodificar(p.Itens[1], &b); err != nil || b.ID != "10" {
		t.Errorf("registro comum: %+v %v", b, err)
	}
	p1, err := c.Listar(context.Background(), "relatorios/estoque", nil, 1, 2)
	if err != nil || !p1.Proxima {
		t.Fatalf("página 1 do relatório: %+v %v", p1, err)
	}
	p2, err := c.Listar(context.Background(), "relatorios/estoque", nil, 2, 2)
	if err != nil || p2.Proxima {
		t.Fatalf("página 2 do relatório: %+v %v", p2, err)
	}
}

// Prévia e execução ao mesmo tempo usam a mesma chave: com o mesmo Ritmo, o segundo cliente espera a vez dele.
func TestClientesDaMesmaContaDividemOIntervalo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"code":200,"status":"success","data":[{"id":"10","nome":"Luxus"}]}`))
	}))
	defer srv.Close()
	var esperas []time.Duration
	ritmo := &Ritmo{}
	novo := func() *Cliente {
		return Novo(Credenciais{"a", "b"}, Opcoes{BaseURL: srv.URL, Intervalo: time.Hour, Ritmo: ritmo,
			Dormir: func(_ context.Context, d time.Duration) error { esperas = append(esperas, d); return nil }})
	}
	for _, c := range []*Cliente{novo(), novo()} {
		if _, err := c.Lojas(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(esperas) == 0 || esperas[len(esperas)-1] < 59*time.Minute {
		t.Fatalf("o segundo cliente deveria esperar o intervalo do primeiro: %v", esperas)
	}
}
