package observ

import (
	"github.com/getsentry/sentry-go"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"
)

// Mascarar troca e-mails e documentos (CPF/CNPJ) de um texto livre, com a mesma limpeza do Sentry (lista única, sem lista nova): é o que
// o log (SEG-11) e quem exibe mensagem de erro de fora (banco, provedor) com dado de cliente usam.
func Mascarar(s string) string { return mascarar(s) }

// mascarar usa a lista única de RedigirPII: CPF e CNPJ viram «[documento]», e-mail vira «[e-mail]» e os demais tipos, «[tipo]».
func mascarar(s string) string {
	return RedigirPII(s, func(tipo string) string {
		switch tipo {
		case "email":
			return "[e-mail]"
		case "cpf", "cnpj":
			return "[documento]"
		}
		return "[" + tipo + "]"
	})
}

func limpar(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
	// Descarta a requisição inteira, inclusive caminhos com identificadores, IP e cabeçalhos arbitrários.
	event.Request = nil
	// Só o id (UUID) de quem usava, o mesmo da etiqueta: é como o Sentry conta quantas pessoas o problema atingiu.
	event.User = sentry.User{}
	if id, err := uuid.Parse(event.Tags["usuario_id"]); err == nil {
		event.User.ID = id.String()
	}
	event.Breadcrumbs = nil
	// O SDK usa Contexts para dados adicionais. Preserva só os IDs válidos do rastro.
	rastro := event.Contexts["trace"]
	event.Contexts = nil
	traceID, _ := rastro["trace_id"].(string)
	spanID, _ := rastro["span_id"].(string)
	if _, err := trace.TraceIDFromHex(traceID); err == nil {
		if _, err := trace.SpanIDFromHex(spanID); err == nil {
			event.Contexts = map[string]sentry.Context{"trace": {"trace_id": traceID, "span_id": spanID}}
		}
	}
	event.ServerName = ""
	event.Message = mascarar(event.Message)
	for i := range event.Exception {
		ex := &event.Exception[i]
		ex.Value = mascarar(ex.Value)
		if ex.Stacktrace != nil {
			for j := range ex.Stacktrace.Frames {
				f := &ex.Stacktrace.Frames[j]
				f.Vars = nil
				f.AbsPath = ""
				f.PreContext, f.ContextLine, f.PostContext = nil, "", nil
			}
		}
	}
	return event
}
