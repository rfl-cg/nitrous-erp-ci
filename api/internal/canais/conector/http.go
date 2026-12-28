package conector

import (
	"net/http"
	"time"

	"nitrous/api/internal/platform/rede"
)

// NovoClienteHTTP é o cliente que todo conector usa para falar com o canal: recusa endereço interno (SSRF), não segue
// redirecionamento e não usa proxy do ambiente. Fora de produção libera a rede local (servidores falsos dos testes).
func NovoClienteHTTP(producao bool, limite time.Duration) *http.Client {
	return rede.Politica{PermitirLocal: !producao}.Cliente(limite)
}
