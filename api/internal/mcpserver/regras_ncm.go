package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
)

type SalvarModeloEmailFiscalIn struct {
	edicao.Precondicao
	Modelo  string `json:"modelo" jsonschema:"nfe (vale para NF-e e NFC-e) ou nfse" mcpenum:"nfe,nfse"`
	Assunto string `json:"assunto" jsonschema:"assunto do e-mail (até 200 caracteres)"`
	Corpo   string `json:"corpo" jsonschema:"texto do e-mail; variáveis: [modelo], [numero], [cliente], [valor], [data], [empresa] e [link]"`
}

// ModelosEmailFiscalOut envolve a lista (o MCP exige um objeto).
type ModelosEmailFiscalOut struct {
	Itens []notas.ModeloEmailNota `json:"itens"`
}

type AtualizarRegraNCMIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da regra (listar_regras_ncm)"`
	notas.RegraNCMInput
}

// addRegrasNCM expõe as «Regras por NCM» (terceiro nível da regra fiscal) e os textos de e-mail das notas (nota-55). Criar, alterar e
// excluir regra por NCM mudam o imposto de vários produtos: só pela fila de aprovação.
func addRegrasNCM(b *builder, d Deps) {
	b.em(acesso.IAFiscal)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_regras_ncm", Description: "Lista as «Regras por NCM»: a regra fiscal que vale para os produtos daquele NCM sem regra própria nem do grupo (apenas quando a empresa ativa o recurso; consulte opcoes_fiscais). Somente leitura.", Annotations: ro},
		func(ctx context.Context, in struct {
			Busca  string `json:"busca,omitempty" jsonschema:"NCM ou nome do grupo de tributação"`
			Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
		}) (httpapi.Page[notas.RegraNCM], error) {
			return d.Fiscal.ListarRegrasNCM(ctx, httpapi.ListParams{Q: in.Busca, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "ver_regra_ncm", Description: "Mostra uma «Regra por NCM» pelo id. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in IDIn) (notas.RegraNCM, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.RegraNCM{}, err
			}
			return d.Fiscal.ObterRegraNCM(ctx, id)
		})
	def(b, &mcp.Tool{Name: "criar_regra_ncm", Description: "Cadastra a regra fiscal de um NCM (8 números) com as mesmas regras do produto: grupo de tributação (listar_tributacoes), CFOPs e natureza. Altera o imposto das próximas notas dos produtos do NCM. Requer escopo mcp:write; o pedido sempre aguarda a aprovação de uma pessoa.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in notas.RegraNCMInput) (notas.RegraNCM, error) {
			return d.Fiscal.SalvarRegraNCM(ctx, uuid.Nil, in)
		})
	def(b, &mcp.Tool{Name: "atualizar_regra_ncm", Description: "Altera uma «Regra por NCM» (envie o NCM e todas as regras; em versao, o atualizado_em lido em ver_regra_ncm). Altera o imposto das próximas notas dos produtos do NCM. Requer escopo mcp:write; o pedido sempre aguarda a aprovação de uma pessoa.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in AtualizarRegraNCMIn) (notas.RegraNCM, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return notas.RegraNCM{}, err
			}
			return d.Fiscal.SalvarRegraNCM(ctx, id, in.RegraNCMInput)
		})
	def(b, &mcp.Tool{Name: "excluir_regra_ncm", Description: "Exclui uma «Regra por NCM». Requer escopo mcp:write; só é executada após a aprovação de uma pessoa.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return ExcluidoOut{}, err
			}
			return excluirAux(in.ID, func(id uuid.UUID) error { return d.Fiscal.ExcluirRegraNCM(ctx, id) })
		})
	def(b, &mcp.Tool{Name: "listar_modelos_email_fiscal", Description: "Textos de e-mail enviados com a NF-e/NFC-e e com a NFS-e: assunto, corpo e atualizado_em.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ModelosEmailFiscalOut, error) {
			itens, err := d.Fiscal.ListarModelosEmail(ctx)
			return ModelosEmailFiscalOut{Itens: itens}, err
		})
	def(b, &mcp.Tool{Name: "salvar_modelo_email_fiscal", Description: "Edita o texto de e-mail da NF-e/NFC-e (nfe) ou da NFS-e (nfse). Envie versao (atualizado_em) para recusar alteração sobre um texto que mudou. Requer escopo mcp:write.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in SalvarModeloEmailFiscalIn) (notas.ModeloEmailNota, error) {
			return d.Fiscal.SalvarModeloEmail(ctx, in.Modelo, notas.ModeloEmailNotaInput{Precondicao: in.Precondicao, Assunto: in.Assunto, Corpo: in.Corpo})
		})
}
