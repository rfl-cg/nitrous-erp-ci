package app_test

import (
	"testing"

	"github.com/google/uuid"
)

// SEG-45: enviar a nota por e-mail e o orçamento/venda ao cliente exige mais que ver. A checagem vem antes de achar o documento:
// quem tem a permissão recebe 404 (id que não existe), quem não tem recebe 403.
func TestEnvioPermissaoNotaEPedido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Envio Perms")
	id := uuid.NewString()
	nota := map[string]any{"para": "cliente@nitrous.test"}
	pedido := map[string]any{"ids": []string{id}}

	soVe := pixUsuario(t, h, c, "SoVeEnvio", "fiscal.notas.ver", "vendas.orcamentos.ver", "vendas.vendas.ver")
	expect(t, soVe.do("POST", "/v1/fiscal/nfe/"+id+"/email", nota), 403)
	expect(t, soVe.do("POST", "/v1/fiscal/nfce/"+id+"/email", nota), 403)
	expect(t, soVe.do("POST", "/v1/orcamentos/enviar", pedido), 403)
	expect(t, soVe.do("POST", "/v1/vendas/enviar", pedido), 403)

	// emitir a NFS-e não libera a NF-e; editar vendas não libera orçamentos
	cruzado := pixUsuario(t, h, c, "CruzadoEnvio", "fiscal.notas.ver", "fiscal.nfse.emitir", "vendas.orcamentos.ver", "vendas.vendas.editar")
	expect(t, cruzado.do("POST", "/v1/fiscal/nfe/"+id+"/email", nota), 403)
	expect(t, cruzado.do("POST", "/v1/orcamentos/enviar", pedido), 403)

	emite := pixUsuario(t, h, c, "EmiteEnvio", "fiscal.notas.ver", "fiscal.notas.emitir")
	expect(t, emite.do("POST", "/v1/fiscal/nfe/"+id+"/email", nota), 404)
	edita := pixUsuario(t, h, c, "EditaEnvio", "fiscal.notas.ver", "fiscal.notas.editar", "vendas.orcamentos.editar", "vendas.vendas.editar")
	expect(t, edita.do("POST", "/v1/fiscal/nfce/"+id+"/email", nota), 404)
	expect(t, edita.do("POST", "/v1/orcamentos/enviar", pedido), 404)
	expect(t, edita.do("POST", "/v1/vendas/enviar", pedido), 404)
}
