package gestaoclick

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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
