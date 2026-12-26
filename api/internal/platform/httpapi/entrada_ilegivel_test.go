package httpapi

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/getsentry/sentry-go"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/observ/observtest"
)

type falhaDisco struct{}

func (falhaDisco) Error() string { return "segredo-disco" }

// ROB-40: a entrada que o servidor não conseguiu ler responde o mesmo 422 de antes e avisa o Sentry com a causa.
func TestErrEntradaIlegivelAvisaSentry(t *testing.T) {
	o, eventos := observtest.Abrir(t)
	const msg = "Não foi possível ler o arquivo."

	antes := Err(context.Background(), apperr.InvalidMsg(msg))
	agora := Err(o.Contexto(context.Background()), apperr.InvalidCausa(msg, falhaDisco{}))
	var m *huma.ErrorModel
	if !errors.As(agora, &m) || m.Status != 422 || m.Detail != msg {
		t.Fatalf("esperava 422 com %q, veio %#v", msg, agora)
	}
	if !reflect.DeepEqual(antes, agora) {
		t.Fatalf("a resposta mudou: antes %#v, agora %#v", antes, agora)
	}

	ev := eventos.Eventos()
	if len(ev) != 1 {
		t.Fatalf("esperava um aviso no Sentry, recebi %d", len(ev))
	}
	e := ev[0]
	if e.Level != sentry.LevelWarning || e.Transaction != "http.entrada_ilegivel" || !reflect.DeepEqual(e.Fingerprint[:3], []string{"{{ default }}", "http.entrada_ilegivel", "entrada-ilegivel"}) {
		t.Fatalf("aviso sem nível, operação ou agrupamento: %+v", e)
	}
	if len(e.Exception) == 0 || e.Exception[0].Type != "httpapi.falhaDisco" || strings.Contains(e.Exception[0].Value, "segredo") {
		t.Fatalf("aviso sem o tipo da causa ou com o texto dela: %+v", e.Exception)
	}

	// 422 comum (sem causa) continua sem aviso
	_ = Err(o.Contexto(context.Background()), apperr.InvalidMsg(msg))
	_ = Err(o.Contexto(context.Background()), apperr.Invalid(map[string]string{"nome": "obrigatório"}))
	if n := len(eventos.Eventos()); n != 1 {
		t.Fatalf("422 sem causa avisou o Sentry: %d eventos", n)
	}
}
