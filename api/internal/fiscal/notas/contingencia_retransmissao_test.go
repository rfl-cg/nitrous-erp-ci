package notas

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func capturaSlog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(antes) })
	return &buf
}

// ROB-58: a retransmissão que falha não pode sumir; vai para o log (a emissão que a disparou segue sem erro).
func TestRetransmitirRegistraAFalha(t *testing.T) {
	logs := capturaSlog(t)
	id := uuid.New()
	var chamadas int
	falso := func(_ context.Context, modelo int, got uuid.UUID) (NotaFiscal, error) {
		chamadas++
		if modelo != NFCe || got != id {
			t.Fatalf("emitiu modelo %d, nota %s; esperava NFC-e %s", modelo, got, id)
		}
		return NotaFiscal{}, errors.New("sefaz fora do ar")
	}
	retransmitir(context.Background(), id, falso)
	if chamadas != 1 {
		t.Fatalf("o reenvio é uma tentativa só, houve %d", chamadas)
	}
	saida := logs.String()
	for _, quer := range []string{"level=WARN", "contingência: retransmissão falhou", "nota=" + id.String(), "sefaz fora do ar"} {
		if !strings.Contains(saida, quer) {
			t.Errorf("o aviso não traz %q: %s", quer, saida)
		}
	}
}

func TestRetransmitirSemFalhaNaoAvisa(t *testing.T) {
	logs := capturaSlog(t)
	retransmitir(context.Background(), uuid.New(), func(context.Context, int, uuid.UUID) (NotaFiscal, error) {
		return NotaFiscal{}, nil
	})
	if logs.Len() != 0 {
		t.Fatalf("retransmissão que deu certo não registra nada: %s", logs.String())
	}
}
