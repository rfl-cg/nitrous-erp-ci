// Comando correiosfake sobe os Correios falsos (internal/integracoes/correios.Falso) como processo, para quem quiser a API de cotação
// dos Correios fora da API do Nitrous (o E2E padrão usa o mesmo falso montado em /v1/teste/correios por NITROUS_CORREIOS_FALSO). Nunca
// fala com os Correios de verdade. O binário não vai para produção (o entrypoint é o nitrous) e a API recusa
// NITROUS_CORREIOS_API_URL em produção. Além da API (token, preço e prazo nacionais), serve:
//
//	POST /__fake/reset           zera as contagens, a falha e o atraso
//	POST /__fake/falha?status=N  preço e prazo passam a responder N (0 desliga)
//	POST /__fake/atraso?ms=N     preço e prazo passam a demorar N milissegundos (0 desliga)
//	GET  /__fake/chamadas        contagem de chamadas por operação (token, preco, prazo)
//
// Acesso aceito: usuário e2e-correios, código de acesso e2e-codigo-acesso, cartão de postagem 0067599079 (mude com as flags).
package main

import (
	"flag"
	"net/http"

	"nitrous/api/internal/integracoes/correios"
	"nitrous/api/internal/platform/falsos"
)

// controle liga o simulador ao painel; as contagens saem com os nomes das operações.
type controle struct{ *correios.Falso }

func (c controle) Contagens() map[string]int {
	return map[string]int{"token": c.Contagem("token"), "preco": c.Contagem("preco"), "prazo": c.Contagem("prazo")}
}

func main() {
	addr := flag.String("addr", ":9100", "endereço de escuta")
	usuario := flag.String("usuario", "e2e-correios", "ID Correios aceito")
	codigo := flag.String("codigo", "e2e-codigo-acesso", "código de acesso aceito")
	cartao := flag.String("cartao", "0067599079", "cartão de postagem aceito")
	flag.Parse()
	f := correios.NovoFalso()
	f.Usuario, f.Codigo, f.Cartao = *usuario, *codigo, *cartao
	mux := http.NewServeMux()
	falsos.Painel(mux, controle{f})
	mux.Handle("/", f)
	falsos.Servir("correiosfake", *addr, mux)
}
