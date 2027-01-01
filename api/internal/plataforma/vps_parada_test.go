package plataforma

import (
	"context"
	"testing"
	"time"
)

// A coleta do console para com o contexto e fecha o canal, sem rodar nenhuma rodada (DUP-61: agora é jobs.Periodica).
func TestIniciarColetaParaComOContexto(t *testing.T) {
	ctx, cancela := context.WithCancel(context.Background())
	pronto := (&Service{}).Iniciar(ctx)
	cancela()
	select {
	case <-pronto:
	case <-time.After(5 * time.Second):
		t.Fatal("a coleta não parou com o contexto")
	}
}
