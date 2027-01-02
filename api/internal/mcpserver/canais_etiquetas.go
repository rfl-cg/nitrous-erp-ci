package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/canais"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

type ListarEtiquetasCanaisIn struct {
	ContaID  string `json:"conta_id,omitempty" jsonschema:"apenas os pedidos desta conta"`
	Canal    string `json:"canal,omitempty" jsonschema:"apenas este canal: ml ou shopee"`
	Situacao string `json:"situacao,omitempty" jsonschema:"a_imprimir, geradas, impressas ou com_erro; vazio: todos"`
	De       string `json:"de,omitempty" jsonschema:"pedidos do canal a partir desta data (AAAA-MM-DD)"`
	Ate      string `json:"ate,omitempty" jsonschema:"pedidos do canal até esta data (AAAA-MM-DD)"`
	Busca    string `json:"busca,omitempty" jsonschema:"número do pedido, do pacote ou do envio, ou apelido do comprador"`
	Pagina   int    `json:"pagina,omitempty" jsonschema:"página (25 por página)"`
}

type PedidosEtiquetaIn struct {
	PedidoIDs []string `json:"pedido_ids" maxItems:"1000" jsonschema:"ids (uuid) dos pedidos do canal, como vêm em listar_pedidos_etiquetas_canais; até 200"`
}

type GerarEtiquetasCanaisIn struct {
	PedidoIDs  []string `json:"pedido_ids" maxItems:"1000" jsonschema:"ids (uuid) dos pedidos do canal; até 200"`
	Formato    string   `json:"formato,omitempty" jsonschema:"pdf (padrão) ou zpl (impressora térmica)"`
	Reimprimir bool     `json:"reimprimir,omitempty" jsonschema:"inclui os pedidos cuja etiqueta já foi marcada como impressa"`
}

type MarcarEtiquetasCanaisIn struct {
	LoteID string `json:"lote_id" jsonschema:"id (uuid) do lote devolvido por gerar_etiquetas_canais"`
}

func idsCanais(campo string, in []string) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(in))
	for _, x := range in {
		//uid:ok texto próprio: «<campo> tem um id inválido»
		id, err := uuid.Parse(x)
		if err != nil {
			return nil, apperr.InvalidMsg(campo + " tem um id inválido")
		}
		out = append(out, id)
	}
	return out, nil
}

// addEtiquetasCanais registra as ferramentas de etiquetas e lista de separação dos canais (CV-10). O arquivo da etiqueta só se baixa
// pela tela ou pela API (o agente recebe o resumo e o id do lote).
func addEtiquetasCanais(b *builder, d Deps) {
	b.em(acesso.IACanais)
	def(b, &mcp.Tool{Name: "listar_pedidos_etiquetas_canais", Description: "Lista os pedidos dos canais de venda que têm envio para etiquetar, com a situação da etiqueta (a_imprimir, gerada, impressa, erro) e o motivo da última falha. Filtros: conta, canal, situação, período do pedido e busca. 25 por página. Exige canais.pedidos.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarEtiquetasCanaisIn) (canais.PaginaPedidoEtiqueta, error) {
			conta, err := uidOpcional(in.ContaID, "conta_id")
			if err != nil {
				return canais.PaginaPedidoEtiqueta{}, err
			}
			return d.Canais.ListarPedidosEtiqueta(ctx, canais.FiltroEtiquetas{ContaID: conta, Canal: in.Canal, Situacao: in.Situacao, De: in.De, Ate: in.Ate, Busca: in.Busca, Page: in.Pagina, PerPage: 25})
		})
	def(b, &mcp.Tool{Name: "lista_separacao_canais", Description: "Monta a lista de separação dos pedidos informados: os itens somados por produto e por loja (o local do estoque), com código, código de barras e quantidade, e os pacotes individualmente. Linhas de anúncio sem produto vinculado são marcadas (vinculado=false). Pedidos cancelados não são incluídos. O PDF para impressão é gerado pela tela. Exige canais.pedidos.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in PedidosEtiquetaIn) (canais.ListaSeparacao, error) {
			ids, err := idsCanais("pedido_ids", in.PedidoIDs)
			if err != nil {
				return canais.ListaSeparacao{}, err
			}
			return d.Canais.ListaDeSeparacao(ctx, canais.SeparacaoIn{PedidoIDs: ids})
		})
	def(b, &mcp.Tool{Name: "gerar_etiquetas_canais", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Busca no canal as etiquetas de envio dos pedidos informados e armazena o arquivo (PDF ou ZPL) por 7 dias para imprimir pela tela. Verifica antes quais envios já estão liberados (o Mercado Livre só libera depois da NF-e). Devolve os lotes gerados e, em «falhas», cada pedido não incluído, com o motivo e se é possível repetir. Repetir o mesmo pedido em poucos minutos devolve o mesmo arquivo. Exige canais.pedidos.etiquetar."},
		func(ctx context.Context, in GerarEtiquetasCanaisIn) (canais.GerarEtiquetasOut, error) {
			ids, err := idsCanais("pedido_ids", in.PedidoIDs)
			if err != nil {
				return canais.GerarEtiquetasOut{}, err
			}
			return d.Canais.GerarEtiquetas(ctx, canais.GerarEtiquetasIn{PedidoIDs: ids, Formato: in.Formato, Reimprimir: in.Reimprimir})
		})
	def(b, &mcp.Tool{Name: "marcar_etiquetas_impressas_canais", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Marca como impressas as etiquetas de um lote gerado por gerar_etiquetas_canais. Repetir não altera nada. Exige canais.pedidos.etiquetar."},
		func(ctx context.Context, in MarcarEtiquetasCanaisIn) (canais.EtiquetasMarcadasOut, error) {
			id, err := uid(in.LoteID, "lote_id")
			if err != nil {
				return canais.EtiquetasMarcadasOut{}, err
			}
			n, err := d.Canais.MarcarEtiquetasImpressas(ctx, id)
			return canais.EtiquetasMarcadasOut{Marcados: n}, err
		})
}
