package app_test

import (
	"context"
	"strings"
	"testing"
	"time"
)

// OE-08: o diagnóstico só lista o que está errado, aponta cada tipo de diferença e é só leitura.
func TestRelatorioIntegridadeEstoque(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Integridade OE08")
	x := montarVendas(t, c) // arroz tem saldo 8 (movimento de cadastro)
	url := "/v1/relatorios/integridade-estoque"

	if m := gerarRel(t, c, url).mapas(); len(m) != 0 {
		t.Fatalf("estoque íntegro não lista nada: %v", m)
	}
	// movimentos pelo caminho normal (ajuste) continuam íntegros
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "3"}}}), 201)
	if m := gerarRel(t, c, url).mapas(); len(m) != 0 {
		t.Fatalf("depois de um ajuste: %v", m)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// saldo alterado fora do movimento (5 → 99): difere do último movimento e da soma
	if _, err := h.db.Sys.Exec(ctx, `UPDATE item_lojas SET atual = 99 WHERE item_id = $1`, x.arroz); err != nil {
		t.Fatal(err)
	}
	rel := gerarRel(t, c, url)
	m := rel.mapas()
	if len(m) != 1 || m[0]["produto"] != "Arroz 5 kg" {
		t.Fatalf("diferença de saldo: %v", m)
	}
	p := m[0]["problema"]
	if !strings.Contains(p, "último movimento") || !strings.Contains(p, "soma dos movimentos") || m[0]["diferenca"] != "94.000" && m[0]["diferenca"] != "94" {
		t.Fatalf("problema/diferença: %v", m[0])
	}

	// cadeia quebrada: o saldo gravado em um movimento não parte do anterior
	if _, err := h.db.Sys.Exec(ctx, `UPDATE item_lojas SET atual = 5 WHERE item_id = $1`, x.arroz); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE estoque_movimentos SET saldo_apos = 50 WHERE id = (SELECT id FROM estoque_movimentos WHERE item_id = $1 ORDER BY created_at LIMIT 1)`, x.arroz); err != nil {
		t.Fatal(err)
	}
	m = gerarRel(t, c, url).mapas()
	if len(m) != 1 || !strings.Contains(m[0]["problema"], "Cadeia de saldos quebrada") {
		t.Fatalf("cadeia quebrada: %v", m)
	}

	// saldo negativo só é problema quando a empresa proíbe
	if _, err := h.db.Sys.Exec(ctx, `UPDATE estoque_movimentos SET saldo_apos = 8 WHERE item_id = $1 AND saldo_apos = 50`, x.arroz); err != nil {
		t.Fatal(err)
	}
	if m = gerarRel(t, c, url).mapas(); len(m) != 0 {
		t.Fatalf("conserto da cadeia: %v", m)
	}
	cfg := c.do("GET", "/v1/estoque/configuracoes", nil).M()
	cfg["estoque_negativo"] = false
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "5"}}}), 201)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE item_lojas SET atual = -2 WHERE item_id = $1`, x.arroz); err != nil {
		t.Fatal(err)
	}
	m = gerarRel(t, c, url).mapas()
	if len(m) != 1 || !strings.Contains(m[0]["problema"], "negativo") {
		t.Fatalf("saldo negativo proibido: %v", m)
	}

	// só leitura e isolada: outra empresa não vê nada, e o saldo segue como estava
	o, _ := h.empresa("Integridade OE08 B")
	if m := gerarRel(t, o, url).mapas(); len(m) != 0 {
		t.Fatalf("isolamento: %v", m)
	}
	var atual string
	if err := h.db.Sys.QueryRow(ctx, `SELECT app_casas(atual,3)::text FROM item_lojas WHERE item_id = $1`, x.arroz).Scan(&atual); err != nil || atual != "-2.000" {
		t.Fatalf("o diagnóstico alterou o saldo: %v %v", atual, err)
	}
}
