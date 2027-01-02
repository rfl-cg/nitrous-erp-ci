package perms

import "github.com/google/uuid"

// CriarOuEditar devolve a permissão de gravação de uma tela: «<prefixo>.criar» para um registro novo (id nulo) e
// «<prefixo>.editar» para um existente. Ex.: CriarOuEditar("estoque.auxiliares", id).
func CriarOuEditar(prefixo string, id uuid.UUID) string {
	if id == uuid.Nil {
		return prefixo + ".criar"
	}
	return prefixo + ".editar"
}
