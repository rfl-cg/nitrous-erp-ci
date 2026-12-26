package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
)

type SalvarTagItemIn struct {
	ID *uuid.UUID `json:"id,omitempty" jsonschema:"id da tag a renomear; vazio = criar uma nova"`
	itens.TagItemInput
}

type MarcarTagsItemIn struct {
	ProdutoID uuid.UUID `json:"produto_id" jsonschema:"id (uuid) do produto"`
	itens.VinculosTagItem
}

// addTagsItem: tags do produto (TAG-01). O mesmo service da API.
func addTagsItem(b *builder, d Deps) {
	b.em(acesso.IAItens)
	def(b, &mcp.Tool{Name: "listar_tags_item", Description: "Lista as tags de produto da empresa (marcadores livres com cor opcional). Com produto_id, só as tags desse produto. O id da tag filtra a lista de produtos (tag_id) e os relatórios de produtos, estoque e produtos vendidos. Exige itens.produtos.ver, marketing.promocoes.ver ou marketing.promocoes.editar.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in struct {
			ProdutoID uuid.UUID `json:"produto_id,omitempty" jsonschema:"id (uuid) do produto; vazio = todas as tags"`
			Busca     string    `json:"busca,omitempty" jsonschema:"parte do nome da tag"`
			Pagina    int       `json:"pagina,omitempty" jsonschema:"página (1 = primeira)"`
		}) (httpapi.Page[itens.TagItem], error) {
			if in.ProdutoID != uuid.Nil {
				l, err := d.Itens.TagsDoItem(ctx, in.ProdutoID)
				return httpapi.Page[itens.TagItem]{Items: l, Total: len(l), Page: 1, PerPage: len(l)}, err
			}
			return d.Itens.Tags(ctx, httpapi.ListParams{Q: in.Busca, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "salvar_tag_item", Description: "Cria uma tag de produto ou, com id, renomeia ou muda a cor da que já existe, e devolve a tag. Exige itens.produtos.editar; grava com aprovação humana quando o agente usa a chave de API (mcp:write).", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in SalvarTagItemIn) (itens.TagItem, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return itens.TagItem{}, err
			}
			return d.Itens.SalvarTag(ctx, id, in.TagItemInput)
		})
	def(b, &mcp.Tool{Name: "marcar_tags_item", Description: "Substitui todas as tags de um produto pela lista informada (lista vazia tira todas) e devolve as tags do produto. Exige itens.produtos.editar; grava com aprovação humana quando o agente usa a chave de API (mcp:write).", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in MarcarTagsItemIn) ([]itens.TagItem, error) {
			return d.Itens.VincularTags(ctx, in.ProdutoID, in.VinculosTagItem)
		})
}
