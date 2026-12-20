package financeiro

import (
	"context"
	"testing"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/adquirentes/stone"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// DUP-95: o arquivo de cartões acima do teto é recusado no service, antes da consulta do limite por hora. O Service vem sem
// banco: se a conferência ficasse depois da consulta, o teste quebraria no s.db.
func TestImportarArquivoCartaoGrandeDemaisAntesDoBanco(t *testing.T) {
	ctx := authctx.With(context.Background(), authctx.Principal{Perms: []string{"*"}})
	adquirentes.Registrar(stone.Adaptador{}) // o app registra as adquirentes ao subir; aqui não há app
	var s Service
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("foi ao banco antes de conferir o tamanho: %v", r)
		}
	}()
	_, err := s.ImportarArquivoCartao(ctx, stone.Adaptador{}.ID(), "a.txt", make([]byte, adquirentes.MaxBytes+1), nil)
	e, ok := apperr.As(err)
	if !ok || e.Kind != apperr.KindInvalid || e.Msg != "Arquivo grande demais." {
		t.Fatalf("esperava «Arquivo grande demais.», veio %v", err)
	}
}
