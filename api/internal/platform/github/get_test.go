package github

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func cliente(t *testing.T, h http.HandlerFunc) (*Cliente, string) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Cliente{Token: "tk", Base: srv.URL, PermitirLocal: true}, srv.URL
}

func TestGetCacheETagEPaginacao(t *testing.T) {
	var base string
	chamadas := 0
	c, base := cliente(t, func(w http.ResponseWriter, r *http.Request) {
		chamadas++
		if r.URL.Path != "/repos/exemplo/repo/pulls" || r.Header.Get("Authorization") != "Bearer tk" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(`[2]`))
			return
		}
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Link", "<"+base+`/repos/exemplo/repo/pulls?page=2>; rel="next", <`+base+`/x>; rel="last"`)
		_, _ = w.Write([]byte(`[1]`))
	})
	ctx := context.Background()
	for i, doCache := range []bool{false, true} {
		var v []int
		r, err := c.Get(ctx, "exemplo/repo", "/pulls", nil, &v)
		if err != nil || len(v) != 1 || v[0] != 1 || r.DoCache != doCache || r.Proxima == "" {
			t.Fatalf("leitura %d: %v %v %+v", i, v, err, r)
		}
		var p []int
		if _, err := c.GetPagina(ctx, r.Proxima, &p); err != nil || len(p) != 1 || p[0] != 2 {
			t.Fatalf("página 2: %v %v", p, err)
		}
	}
	antes := chamadas
	for _, ruim := range []string{"", "sem-barra", "exemplo/..", "a/b/c"} {
		if _, err := c.Get(ctx, ruim, "/pulls", nil, nil); err == nil {
			t.Fatalf("repositório %q aceito", ruim)
		}
	}
	if _, err := c.GetPagina(ctx, "http://outro.exemplo/repos", nil); err == nil || chamadas != antes {
		t.Fatalf("outro servidor não pode receber o token: %v", err)
	}
}

func TestGetLimiteDeUso(t *testing.T) {
	reset := time.Unix(time.Now().Add(10*time.Minute).Unix(), 0)
	chamadas := 0
	c, _ := cliente(t, func(w http.ResponseWriter, r *http.Request) {
		chamadas++
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
		w.WriteHeader(http.StatusForbidden)
	})
	for range 2 {
		var lim *ErroLimite
		if _, err := c.Get(context.Background(), "exemplo/repo", "", nil, nil); !errors.As(err, &lim) || !lim.Ate.Equal(reset) {
			t.Fatalf("limite: %v", err)
		}
	}
	if chamadas != 1 {
		t.Fatalf("dentro da espera não chama de novo: %d", chamadas)
	}
}

