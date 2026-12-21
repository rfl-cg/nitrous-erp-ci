package mensageria

import (
	"github.com/google/uuid"

	"nitrous/api/internal/platform/segredo"
)

// Coluna cifrada deste pacote (recifrar, contagem em chave anterior, teste de cobertura). O contexto é o de contextoCred.
func init() {
	segredo.Registrar(segredo.Entrada{Tabela: "msg_canais", Coluna: "credenciais_cifradas", PK: []string{"id"}, Extras: []string{"tenant_id"},
		Contexto: func(l segredo.Linha) string {
			return contextoCred(uuid.MustParse(l["tenant_id"]), uuid.MustParse(l["id"]))
		}})
}
