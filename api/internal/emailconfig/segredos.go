package emailconfig

import "nitrous/api/internal/platform/segredo"

// Coluna cifrada deste pacote (recifrar, contagem em chave anterior, teste de cobertura).
func init() {
	segredo.Registrar(segredo.Entrada{Tabela: "email_config", Coluna: "senha_cifrada", PK: []string{"tenant_id"},
		Contexto: func(l segredo.Linha) string { return contextoSegre + l["tenant_id"] }})
}