func TestGet403SemLimiteE404(t *testing.T) {
	c, _ := cliente(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/exemplo/sumido" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	})
	var lim *ErroLimite
	if _, err := c.Get(context.Background(), "exemplo/repo", "", nil, nil); !errors.Is(err, ErrChaveRecusada) || errors.As(err, &lim) {
		t.Fatalf("403 de permissão: %v", err)
	}
	if _, err := c.Get(context.Background(), "exemplo/sumido", "", nil, nil); !errors.Is(err, ErrNaoEncontrado) {
		t.Fatalf("404: %v", err)
	}
}

func TestGetCaminhos(t *testing.T) {
	visto := ""
	c, _ := cliente(t, func(w http.ResponseWriter, r *http.Request) {
		visto = r.URL.Path
		_, _ = w.Write([]byte(`{}`))
	})
	var v struct{}
	if _, err := c.Get(context.Background(), "exemplo/repo", "/compare/main...pacote/b0", nil, &v); err != nil || visto != "/repos/exemplo/repo/compare/main...pacote/b0" {
		t.Fatalf("compare: %q %v", visto, err)
	}
	visto = ""
	for _, ruim := range []string{"pulls", "/..", "/../x", "/a/../b", "/a/./b", "/%2e%2e/x", "/a/%2E./b", "/a%2f..%2fb", "/%252e%252e/x", "/a/%252E%252E/b", "/a%252fb", "/x?y=1", "/x#y", `/a\..\b`, "/%zz"} {
		if _, err := c.Get(context.Background(), "exemplo/repo", ruim, nil, &v); err == nil || visto != "" {
			t.Fatalf("caminho %q aceito (%q)", ruim, visto)
		}
	}
}

func TestGetLimiteSecundarioSemPrazo(t *testing.T) {
	c, _ := cliente(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "4000")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"You have exceeded a secondary rate limit."}`))
	})
	for _, espera := range []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute} {
		c.bloqueadoAte = time.Time{} // a espera anterior venceu
		antes := time.Now()
		var lim *ErroLimite
		if _, err := c.Get(context.Background(), "exemplo/repo", "", nil, nil); !errors.As(err, &lim) {
			t.Fatalf("limite secundário: %v", err)
		}
		if d := lim.Ate.Sub(antes); d < espera || d > espera+30*time.Second {
			t.Fatalf("espera %v, esperada %v", d, espera)
		}
	}
}

func TestGetCacheTemTetoEmBytes(t *testing.T) {
	corpo := []byte(`"` + strings.Repeat("a", tetoCache-2) + `"`)
	c, _ := cliente(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write(corpo)
	})
	for i := range 40 {
		var v string
		if _, err := c.Get(context.Background(), "exemplo/repo", "/c/"+strconv.Itoa(i%30), nil, &v); err != nil {
			t.Fatal(err)
		}
		soma := 0
		for k, e := range c.cache {
			soma += e.tamanho(k)
		}
		if soma > tetoCacheTotal || soma != c.cacheBytes || len(c.cache) > tetoEntradas {
			t.Fatalf("cache com %d bytes (contados %d)", soma, c.cacheBytes)
		}
	}
}

func TestGetCacheTemTetoDeEnderecos(t *testing.T) {
	c, _ := cliente(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte(`1`))
	})
	for i := range tetoEntradas + 20 {
		var v int
		if _, err := c.Get(context.Background(), "exemplo/repo", "/c/"+strconv.Itoa(i), nil, &v); err != nil {
			t.Fatal(err)
		}
		if len(c.cache) > tetoEntradas {
			t.Fatalf("cache com %d endereços", len(c.cache))
		}
	}
}

// Recusas de chamadas que já estavam no ar não dobram a espera de novo, e um prazo menor não encurta o maior.
func TestRecusasSimultaneas(t *testing.T) {
	c := &Cliente{}
	agora := time.Now()
	recusa := func(cabecalho, valor string) time.Time {
		res := &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{}, Body: http.NoBody}
		if cabecalho != "" {
			res.Header.Set(cabecalho, valor)
		}
		ate, ok := c.recusa(res, agora)
		if !ok {
			t.Fatal("429 é limite")
		}
		return ate
	}
	for range 3 {
		if ate := recusa("", ""); !ate.Equal(agora.Add(time.Minute)) {
			t.Fatalf("espera dobrou: %v", ate.Sub(agora))
		}
	}
	longa := recusa("Retry-After", "600")
	if ate := recusa("Retry-After", "5"); !ate.Equal(longa) || !c.bloqueadoAte.Equal(longa) {
		t.Fatalf("prazo menor encurtou a espera: %v", ate.Sub(agora))
	}
}

func TestRepetirFalhas(t *testing.T) {
	visto, status := "", http.StatusCreated
	c, _ := cliente(t, func(w http.ResponseWriter, r *http.Request) {
		visto = r.Method + " " + r.URL.Path
		w.WriteHeader(status)
	})
	if err := c.RepetirFalhas(context.Background(), "exemplo/repo", 7); err != nil || visto != "POST /repos/exemplo/repo/actions/runs/7/rerun-failed-jobs" {
		t.Fatalf("repetir: %q %v", visto, err)
	}
	status = http.StatusForbidden
	var lim *ErroLimite
	if err := c.RepetirFalhas(context.Background(), "exemplo/repo", 7); err == nil || errors.As(err, &lim) {
		t.Fatalf("recusa de permissão: %v", err)
	}
	visto = ""
	for _, ruim := range []string{"exemplo/..", "a/b/c", ""} {
		if err := c.RepetirFalhas(context.Background(), ruim, 7); err == nil || visto != "" {
			t.Fatalf("repositório %q aceito", ruim)
		}
	}
}
