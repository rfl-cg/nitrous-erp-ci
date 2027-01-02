package mcpserver

import (
	"context"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/itens"
)

type AlternativasIn struct {
	ProdutoID  string `json:"produto_id" jsonschema:"id (uuid) do produto em falta"`
	LojaID     string `json:"loja_id,omitempty" jsonschema:"loja do saldo; vazio: a loja ativa"`
	Quantidade string `json:"quantidade,omitempty" jsonschema:"quantidade pedida em unidades base (padrão 1); define quem cobre o pedido inteiro"`
}

type SalvarAlternativoIn struct {
	ProdutoID string `json:"produto_id" jsonschema:"id (uuid) do produto"`
	VinculoID string `json:"vinculo_id,omitempty" jsonschema:"id do vínculo a editar; vazio: vincular um novo alternativo"`
	itens.AlternativoInput
}

type AlternativoIDIn struct {
	ProdutoID string `json:"produto_id" jsonschema:"id (uuid) do produto"`
	VinculoID string `json:"vinculo_id" jsonschema:"id do vínculo (campo id do alternativo)"`
}

// addAlternativos: item alternativo, substituto sugerido (ALT-01). O mesmo service da API.
func addAlternativos(b *builder, d Deps) {
	b.em(acesso.IAItens)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "listar_alternativos_item", Description: "Itens alternativos (substitutos sugeridos) de um produto, como na ficha: nome, código, preço de tabela, se é válido nos dois sentidos e a observação. Com loja_id ou quantidade, devolve só os alternativos ativos com saldo na loja (os que cobrem a quantidade primeiro), para oferecer o substituto quando falta estoque. Apenas sugere: nada é substituído automaticamente. O custo não é retornado.", Annotations: ro},
		func(ctx context.Context, in AlternativasIn) (any, error) {
			p, err := uid(in.ProdutoID, "produto_id")
			if err != nil {
				return nil, err
			}
			if in.LojaID == "" && in.Quantidade == "" {
				return d.Itens.AlternativosDoItem(ctx, p)
			}
			var loja uuid.UUID
			if in.LojaID != "" {
				if loja, err = uid(in.LojaID, "loja_id"); err != nil {
					return nil, err
				}
			}
			return d.Itens.AlternativasComSaldoDoItem(ctx, p, loja, in.Quantidade)
		})
	def(b, &mcp.Tool{Name: "salvar_alternativo_item", Description: "Vincula um item alternativo ao produto (sem vinculo_id) ou edita o vínculo (nos dois sentidos, observação). Um item não pode ser alternativo de si mesmo. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarAlternativoIn) (itens.AlternativosItem, error) {
			p, err := uid(in.ProdutoID, "produto_id")
			if err != nil {
				return itens.AlternativosItem{}, err
			}
			v, err := uidDeRegistroOpcional(in.VinculoID, "vinculo_id")
			if err != nil {
				return itens.AlternativosItem{}, err
			}
			return d.Itens.SalvarAlternativo(ctx, p, v, in.AlternativoInput)
		})
	def(b, &mcp.Tool{Name: "excluir_alternativo_item", Description: "Desfaz o vínculo de um item alternativo. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in AlternativoIDIn) (itens.AlternativosItem, error) {
			p, err := uid(in.ProdutoID, "produto_id")
			if err != nil {
				return itens.AlternativosItem{}, err
			}
			v, err := uid(in.VinculoID, "vinculo_id")
			if err != nil {
				return itens.AlternativosItem{}, err
			}
			return d.Itens.ExcluirAlternativo(ctx, p, v)
		})
}
