package app_test

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/platform/perms"
	"nitrous/api/migrations"
)

// A migration 0043 (decisão do Rafael, 11/11/2026) tira o PDV e as Ordens de serviço do banco, das rotas e das permissões.
func TestRemocaoPDVEOS(t *testing.T) {
	h := setup(t)
	ctx := context.Background()

	for _, tabela := range []string{"ordens_servico", "os_equipamentos", "os_tecnicos", "os_itens", "os_parcelas", "os_situacoes", "os_mensagens", "os_envios", "os_config", "caixas", "caixa_movimentos", "balancas"} {
		var existe bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+tabela).Scan(&existe); err != nil || existe {
			t.Fatalf("a tabela %s devia ter saído (%v)", tabela, err)
		}
	}
	colunas := map[string][]string{
		"pedidos":          {"caixa_id", "troco", "em_espera", "origem", "chave_idempotencia"},
		"pedido_parcelas":  {"pagamento"},
		"itens":            {"codigo_balanca", "vende_pdv"},
		"formas_pagamento": {"disponivel_pdv"},
		"devolucoes":       {"caixa_id"},
		"assinaturas":      {"os_id"},
	}
	for tabela, cs := range colunas {
		for _, col := range cs {
			var n int
			if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND column_name=$2`, tabela, col).Scan(&n); err != nil || n != 0 {
				t.Fatalf("a coluna %s.%s devia ter saído (%v)", tabela, col, err)
			}
		}
	}
	var fn int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM pg_proc WHERE proname = 'app_seed_os'`).Scan(&fn); err != nil || fn != 0 {
		t.Fatalf("app_seed_os devia ter saído (%v)", err)
	}

	// As restrições de origem não aceitam mais OS nem caixa.
	for restricao, proibido := range map[string]string{"estoque_movimentos_origem_check": "'os'", "lancamentos_origem_check": "'caixa'", "campos_extras_entidade_check": "'os'"} {
		var def string
		if err := h.db.Sys.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = $1`, restricao).Scan(&def); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(def, proibido) {
			t.Fatalf("%s ainda aceita %s: %s", restricao, proibido, def)
		}
	}

	// Nenhuma permissão de OS nem de PDV no catálogo, e o grupo Vendedor nasce sem elas.
	for _, m := range perms.Catalogo {
		for _, p := range m.Itens {
			if strings.HasPrefix(p.Chave, "os.") || strings.HasPrefix(p.Chave, "vendas.balcao.") {
				t.Fatalf("permissão que devia ter saído: %s", p.Chave)
			}
		}
	}
	c, _ := h.empresa("Loja Sem PDV")
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	for _, g := range grupos {
		for _, p := range g["permissoes"].([]any) {
			if s := p.(string); strings.HasPrefix(s, "os.") || s == "vendas.balcao.vender" {
				t.Fatalf("o grupo %v ainda tem %s", g["nome"], s)
			}
		}
	}

	// As rotas saíram.
	for _, rota := range []string{"/v1/os", "/v1/os-situacoes", "/v1/caixas/atual", "/v1/balcao/espera", "/v1/balancas"} {
		expect(t, c.do("GET", rota, nil), 404)
	}
	expect(t, c.do("POST", "/v1/balcao/vendas", map[string]any{}), 404)
	expect(t, c.do("POST", "/v1/vendas/00000000-0000-0000-0000-000000000001/gerar-os", map[string]any{}), 404)

	// Não há volta: o Down avisa.
	sql, err := migrations.FS.ReadFile("0043_remove_pdv_os.sql")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, strings.Split(string(sql), "-- +goose Down")[1]); err == nil || !strings.Contains(err.Error(), "irreversível") {
		t.Fatalf("o Down devia recusar com a mensagem de migration irreversível: %v", err)
	}
}
