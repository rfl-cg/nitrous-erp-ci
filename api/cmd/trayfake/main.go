// Comando trayfake sobe a Tray falsa (internal/canais/tray/trayfake) como processo, para o E2E das telas dos canais de venda (CON-04c).
// Nunca fala com a Tray de verdade. O binário vai na imagem só para o CI subir em outro contêiner; ninguém o executa em produção (o
// entrypoint é o nitrous) e a API recusa NITROUS_TRAY_BASE_URL/_SITE_URL em produção. Além da API falsa, serve:
//
//	GET  /{loja}/auth.php               como a Tray: devolve o navegador ao callback (que já leva o state; tem de começar pelo -retorno) com code, api_address, store, store_host e adm_user (ou error=access_denied se ?negar=1)
//	POST /__fake/reset                  zera produtos, pedidos e tokens
//	POST /__fake/loja                   {"id":"391250"}: o id da loja que o código autoriza
//	POST /__fake/anuncios               lista de anúncios (formato de conector.Anuncio; sem variações = produto simples)
//	POST /__fake/pedidos                lista de pedidos (formato de conector.PedidoCanal)
//	POST /__fake/status                 {"pedido":"1001","status":"enviado"}: muda o status neutro de um pedido
//	GET  /__fake/loja-estoque           ?produto=A1: o produto como a loja o vê agora (estoque e preço)
//	POST /__fake/aviso                  {"loja":"391250","escopo":"order","acao":"update","id":"1001","url":"..."}: envia uma notificação (formulário, sem assinatura) à URL dada, que já leva ?conta=&chave= (trayfake.Consulta)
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
	"nitrous/api/internal/canais/tray/trayfake"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/falsos"
)

type mundo struct {
	mu   sync.Mutex
	s    *trayfake.Servidor
	loja string
}

func novo() *mundo {
	m := &mundo{loja: trayfake.IDPadrao}
	m.zerar()
	return m
}

func (m *mundo) zerar() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.s != nil {
		m.s.Close()
	}
	m.s = trayfake.Novo()
	m.s.DefinirLoja(m.loja)
}

func (m *mundo) atual() *trayfake.Servidor {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s
}

func main() {
	addr := flag.String("addr", ":9000", "endereço de escuta")
	retorno := flag.String("retorno", "http://127.0.0.1:8080/v1/canais/retorno/tray", "endereço de retorno do aplicativo (o callback do auth.php tem de começar por ele)")
	flag.Parse()
	m := novo()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{loja}/auth.php", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		callback := q.Get("callback")
		if q.Get("consumer_key") != trayfake.ConsumerKey || q.Get("response_type") != "code" || !strings.HasPrefix(callback, *retorno) {
			http.Error(w, "aplicativo ou callback desconhecido", http.StatusBadRequest)
			return
		}
		destino := callback
		if q.Get("negar") == "1" {
			sep := "?"
			if strings.Contains(destino, "?") {
				sep = "&"
			}
			destino += sep + url.Values{"error": {"access_denied"}}.Encode()
		} else {
			destino = trayfake.Retorno(callback, r.PathValue("loja"), m.atual().Loja(), trayfake.CodigoValido)
		}
		http.Redirect(w, r, destino, http.StatusFound)
	})
	falsos.Reiniciar(mux, m.zerar)
	mux.HandleFunc("/__fake/loja", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || !br.SoDigitos(in.ID) {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.loja = in.ID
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
	mux.HandleFunc("/__fake/loja-estoque", func(w http.ResponseWriter, r *http.Request) {
		a, ok := m.atual().Anuncio(r.URL.Query().Get("produto"))
		if !ok {
			http.Error(w, "produto desconhecido", http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(a)
	})
	mux.HandleFunc("/__fake/aviso", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Loja, Escopo, Acao, ID, URL string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || !strings.HasPrefix(in.URL, "http") {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		if in.Escopo == "" {
			in.Escopo = "order"
		}
		if in.Acao == "" {
			in.Acao = "update"
		}
		corpo, _ := trayfake.Aviso(in.Loja, in.Escopo, in.Acao, in.ID, "")
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, in.URL, bytes.NewReader(corpo))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			http.Error(w, "o receptor não respondeu", http.StatusBadGateway)
			return
		}
		defer res.Body.Close()
		w.WriteHeader(res.StatusCode)
	})
	// o resto é a API da Tray falsa; o servidor é trocado no reset, então o destino é lido a cada pedido
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		alvo, _ := url.Parse(m.atual().URL)
		httputil.NewSingleHostReverseProxy(alvo).ServeHTTP(w, r)
	})
	falsos.Servir("trayfake", *addr, mux)
}
