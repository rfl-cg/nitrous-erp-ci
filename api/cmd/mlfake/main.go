// Comando mlfake sobe o Mercado Livre falso (internal/canais/ml/mlfake) como processo, para o E2E das telas dos canais de venda (CV-06).
// Nunca fala com o Mercado Livre de verdade. O binário vai na imagem só para o CI subir em outro contêiner; ninguém o executa em produção (o entrypoint é o nitrous) e a API recusa NITROUS_ML_API_URL/NITROUS_ML_AUTH_URL em produção. Além da API falsa, serve:
//
//	GET  /authorization              redireciona o navegador de volta ao Nitrous com o código de autorização válido (ou com error=access_denied se ?negar=1)
//	POST /__fake/reset               zera anúncios, pedidos e tokens
//	POST /__fake/vendedor            {"id":"1001","tipo":"PJ"}: quem o código autoriza
//	POST /__fake/anuncios            lista de anúncios (formato de conector.Anuncio)
//	POST /__fake/pedidos             lista de pedidos (formato de conector.PedidoCanal)
//	GET  /__fake/nota?pedido=ID      chave da NF-e que o canal recebeu para o pedido
//	GET  /__fake/publicados          corpos dos POST /items que criaram anúncio (CV-08)
//	POST /__fake/falhar-posts?n=N    os próximos N POST /items respondem 503 sem criar o anúncio
//	POST /__fake/perder-resposta?n=N os próximos N POST /items criam o anúncio e respondem 502 (resposta perdida)
//	POST /__fake/envio, /__fake/etiqueta   estado do envio e recusa de etiqueta (etiquetas.go)
package main

import (
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"sync"
	"time"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/ml/mlfake"
	"nitrous/api/internal/platform/falsos"
)

type mundo struct {
	mu       sync.Mutex
	s        *mlfake.Servidor
	vendedor string
	tipo     string
}

func novo() *mundo {
	m := &mundo{vendedor: "1001", tipo: "PJ"}
	m.zerar()
	return m
}

func (m *mundo) zerar() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.s != nil {
		m.s.Close()
	}
	m.s = mlfake.Novo()
	m.s.DefinirVendedor(m.vendedor, m.tipo)
}

func (m *mundo) atual() *mlfake.Servidor {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s
}

func main() {
	addr := flag.String("addr", ":9000", "endereço de escuta")
	flag.Parse()
	m := novo()
	mux := http.NewServeMux()
	mux.HandleFunc("/authorization", func(w http.ResponseWriter, r *http.Request) {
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
			v.Set("code", mlfake.CodigoValido)
		}
		redirect.RawQuery = v.Encode()
		http.Redirect(w, r, redirect.String(), http.StatusFound)
	})
	falsos.Reiniciar(mux, m.zerar)
	mux.HandleFunc("/__fake/vendedor", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID, Tipo string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.ID == "" {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.vendedor, m.tipo = in.ID, in.Tipo
		m.s.DefinirVendedor(in.ID, in.Tipo)
		m.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__fake/anuncios", func(w http.ResponseWriter, r *http.Request) {
		var as []conector.Anuncio
		if json.NewDecoder(r.Body).Decode(&as) != nil {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		for _, a := range as {
			m.atual().AdicionarAnuncio(a)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__fake/pedidos", func(w http.ResponseWriter, r *http.Request) {
		var ps []conector.PedidoCanal
		if json.NewDecoder(r.Body).Decode(&ps) != nil {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		for _, p := range ps {
			if p.CriadoEm.IsZero() {
				p.CriadoEm = time.Now()
			}
			m.atual().AdicionarPedido(p)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__fake/nota", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"chave": m.atual().ChaveDaNota(r.URL.Query().Get("pedido"))})
	})
	mux.HandleFunc("/__fake/publicados", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(m.atual().Publicados())
	})
	mux.HandleFunc("/__fake/falhar-posts", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		m.atual().FalharProximosPosts(n)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__fake/perder-resposta", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		m.atual().PerderRespostaDosProximosPosts(n)
		w.WriteHeader(http.StatusNoContent)
	})
	registrarEtiquetas(mux, m) // CV-10 (etiquetas.go)
	registrarPerguntas(mux, m)
	// o resto é a API do Mercado Livre falso; o servidor é trocado no reset, então o destino é lido a cada pedido
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		alvo, _ := url.Parse(m.atual().URL)
		httputil.NewSingleHostReverseProxy(alvo).ServeHTTP(w, r)
	})
	falsos.Servir("mlfake", *addr, mux)
}
