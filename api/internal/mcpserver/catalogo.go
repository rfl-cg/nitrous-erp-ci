package mcpserver

import (
	"context"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/catalogo"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

// CAT-01: o catálogo público. A ferramenta chama o mesmo service da API (catalogo.Service.Criar).

type GerarCatalogoIn struct {
	Nome         string `json:"nome,omitempty" jsonschema:"rótulo do link na lista (até 80 caracteres)"`
	TabelaID     string `json:"tabela_id,omitempty" jsonschema:"tabela de preço; vazio: a padrão"`
	GrupoID      string `json:"grupo_id,omitempty" jsonschema:"apenas este grupo de produtos"`
	LojaID       string `json:"loja_id,omitempty" jsonschema:"loja do saldo"`
	SoComSaldo   bool   `json:"so_com_saldo,omitempty" jsonschema:"apenas produtos com saldo em estoque"`
	ValidadeDias int    `json:"validade_dias,omitempty" jsonschema:"dias até o link expirar (1 a 90; padrão 7)"`
	ComContato   bool   `json:"com_contato,omitempty" jsonschema:"mostra o nome da loja e o WhatsApp ao cliente"`
}

type GerarCatalogoOut struct {
	ID        string    `json:"id"`
	URL       string    `json:"url" jsonschema:"endereço público para enviar ao cliente (o cliente não vê custo nem saldo exato)"`
	ValidoAte time.Time `json:"valido_ate"`
}

func addCatalogo(b *builder, d Deps) {
	b.em(acesso.IAItens)
	def(b, &mcp.Tool{Name: "listar_catalogos", Description: "CAT-01: lista os links de catálogo gerados (nome, filtros, validade e situação: ativo, expirado ou revogado). Nunca exibe o link: o endereço só é exibido uma vez, na geração. Exige itens.produtos.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) ([]catalogo.CatalogoLink, error) {
			return d.Catalogo.Listar(ctx)
		})
	def(b, &mcp.Tool{Name: "gerar_catalogo", Description: "CAT-01: gera o link público de um catálogo de produtos com os preços de uma tabela (já com as regras de preço), filtrado por grupo e «só com saldo». Exibe foto, código, unidade e preço; nunca custo nem saldo exato (apenas «disponível»). O link expira e pode ser revogado na tela de Produtos. Passa pela aprovação humana.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in GerarCatalogoIn) (GerarCatalogoOut, error) {
			f := catalogo.CatalogoFiltros{SoComSaldo: in.SoComSaldo}
			var err error
			if f.TabelaID, err = uidPonteiro(strings.TrimSpace(in.TabelaID), "tabela_id"); err != nil {
				return GerarCatalogoOut{}, err
			}
			if f.GrupoID, err = uidPonteiro(strings.TrimSpace(in.GrupoID), "grupo_id"); err != nil {
				return GerarCatalogoOut{}, err
			}
			if f.LojaID, err = uidPonteiro(strings.TrimSpace(in.LojaID), "loja_id"); err != nil {
				return GerarCatalogoOut{}, err
			}
			c, err := d.Catalogo.Criar(ctx, catalogo.CatalogoCriarIn{Nome: in.Nome, Filtros: f, ValidadeDias: in.ValidadeDias, ComContato: in.ComContato})
			if err != nil {
				return GerarCatalogoOut{}, err
			}
			return GerarCatalogoOut{ID: c.ID.String(), URL: c.URL, ValidoAte: c.ValidoAte}, nil
		})
}
