package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/vendas"
)

type ListarModelosPedidoIn struct {
	Etapa string `json:"etapa,omitempty" jsonschema:"orcamento ou venda; vazio: as duas"`
	Todas bool   `json:"todas_as_lojas,omitempty" jsonschema:"true inclui os modelos restritos a outras lojas (exige vendas.auxiliares.ver)"`
}

type ListaModelosPedidoOut struct {
	Modelos []vendas.ModeloPedido `json:"modelos" jsonschema:"modelos de orçamento e de venda, com as linhas (quantidade e desconto, sem preço) e a situação de cada item"`
}

type SalvarModeloPedidoIn struct {
	ID string `json:"id,omitempty" jsonschema:"id do modelo a alterar; vazio: criar um novo"`
	vendas.ModeloPedidoInput
}

type ModeloPedidoIDIn struct {
	ModeloID string `json:"modelo_id" jsonschema:"id (uuid) do modelo de pedido"`
}

// addModelosPedido: modelos de orçamento e de venda (MOD-01). O mesmo service da API; montar não grava, devolve as linhas
// para o agente passar a criar_orcamento ou criar_venda.
func addModelosPedido(b *builder, d Deps) {
	b.em(acesso.IAVendas)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "listar_modelos_pedido", Description: "Lista os modelos de orçamento e de venda (itens e observações salvos para começar um pedido já preenchido). Item inativo ou removido aparece com a situação, e o modelo continua valendo.", Annotations: ro},
		func(ctx context.Context, in ListarModelosPedidoIn) (ListaModelosPedidoOut, error) {
			l, err := d.Vendas.ListarModelos(ctx, in.Etapa, in.Todas)
			return ListaModelosPedidoOut{Modelos: l}, err
		})
	def(b, &mcp.Tool{Name: "montar_pedido_de_modelo", Description: "Resolve um modelo em linhas de pedido com o preço ATUAL da tabela, o saldo da loja e o aviso de cada item; itens inativos ou removidos não são incluídos e são informados em avisos. Não salva nada: copie cada linhas[].item_pedido para o campo itens de criar_orcamento ou criar_venda (o preço é obtido da tabela no momento de salvar) e as observações para observacoes e observacoes_internas.", Annotations: ro},
		func(ctx context.Context, in ModeloPedidoIDIn) (vendas.PedidoDeModelo, error) {
			id, err := uid(in.ModeloID, "modelo_id")
			if err != nil {
				return vendas.PedidoDeModelo{}, err
			}
			return d.Vendas.MontarPedidoDeModelo(ctx, id)
		})
	def(b, &mcp.Tool{Name: "salvar_modelo_pedido", Description: "Cria (sem id) ou altera (com id) um modelo de orçamento ou de venda: nome, etapa, observações e linhas com item, quantidade e desconto (sem preço: o preço é obtido da tabela no momento da montagem). Para alterar, envie o modelo completo e copie atualizado_em de listar_modelos_pedido para versao. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in SalvarModeloPedidoIn) (vendas.ModeloPedido, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return vendas.ModeloPedido{}, err
			}
			return d.Vendas.SalvarModelo(ctx, id, in.ModeloPedidoInput)
		})
	def(b, &mcp.Tool{Name: "excluir_modelo_pedido", Description: "Exclui um modelo de pedido. Os pedidos já criados a partir dele não são alterados. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in ModeloPedidoIDIn) (ModeloExcluidoOut, error) {
			id, err := uid(in.ModeloID, "modelo_id")
			if err != nil {
				return ModeloExcluidoOut{}, err
			}
			if err := d.Vendas.ExcluirModelo(ctx, id); err != nil {
				return ModeloExcluidoOut{}, err
			}
			return ModeloExcluidoOut{Excluido: true}, nil
		})
}

type ModeloExcluidoOut struct {
	Excluido bool `json:"excluido" jsonschema:"true quando o modelo foi excluído"`
}
