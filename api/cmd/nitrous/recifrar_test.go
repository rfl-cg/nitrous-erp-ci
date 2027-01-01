package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/platform/config"
)

func TestRecifrarRecusaUsoEChaveInvalida(t *testing.T) {
	var w bytes.Buffer
	if err := recifrarEm(context.Background(), &w, config.Config{Env: "test"}, []string{"--nada"}, nil); err == nil || !strings.Contains(err.Error(), "uso:") {
		t.Fatalf("flag desconhecida deve mostrar o uso: %v", err)
	}
	// o id da atual repetido nas anteriores é recusado antes de abrir o banco, sem eco da chave
	k := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	cfg := config.Config{Env: "test", FiscalKey: k, FiscalKeyID: 1, FiscalKeysAnteriores: "1=" + k}
	err := recifrarEm(context.Background(), &w, cfg, []string{"recifrar", "--simular"}, nil)
	if err == nil || strings.Contains(err.Error(), k) || !strings.Contains(err.Error(), "id 1") {
		t.Fatalf("esperava recusa clara sem eco da chave: %v", err)
	}
}
