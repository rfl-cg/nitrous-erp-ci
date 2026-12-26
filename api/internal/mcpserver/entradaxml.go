package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/entradaxml"
	"nitrous/api/internal/platform/acesso"
)

type EntradaXMLHistoricoIn struct {
	Pagina int `json:"pagina,omitempty" jsonschema:"página do histórico (padrão 1)"`
}

// addEntradaXML (CON-10): leitura do endereço de e-mail da empresa para encaminhar XMLs de compras e do histórico dos e-mails
// recebidos. Gerar, girar o código e confirmar mensagens ficam na tela (mudam por onde a empresa recebe notas).
func addEntradaXML(b *builder, d Deps) {
	b.em(acesso.IAEstoque)
	def(b, &mcp.Tool{Name: "consultar_entrada_xml", Description: "Mostra o endereço de e-mail da empresa para encaminhar XMLs de compras (NF-e e NFS-e de fornecedores; vem nulo se ainda não foi gerado) e a lista de remetentes confiáveis. Gerar ou girar o endereço é feito na tela de Notas de compras.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (entradaxml.EntradaXMLConfig, error) {
			return d.EntradaXML.Consultar(ctx)
		})
	def(b, &mcp.Tool{Name: "listar_entrada_xml_mensagens", Description: "Lista os e-mails de XML de compras recebidos (remetente mascarado, estado, quantas notas entraram, repetiram ou deram erro e o motivo de cada arquivo), do mais recente. EntradaXMLMensagem em «aguardando_confirmacao» espera uma pessoa na tela de Notas de compras.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in EntradaXMLHistoricoIn) (entradaxml.EntradaXMLPagina, error) {
			return d.EntradaXML.Listar(ctx, in.Pagina, 20)
		})
}
