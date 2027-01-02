package plataforma

import (
	"context"
	"errors"
	"testing"
)

// CON-70F: a coleta que falha não pode terminar como concluída, e a falha de uma parte não impede a outra.
func TestRodadaDaColetaDevolveAsFalhas(t *testing.T) {
	falha := errors.New("banco indisponível")
	avisou := 0
	avisar := func(context.Context) error { avisou++; return nil }
	quebra := func(context.Context) error { return falha }

	if err := rodadaDaColeta(context.Background(), quebra, avisar); !errors.Is(err, falha) || avisou != 1 {
		t.Fatalf("coleta com erro: %v (avisos %d)", err, avisou)
	}
	if err := rodadaDaColeta(context.Background(), avisar, quebra); !errors.Is(err, falha) {
		t.Fatalf("resumo com erro: %v", err)
	}
	if err := rodadaDaColeta(context.Background(), func(context.Context) error { panic("estourou") }, avisar); err == nil || avisou != 3 {
		t.Fatalf("pânico na coleta: %v (avisos %d)", err, avisou)
	}
	if err := rodadaDaColeta(context.Background(), avisar, avisar); err != nil {
		t.Fatalf("rodada sem falha: %v", err)
	}
}
