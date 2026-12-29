package main

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/platform/config"
)

func TestEmailTesteRecusaSMTPDesligado(t *testing.T) {
	err := emailTeste(context.Background(), config.Config{}, []string{"--para", "teste@nitrous.test"})
	if err == nil || !strings.Contains(err.Error(), "NITROUS_SMTP_ADDR") {
		t.Fatalf("esperava recusa com SMTP desligado, erro = %v", err)
	}
}
