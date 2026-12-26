package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// Cada empresa tem a linha de tenant_config desde o cadastro (I-13): a primeira pessoa não precisa criá-la
// dentro de uma transação longa, que travaria os cadastros concorrentes.
func TestCadastroCriaConfigDaEmpresa(t *testing.T) {
	h := setup(t)
	nome := fmt.Sprintf("Config Nasce %d", time.Now().UnixNano())
	h.empresa(nome)
	var n, registros int
	var bloquear bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*), coalesce(max(tc.registros_por_pagina), 0), coalesce(bool_and(tc.bloquear_documento_repetido), false)
		FROM tenant_config tc JOIN tenants t ON t.id = tc.tenant_id WHERE t.nome = $1`, nome).Scan(&n, &registros, &bloquear); err != nil {
		t.Fatal(err)
	}
	if n != 1 || registros != 20 || !bloquear {
		t.Fatalf("linha de configuração da empresa nova: linhas=%d registros=%d bloquear=%v", n, registros, bloquear)
	}
}

// Empresa sem a linha (criada antes do cadastro gravá-la) ganha a linha pelo backfill da migration 0066.
func TestCadastroBackfillConfigEmpresasExistentes(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	nome := fmt.Sprintf("Config Antiga %d", time.Now().UnixNano())
	h.empresa(nome)
	if _, err := h.db.Sys.Exec(ctx, `DELETE FROM tenant_config WHERE tenant_id = (SELECT id FROM tenants WHERE nome = $1)`, nome); err != nil {
		t.Fatal(err)
	}
	// Mesmo comando da migration 0066.
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO tenant_config(tenant_id) SELECT t.id FROM tenants t WHERE NOT EXISTS (SELECT 1 FROM tenant_config c WHERE c.tenant_id = t.id)`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM tenant_config tc JOIN tenants t ON t.id = tc.tenant_id WHERE t.nome = $1`, nome).Scan(&n); err != nil || n != 1 {
		t.Fatalf("backfill não recriou a linha: %d %v", n, err)
	}
	// Idempotente: rodar de novo não duplica nem falha.
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO tenant_config(tenant_id) SELECT t.id FROM tenants t WHERE NOT EXISTS (SELECT 1 FROM tenant_config c WHERE c.tenant_id = t.id)`); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM tenant_config tc JOIN tenants t ON t.id = tc.tenant_id WHERE t.nome = $1`, nome).Scan(&n); err != nil || n != 1 {
		t.Fatalf("backfill duplicou a linha: %d %v", n, err)
	}
}
