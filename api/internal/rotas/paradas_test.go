package rotas

import (
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/texto"
)

// O MCP e o pedido aprovado não passam pelo minItems/maxItems do HTTP: o service recusa a lista vazia e a que passa do teto.
func TestValidarParadasConfereOsDoisLados(t *testing.T) {
	for n, quer := range map[int]bool{0: false, 1: true, texto.MaxParadasRota: true, texto.MaxParadasRota + 1: false} {
		ps := make([]ParadaInput, n)
		for i := range ps {
			ps[i].ClienteID = uuid.New()
		}
		f := apperr.Fields{}
		validarParadas(f, ps)
		if (f.Err() == nil) != quer {
			t.Errorf("%d paradas: aceita=%v, erro=%v", n, quer, f.Err())
		}
	}
}
