// Comando shopifyfake sobe a Shopify falsa (internal/canais/shopify/shopifyfake) como processo, para o E2E das telas dos canais de venda
// (CON-04b). Nunca fala com a Shopify de verdade. O binário vai na imagem só para o CI subir em outro contêiner; ninguém o executa em
// produção (o entrypoint é o nitrous) e a API recusa NITROUS_SHOPIFY_BASE_URL/_SITE_URL em produção. Além da API falsa, serve:
//
//	GET  /{loja}/admin/oauth/authorize  como a Shopify: devolve o navegador ao endereço de retorno (flag -retorno) com code, shop, state, host, timestamp e hmac (ou error=access_denied se ?negar=1)
//	POST /__fake/reset                  zera produtos, pedidos e tokens
//	POST /__fake/loja                   {"dominio":"loja-teste.myshopify.com"}: a loja que o código autoriza
//	POST /__fake/anuncios               lista de anúncios (formato de conector.Anuncio; sem variações = produto simples)
//	POST /__fake/pedidos                lista de pedidos (formato de conector.PedidoCanal)
//	POST /__fake/status                 {"pedido":"1001","status":"enviado"}: muda o status neutro de um pedido
//	GET  /__fake/avisos                 assinaturas de webhook que o Nitrous cadastrou na loja («TOPICO uri»)
//	GET  /__fake/loja-estoque           {"produto":"A1"}: o produto como a loja o vê agora (estoque e preço)
//	POST /__fake/aviso                  {"loja":"...","topico":"orders/paid","id":"1001","url":"..."}: envia um webhook de pedido assinado à URL dada
//	POST /__fake/aviso-corpo            {"loja":"...","topico":"shop/redact","corpo":{...},"url":"..."}: idem com corpo livre (privacidade, app/uninstalled)
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/shopify/shopifyfake"
	"nitrous/api/internal/platform/falsos"
)

type mundo struct {
	mu   sync.Mutex
	s    *shopifyfake.Servidor
	loja string
}

func novo() *mundo {
	m := &mundo{loja: shopifyfake.LojaPadrao}
	m.zerar()
	return m
}

func (m *mundo) zerar() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.s != nil {
		m.s.Close()
	}
	m.s = shopifyfake.Novo()
	m.s.DefinirLoja(m.loja)
}

func (m *mundo) atual() *shopifyfake.Servidor {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s
}

func enviar(w http.ResponseWriter, r *http.Request, destino string, corpo []byte, cab http.Header) {
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, destino, bytes.NewReader(corpo))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range cab {
		req.Header[k] = v
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, "o receptor não respondeu", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	w.WriteHeader(res.StatusCode)
}

func main() {
	addr := flag.String("addr", ":9000", "endereço de escuta")
	retorno := flag.String("retorno", "http://127.0.0.1:8080/v1/canais/retorno/shopify", "URL de redirecionamento cadastrada no aplicativo (a que o navegador volta depois da autorização)")
	flag.Parse()
	m := novo()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{loja}/admin/oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("client_id") != shopifyfake.ClientID {
			http.Error(w, "aplicativo desconhecido", http.StatusNotFound)
			return
		}
		destino := *retorno
		state := r.URL.Query().Get("state")
		if r.URL.Query().Get("negar") == "1" {
			sep := "?"
			if strings.Contains(destino, "?") {
				sep = "&"
			}
			destino += sep + url.Values{"error": {"access_denied"}, "state": {state}}.Encode()
		} else {
			destino = shopifyfake.Retorno(destino, r.PathValue("loja"), shopifyfake.CodigoValido, state, shopifyfake.ClientSecret)
		}
		http.Redirect(w, r, destino, http.StatusFound)
	})
	falsos.Reiniciar(mux, m.zerar)
	mux.HandleFunc("/__fake/loja", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Dominio string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Dominio == "" {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.loja = in.Dominio
		m.s.DefinirLoja(m.loja)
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
	mux.HandleFunc("/__fake/status", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Pedido, Status string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || !m.atual().MudarStatus(in.Pedido, in.Status) {
			http.Error(w, "pedido desconhecido", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__fake/avisos", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(m.atual().Avisos())
	})
	mux.HandleFunc("/__fake/loja-estoque", func(w http.ResponseWriter, r *http.Request) {
		a, ok := m.atual().Anuncio(r.URL.Query().Get("produto"))
		if !ok {
			http.Error(w, "produto desconhecido", http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(a)
	})
	mux.HandleFunc("/__fake/aviso", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Loja, Topico, ID, URL string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || !strings.HasPrefix(in.URL, "http") {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		corpo, cab := shopifyfake.Aviso(in.Loja, in.Topico, in.ID, shopifyfake.ClientSecret)
		enviar(w, r, in.URL, corpo, cab)
	})
	mux.HandleFunc("/__fake/aviso-corpo", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Loja, Topico, URL string
			Corpo             json.RawMessage
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || !strings.HasPrefix(in.URL, "http") || len(in.Corpo) == 0 {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		enviar(w, r, in.URL, in.Corpo, shopifyfake.AvisoCabecalhos(in.Loja, in.Topico, in.Corpo, shopifyfake.ClientSecret))
	})
	// o resto é a API da Shopify falsa; o servidor é trocado no reset, então o destino é lido a cada pedido
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		alvo, _ := url.Parse(m.atual().URL)
		httputil.NewSingleHostReverseProxy(alvo).ServeHTTP(w, r)
	})
	falsos.Servir("shopifyfake", *addr, mux)
}
