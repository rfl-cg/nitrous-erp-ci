package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

type SolicitacoesTitularIn struct {
	PessoaID string `json:"pessoa_id,omitempty" jsonschema:"apenas os pedidos deste titular (id do cadastro)"`
	Tipo     string `json:"tipo,omitempty" jsonschema:"relatorio ou anonimizacao"`
	Pagina   int    `json:"pagina,omitempty" jsonschema:"página da lista (50 por página)"`
}

type SolicitacoesTitularOut struct {
	Total int                     `json:"total"`
	Itens []cadastros.Solicitacao `json:"itens"`
}

// addCadastroPrivacidade: CAD-02. Só leitura: o relatório de dados e a anonimização exigem uma pessoa logada na tela.
func addCadastroPrivacidade(b *builder, d Deps) {
	b.em(acesso.IACadastros)
	def(b, &mcp.Tool{Name: "listar_solicitacoes_titular", Description: "Lista os pedidos do titular (LGPD) já atendidos, relatórios de dados e anonimizações, com o prazo de 15 dias e o resultado. Somente leitura: o relatório e a anonimização são feitos por um usuário na ficha do cadastro. Requer cadastros.privacidade.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in SolicitacoesTitularIn) (SolicitacoesTitularOut, error) {
			f := cadastros.FiltroSolicitacoes{PessoaID: in.PessoaID, Tipo: in.Tipo}
			f.ListParams = httpapi.ListParams{Page: in.Pagina, PerPage: 50}
			itens, total, err := d.Cadastros.Solicitacoes(ctx, f)
			return SolicitacoesTitularOut{Total: total, Itens: itens}, err
		})
}
