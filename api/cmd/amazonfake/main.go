// Comando amazonfake sobe a Amazon falsa (internal/canais/amazon/amazonfake) como processo, para o E2E das telas dos canais de venda (CON-05b).
// Nunca fala com a Amazon de verdade. O binário vai na imagem só para o CI subir em outro contêiner; ninguém o executa em produção (o entrypoint é o nitrous) e a API recusa NITROUS_AMAZON_API_URL/NITROUS_AMAZON_AUTH_URL/NITROUS_AMAZON_TOKEN_URL em produção. Além da API falsa, serve:
//
//	GET  /apps/authorize/consent     redireciona o navegador de volta ao Nitrous com spapi_oauth_code, selling_partner_id e state (ou error=access_denied se ?negar=1)
//	POST /__fake/vendedor            {"id":"A1B2C3D4E5F6G7","brasil":true}: o vendedor que o código autoriza
//	POST /__fake/reset e de cenário  as rotas comuns (platform/falsos e fakeestado.RotasDeCenario)
package main

import (
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"

	"nitrous/api/internal/canais/amazon/amazonfake"
	"nitrous/api/internal/canais/conector/fakeestado"
	"nitrous/api/internal/platform/falsos"
)

type mundo struct {
	mu     sync.Mutex
	s      *amazonfake.Servidor
	vend   string
	brasil bool
}

func (m *mundo) zerar() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.s != nil {
		m.s.Close()
	}
	m.s = amazonfake.Novo()
	m.s.DefinirVendedor(m.vend, m.brasil)
}

func (m *mundo) atual() *amazonfake.Servidor {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s
}

func main() {
	addr := flag.String("addr", ":9000", "endereço de escuta")
	flag.Parse()
	m := &mundo{vend: amazonfake.VendedorPadrao, brasil: true}
	m.zerar()
	mux := http.NewServeMux()
	mux.HandleFunc("/apps/authorize/consent", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		redirect, err := url.Parse(q.Get("redirect_uri"))
		if err != nil || redirect.Scheme == "" || redirect.Host == "" {
			http.Error(w, "redirect_uri inválido", http.StatusBadRequest)
			return
		}
		v := redirect.Query()
		v.Set("state", q.Get("state"))
		if q.Get("negar") == "1" {
			v.Set("error", "access_denied")
		} else {
			v.Set("spapi_oauth_code", amazonfake.CodigoValido)
			v.Set("selling_partner_id", m.atual().Vendedor())
		}
		redirect.RawQuery = v.Encode()
		http.Redirect(w, r, redirect.String(), http.StatusFound)
	})
	mux.HandleFunc("/__fake/vendedor", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID     string `json:"id"`
			Brasil bool   `json:"brasil"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.ID == "" {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.vend, m.brasil = in.ID, in.Brasil
		m.s.DefinirVendedor(in.ID, in.Brasil)
		m.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	falsos.Reiniciar(mux, m.zerar)
	fakeestado.RotasDeCenario(mux, func() fakeestado.Cenario { return m.atual() })
	// o resto é a API da Amazon falsa; o servidor é trocado no reset, então o destino é lido a cada pedido
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		alvo, _ := url.Parse(m.atual().URL)
		httputil.NewSingleHostReverseProxy(alvo).ServeHTTP(w, r)
	})
	falsos.Servir("amazonfake", *addr, mux)
}
