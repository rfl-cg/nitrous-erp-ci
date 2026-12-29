package notas

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/observ/observtest"
)

// ROB-76: se a divergência de chave não foi gravada (sem `cstat = 539` e sem auditoria), «Conciliar» não tem o que conciliar. A mensagem não
// pode prometer a nota aguardando, o erro continua Conflict (não o «mudou de situação») e a falha vai ao Sentry uma vez. Sem principal no
// contexto o db.Tx devolve Unauthorized sem tocar o banco: é a falha de gravação do teste (não precisa de banco).
func TestChaveDivergenteSemGravacaoNaoPrometeConciliar(t *testing.T) {
	o, fake := observtest.Abrir(t)
	bg := context.WithoutCancel(o.Contexto(context.Background()))
	chaveDoc, chaveSefaz := strings.Repeat("1", 44), strings.Repeat("2", 44)
	err := (&Service{}).chaveDivergente(bg, uuid.New(), time.Time{}, chaveDoc, chaveSefaz, fiscal.Retorno{CStat: 100})
	e, ok := apperr.As(err)
	if !ok || e.Kind != apperr.KindConflict {
		t.Fatalf("esperava Conflict, veio %v", err)
	}
	for _, proibido := range []string{"mantida aguardando", "Conciliar", "mudou de situação"} {
		if strings.Contains(e.Msg, proibido) {
			t.Errorf("a mensagem não pode dizer %q: %s", proibido, e.Msg)
		}
	}
	for _, quer := range []string{"autorizou a chave " + chaveSefaz, "(" + chaveDoc + ")", "não foi possível registrar a divergência", "Consulte a nota novamente"} {
		if !strings.Contains(e.Msg, quer) {
			t.Errorf("a mensagem deveria trazer %q: %s", quer, e.Msg)
		}
	}
	ev := fake.Eventos()
	if len(ev) != 1 || ev[0].Transaction != "fiscal.nota.chave_divergente" {
		t.Fatalf("esperava 1 evento de fiscal.nota.chave_divergente, veio %d: %+v", len(ev), ev)
	}
}

// Denegada troca o verbo da mensagem («denegou»), e só isso.
func TestChaveDivergenteSemGravacaoUsaOVerboDaDenegacao(t *testing.T) {
	o, _ := observtest.Abrir(t)
	bg := context.WithoutCancel(o.Contexto(context.Background()))
	err := (&Service{}).chaveDivergente(bg, uuid.New(), time.Time{}, strings.Repeat("1", 44), strings.Repeat("2", 44), fiscal.Retorno{CStat: 110})
	if e, ok := apperr.As(err); !ok || !strings.Contains(e.Msg, "A SEFAZ denegou a chave") {
		t.Fatalf("a mensagem deveria dizer «denegou»: %v", err)
	}
}
