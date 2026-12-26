package mercadopago

import (
	"strings"
	"testing"
	"time"
)

// DUP-257: o x-signature do Mercado Pago não pode mudar um byte, e a conferência segue aceitando o v1 em qualquer caixa e recusando o alterado.
func TestAssinaturaDourada(t *testing.T) {
	const segredo = "chave-fixa-dourada"
	agora := time.UnixMilli(1700000000000)
	const quer = "ts=1700000000000,v1=2ccc3889581722f60c04ebaf5b4d7edbcbd338ef89e93fa75ac2db9ca37ae2dd"
	got := Assinar(segredo, "req-1", "ABC", agora)
	if got != quer {
		t.Fatalf("Assinar = %s, queria %s", got, quer)
	}
	if err := VerificarAssinatura(segredo, got, "req-1", "ABC", agora, time.Minute); err != nil {
		t.Errorf("assinatura válida recusada: %v", err)
	}
	maiusculo := "ts=1700000000000,v1=" + strings.ToUpper(strings.TrimPrefix(got, "ts=1700000000000,v1="))
	if err := VerificarAssinatura(segredo, maiusculo, "req-1", "ABC", agora, time.Minute); err != nil {
		t.Errorf("v1 em maiúsculas recusado: %v", err)
	}
	trocado := got[:len(got)-1] + "0"
	if got[len(got)-1] == '0' {
		trocado = got[:len(got)-1] + "1"
	}
	if err := VerificarAssinatura(segredo, trocado, "req-1", "ABC", agora, time.Minute); err == nil {
		t.Error("assinatura alterada aceita")
	}
	if err := VerificarAssinatura("outro-segredo", got, "req-1", "ABC", agora, time.Minute); err == nil {
		t.Error("segredo errado aceito")
	}
}
