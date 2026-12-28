package mcpserver

import (
	"context"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/itens"
)

type PrecosFornecedorIn struct {
	ProdutoID  string `json:"produto_id" jsonschema:"id (uuid) do produto"`
	Quantidade string `json:"quantidade,omitempty" jsonschema:"quantidade para escolher o melhor preço (padrão 1); a quantidade mínima do fornecedor tem de caber nela"`
}

type DefinirPrecoFornecedorIn struct {
	ProdutoID    string `json:"produto_id" jsonschema:"id (uuid) do produto"`
	FornecedorID string `json:"fornecedor_id" jsonschema:"id (uuid) do fornecedor"`
	itens.PrecoFornecedorInput
}

type MelhorPrecoFornecedorOut struct {
	ProdutoID  string                 `json:"produto_id"`
	Quantidade string                 `json:"quantidade"`
	Melhor     *itens.PrecoFornecedor `json:"melhor" jsonschema:"fornecedor de menor preço líquido que vale hoje e atende a quantidade; vazio quando nenhum atende"`
}

// addPrecosFornecedor: preço do fornecedor com vigência, desconto e histórico (FOR-01). O mesmo service da API.
func addPrecosFornecedor(b *builder, d Deps) {
	b.em(acesso.IAEstoque)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "listar_precos_fornecedor_item", Description: "Preços do produto em cada fornecedor (FOR-01): preço por unidade de estoque, desconto %, preço líquido, quantidade mínima, prazo, vigência (valido_de/valido_ate), situação (vigente, futuro, vencido), o melhor preço atual para a quantidade e o histórico de alterações (valor antigo e novo, origem manual, xml ou compra). Sem a permissão de custos, os preços e o histórico são retornados vazios.", Annotations: ro},
		func(ctx context.Context, in PrecosFornecedorIn) (itens.PrecosFornecedorItem, error) {
			p, err := uid(in.ProdutoID, "produto_id")
			if err != nil {
				return itens.PrecosFornecedorItem{}, err
			}
			return d.Itens.PrecosFornecedorDoItem(ctx, p, in.Quantidade)
		})
	def(b, &mcp.Tool{Name: "melhor_preco_fornecedor_item", Description: "O fornecedor de melhor preço líquido atual para o produto na quantidade informada (apenas preços vigentes com quantidade mínima atendida). O fornecedor padrão (o da última compra ou o primeiro cadastrado) sempre participa e prevalece em caso de empate; outro fornecedor só o supera se a sua linha tiver vigência ou desconto preenchidos. É o mesmo critério da sugestão de reposição.", Annotations: ro},
		func(ctx context.Context, in PrecosFornecedorIn) (MelhorPrecoFornecedorOut, error) {
			p, err := uid(in.ProdutoID, "produto_id")
			if err != nil {
				return MelhorPrecoFornecedorOut{}, err
			}
			r, err := d.Itens.PrecosFornecedorDoItem(ctx, p, in.Quantidade)
			out := MelhorPrecoFornecedorOut{ProdutoID: in.ProdutoID, Quantidade: r.Quantidade}
			for i := range r.Fornecedores {
				if r.Fornecedores[i].Melhor {
					out.Melhor = &r.Fornecedores[i]
				}
			}
			return out, err
		})
	def(b, &mcp.Tool{Name: "definir_preco_fornecedor_item", Description: "Define o preço do produto num fornecedor: preço por unidade de estoque, desconto %, vigência (valido_de e valido_ate, AAAA-MM-DD) e, se informados, quantidade mínima e prazo. Substitui preço, desconto e vigência anteriores e registra a alteração no histórico. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in DefinirPrecoFornecedorIn) (itens.PrecosFornecedorItem, error) {
			p, err := uid(in.ProdutoID, "produto_id")
			if err != nil {
				return itens.PrecosFornecedorItem{}, err
			}
			f, err := uid(in.FornecedorID, "fornecedor_id")
			if err != nil {
				return itens.PrecosFornecedorItem{}, err
			}
			return d.Itens.DefinirPrecoFornecedor(ctx, p, f, in.PrecoFornecedorInput)
		})
	conferirAntesDoPedido(b, "definir_preco_fornecedor_item", func(ctx context.Context, _ DefinirPrecoFornecedorIn) error {
		return itens.RecusarPrecoFornecedor(acesso.MoldarParaIA(ctx))
	})
}
