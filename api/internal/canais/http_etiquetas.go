package canais

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type etiquetasListaIn struct {
	ContaID  uuid.UUID `query:"conta_id" doc:"Só os pedidos desta conta"`
	Canal    string    `query:"canal" maxLength:"20" doc:"Só os pedidos deste canal (ml, shopee)"`
	Situacao string    `query:"situacao" enum:"a_imprimir,geradas,impressas,com_erro" doc:"Situação da etiqueta; vazio: todos"`
	De       string    `query:"de" maxLength:"10" doc:"Pedidos do canal a partir desta data (AAAA-MM-DD)"`
	Ate      string    `query:"ate" maxLength:"10" doc:"Pedidos do canal até esta data (AAAA-MM-DD)"`
	Busca    string    `query:"busca" maxLength:"100" doc:"Número do pedido, do pacote ou do envio, ou apelido do comprador"`
	Page     int       `query:"page" default:"1" minimum:"1"`
	PerPage  int       `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

// EtiquetasMarcadasOut é a resposta de «marcar impressas».
type EtiquetasMarcadasOut struct {
	Marcados int `json:"marcados" doc:"Pedidos marcados como impressos"`
}

// registrarEtiquetas expõe as etiquetas em lote e a lista de separação (CV-10).
func (s *Service) registrarEtiquetas(api huma.API) {
	tag := []string{"Canais de venda"}
	huma.Register(api, huma.Operation{OperationID: "listar-pedidos-etiquetas-canais", Method: http.MethodGet, Path: "/canais/pedidos/etiquetas", Summary: "Listar os pedidos com envio para etiquetar",
		Description: "Pedidos dos canais que têm envio e não foram cancelados, mais novos primeiro, com a situação da etiqueta (a imprimir, gerada, impressa, erro). Filtros: conta, canal, situação, período do pedido e busca. Requer canais.pedidos.ver.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *etiquetasListaIn) (*struct{ Body PaginaPedidoEtiqueta }, error) {
			out, err := s.ListarPedidosEtiqueta(ctx, FiltroEtiquetas{ContaID: in.ContaID, Canal: in.Canal, Situacao: in.Situacao, De: in.De, Ate: in.Ate, Busca: in.Busca, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body PaginaPedidoEtiqueta }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "gerar-etiquetas-canais", Method: http.MethodPost, Path: "/canais/pedidos/etiquetas", Summary: "Gerar as etiquetas de envio dos pedidos escolhidos em um único arquivo",
		Description: "Confere no canal quais envios já têm a etiqueta liberada, busca todas juntas (PDF para impressora comum, ZPL para térmica) e armazena o arquivo por 7 dias. Um arquivo por conta (e por grupo de 50 envios). Pedido não incluído é informado em «falhas» com o motivo e a indicação de repetição;  repetir o mesmo pedido em poucos minutos devolve o mesmo arquivo, sem nova solicitação ao canal. Pedidos já impressos só entram com reimprimir. Requer canais.pedidos.etiquetar.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body GerarEtiquetasIn }) (*struct{ Body GerarEtiquetasOut }, error) {
			out, err := s.GerarEtiquetas(ctx, in.Body)
			return &struct{ Body GerarEtiquetasOut }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.OperacaoArquivo(huma.Operation{OperationID: "baixar-etiquetas-canais", Method: http.MethodGet, Path: "/canais/pedidos/etiquetas/{id}/arquivo", Summary: "Baixar o arquivo de etiquetas de um lote",
		Description: "PDF ou ZPL gerado por «gerar etiquetas». Vale por 7 dias. Requer canais.pedidos.etiquetar.", Tags: tag, Security: httpapi.Bearer}, "application/pdf", "Arquivo de etiquetas (PDF ou ZPL)"),
		func(ctx context.Context, in *idPath) (*httpapi.ArquivoOut, error) {
			a, err := s.ObterArquivoEtiquetas(ctx, in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return httpapi.Arquivo(a.Tipo, a.Nome, a.Dados), nil
		})
	huma.Register(api, huma.Operation{OperationID: "marcar-etiquetas-impressas-canais", Method: http.MethodPost, Path: "/canais/pedidos/etiquetas/{id}/impressas", Summary: "Marcar como impressas as etiquetas de um lote",
		Description: "Marca os pedidos do lote como impressos (a primeira data é mantida; repetir não altera nada). Requer canais.pedidos.etiquetar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body EtiquetasMarcadasOut }, error) {
			n, err := s.MarcarEtiquetasImpressas(ctx, in.ID)
			return &struct{ Body EtiquetasMarcadasOut }{EtiquetasMarcadasOut{Marcados: n}}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "lista-separacao-canais", Method: http.MethodPost, Path: "/canais/pedidos/separacao", Summary: "Montar a lista de separação dos pedidos escolhidos",
		Description: "Soma os itens por produto e por loja (o local do estoque) e lista os pacotes individualmente.  Linhas de anúncio sem produto vinculado aparecem pelo SKU e título, marcadas como sem vínculo. Pedidos cancelados não são incluídos. Requer canais.pedidos.ver.",
		Tags:        tag, Security: httpapi.Bearer}),
		func(ctx context.Context, in *struct{ Body SeparacaoIn }) (*struct{ Body ListaSeparacao }, error) {
			out, err := s.ListaDeSeparacao(ctx, in.Body)
			return &struct{ Body ListaSeparacao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(httpapi.OperacaoArquivo(huma.Operation{OperationID: "lista-separacao-pdf-canais", Method: http.MethodPost, Path: "/canais/pedidos/separacao/pdf", Summary: "Baixar a lista de separação em PDF",
		Description: "A mesma lista de «montar a lista de separação», em A4, com caixa para marcar cada item. Requer canais.pedidos.ver.", Tags: tag, Security: httpapi.Bearer}, "application/pdf", "PDF da lista de separação")),
		func(ctx context.Context, in *struct{ Body SeparacaoIn }) (*httpapi.ArquivoOut, error) {
			a, err := s.SeparacaoPDF(ctx, in.Body)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return httpapi.Arquivo("application/pdf", a.Nome, a.Dados), nil
		})
}
