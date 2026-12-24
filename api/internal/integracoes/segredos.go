package integracoes

import "nitrous/api/internal/platform/segredo"

// Coluna cifrada deste pacote (recifrar, contagem em chave anterior, teste de cobertura). Subchave «nitrous-integracoes»; o contexto é
// o de contexto (empresa, conexão e o nome do campo).
func init() {
	segredo.Registrar(segredo.Entrada{Tabela: "integracoes_credenciais", Coluna: "cifrado", PK: []string{"id"}, Extras: []string{"tenant_id", "conexao_id", "campo"}, Rotulo: rotuloCofre,
		Contexto: func(l segredo.Linha) string { return contexto(l["tenant_id"], l["conexao_id"], l["campo"]) }})
}
