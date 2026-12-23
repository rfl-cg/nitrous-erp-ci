package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/num"
)

// LINK-01: validade e cancelamento dos links públicos, pelo mesmo service das telas. A permissão depende do tipo do documento.

type LinkPublicoIn struct {
	Tipo         string `json:"tipo" enum:"orcamento,venda,nfe,nfce,cotacao_fornecedor,pacote_contador,campanha" jsonschema:"de que documento é o link. Valores: orcamento, venda, nfe, nfce, cotacao_fornecedor, pacote_contador, campanha"`
	ID           string `json:"id" jsonschema:"id (uuid) do documento: orçamento, venda, nota, cotação, pacote ou campanha"`
	FornecedorID string `json:"fornecedor_id,omitempty" jsonschema:"só em cotacao_fornecedor: id (uuid) do fornecedor da cotação"`
}

// permissaoDoLink é o que o módulo exige de quem gera ou cancela o link: a mesma permissão de quem o envia.
var permissaoDoLink = map[string]string{
	"orcamento":          "vendas.orcamentos.editar",
	"venda":              "vendas.vendas.editar",
	"nfe":                notas.PermEnviarEmail,
	"nfce":               notas.PermEnviarEmail,
	"cotacao_fornecedor": "estoque.cotacoes.editar",
	"pacote_contador":    pacote.Permissao,
	"campanha":           "marketing.promocoes.enviar",
}

func (in LinkPublicoIn) ids() (id, fornecedor uuid.UUID, err error) {
	if id, err = uid(in.ID, "id"); err != nil {
		return
	}
	fornecedor, err = uidOpcional(in.FornecedorID, "fornecedor_id")
	return
}

func registrarLinksPublicos(b *builder, s *linkpublico.Servico) {
	b.em(acesso.IASistema)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "ver_link_publico", Annotations: ro, Description: "Mostra o link público de um documento (orçamento, venda, DANFE, cotação de fornecedor, pacote do contador ou promoção): o endereço, até que dia vale e a situação (ativo, vencido, cancelado ou sem link). Só leitura."},
		func(ctx context.Context, in LinkPublicoIn) (linkpublico.LinkPublico, error) {
			id, f, err := in.ids()
			if err != nil {
				return linkpublico.LinkPublico{}, err
			}
			return s.Ver(ctx, in.Tipo, id, f)
		})
	def(b, &mcp.Tool{Name: "gerar_link_publico", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}, Description: "Gera um link público novo para o documento e devolve o endereço: o link anterior para de abrir na hora. Não envia nada a ninguém. Promoção não tem link para gerar, só para cancelar."},
		func(ctx context.Context, in LinkPublicoIn) (linkpublico.LinkPublico, error) {
			id, f, err := in.ids()
			if err != nil {
				return linkpublico.LinkPublico{}, err
			}
			return s.Gerar(ctx, in.Tipo, id, f)
		})
	def(b, &mcp.Tool{Name: "cancelar_link_publico", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}, Description: "Cancela o link público do documento: quem tiver o endereço deixa de abrir a página, o PDF, a assinatura e os opcionais na hora. O documento não muda."},
		func(ctx context.Context, in LinkPublicoIn) (linkpublico.LinkPublico, error) {
			id, f, err := in.ids()
			if err != nil {
				return linkpublico.LinkPublico{}, err
			}
			return s.Cancelar(ctx, in.Tipo, id, f)
		})
	def(b, &mcp.Tool{Name: "ver_validade_links", Annotations: ro, Description: "Mostra por quantos dias valem os links públicos da empresa, por tipo de documento, contados do último envio. Exige config.empresa. Só leitura."},
		func(ctx context.Context, _ struct{}) (linkpublico.ValidadeLinks, error) { return s.Validades(ctx) })
	def(b, &mcp.Tool{Name: "salvar_validade_links", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Grava por quantos dias valem os links públicos (todos os tipos juntos; leia antes com ver_validade_links). Vale para os próximos envios: links já enviados mantêm a data. Exige config.empresa."},
		func(ctx context.Context, in linkpublico.ValidadeLinks) (linkpublico.ValidadeLinks, error) {
			return s.SalvarValidades(ctx, in)
		})
}

// permissaoDoPedidoDeLink escolhe a permissão pelo tipo pedido; tipo ilegível cai na de venda (a ferramenta recusa de qualquer jeito).
func permissaoDoPedidoDeLink(raw json.RawMessage) string {
	var in LinkPublicoIn
	if json.Unmarshal(raw, &in) == nil {
		if p := permissaoDoLink[in.Tipo]; p != "" {
			return p
		}
	}
	return permissaoDoLink["venda"]
}
