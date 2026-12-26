// Pacote falsos reúne o que os binários de servidor falso (cmd/*fake) têm em comum: o painel /__fake/* de controle e a subida do
// servidor HTTP. São só simuladores para o E2E e para o desenvolvimento: nada aqui fala com um serviço externo de verdade, e os
// binários não vão para produção (o entrypoint é o nitrous).
//
// As rotas não conferem o método HTTP (o E2E usa POST e GET como abaixo, mas qualquer um passa). O contrato das rotas é o que o E2E e o scripts/ci-local.sh usam; não mude sem mudar os dois:
//
//	POST /__fake/reset           204; zera o simulador
//	POST /__fake/falha?status=N  204; as chamadas passam a responder N (0 desliga); 400 «status inválido» fora de 0 a 599
//	POST /__fake/atraso?ms=N     204; as chamadas passam a demorar N milissegundos (0 desliga); 400 «ms inválido» se negativo
//	GET  /__fake/chamadas        JSON com a contagem de chamadas por operação
package falsos

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"
)

// Controle é o que todo falso precisa para ter o painel: zerar o estado.
type Controle interface{ Reiniciar() }

// ControleFalha é implementado pelos falsos que simulam erro HTTP.
type ControleFalha interface{ DefinirFalha(status int) }

// ControleAtraso é implementado pelos falsos que simulam demora.
type ControleAtraso interface{ DefinirAtraso(d time.Duration) }

// ControleChamadas é implementado pelos falsos que contam chamadas por operação.
type ControleChamadas interface{ Contagens() map[string]int }

// Reiniciar registra /__fake/reset chamando f (para os falsos cujo estado é um mundo próprio).
func Reiniciar(mux *http.ServeMux, f func()) {
	mux.HandleFunc("/__fake/reset", func(w http.ResponseWriter, _ *http.Request) { f(); w.WriteHeader(http.StatusNoContent) })
}

// Painel registra no mux as rotas /__fake/* que o controle suporta: reset sempre; falha, atraso e chamadas conforme as
// interfaces opcionais que c implementa.
func Painel(mux *http.ServeMux, c Controle) {
	Reiniciar(mux, c.Reiniciar)
	if f, ok := c.(ControleFalha); ok {
		mux.HandleFunc("/__fake/falha", func(w http.ResponseWriter, r *http.Request) {
			n, err := strconv.Atoi(r.URL.Query().Get("status"))
			if err != nil || n < 0 || n > 599 {
				http.Error(w, "status inválido", http.StatusBadRequest)
				return
			}
			f.DefinirFalha(n)
			w.WriteHeader(http.StatusNoContent)
		})
	}
	if a, ok := c.(ControleAtraso); ok {
		mux.HandleFunc("/__fake/atraso", func(w http.ResponseWriter, r *http.Request) {
			n, err := strconv.Atoi(r.URL.Query().Get("ms"))
			if err != nil || n < 0 {
				http.Error(w, "ms inválido", http.StatusBadRequest)
				return
			}
			a.DefinirAtraso(time.Duration(n) * time.Millisecond)
			w.WriteHeader(http.StatusNoContent)
		})
	}
	if ch, ok := c.(ControleChamadas); ok {
		mux.HandleFunc("/__fake/chamadas", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(ch.Contagens())
		})
	}
}

// JSON responde com status e corpo JSON (cabeçalho Content-Type: application/json). v é codificado com json.Encoder; um
// []byte é escrito como veio (JSON já pronto).
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if b, ok := v.([]byte); ok {
		_, _ = w.Write(b)
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// Servidor monta o http.Server padrão dos falsos (com ReadHeaderTimeout).
func Servidor(addr string, h http.Handler) *http.Server {
	return &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
}

// Servir loga «<nome>: ouvindo em <addr>» e sobe o servidor até ele falhar (log.Fatal).
func Servir(nome, addr string, h http.Handler) {
	log.Printf("%s: ouvindo em %s", nome, addr)
	log.Fatal(Servidor(addr, h).ListenAndServe())
}
