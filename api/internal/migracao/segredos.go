package migracao

import (
	"github.com/google/uuid"

	"nitrous/api/internal/platform/segredo"
)

// Colunas cifradas deste pacote (recifrar, contagem em chave anterior, teste de cobertura). Subchave «nitrous-gestaoclick»; o contexto
// é o de contextoSegredo.
func init() {
	for coluna, qual := range map[string]string{"access_token": "access", "secret_token": "secret"} {
		segredo.Registrar(segredo.Entrada{Tabela: "migracao_gc_conexoes", Coluna: coluna, PK: []string{"tenant_id"}, Rotulo: rotuloCofreGestaoClick,
			Contexto: func(l segredo.Linha) string { return contextoSegredo(uuid.MustParse(l["tenant_id"]), qual) }})
	}
}
