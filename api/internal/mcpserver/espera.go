package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/estoque"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

// EST-08: lista de espera do produto. As duas ferramentas chamam o mesmo service da API; nada é enviado ao cliente.

type ListarEsperaIn struct {
	LojaID     string `json:"loja_id,omitempty" jsonschema:"vazio: todas as lojas da chave"`
	ProdutoID  string `json:"produto_id,omitempty" jsonschema:"id (uuid) do produto; vazio: todos"`
	ClienteID  string `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cliente; vazio: todos"`
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"usuário que recebe o aviso"`
	Status     string `json:"status,omitempty" jsonschema:"aberta, avisada, atendida ou cancelada (vazio: todas)"`
	Pagina     int    `json:"pagina,omitempty" jsonschema:"página (1 = primeira)"`
}

type AnotarEsperaIn struct {
	ClienteID  string `json:"cliente_id" jsonschema:"id (uuid) do cliente"`
	ProdutoID  string `json:"produto_id" jsonschema:"id (uuid) do produto sem saldo"`
	LojaID     string `json:"loja_id,omitempty" jsonschema:"padrão: a loja da chave"`
	Quantidade string `json:"quantidade" jsonschema:"quanto o cliente quer, maior que zero"`
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"destinatário da tarefa e do aviso (padrão: quem registrou)"`
	Observacao string `json:"observacao,omitempty" jsonschema:"observação livre da anotação"`
}

func addEspera(b *builder, d Deps) {
	b.em(acesso.IAEstoque)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "listar_lista_espera", Description: "Lista de espera dos produtos (clientes a avisar quando houver estoque): cliente, produto, loja, quantidade, saldo atual da loja, vendedor e situação (aberta, avisada quando o saldo passou a cobrir, atendida, cancelada). 25 por página.", Annotations: ro},
		func(ctx context.Context, in ListarEsperaIn) (estoque.Pagina[estoque.EsperaItem], error) {
			return d.Estoque.ListarEspera(ctx, estoque.FiltroEspera{LojaID: in.LojaID, ItemID: in.ProdutoID, ClienteID: in.ClienteID, VendedorID: in.VendedorID, Status: in.Status, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "anotar_lista_espera", Description: "Anota um cliente na lista de espera de um produto sem saldo na loja. Quando o saldo da loja cobrir a quantidade, o vendedor recebe uma tarefa na Agenda e um aviso no sino (nada é enviado ao cliente). Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in AnotarEsperaIn) (estoque.EsperaItem, error) {
			cli, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return estoque.EsperaItem{}, err
			}
			item, err := uid(in.ProdutoID, "produto_id")
			if err != nil {
				return estoque.EsperaItem{}, err
			}
			x := estoque.EsperaInput{ClienteID: cli, ItemID: item, Quantidade: in.Quantidade, Observacao: in.Observacao}
			if x.LojaID, err = uidPonteiro(in.LojaID, "loja_id"); err != nil {
				return estoque.EsperaItem{}, err
			}
			if x.VendedorID, err = uidPonteiro(in.VendedorID, "vendedor_id"); err != nil {
				return estoque.EsperaItem{}, err
			}
			return d.Estoque.AnotarEspera(ctx, x)
		})
}
