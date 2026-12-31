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

type falhaSenha struct{}

func (falhaSenha) Error() string { return "segredo-senha" }

// ROB-69: o conflito que guarda a causa responde o mesmo 409 de antes e registra a causa uma vez; o conflito comum não registra nada.
func TestErrConflitoComCausaAvisaSentry(t *testing.T) {
	o, eventos := observtest.Abrir(t)
	const msg = "não foi possível ler a configuração de e-mail da empresa"

	antes := Err(context.Background(), apperr.Conflict(msg))
	agora := Err(o.Contexto(context.Background()), apperr.ConflictCausa(msg, falhaSenha{}))
	var m *huma.ErrorModel
	if !errors.As(agora, &m) || m.Status != 409 || m.Detail != msg {
		t.Fatalf("esperava 409 com %q, veio %#v", msg, agora)
	}
	if !reflect.DeepEqual(antes, agora) {
		t.Fatalf("a resposta mudou: antes %#v, agora %#v", antes, agora)
	}

	ev := eventos.Eventos()
	if len(ev) != 1 {
		t.Fatalf("esperava um aviso no Sentry, recebi %d", len(ev))
	}
	e := ev[0]
	if e.Level != sentry.LevelWarning || e.Transaction != "http.conflito_com_causa" || !reflect.DeepEqual(e.Fingerprint[:3], []string{"{{ default }}", "http.conflito_com_causa", msg}) {
		t.Fatalf("aviso sem nível, operação ou agrupamento: %+v", e)
	}
	if len(e.Exception) == 0 || e.Exception[0].Type != "httpapi.falhaSenha" || strings.Contains(e.Exception[0].Value, "segredo") {
		t.Fatalf("aviso sem o tipo da causa ou com o texto dela: %+v", e.Exception)
	}

	// com código da regra: mesma resposta de ConflictCode, agrupado pelo código
	antesCodigo := Err(context.Background(), apperr.ConflictCode("limite-credito", msg))
	comCausa := Err(o.Contexto(context.Background()), &apperr.Error{Kind: apperr.KindConflict, Code: "limite-credito", Msg: msg, Causa: falhaSenha{}})
	if !reflect.DeepEqual(antesCodigo, comCausa) {
		t.Fatalf("a resposta com código mudou: antes %#v, agora %#v", antesCodigo, comCausa)
	}
	if ev := eventos.Eventos(); len(ev) != 2 || ev[1].Fingerprint[2] != "limite-credito" {
		t.Fatalf("esperava o segundo aviso agrupado pelo código: %+v", ev)
	}

	// conflito comum (sem causa) continua sem aviso
	_ = Err(o.Contexto(context.Background()), apperr.Conflict(msg))
	_ = Err(o.Contexto(context.Background()), apperr.ConflictCode("limite-credito", msg))
	if n := len(eventos.Eventos()); n != 2 {
		t.Fatalf("409 sem causa avisou o Sentry: %d eventos", n)
	}
}
