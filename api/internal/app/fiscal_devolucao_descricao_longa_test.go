package app_test

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestFiscalDevolucaoComDescricaoLongaEmite (SEG-36): a descrição guardada na nota de origem passa do teto (XML de fornecedor, nota
// antiga importada); a NF-e de devolução sai com a descrição cortada em 2 000 caracteres em vez de voltar 422 num campo que a tela
// da devolução nem mostra, e o corte fica no log de auditoria. Quem digita a nota continua recebendo o erro do campo.
func TestFiscalDevolucaoComDescricaoLongaEmite(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Devolução com descrição longa")
	x := montarFiscal(t, c)

	// digitada: 2 001 caracteres são recusados, 2 000 entram (a NF-e continua cortando em 120 no XML)
	itens := []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "20", "descricao": strings.Repeat("ç", 2001)}}
	body := notaBody(x, "Venda de mercadoria", destCompleto, "2", "20")
	body["itens"] = itens
	expect(t, c.do("POST", "/v1/fiscal/nfe", body), 422)

	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "20"}}})
	expect(t, r, 201)
	pedido := r.M()["id"].(string)

	body = notaBody(x, "Venda de mercadoria", destCompleto, "2", "20")
	body["itens"] = []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "20"}}
	r = c.do("POST", "/v1/fiscal/nfe", body)
	expect(t, r, 201)
	n := r.M()
	chave := chaveTeste(cnpjLoja, 55, 1, int(n["numero"].(float64)))
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE notas_fiscais SET pedido_id=$2,status='autorizada',chave=$3,modelo=55 WHERE id=$1`, n["id"], pedido, chave); err != nil {
		t.Fatal(err)
	}
	// a descrição gravada passa do teto: dado antigo, ninguém a digitou agora
	if _, err := h.db.Sys.Exec(ctx, `UPDATE nota_itens SET descricao=$2 WHERE nota_id=$1`, n["id"], strings.Repeat("é", 2500)); err != nil {
		t.Fatal(err)
	}

	r = c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": pedido, "tipo": "devolucao", "destino": "vale",
		"itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
	expect(t, r, 201)
	dev := r.M()["id"].(string)
	r = c.do("POST", rotaNFeDevolucao, map[string]any{"id": dev, "tipo": "venda"})
	expect(t, r, 200)
	nota := r.M()
	linha := nota["itens"].([]any)[0].(map[string]any)
	if got := utf8.RuneCountInString(linha["descricao"].(string)); got != 2000 {
		t.Fatalf("a descrição da devolução devia sair cortada em 2000 caracteres, tem %d: %s", got, r.Body)
	}
	var cortes int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entidade='nota_fiscal' AND entidade_id=$1 AND acao='criada' AND dados ? 'descricoes_cortadas'`, nota["id"]).Scan(&cortes); err != nil || cortes != 1 {
		t.Fatalf("o corte da descrição devia estar no log de auditoria da nota: %d, %v", cortes, err)
	}
}
