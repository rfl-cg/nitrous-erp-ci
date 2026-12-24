package httpapi

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/danielgtaylor/huma/v2"
)

func TestErrClienteDesistiuNaoViraErroInterno(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := Err(ctx, fmt.Errorf("consulta: %w", context.Canceled))
	var m *huma.ErrorModel
	if !errors.As(err, &m) || m.Status != StatusClienteDesistiu {
		t.Fatalf("esperava %d, veio %#v", StatusClienteDesistiu, err)
	}
}

func TestErrCanceladoSemCancelarARequisicaoContinuaInterno(t *testing.T) {
	err := Err(context.Background(), context.Canceled)
	var m *huma.ErrorModel
	if !errors.As(err, &m) || m.Status != 500 {
		t.Fatalf("esperava 500, veio %#v", err)
	}
}
