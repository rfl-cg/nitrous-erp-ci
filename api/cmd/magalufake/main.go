// Comando magalufake sobe o Magalu falso (internal/canais/magalu/magalufake) como processo, para o E2E das telas dos canais de venda (CON-05).
// Nunca fala com o Magalu de verdade. O binário vai na imagem só para o CI subir em outro contêiner; ninguém o executa em produção (o entrypoint é o nitrous) e a API recusa NITROUS_MAGALU_API_URL/NITROUS_MAGALU_AUTH_URL/NITROUS_MAGALU_TOKEN_URL em produção. Além da API falsa, serve:
//
//	GET  /login                      redireciona o navegador de volta ao Nitrous com o código de autorização válido (ou com error=access_denied se ?negar=1)
//	POST /__fake/reset               zera anúncios, pedidos e tokens
//	POST /__fake/loja                {"id":"mg-1001","tipo":"PJ"}: a loja (tenant) que o código autoriza
//	POST /__fake/anuncios            lista de anúncios (formato de conector.Anuncio)
//	POST /__fake/pedidos             lista de pedidos (formato de conector.PedidoCanal)
//	POST /__fake/status              {"pedido":"P1","status":"enviado"}: muda o status de um pedido
//	GET  /__fake/nota?pedido=ID      chave da NF-e que o canal recebeu para o pedido
package main

import (
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"

	"nitrous/api/internal/canais/conector/fakeestado"
	"nitrous/api/internal/canais/magalu/magalufake"
	"nitrous/api/internal/platform/falsos"
)

type mundo struct {
	mu   sync.Mutex
	s    *magalufake.Servidor
	loja string
	tipo string
}

func novo() *mundo {
	m := &mundo{loja: "mg-1001", tipo: "PJ"}
	m.zerar()
	return m
}

func (m *mundo) zerar() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.s != nil {
		m.s.Close()
	}
	m.s = magalufake.Novo()
	m.s.DefinirLoja(m.loja, m.tipo)
}

func (m *mundo) atual() *magalufake.Servidor {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s
}

func main() {
	addr := flag.String("addr", ":9000", "endereço de escuta")
	flag.Parse()
	m := novo()
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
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
			v.Set("code", magalufake.CodigoValido)
		}
		redirect.RawQuery = v.Encode()
		http.Redirect(w, r, redirect.String(), http.StatusFound)
	})
	falsos.Reiniciar(mux, m.zerar)
	mux.HandleFunc("/__fake/loja", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID, Tipo string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.ID == "" {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.loja, m.tipo = in.ID, in.Tipo
		m.s.DefinirLoja(in.ID, in.Tipo)
		m.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	fakeestado.RotasDeCenario(mux, func() fakeestado.Cenario { return m.atual() })
	// o resto é a API do Magalu falso; o servidor é trocado no reset, então o destino é lido a cada pedido
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		alvo, _ := url.Parse(m.atual().URL)
		httputil.NewSingleHostReverseProxy(alvo).ServeHTTP(w, r)
	})
	falsos.Servir("magalufake", *addr, mux)
}
