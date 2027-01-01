package main

import (
	"encoding/json"
	"net/http"
)

// Controle do Mercado Envios falso para o E2E das etiquetas (CV-10):
//
//	POST /__fake/envio     {"envio":"S2000001","status":"ready_to_ship","substatus":"invoice_pending"}: o estado do envio
//	POST /__fake/etiqueta  {"envio":"S2000001","msg":"…"}: o envio passa a ter a etiqueta recusada (msg vazia não recusa nada)
func registrarEtiquetas(mux *http.ServeMux, m *mundo) {
	mux.HandleFunc("/__fake/envio", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Envio, Status, Substatus string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Envio == "" || in.Status == "" {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		m.atual().DefinirEnvio(in.Envio, in.Status, in.Substatus)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__fake/etiqueta", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Envio, Msg string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Envio == "" {
			http.Error(w, "corpo inválido", http.StatusBadRequest)
			return
		}
		m.atual().RecusarEtiquetaDoEnvio(in.Envio, in.Msg)
		w.WriteHeader(http.StatusNoContent)
	})
}
