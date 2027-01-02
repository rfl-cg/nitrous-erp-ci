package aprovacao

import (
	"context"
	"testing"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
)

// LOJAS-76: quem nunca decide (sem alcada.aprovar, ou chave de API) recebe a lista vazia sem ler a fila. A transação é nil:
// qualquer leitura derruba o teste.
func TestDecidoSemPermissaoNaoLeAFila(t *testing.T) {
	for nome, p := range map[string]authctx.Principal{
		"sem alcada.aprovar": {Nome: "Ana", Tipo: "usuario"},
		"chave de API":       {Nome: "Chave", Tipo: "chave", Perms: []string{"alcada.aprovar"}},
	} {
		out := AprovacaoPagina{Items: []Aprovacao{}}
		err := decididasPorMim(authctx.With(context.Background(), p), nil, "true", nil, db.Janela{Page: 1, Per: 10}, &out)
		if err != nil || out.Total != 0 || len(out.Items) != 0 {
			t.Fatalf("%s: %v %+v", nome, err, out)
		}
	}
}
