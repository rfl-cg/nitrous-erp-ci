// Comando nuvemshopfake sobe a Nuvemshop falsa (internal/canais/nuvemshop/nuvemshopfake) como processo, para o E2E das telas dos canais de
// venda (CON-04). Nunca fala com a Nuvemshop de verdade. O binário vai na imagem só para o CI subir em outro contêiner; ninguém o executa
// em produção (o entrypoint é o nitrous) e a API recusa NITROUS_NUVEMSHOP_API_URL/_SITE_URL/_TOKEN_URL em produção. Além da API falsa, serve:
//
//	GET  /apps/{app_id}/authorize    como a Nuvemshop: devolve o navegador ao endereço de retorno (flag -retorno) com code e o state recebido (ou error=access_denied se ?negar=1)
//	POST /__fake/reset               zera produtos, pedidos e tokens
//	POST /__fake/loja                {"id":"7001","documento":"11222333000181"}: a loja que o código autoriza
//	POST /__fake/anuncios            lista de anúncios (formato de conector.Anuncio; sem variações = produto simples)
//	POST /__fake/pedidos             lista de pedidos (formato de conector.PedidoCanal)
//	POST /__fake/status              {"pedido":"1001","status":"enviado"}: muda o status neutro de um pedido
//	GET  /__fake/webhooks            webhooks que o Nitrous cadastrou na loja
//	POST /__fake/aviso               {"loja":"7001","evento":"order/paid","id":"1001","url":"..."}: envia um webhook assinado à URL dada (o receptor do Nitrous)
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
	"nitrous/api/internal/canais/nuvemshop/nuvemshopfake"
	"nitrous/api/internal/platform/falsos"
)

type mundo struct {
	mu        sync.Mutex
	s         *nuvemshopfake.Servidor
	loja      string
	documento string
}

func novo() *mundo {
	m := &mundo{loja: "7001", documento: "11222333000181"}
	m.zerar()
	return m
}

func (m *mundo) zerar() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.s != nil {
		m.s.Close()
	}
	m.s = nuvemshopfake.Novo()
	m.s.DefinirLoja(m.loja, m.documento)
}

func (m *mundo) atual() *nuvemshopfake.Servidor {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s
}

func main() {
	addr := flag.String("addr", ":9000", "endereço de escuta")
	retorno := flag.String("retorno", "http://127.0.0.1:8080/v1/canais/retorno/nuvemshop", "URL de redirecionamento cadastrada no aplicativo (a que o navegador volta depois da autorização)")
	flag.Parse()
	m := novo()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /apps/{app}/authorize", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("app") != nuvemshopfake.AppID {
			http.Error(w, "aplicativo desconhecido", http.StatusNotFound)
			return
		}
		destino, err := url.Parse(*retorno)
		if err != nil {
			http.Error(w, "retorno inválido", http.StatusInternalServerError)
			return
		}
		v := destino.Query()
		v.Set("state", r.URL.Query().Get("state"))
		if r.URL.Query().Get("negar") == "1" {
			v.Set("error", "access_denied")
		} else {
			v.Set("code", nuvemshopfake.CodigoValido)
		}
		destino.RawQuery = v.Encode()
		http.Redirect(w, r, destino.String(), http.StatusFound)
	})
	falsos.Reiniciar(mux, m.zerar)
	mux.HandleFunc("/__fake/loja", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID, Documento string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.ID == "" {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.loja = in.ID
		if in.Documento != "" {
			m.documento = in.Documento
		}
		m.s.DefinirLoja(m.loja, m.documento)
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
	mux.HandleFunc("/__fake/webhooks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(m.atual().Webhooks())
	})
	mux.HandleFunc("/__fake/aviso", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Loja, Evento, ID, URL string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || !strings.HasPrefix(in.URL, "http") {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		corpo, cab := nuvemshopfake.Aviso(in.Loja, in.Evento, in.ID, nuvemshopfake.ClientSecret)
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, in.URL, bytes.NewReader(corpo))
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
	})
	// o resto é a API da Nuvemshop falsa; o servidor é trocado no reset, então o destino é lido a cada pedido
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		alvo, _ := url.Parse(m.atual().URL)
		httputil.NewSingleHostReverseProxy(alvo).ServeHTTP(w, r)
	})
	falsos.Servir("nuvemshopfake", *addr, mux)
}
