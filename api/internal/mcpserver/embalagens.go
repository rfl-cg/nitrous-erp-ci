package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
)

type BuscarPorCodigoIn struct {
	Codigo string `json:"codigo" jsonschema:"código de barras (do produto ou de uma embalagem) ou código interno, como lido pelo leitor"`
	Uso    string `json:"uso,omitempty" jsonschema:"onde o código foi lido: compra ou venda (vazio: qualquer). A embalagem de outro uso é retornada como produto (via embalagem_outro_uso), sem a embalagem"`
}

type CodigosOut struct {
	Itens []itens.CodigoResolvido `json:"itens"`
}

type ProdutoIDIn struct {
	ProdutoID string `json:"produto_id" jsonschema:"id (uuid) do produto"`
}

type SalvarEmbalagemIn struct {
	ProdutoID   string `json:"produto_id" jsonschema:"id (uuid) do produto"`
	EmbalagemID string `json:"embalagem_id,omitempty" jsonschema:"id (uuid) da embalagem a editar; vazio: criar uma nova"`
	itens.EmbalagemInput
}

type EmbalagemIDIn struct {
	edicao.Precondicao
	ProdutoID   string `json:"produto_id" jsonschema:"id (uuid) do produto"`
	EmbalagemID string `json:"embalagem_id" jsonschema:"id (uuid) da embalagem"`
}

// addEmbalagens: embalagens e códigos de barras adicionais (OE-10). O mesmo service da API.
func addEmbalagens(b *builder, d Deps) {
	b.em(acesso.IAItens)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "buscar_item_por_codigo", Description: "Localiza o produto de um código lido: o código de barras do produto, o de uma embalagem (caixa, fardo) ou o código interno. Quando o código é de uma embalagem, devolve a embalagem e o fator (a leitura da caixa com 12 retorna o produto com 12 unidades). Mais de um resultado indica código repetido no cadastro antigo.", Annotations: ro},
		func(ctx context.Context, in BuscarPorCodigoIn) (CodigosOut, error) {
			r, err := d.Itens.ResolverCodigo(ctx, in.Codigo, in.Uso)
			return CodigosOut{Itens: r}, err
		})
	def(b, &mcp.Tool{Name: "listar_embalagens_produto", Description: "Embalagens do produto (OE-10): nome, sigla, conteúdo (fator, em unidades da unidade base), código de barras, preço, uso (compra, venda ou ambos) e os padrões de compra e de venda. O estoque fica sempre na unidade base.", Annotations: ro},
		func(ctx context.Context, in ProdutoIDIn) (itens.EmbalagensItem, error) {
			p, err := uid(in.ProdutoID, "produto_id")
			if err != nil {
				return itens.EmbalagensItem{}, err
			}
			return d.Itens.EmbalagensDoItem(ctx, p)
		})
	def(b, &mcp.Tool{Name: "salvar_embalagem_produto", Description: "Cria (sem embalagem_id) ou edita uma embalagem do produto: nome, sigla, fator (unidades base que ela contém), código de barras opcional (único na empresa, entre produtos e embalagens), preço de venda opcional (vazio: unidade × fator), uso e padrões. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarEmbalagemIn) (itens.EmbalagensItem, error) {
			p, err := uid(in.ProdutoID, "produto_id")
			if err != nil {
				return itens.EmbalagensItem{}, err
			}
			e, err := uidDeRegistroOpcional(in.EmbalagemID, "embalagem_id")
			if err != nil {
				return itens.EmbalagensItem{}, err
			}
			if e == uuid.Nil {
				return d.Itens.CriarEmbalagem(ctx, p, in.EmbalagemInput)
			}
			return d.Itens.AtualizarEmbalagem(ctx, p, e, in.EmbalagemInput)
		})
	def(b, &mcp.Tool{Name: "excluir_embalagem_produto", Description: "Remove uma embalagem do produto. As compras e vendas já feitas mantêm a sigla e o fator. Requer escopo mcp:write.", Annotations: destrutiva},
		func(ctx context.Context, in EmbalagemIDIn) (itens.EmbalagensItem, error) {
			p, err := uid(in.ProdutoID, "produto_id")
			if err != nil {
				return itens.EmbalagensItem{}, err
			}
			e, err := uid(in.EmbalagemID, "embalagem_id")
			if err != nil {
				return itens.EmbalagensItem{}, err
			}
			return d.Itens.ExcluirEmbalagem(ctx, p, e, in.Versao)
		})
}
