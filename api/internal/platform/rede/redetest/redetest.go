// Package redetest sobe, nos testes, um servidor que responde 302 e um segundo para onde ele aponta: serve para provar que um cliente
// HTTP que leva credencial em cabeçalho próprio (apikey, x-api-key, Authorization) não segue redirecionamento (SEG-31, rede.SemRedirecionar).
package redetest

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Redirecionamento é o par de servidores: a Origem responde 302 a tudo e o Destino só existe para registrar quem chegou nele.
type Redirecionamento struct {
	Origem, Destino *httptest.Server

	mu         sync.Mutex
	naOrigem   int
	noDestino  int
	cabDestino []http.Header
}

// Novo sobe os dois servidores (fechados no fim do teste).
func Novo(t *testing.T) *Redirecionamento {
	t.Helper()
	r := &Redirecionamento{}
	r.Destino = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.noDestino++
		r.cabDestino = append(r.cabDestino, req.Header.Clone())
		r.mu.Unlock()
	}))
	r.Origem = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.naOrigem++
		r.mu.Unlock()
		http.Redirect(w, req, r.Destino.URL+"/novo", http.StatusFound)
	}))
	t.Cleanup(func() { r.Origem.Close(); r.Destino.Close() })
	return r
}

// Conferir falha se a Origem não foi chamada (o teste não exercitou o cliente) ou se o Destino recebeu qualquer chamada;
// no segundo caso diz também quais dos cabeçalhos dados (as credenciais) chegaram a ele.
func (r *Redirecionamento) Conferir(t *testing.T, credenciais ...string) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.naOrigem == 0 {
		t.Fatal("a origem não recebeu a chamada: o teste não exercitou o cliente")
	}
	for _, h := range r.cabDestino {
		for _, c := range credenciais {
			if h.Get(c) != "" {
				t.Errorf("o cabeçalho %s foi levado ao endereço do redirecionamento", c)
			}
		}
	}
	if r.noDestino != 0 {
		t.Fatalf("o cliente seguiu o 302: o destino recebeu %d chamada(s)", r.noDestino)
	}
}

// ConferirSeguiuSemCredencial é para o cliente que segue o redirecionamento de propósito (rede.SeguirSemCredenciais): o Destino recebeu a
// chamada e nenhum dos cabeçalhos dados (as credenciais) chegou a ele.
func (r *Redirecionamento) ConferirSeguiuSemCredencial(t *testing.T, credenciais ...string) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.naOrigem == 0 || r.noDestino == 0 {
		t.Fatalf("o cliente deveria seguir o 302 (origem %d, destino %d chamada(s))", r.naOrigem, r.noDestino)
	}
	for _, h := range r.cabDestino {
		for _, c := range credenciais {
			if h.Get(c) != "" {
				t.Errorf("o cabeçalho %s foi levado ao endereço do redirecionamento", c)
			}
		}
	}
}
