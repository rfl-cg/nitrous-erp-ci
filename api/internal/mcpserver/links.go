package mcpserver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/estoque"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/notasservico"
	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/marketing"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/vendas"
)

// LINK-01: validade e cancelamento dos links públicos, pelo mesmo service das telas. A permissão depende do tipo do documento.
// Os prazos da empresa ficam só na tela: config.empresa não está nos escopos das chaves.

type LinkPublicoIn struct {
	Tipo         string `json:"tipo" enum:"orcamento,venda,nfe,nfce,nfse,cotacao_fornecedor,pacote_contador,campanha" jsonschema:"de que documento é o link. Valores: orcamento, venda, nfe, nfce, nfse, cotacao_fornecedor, pacote_contador, campanha"`
	ID           string `json:"id" jsonschema:"id (uuid) do documento: orçamento, venda, nota, nota de serviço, cotação, pacote ou campanha"`
	FornecedorID string `json:"fornecedor_id,omitempty" jsonschema:"apenas em cotacao_fornecedor: id (uuid) do fornecedor da cotação"`
}

// permissaoDoLink é o que o módulo exige de quem gera ou cancela o link: a mesma permissão de quem o envia.
var permissaoDoLink = map[string]string{
	"orcamento":          vendas.PermLink(vendas.Orcamento),
	"venda":              vendas.PermLink(vendas.Venda),
	"nfe":                notas.PermEnviarEmail,
	"nfce":               notas.PermEnviarEmail,
	"nfse":               notasservico.PermEnviar,
	"cotacao_fornecedor": estoque.PermLinkCotacao,
	"pacote_contador":    pacote.Permissao,
	"campanha":           marketing.PermLinkCampanha,
}

// permissoesDoLink é a forma geral (qualquer um dos tipos) que o catálogo de escritas declara.
func permissoesDoLink() string {
	return strings.Join([]string{permissaoDoLink["orcamento"], permissaoDoLink["venda"], permissaoDoLink["nfe"], permissaoDoLink["nfse"], permissaoDoLink["cotacao_fornecedor"],
		permissaoDoLink["pacote_contador"], permissaoDoLink["campanha"]}, "|")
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
	def(b, &mcp.Tool{Name: "ver_link_publico", Annotations: ro, Description: "Mostra o link público de um documento (orçamento, venda, DANFE, DANFSe, cotação de fornecedor, pacote do contador ou promoção): o endereço, a validade e a situação (ativo, vencido, cancelado ou sem link). Somente leitura."},
		func(ctx context.Context, in LinkPublicoIn) (linkpublico.LinkPublico, error) {
			id, f, err := in.ids()
			if err != nil {
				return linkpublico.LinkPublico{}, err
			}
			return s.Ver(ctx, in.Tipo, id, f)
		})
	def(b, &mcp.Tool{Name: "gerar_link_publico", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}, Description: "Gera um link público novo para o documento e devolve o endereço: o link anterior deixa de funcionar imediatamente. Não envia nada. Promoção não permite gerar link, apenas cancelar."},
		func(ctx context.Context, in LinkPublicoIn) (linkpublico.LinkPublico, error) {
			id, f, err := in.ids()
			if err != nil {
				return linkpublico.LinkPublico{}, err
			}
			return s.Gerar(ctx, in.Tipo, id, f)
		})
	def(b, &mcp.Tool{Name: "cancelar_link_publico", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}, Description: "Cancela o link público do documento: o endereço deixa de abrir a página, o PDF, a assinatura e os opcionais imediatamente. O documento não é alterado."},
		func(ctx context.Context, in LinkPublicoIn) (linkpublico.LinkPublico, error) {
			id, f, err := in.ids()
			if err != nil {
				return linkpublico.LinkPublico{}, err
			}
			return s.Cancelar(ctx, in.Tipo, id, f)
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
