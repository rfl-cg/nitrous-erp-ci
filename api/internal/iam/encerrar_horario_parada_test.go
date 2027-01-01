package iam

import (
	"context"
	"testing"
	"time"
)

// A rotina de encerramento por horário para com o contexto e fecha o canal, sem rodar nenhuma rodada (DUP-61: agora é jobs.Periodica).
func TestIniciarEncerramentoParaComOContexto(t *testing.T) {
	ctx, cancela := context.WithCancel(context.Background())
	pronto := (&Service{}).IniciarEncerramento(ctx)
	cancela()
	select {
	case <-pronto:
	case <-time.After(5 * time.Second):
		t.Fatal("a rotina não parou com o contexto")
	}
}
