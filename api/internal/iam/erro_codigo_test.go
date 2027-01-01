package iam

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"nitrous/api/internal/platform/apperr"
)

// TEST-121: o erro interno do envio do código vira o que a pessoa vê (tipo, frase e quando tentar de novo).

func TestErroCodigo(t *testing.T) {
	casos := []struct {
		nome  string
		in    error
		kind  apperr.Kind
		msg   string
		retry time.Duration
	}{
		{"espera de um minuto", errCodigoEspera, apperr.KindTooManyRequests, "Aguarde um minuto para pedir outro código.", codigoReenvioEspera},
		{"limite de envios", errCodigoLimite, apperr.KindTooManyRequests, "O limite de WhatsApp foi atingido. Tente novamente mais tarde ou use outro método.", time.Hour},
		{"falha no envio", errCodigoFalha, apperr.KindConflict, "Não foi possível enviar o WhatsApp agora. Tente novamente em instantes ou use outro método.", 0},
		{"desligado", errCodigoDesligado, apperr.KindConflict, "O envio de WhatsApp não está disponível neste ambiente.", 0},
		{"embrulhado", fmt.Errorf("enviar: %w", errCodigoEspera), apperr.KindTooManyRequests, "Aguarde um minuto para pedir outro código.", codigoReenvioEspera},
	}
	for _, c := range casos {
		ae, ok := apperr.As(erroCodigo(c.in))
		if !ok {
			t.Errorf("%s: o erro não é um apperr.Error", c.nome)
			continue
		}
		if ae.Kind != c.kind || ae.Msg != c.msg || ae.Retry != c.retry {
			t.Errorf("%s: kind=%v msg=%q retry=%v, quer kind=%v msg=%q retry=%v", c.nome, ae.Kind, ae.Msg, ae.Retry, c.kind, c.msg, c.retry)
		}
	}
	if codigoReenvioEspera != 60*time.Second {
		t.Errorf("codigoReenvioEspera = %v: a frase diz «um minuto»", codigoReenvioEspera)
	}
}

func TestErroCodigoRepassa(t *testing.T) {
	if got := erroCodigo(nil); got != nil {
		t.Errorf("erroCodigo(nil) = %v, quer nil", got)
	}
	// o erro de banco (ou outro sem tipo) passa como veio, sem virar frase para a pessoa
	banco := errors.New("conexão com o banco perdida")
	if got := erroCodigo(banco); got != banco {
		t.Errorf("erroCodigo(banco) = %v, quer o mesmo erro", got)
	}
	// um erro de aplicação que já tem frase também passa intacto
	ja := apperr.Conflict("Já tem frase.")
	if got := erroCodigo(ja); got != ja {
		t.Errorf("erroCodigo(apperr) = %v, quer o mesmo erro", got)
	}
}
