package concorrentes

import (
	"github.com/google/uuid"
	"nitrous/api/internal/platform/db/dbtest"
	"strings"
	"testing"
)

func TestLinhasInvalidasPermitemConsultaMasImpedemGravacao(t *testing.T) {
	tx := &dbtest.TxLinha{Resposta: dbtest.ComJSON(`[{},42]`)}
	if e, err := lerEnvio(t.Context(), tx, uuid.Nil, false); err != nil || len(e.Linhas) != 0 {
		t.Fatalf("consulta: %v, %v", e.Linhas, err)
	}
	if _, err := lerEnvio(t.Context(), tx, uuid.Nil, true); err == nil || !strings.Contains(err.Error(), "monitor_envios.linhas") {
		t.Fatalf("gravação: %v", err)
	}
}
