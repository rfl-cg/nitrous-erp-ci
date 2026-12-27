package webhooks

import (
	"github.com/google/uuid"

	"nitrous/api/internal/platform/segredo"
)

// Colunas cifradas deste pacote (recifrar, contagem em chave anterior, teste de cobertura). O contexto é o de contextoSegredo.
func init() {
	ctx := func(l segredo.Linha) string {
		return contextoSegredo(uuid.MustParse(l["tenant_id"]), uuid.MustParse(l["id"]))
	}
	for _, c := range []string{"segredo_cifrado", "segredo_anterior_cifrado"} {
		segredo.Registrar(segredo.Entrada{Tabela: "webhooks", Coluna: c, PK: []string{"id"}, Extras: []string{"tenant_id"}, Contexto: ctx})
	}
}
