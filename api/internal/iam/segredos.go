package iam

import (
	"github.com/google/uuid"

	"nitrous/api/internal/platform/segredo"
)

// Coluna cifrada deste pacote (recifrar, contagem em chave anterior, teste de cobertura). O segredo do 2FA leva 1 byte de formato
// (idChave) antes do texto do cofre, e usa a subchave «nitrous-2fa».
func init() {
	segredo.Registrar(segredo.Entrada{Tabela: "usuario_2fa", Coluna: "segredo", PK: []string{"user_id"}, Extras: []string{"tenant_id"}, Rotulo: rotuloCofre2FA, Prefixo: 1,
		Contexto: func(l segredo.Linha) string {
			return contextoSegredo(uuid.MustParse(l["tenant_id"]), uuid.MustParse(l["user_id"]))
		}})
}
