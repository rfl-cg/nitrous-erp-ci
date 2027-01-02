package app_test

import (
	"context"
	"strings"
	"testing"
	"time"
)

// EST-03: ajuste sugerido que fecha a diferença (só pela marca explícita), soma dos lotes, custo médio e movimento sem documento de origem.
func TestIntegridadeEstoqueEST03(t *testing.T) {
	h := setup(t)
	url := "/v1/relatorios/integridade-estoque"
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("a marca explicita fecha a diferenca e o texto digitado nao esconde nada", func(t *testing.T) {
		c, _ := h.empresa("Integridade EST03 A")
		x := montarVendas(t, c)
		exec(`UPDATE item_lojas SET atual = 99 WHERE item_id = $1`, x.arroz) // o razão diz 8 (saldo inicial do montarVendas): diferença de 91
		m := gerarRel(t, c, url).mapas()
		if len(m) != 1 || m[0]["ajuste"] != "-91.000" && m[0]["ajuste"] != "-91" {
			t.Fatalf("ajuste sugerido: %v", m)
		}
		// alguém digita o prefixo na observação, sem a marca: a divergência continua (o ajuste muda saldo e razão no mesmo valor)
		expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "observacoes": "Correção de integridade: digitado à mão", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "91"}}}), 201)
		if m := gerarRel(t, c, url).mapas(); len(m) != 1 {
			t.Fatalf("o prefixo digitado não pode esconder a divergência: %v", m)
		}

		// com a marca explícita, o ajuste passa pelo razão e fecha a diferença
		c2, _ := h.empresa("Integridade EST03 A2")
		x2 := montarVendas(t, c2)
		exec(`UPDATE item_lojas SET atual = 99 WHERE item_id = $1`, x2.arroz)
		corrige := func(tipo, qtd string) resp {
			return c2.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": tipo, "correcao_integridade": true, "itens": []map[string]any{{"item_id": x2.arroz, "quantidade": qtd}}})
		}
		expect(t, corrige("saida", "50"), 422)   // quantidade diferente da diferença
		expect(t, corrige("entrada", "91"), 422) // sinal contrário
		if m := gerarRel(t, c2, url).mapas(); len(m) != 1 {
			t.Fatalf("correção recusada não pode mexer no saldo: %v", m)
		}
		expect(t, corrige("saida", "91"), 201)
		if m := gerarRel(t, c2, url).mapas(); len(m) != 0 {
			t.Fatalf("depois do ajuste marcado o diagnóstico deve fechar: %v", m)
		}
		var atual string
		if err := h.db.Sys.QueryRow(ctx, `SELECT app_casas(atual,3)::text FROM item_lojas WHERE item_id = $1`, x2.arroz).Scan(&atual); err != nil || atual != "8.000" {
			t.Fatalf("saldo depois do ajuste: %v %v", atual, err)
		}
		var n int
		if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM estoque_movimentos WHERE item_id = $1 AND origem = 'ajuste' AND correcao_integridade`, x2.arroz).Scan(&n); err != nil || n != 1 {
			t.Fatalf("o ajuste não passou pelo razão com a marca: %v %v", n, err)
		}
	})

	t.Run("correcao marcada sem diferenca e recusada", func(t *testing.T) {
		c, _ := h.empresa("Integridade EST03 E")
		x := montarVendas(t, c)
		expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "correcao_integridade": true, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}), 422)
		if m := gerarRel(t, c, url).mapas(); len(m) != 0 {
			t.Fatalf("nada deve ter mudado: %v", m)
		}
	})

	t.Run("custo medio so para quem ve custos", func(t *testing.T) {
		c, _ := h.empresa("Integridade EST03 B")
		x := montarVendas(t, c)
		exec(`UPDATE item_lojas SET custo_medio = 0 WHERE item_id = $1`, x.arroz)
		m := gerarRel(t, c, url).mapas()
		if len(m) != 1 || !strings.Contains(m[0]["problema"], "Custo médio") || m[0]["ajuste"] != "" {
			t.Fatalf("custo médio: %v", m)
		}
		g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Sem custos", "permissoes": []string{"relatorios.estoque.ver", "itens.produtos.ver"}})
		expect(t, g, 201)
		expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Estoquista", "email": "estoquista@est03.nitrous.test", "lojas": []string{x.b.loja},
			"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
		u := login(t, h, "estoquista@est03.nitrous.test", "senha-forte-123")
		if m := gerarRel(t, u, url).mapas(); len(m) != 0 {
			t.Fatalf("sem relatorios.custos.ver o custo médio não pode aparecer: %v", m)
		}
	})

	t.Run("lotes", func(t *testing.T) {
		c, _ := h.empresa("Integridade EST03 C")
		x := montarVendas(t, c)
		it := produtoLote(t, c, x.b, "Iogurte EST03", "0", nil)
		expect(t, entradaLote(c, it, "10", "L1", diaEm(30)), 201)
		expect(t, entradaLote(c, it, "4", "L2", diaEm(60)), 201)
		if m := gerarRel(t, c, url).mapas(); len(m) != 0 {
			t.Fatalf("lotes que somam o saldo não são problema: %v", m)
		}
		exec(`UPDATE item_lote_lojas SET atual = atual + 1 WHERE lote_id = (SELECT id FROM item_lotes WHERE item_id = $1 AND codigo = 'L1')`, it)
		m := gerarRel(t, c, url).mapas()
		if len(m) != 1 || !strings.Contains(m[0]["problema"], "lotes") || m[0]["ajuste"] != "" {
			t.Fatalf("soma dos lotes divergente (sem ajuste de saldo sugerido): %v", m)
		}
	})

	t.Run("movimento sem documento de origem", func(t *testing.T) {
		c, _ := h.empresa("Integridade EST03 D")
		x := montarVendas(t, c)
		expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}), 201)
		if m := gerarRel(t, c, url).mapas(); len(m) != 0 {
			t.Fatalf("documento existente: %v", m)
		}
		// um movimento por origem com documento (id que não existe) e um de origem sem documento (migracao), que não conta
		origens := []string{"ajuste", "zerar", "perda", "compra", "estorno_compra", "venda", "estorno_venda", "devolucao", "devolucao_compra", "transferencia", "contagem", "estorno_contagem"}
		for _, o := range append(origens, "migracao") {
			exec(`INSERT INTO estoque_movimentos (id, tenant_id, loja_id, item_id, tipo, quantidade, saldo_apos, origem, origem_id)
				SELECT gen_random_uuid(), i.tenant_id, $2::uuid, i.id, 'entrada', 1, 0, $3, gen_random_uuid() FROM itens i WHERE i.id = $1`, x.arroz, x.b.loja, o)
		}
		m := gerarRel(t, c, url).mapas()
		if len(m) != 1 || !strings.Contains(m[0]["problema"], "12 movimentos sem o documento de origem") {
			t.Fatalf("movimento sem origem: %v", m)
		}
	})
}
