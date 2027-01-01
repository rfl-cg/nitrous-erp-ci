package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

// addReajuste: reajuste de preços em massa (PRC-01). Chama os mesmos métodos do service da tela. Aplicar sempre passa pela aprovação
// humana (catalogoEscritas: ExigeAprovacao), e quem aprova executa com as permissões dele.
func addReajuste(b *builder, d Deps) {
	b.em(acesso.IAItens)
	def(b, &mcp.Tool{Name: "prever_reajuste_precos", Description: "Prévia, sem salvar nada, de um reajuste de preços em massa: escolha os produtos (grupo, fornecedor, marca e modelo — cada um com o id do campo extra —, número da compra, loja, situação do estoque, apenas ativos) e a regra (percentual ou valor, em preço de venda e/ou custo, com arredondamento ,00 ,50 ,90 ou ,99). Devolve linha a linha o preço atual, o novo, a variação e o markup resultante (acréscimo sobre o custo: preço ÷ custo − 1, não a margem sobre a venda), e avisa margem negativa. Custo e margem apenas com a permissão de ver custos. Produtos com variações ou kits não são incluídos (reajuste pela ficha).", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in itens.PreviaReajusteInput) (itens.PreviaReajuste, error) {
			return d.Itens.PreviaReajuste(ctx, in)
		})
	def(b, &mcp.Tool{Name: "aplicar_reajuste_precos", Description: "Aplica o reajuste de preços em massa (mesma regra e filtro de prever_reajuste_precos; consulte antes a prévia e envie esperado_afetados com o número informado nela). Salva cada produto pela ficha, registrando a alteração no histórico de preços e na auditoria; produto editado durante a aplicação é ignorado e listado. Sempre exige aprovação de uma pessoa. O usuário pode desfazer posteriormente pela tela. Requer escopo mcp:write.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in itens.AplicarReajusteInput) (itens.ResultadoReajuste, error) {
			return d.Itens.AplicarReajuste(ctx, in)
		})
}
