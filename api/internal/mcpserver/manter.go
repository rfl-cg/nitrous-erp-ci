package mcpserver

import (
	"slices"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

// ROB-147: os services das salvar_situacao_* regravam o registro inteiro. Na edição pelo MCP, o campo que o pedido não traz
// continua como está: a ferramenta parte do registro gravado e troca só o que veio. A versão lida vai junto quando o agente
// não manda a dele, para a mistura não gravar por cima de quem mudou o registro no meio.

// referenciaNenhuma é o valor que tira uma referência opcional: o omitido (ou null) mantém.
const referenciaNenhuma = "nenhuma"

// gravada lê, na lista do mesmo assunto, o registro que a edição altera; sem id (registro novo) devolve nil.
func gravada[T any](id uuid.UUID, listar func() ([]T, error), mesma func(T) bool) (*T, error) {
	if id == uuid.Nil {
		return nil, nil
	}
	lista, err := listar()
	if err != nil {
		return nil, err
	}
	if i := slices.IndexFunc(lista, mesma); i >= 0 {
		return &lista[i], nil
	}
	return nil, apperr.NotFound("Situação")
}

// veio troca o valor gravado pelo do pedido, quando o campo veio.
func veio[T any](gravado, enviado *T) {
	if enviado != nil {
		*gravado = *enviado
	}
}

// veioReferencia é o veio de um id opcional: omitido mantém, «nenhuma» tira.
func veioReferencia(gravado **uuid.UUID, enviado *string, campo string) error {
	switch {
	case enviado == nil:
	case *enviado == referenciaNenhuma:
		*gravado = nil
	default:
		id, err := uid(*enviado, campo)
		if err != nil {
			return err
		}
		*gravado = &id
	}
	return nil
}
