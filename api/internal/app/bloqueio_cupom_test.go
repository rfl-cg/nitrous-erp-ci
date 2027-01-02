package app_test

import "testing"

// SAAS-03 com SAAS-05: o cupom de módulo libera o serviço bloqueado já na requisição seguinte, e a retirada volta a recusar, sem gancho próprio
// (aplicar e retirar invalidam o cache da liberação).
func TestBloqueioAcompanhaCupomDeModulo(t *testing.T) {
	c := setupCupons(t)
	cli, email := c.h.empresa("Bloqueio Cupom")
	empresa := c.empresaDe(email)
	foraDoPlano(t, c.h, empresa)
	ligarBloqueio(t, c.h)
	recusadoPorPlano(t, c.h, cli.do("POST", "/v1/fiscal/intermediadores", intermediadorDoBloqueio("antes")))

	cupom := c.cupom(map[string]any{"tipo": "modulo_incluido", "servico": "fiscal", "meses": 3, "codigo": "JUNTA-FISCAL", "publico": "todas", "um_por_cnpj": false})
	expect(t, c.aplicar(cupom, empresa, codigoNovo(t, c.h, c.segredo)), 200)
	expect(t, cli.do("POST", "/v1/fiscal/intermediadores", intermediadorDoBloqueio("com o cupom")), 201)

	c.retirarUltimoUso(empresa, cupom)
	recusadoPorPlano(t, c.h, cli.do("POST", "/v1/fiscal/intermediadores", intermediadorDoBloqueio("depois")))
}
