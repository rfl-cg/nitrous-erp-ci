package app_test

import (
	"context"
	"strings"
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

	// dentro das 24 h: corpo diferente segue recusado, e a conferência devolve o que existe e diz se é o mesmo
	expect(t, c.doChave("POST", "/v1/orcamentos", chave, corpo("2")), 422)
	for qtd, igual := range map[string]bool{"1": true, "2": false} {
		r = c.do("POST", "/v1/campo/conferir", corpo(qtd))
		expect(t, r, 200)
		if ja, _ := r.M()["enviado"].(map[string]any); ja == nil || ja["id"] != id || r.M()["total"] != ja["total"] || (r.M()["enviado_igual"] == true) != igual {
			t.Fatalf("a conferência devia devolver o orçamento enviado (igual=%v): %s", igual, r.Body)
		}
	}

	// depois de vencida a chave: o mesmo conteúdo devolve o mesmo pedido, sem gravar outro
	vencer()
	r = c.doChave("POST", "/v1/orcamentos", chave, corpo("1"))
	expect(t, r, 201)
	if r.M()["id"] != id || docs() != 1 {
		t.Fatalf("devia voltar o primeiro pedido (%d pedidos): %s", docs(), r.Body)
	}
	// e o conteúdo mudado é recusado com o número do pedido, em vez de parecer que subiu
	vencer()
	r = c.doChave("POST", "/v1/orcamentos", chave, corpo("2"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "já foi convertido no orçamento nº") || docs() != 1 {
		t.Fatalf("conteúdo diferente (%d pedidos): %s", docs(), r.Body)
	}

	// com a descrição do aparelho (offline_conteudo) o corpo pode mudar (parcelas refeitas, outro dia): vale a descrição
	outra := uuid.NewString()
	descrito := func(data, conteudo string) map[string]any {
		m := corpo("1")
		m["offline_id"], m["data"], m["offline_conteudo"] = outra, data, conteudo
		return m
	}
	r = c.doChave("POST", "/v1/orcamentos", outra, descrito("2026-11-09", "um arroz"))
	expect(t, r, 201)
	segundo := r.M()["id"].(string)
	r = c.do("POST", "/v1/orcamentos", descrito("2026-11-10", "um arroz"))
	expect(t, r, 201)
	if r.M()["id"] != segundo || docs() != 2 {
		t.Fatalf("mesmo conteúdo em outro dia (%d pedidos): %s", docs(), r.Body)
	}
	r = c.do("POST", "/v1/campo/conferir", descrito("2026-11-10", "um arroz para outro cliente"))
	expect(t, r, 200)
	if r.M()["enviado"] == nil || r.M()["enviado_igual"] == true {
		t.Fatalf("outra descrição devia vir como diferente: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/orcamentos", descrito("2026-11-09", "um arroz para outro cliente")), 422)

	// o identificador vale para quem criou: outra pessoa não recebe o pedido alheio
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	outro, _ := funcionarioComAcesso(t, h, c, "Outro Rascunho", []string{"vendas.orcamentos.ver", "vendas.orcamentos.criar"}, []string{lojas[0]["id"].(string)})
	r = outro.do("POST", "/v1/campo/conferir", corpo("1"))
	expect(t, r, 200)
	if r.M()["enviado"] != nil {
		t.Fatalf("pedido de outra pessoa: %s", r.Body)
	}

	// excluído no sistema: o rascunho não o recria, e a recusa é 422 (o app lê o 409 como «ainda enviando» e pararia a fila)
	expect(t, c.do("POST", "/v1/orcamentos/excluir", map[string]any{"ids": []string{id}}), 200)
	for _, caminho := range []string{"/v1/campo/conferir", "/v1/orcamentos"} {
		vencer()
		r = c.do("POST", caminho, corpo("1"))
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "excluído no sistema") {
			t.Fatalf("%s: %s", caminho, r.Body)
		}
	}
	if n := contar(t, h, `SELECT count(*) FROM pedidos WHERE tenant_id = $1`, tid); n != 2 {
		t.Fatalf("pedidos gravados: %d", n)
	}
}
