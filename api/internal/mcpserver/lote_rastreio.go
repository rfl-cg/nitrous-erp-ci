package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/estoque"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
)

// RastrearLoteIn pede a rastreabilidade de um lote (LOT-02): ou o id do lote, ou o produto e o código.
type RastrearLoteIn struct {
	LoteID    string `json:"lote_id,omitempty" jsonschema:"id (uuid) do lote (listar_lotes)"`
	ProdutoID string `json:"produto_id,omitempty" jsonschema:"produto do lote, junto com codigo (veja buscar_produtos)"`
	Codigo    string `json:"codigo,omitempty" jsonschema:"código do lote, junto com produto_id"`
}

// addLoteRastreio: o mesmo service da tela e da rota GET /lotes-estoque/{id}/rastreio. Só leitura: avisar clientes não existe como ferramenta.
func addLoteRastreio(b *builder, d Deps) {
	b.em(acesso.IAEstoque)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "rastrear_lote", Description: "Rastreabilidade de um lote, para recall (LOT-02): de onde veio (compras, NF-e, fornecedor), para onde foi (vendas, transferências, perdas e devoluções, em ordem), o saldo atual por loja e os clientes que ainda estão com a mercadoria (venda sem cadastro aparece como «Consumidor»). Informe lote_id, ou produto_id e codigo. Sem relatorios.custos.ver os valores vêm vazios; respeita as lojas da chave. Não envia nada.", Annotations: ro},
		func(ctx context.Context, in RastrearLoteIn) (estoque.RastroLote, error) {
			//uid:ok lote_id malformado não é erro: cai para produto_id e codigo (texto próprio «Informe lote_id, ou produto_id e codigo.»)
			id, err := uuid.Parse(in.LoteID)
			if err != nil {
				//uid:ok produto_id só decide a mensagem «Informe lote_id, ou produto_id e codigo.»; o erro não é de formato
				if _, errItem := uuid.Parse(in.ProdutoID); errItem != nil || in.Codigo == "" {
					return estoque.RastroLote{}, apperr.InvalidMsg("Informe lote_id, ou produto_id e codigo.")
				}
				if id, err = d.Estoque.AcharLote(ctx, in.ProdutoID, in.Codigo); err != nil {
					return estoque.RastroLote{}, err
				}
			}
			return d.Estoque.RastrearLote(ctx, id)
		})
}
