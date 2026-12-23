package canais

import (
	"github.com/google/uuid"

	"nitrous/api/internal/platform/segredo"
)

// Colunas cifradas deste pacote (recifrar, contagem em chave anterior, teste de cobertura). Subchave «nitrous-canais»; o contexto é
// o de contexto.
func init() {
	for coluna, qual := range map[string]string{"access_cifrado": "acesso", "refresh_cifrado": "renovacao"} {
		segredo.Registrar(segredo.Entrada{Tabela: "mkt_credenciais", Coluna: coluna, PK: []string{"id"}, Extras: []string{"tenant_id", "conta_id"}, Rotulo: rotuloCofre,
			Contexto: func(l segredo.Linha) string {
				return contexto(uuid.MustParse(l["tenant_id"]), uuid.MustParse(l["conta_id"]), qual)
			}})
	}
}
