package financeiro

import (
	"github.com/google/uuid"

	"nitrous/api/internal/platform/segredo"
)

// Colunas cifradas deste pacote (recifrar, contagem em chave anterior, teste de cobertura). Subchave rotuloCofreBancoAPI; o contexto é
// o de aad (empresa, conta bancária e o nome do campo).
func init() {
	for coluna, campo := range map[string]string{"client_id_cifrado": "client_id", "client_secret_cifrado": "client_secret", "certificado_cifrado": "certificado", "chave_cifrada": "chave", "app_key_cifrada": "app_key"} {
		segredo.Registrar(segredo.Entrada{Tabela: "banco_api_conexoes", Coluna: coluna, PK: []string{"id"}, Extras: []string{"tenant_id", "conta_bancaria_id"}, Rotulo: rotuloCofreBancoAPI,
			Contexto: func(l segredo.Linha) string {
				return aad(uuid.MustParse(l["tenant_id"]), uuid.MustParse(l["conta_bancaria_id"]), campo)
			}})
	}
}
