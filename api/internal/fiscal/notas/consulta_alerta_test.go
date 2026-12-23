package notas

import (
	"errors"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// Ciência automática: só recusa esperada (conflito ou entrada inválida) fica no log; qualquer outro erro, mesmo apperr de outro tipo, vai ao observ.
func TestRecusaEsperadaDaCienciaAutomatica(t *testing.T) {
	if !recusaEsperada(apperr.Conflict("Esta manifestação já foi enviada.")) || !recusaEsperada(apperr.InvalidMsg("Emissor sem manifestação.")) {
		t.Fatal("conflito e entrada inválida são recusas esperadas")
	}
	if recusaEsperada(apperr.Forbidden("sem acesso")) || recusaEsperada(errors.New("banco caiu")) || recusaEsperada(nil) {
		t.Fatal("permissão negada e erro comum são reais")
	}
}

func TestMotivoFalhaDizOQueAconteceu(t *testing.T) {
	casos := map[string]string{
		"SEFAZ 656: Consumo Indevido":           "consumo indevido (656)",
		"Certificado digital vencido":           "certificado digital",
		"Consulta sem confirmação: i/o timeout": "comunicação com a SEFAZ",
	}
	for msg, quer := range casos {
		if got := motivoFalha(apperr.Conflict(msg)); !strings.Contains(got, quer) {
			t.Errorf("%q: %q não diz %q", msg, got, quer)
		}
	}
}
