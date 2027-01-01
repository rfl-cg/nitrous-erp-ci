package app_test

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestFiscalEntregaDoPedidoGravadaLongaContinuaEditavel (SEG-36): o endereço de entrega gravado no pedido antes do teto (logradouro de
// 200 caracteres) é cortado ao montar o local de entrega da nota, e o rascunho continua editável e calculável, sem 422 por um texto
// que ninguém digitou agora.
func TestFiscalEntregaDoPedidoGravadaLongaContinuaEditavel(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Entrega gravada longa", comFalsa(&sefazFalsa{}), false)
	venda := vendaX39b(t, c, x, x.cliente, enderecoArmazemX39b, true)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET endereco_entrega = jsonb_set(endereco_entrega, '{logradouro}', to_jsonb($2::text)) WHERE id = $1`,
		venda, strings.Repeat("é", 200)); err != nil {
		t.Fatal(err)
	}
	r := c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": venda})
	expect(t, r, 201)
	n := r.M()
	ent, _ := n["entrega"].(map[string]any)
	if ent == nil || utf8.RuneCountInString(ent["logradouro"].(string)) != 120 {
		t.Fatalf("o logradouro do local de entrega devia sair cortado em 120 caracteres: %s", r.Body)
	}
	edicao := notaBody(x, "Venda de mercadoria", destCompleto, "1", "20")
	edicao["natureza_id"] = n["natureza_id"]
	edicao["entrega"] = ent
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+n["id"].(string), edicao), 200)
}
