package fakeestado

import (
	"encoding/json"
	"net/http"
	"time"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/falsos"
)

// Cenario é o que um falso de canal oferece ao E2E para montar o mundo.
type Cenario interface {
	AdicionarAnuncio(conector.Anuncio)
	AdicionarPedido(conector.PedidoCanal)
	MudarStatus(pedido, status string) bool
	ChaveDaNota(pedido string) string
}

// RotasDeCenario registra no mux as rotas de cenário que os processos cmd/<canal>fake dividem (o reset e o resto do painel são do
// pacote platform/falsos):
//
//	POST /__fake/anuncios       lista de anúncios (formato de conector.Anuncio)
//	POST /__fake/pedidos        lista de pedidos (formato de conector.PedidoCanal; sem data, vale agora)
//	POST /__fake/status         {"pedido":"P1","status":"enviado"}: muda o status de um pedido
//	GET  /__fake/nota?pedido=ID chave da NF-e que o canal recebeu para o pedido
//
// atual devolve o falso vivo (o reset o troca, por isso é lido a cada pedido).
func RotasDeCenario(mux *http.ServeMux, atual func() Cenario) {
	mux.HandleFunc("/__fake/anuncios", func(w http.ResponseWriter, r *http.Request) {
		var as []conector.Anuncio
		if json.NewDecoder(r.Body).Decode(&as) != nil {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		for _, a := range as {
			atual().AdicionarAnuncio(a)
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
			atual().AdicionarPedido(p)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__fake/status", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Pedido, Status string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || !atual().MudarStatus(in.Pedido, in.Status) {
			http.Error(w, "pedido desconhecido", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__fake/nota", func(w http.ResponseWriter, r *http.Request) {
		falsos.JSON(w, http.StatusOK, map[string]string{"chave": atual().ChaveDaNota(r.URL.Query().Get("pedido"))})
	})
}
