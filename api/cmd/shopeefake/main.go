// Comando shopeefake sobe a Shopee falsa (internal/canais/shopee/shopeefake) como processo, para o E2E das telas dos canais de venda
// (CV-07). Nunca fala com a Shopee de verdade. O binário vai na imagem só para o CI subir em outro contêiner; ninguém o executa em
// produção (o entrypoint é o nitrous) e a API recusa NITROUS_SHOPEE_API_URL/NITROUS_SHOPEE_AUTH_URL em produção. Além da API falsa, serve:
//
//	GET  /api/v2/shop/auth_partner   confere a assinatura e redireciona o navegador de volta ao Nitrous com code e shop_id (ou error=access_denied se ?negar=1)
//	POST /__fake/reset               zera anúncios, pedidos e tokens
//	POST /__fake/loja                {"id":"7001","regiao":"BR"}: a loja que o código autoriza
//	POST /__fake/anuncios            lista de anúncios (formato de conector.Anuncio)
//	POST /__fake/pedidos             lista de pedidos (formato de conector.PedidoCanal)
//	POST /__fake/status              {"pedido":"SN1","status":"enviado"}: muda o status de um pedido (o formato neutro ou o da Shopee)
//	POST /__fake/escrow              {"Pedido":"SN1","Liquido":"93.60","Comissao":"18",...,"LiberadoEm":"2026-12-02T12:00:00Z"}: o detalhe de pagamento (tarifas e liberação) do pedido
//	GET  /__fake/nota?pedido=ID      chave da NF-e que a Shopee falsa recebeu para o pedido
package main

import (
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"sync"

	"nitrous/api/internal/canais/conector/fakeestado"
	"nitrous/api/internal/canais/shopee"
	"nitrous/api/internal/canais/shopee/shopeefake"
	"nitrous/api/internal/platform/falsos"
)

type mundo struct {
	mu     sync.Mutex
	s      *shopeefake.Servidor
	loja   string
	regiao string
}

func novo() *mundo {
	m := &mundo{loja: "7001", regiao: "BR"}
	m.zerar()
	return m
}

func (m *mundo) zerar() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.s != nil {
		m.s.Close()
	}
	m.s = shopeefake.Novo()
	m.s.DefinirLoja(m.loja, m.regiao)
}

func (m *mundo) atual() *shopeefake.Servidor {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s
}

func main() {
	addr := flag.String("addr", ":9000", "endereço de escuta")
	flag.Parse()
	m := novo()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/shop/auth_partner", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		ts, _ := strconv.ParseInt(q.Get("timestamp"), 10, 64)
		if q.Get("partner_id") != shopeefake.PartnerID || q.Get("sign") != shopee.Assinar(shopeefake.PartnerKey, shopee.BasePublica(1000123, r.URL.Path, ts)) {
			http.Error(w, "assinatura inválida", http.StatusForbidden)
			return
		}
		redirect, err := url.Parse(q.Get("redirect"))
		if err != nil || redirect.Scheme == "" || redirect.Host == "" {
			http.Error(w, "redirect inválido", http.StatusBadRequest)
			return
		}
		// como a Shopee de verdade: acrescenta code e shop_id ao redirect, sem tocar nos parâmetros que ele já tem (o state)
		v := redirect.Query()
		if q.Get("negar") == "1" {
			v.Set("error", "access_denied")
		} else {
			v.Set("code", shopeefake.CodigoValido)
			v.Set("shop_id", m.atual().Loja())
		}
		redirect.RawQuery = v.Encode()
		http.Redirect(w, r, redirect.String(), http.StatusFound)
	})
	falsos.Reiniciar(mux, m.zerar)
	mux.HandleFunc("/__fake/loja", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID, Regiao string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.ID == "" {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.loja = in.ID
		if in.Regiao != "" {
			m.regiao = in.Regiao
		}
		m.s.DefinirLoja(m.loja, m.regiao)
		m.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	fakeestado.RotasDeCenario(mux, func() fakeestado.Cenario { return m.atual() })
	mux.HandleFunc("/__fake/escrow", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Pedido string
			shopeefake.Escrow
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Pedido == "" {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		m.atual().DefinirEscrow(in.Pedido, in.Escrow)
		w.WriteHeader(http.StatusNoContent)
	})
	// o resto é a API da Shopee falsa; o servidor é trocado no reset, então o destino é lido a cada pedido
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		alvo, _ := url.Parse(m.atual().URL)
		httputil.NewSingleHostReverseProxy(alvo).ServeHTTP(w, r)
	})
	falsos.Servir("shopeefake", *addr, mux)
}
