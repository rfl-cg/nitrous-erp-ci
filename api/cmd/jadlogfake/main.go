// Comando jadlogfake sobe a Jadlog falsa (internal/integracoes/jadlog.Falso) como processo, para quem quiser a API de cotação da
// Jadlog fora da API do Nitrous (o E2E padrão usa o mesmo falso montado em /v1/teste/jadlog por NITROUS_JADLOG_FALSO). Nunca fala com
// a Jadlog de verdade. O binário não vai para produção (o entrypoint é o nitrous) e a API recusa NITROUS_JADLOG_API_URL em produção.
// Além do simulador de frete (POST /embarcador/api/frete/valor), serve:
//
//	POST /__fake/reset           zera a contagem, a falha e o atraso
//	POST /__fake/falha?status=N  a cotação passa a responder N (0 desliga)
//	POST /__fake/atraso?ms=N     a cotação passa a demorar N milissegundos (0 desliga)
//	GET  /__fake/chamadas        {"frete": N}
//
// Acesso aceito: token e2e-jadlog-token e CNPJ 11222333000181 (mude com as flags).
package main

import (
	"flag"
	"net/http"

	"nitrous/api/internal/integracoes/jadlog"
	"nitrous/api/internal/platform/falsos"
)

// controle liga o simulador ao painel; a única operação contada é o frete.
type controle struct{ *jadlog.Falso }

func (c controle) Contagens() map[string]int { return map[string]int{"frete": c.Contagem()} }

func main() {
	addr := flag.String("addr", ":9101", "endereço de escuta")
	token := flag.String("token", "e2e-jadlog-token", "token aceito")
	cnpj := flag.String("cnpj", "11222333000181", "CNPJ aceito")
	flag.Parse()
	f := jadlog.NovoFalso()
	f.Token, f.CNPJ = *token, *cnpj
	mux := http.NewServeMux()
	falsos.Painel(mux, controle{f})
	mux.Handle("/", f)
	falsos.Servir("jadlogfake", *addr, mux)
}
