package canais

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type pedidosCanalIn struct {
	ContaID uuid.UUID `query:"conta_id" doc:"Só os pedidos desta conta"`
	Filtro  string    `query:"filtro" enum:"pendentes,sem_nota,nota_autorizada,enviados,com_erro,cancelados" doc:"Visão da lista"`
	Busca   string    `query:"busca" maxLength:"100" doc:"Número do pedido, do pacote ou apelido do comprador"`
	Ordem   string    `query:"ordem" enum:"criado,-criado,valor,-valor" doc:"Ordenação; «-» na frente é decrescente (padrão: mais novos primeiro)"`
	Page    int       `query:"page" default:"1" minimum:"1"`
	PerPage int       `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

type importarPedidosIn struct {
	ContaID     uuid.UUID `json:"conta_id" doc:"Conta da qual importar os pedidos"`
	ExtPedidoID string    `json:"ext_pedido_id,omitempty" required:"false" maxLength:"100" doc:"Só este pedido (número no canal); vazio importa os novos e refaz as pendências"`
}

// registrarPedidos expõe os pedidos dos canais (CV-05): lista, detalhe, importação, emissão da NF-e e envio ao canal.
func (s *Service) registrarPedidos(api huma.API) {
	tag := []string{"Canais de venda"}
	huma.Register(api, huma.Operation{OperationID: "listar-pedidos-canais", Method: http.MethodGet, Path: "/canais/pedidos", Summary: "Listar os pedidos importados dos canais de venda",
		Description: "Pedidos das contas conectadas, com a venda do Nitrous, o status no canal, as pendências e onde a NF-e está. Filtros: conta, visão (pendentes, sem nota, nota autorizada, enviados ao canal, com erro, cancelados) e busca. Requer canais.pedidos.ver.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *pedidosCanalIn) (*struct{ Body PaginaPedidoDoCanal }, error) {
			out, err := s.ListarPedidos(ctx, FiltroPedidosCanal{ContaID: in.ContaID, Filtro: in.Filtro, Busca: in.Busca, Ordem: in.Ordem, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body PaginaPedidoDoCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-pedido-canal", Method: http.MethodGet, Path: "/canais/pedidos/{id}", Summary: "Ver um pedido do canal com a linha do tempo",
		Description: "Itens, valores, venda vinculada,  NF-e e a linha do tempo (importado, alteração de status,  nota emitida, enviada ao canal, falhas). Requer canais.pedidos.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body PedidoDoCanal }, error) {
			out, err := s.ObterPedidoCanal(ctx, in.ID)
			return &struct{ Body PedidoDoCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "importar-pedidos-canais", Method: http.MethodPost, Path: "/canais/pedidos/importar", Summary: "Importar os pedidos de uma conta agora",
		Description: "Enfileira a consulta de pedidos novos e a nova tentativa dos pedidos parados em pendência (por exemplo, item que agora tem vínculo). Com ext_pedido_id, busca só esse pedido. Requer canais.sincronizar.",
		Tags:        tag, Security: httpapi.Bearer, DefaultStatus: http.StatusAccepted},
		func(ctx context.Context, in *struct{ Body importarPedidosIn }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ImportarPedidosAgora(ctx, in.Body.ContaID, in.Body.ExtPedidoID))
		})
	huma.Register(api, huma.Operation{OperationID: "faturar-pedidos-canais", Method: http.MethodPost, Path: "/canais/pedidos/nfe", Summary: "Emitir a NF-e de pedidos dos canais (em lote) e enviá-la ao canal",
		Description: "Gera e emite a NF-e (modelo 55) das vendas pelo lote de notas, com atendimento «operação não presencial, pela Internet» e o intermediador do canal, e enfileira o envio de cada nota autorizada ao canal. Devolve o lote para acompanhar. Requer canais.pedidos.faturar e fiscal.notas.criar, fiscal.notas.emitir e vendas.vendas.ver.",
		Tags:        tag, Security: httpapi.Bearer, DefaultStatus: http.StatusAccepted},
		func(ctx context.Context, in *struct{ Body FaturarPedidosIn }) (*struct{ Body FaturarPedidosOut }, error) {
			out, err := s.FaturarPedidos(ctx, in.Body)
			return &struct{ Body FaturarPedidosOut }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "enviar-nfe-ao-canal", Method: http.MethodPost, Path: "/canais/pedidos/{id}/enviar-nfe", Summary: "Enviar (ou reenviar) a NF-e autorizada ao canal",
		Description: "Enfileira o envio da nota autorizada do pedido ao canal; se a nota ainda não foi autorizada, o envio espera. Use depois de uma falha. Requer canais.pedidos.faturar.",
		Tags:        tag, Security: httpapi.Bearer, DefaultStatus: http.StatusAccepted},
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.EnviarNotaAoCanal(ctx, in.ID))
		})
	huma.Register(api, huma.Operation{OperationID: "obter-config-pedidos-canal", Method: http.MethodGet, Path: "/canais/contas/{id}/config-pedidos", Summary: "Ver o mapa de status e as opções fiscais de uma conta",
		Description: "Cada status do canal e a situação de venda que ele usa (a escolhida ou a padrão), mais as opções fiscais (intermediador, emissão automática, envio da nota ao canal). Requer canais.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *idPath) (*struct{ Body ConfigPedidosCanal }, error) {
			out, err := s.ObterConfigPedidos(ctx, in.ID)
			return &struct{ Body ConfigPedidosCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-config-pedidos-canal", Method: http.MethodPut, Path: "/canais/contas/{id}/config-pedidos", Summary: "Salvar o mapa de status e as opções fiscais de uma conta",
		Description: "Substitui o mapa (linha sem situação retorna ao padrão) e as opções fiscais. A emissão automática da NF-e é desativada por padrão. Requer canais.configurar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body ConfigPedidosCanal
		}) (*struct{ Body ConfigPedidosCanal }, error) {
			out, err := s.SalvarConfigPedidos(ctx, in.ID, in.Body)
			return &struct{ Body ConfigPedidosCanal }{out}, httpapi.Err(ctx, err)
		})
}
