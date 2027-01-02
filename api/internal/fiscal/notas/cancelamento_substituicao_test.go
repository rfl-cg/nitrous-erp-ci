package notas

import (
	"strings"
	"testing"
	"time"
)

func TestPrazoCancelamentoPorSubstituicao(t *testing.T) {
	s := &Service{}
	s.ConfigurarEmissao(ConfigEmissao{PrazoCancelamento: 48 * time.Hour})
	autorizada := time.Date(2026, 11, 8, 14, 0, 0, 0, time.UTC)
	n := NotaFiscal{Modelo: NFCe, FormaEmissao: 1, Status: "autorizada", AutorizadaEm: &autorizada, Chave: "29" + strings.Repeat("0", 42)}
	if prazo := s.prazoSubstituicao(n); prazo == nil || prazo.Sub(autorizada) != 168*time.Hour {
		t.Fatalf("prazo na Bahia: %v", prazo)
	}
	n.Chave = "35" + n.Chave[2:]
	if prazo := s.prazoSubstituicao(n); prazo == nil || prazo.Sub(autorizada) != 168*time.Hour {
		t.Fatalf("prazo fixo fora da Bahia: %v", prazo)
	}
	n.FormaEmissao = 9
	if prazo := s.prazoSubstituicao(n); prazo != nil {
		t.Fatalf("uma NFC-e offline não é elegível para ser cancelada pelo evento 110112: %v", prazo)
	}
}
