package contabilidade

import "nitrous/api/internal/platform/segredo"

// Coluna cifrada deste pacote (recifrar, contagem em chave anterior, teste de cobertura). Mesmo contexto de contextoSegredo.
func init() {
	segredo.Registrar(segredo.Entrada{Tabela: "contador_contas", Coluna: "totp_cifrado", PK: []string{"id"},
		Contexto: func(l segredo.Linha) string { return "contador-2fa:" + l["id"] }})
}
