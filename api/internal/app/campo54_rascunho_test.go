package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// campo-54: o rascunho que já virou pedido não vira outro, nem depois que a chave de idempotência vence, e a conferência avisa
// o aparelho (a resposta do primeiro envio pode ter se perdido).
func TestCampo54RascunhoNaoViraSegundoPedido(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Campo Rascunho")
	tid := tenantDe(t, h, email)
	x := montarVendas(t, c)
	chave := uuid.NewString()
	corpo := func(qtd string) map[string]any {
		return map[string]any{"offline_id": chave, "cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd}}}
	}
	docs := func() int {
		return contar(t, h, `SELECT count(*) FROM pedidos WHERE tenant_id = $1 AND etapa = 'orcamento'`, tid)
	}
	vencer := func() {
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE chaves_idempotencia SET expira_em = now() - interval '1 hour' WHERE tenant_id = $1`, tid); err != nil {
			t.Fatal(err)
		}
	}

	// antes do envio a conferência não acha nada
	r := c.do("POST", "/v1/campo/conferir", corpo("1"))
	expect(t, r, 200)
	if r.M()["enviado"] != nil {
		t.Fatalf("nada foi enviado ainda: %s", r.Body)
	}
	r = c.doChave("POST", "/v1/orcamentos", chave, corpo("1"))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	// dentro das 24 h: corpo diferente segue recusado, e a conferência devolve o que existe
	expect(t, c.doChave("POST", "/v1/orcamentos", chave, corpo("2")), 422)
	r = c.do("POST", "/v1/campo/conferir", corpo("2"))
	expect(t, r, 200)
	if ja, _ := r.M()["enviado"].(map[string]any); ja == nil || ja["id"] != id || r.M()["total"] != ja["total"] {
		t.Fatalf("a conferência devia devolver o orçamento enviado: %s", r.Body)
	}

	// depois de vencida a chave: o mesmo rascunho devolve o mesmo pedido, sem gravar outro
	vencer()
	r = c.doChave("POST", "/v1/orcamentos", chave, corpo("2"))
	expect(t, r, 201)
	if r.M()["id"] != id || docs() != 1 {
		t.Fatalf("devia voltar o primeiro pedido (%d pedidos): %s", docs(), r.Body)
	}
	// sem a chave também
	r = c.do("POST", "/v1/orcamentos", corpo("3"))
	expect(t, r, 201)
	if r.M()["id"] != id || docs() != 1 {
		t.Fatalf("sem Idempotency-Key (%d pedidos): %s", docs(), r.Body)
	}

	// o identificador vale para quem criou: outra pessoa não recebe o pedido alheio
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	outro, _ := funcionarioComAcesso(t, h, c, "Outro Rascunho", []string{"vendas.orcamentos.ver", "vendas.orcamentos.criar"}, []string{lojas[0]["id"].(string)})
	r = outro.do("POST", "/v1/campo/conferir", corpo("1"))
	expect(t, r, 200)
	if r.M()["enviado"] != nil {
		t.Fatalf("pedido de outra pessoa: %s", r.Body)
	}

	// excluído no sistema: o rascunho não o recria
	expect(t, c.do("POST", "/v1/orcamentos/excluir", map[string]any{"ids": []string{id}}), 200)
	expect(t, c.do("POST", "/v1/campo/conferir", corpo("1")), 409)
	vencer()
	expect(t, c.doChave("POST", "/v1/orcamentos", chave, corpo("1")), 409)
	if n := contar(t, h, `SELECT count(*) FROM pedidos WHERE tenant_id = $1`, tid); n != 1 {
		t.Fatalf("pedidos gravados: %d", n)
	}
}
