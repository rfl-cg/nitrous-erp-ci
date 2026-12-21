package mcpserver

import (
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/edicao"
)

// OrdenarIn é a ordenação de uma LISTA (consulta): a coluna e o sentido, no mesmo formato das listas HTTP (sort/order). As colunas
// aceitas de cada ferramenta ficam na descrição dela. Não confundir com OrdemColecaoIn, que GRAVA uma nova ordem (reordenar).
type OrdenarIn struct {
	Ordenar string `json:"ordenar,omitempty" jsonschema:"coluna de ordenação (as aceitas estão na descrição da ferramenta; vazio = a padrão)"`
	Ordem   string `json:"ordem,omitempty" jsonschema:"asc ou desc"`
}

// Validar recusa, com o erro de campo (RFC 9457), a coluna que a ferramenta não aceita e um sentido que não seja asc ou desc. Vazio
// vale (a ordem de antes). Serve a quem ordena num motor que não valida sozinho; os relatórios já recusam a coluna no service.
func (o OrdenarIn) Validar(aceitas ...string) error {
	campos := map[string]string{}
	if o.Ordenar != "" && !slices.Contains(aceitas, o.Ordenar) {
		campos["ordenar"] = "Coluna inválida. Use uma de: " + strings.Join(aceitas, ", ") + "."
	}
	if o.Ordem != "" && o.Ordem != "asc" && o.Ordem != "desc" {
		campos["ordem"] = "Use asc ou desc."
	}
	if len(campos) > 0 {
		return apperr.Invalid(campos)
	}
	return nil
}

// OrdemColecaoIn é a nova ordem de uma coleção (reordenar): todos os ids na ordem desejada e, para recusar se a lista mudou depois da
// leitura, a posição e a versão lidas. Compartilhado pelas ferramentas ordenar_*; as que precisam de mais um campo embutem este tipo.
type OrdemColecaoIn struct {
	IDs     []uuid.UUID          `json:"ids" maxItems:"1000" jsonschema:"ids de todos os itens da coleção, na nova ordem (a lista que a ferramenta listar_ correspondente devolve)"`
	Ordens  map[string]int       `json:"ordens,omitempty" jsonschema:"opcional: mapa id -> campo ordem lido, para recusar se a lista mudou depois da leitura"`
	Versoes map[string]time.Time `json:"versoes,omitempty" jsonschema:"opcional: mapa id -> atualizado_em lido, para recusar se a lista mudou depois da leitura"`
}

// Precondicao é a precondição de coleção que os services de reordenar recebem.
func (o OrdemColecaoIn) Precondicao() edicao.PrecondicaoColecao {
	return edicao.PrecondicaoColecao{Ordens: o.Ordens, Versoes: o.Versoes}
}
