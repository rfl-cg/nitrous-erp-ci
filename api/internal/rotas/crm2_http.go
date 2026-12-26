package rotas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarCRM2 expõe o CRM de campo, fase 2 (sugestão de pedido, metas e ranking, painel do supervisor). Mesmo service do MCP.
func (s *Service) registrarCRM2(api huma.API) {
	sec := httpapi.Bearer
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Vendas: CRM de campo"}, Security: sec}
	}
	huma.Register(api, op("sugestao-pedido-cliente", http.MethodGet, "/crm-campo/clientes/{cliente_id}/sugestao-pedido", "Sugestão de pedido: itens que o cliente costuma comprar, itens não incluídos e itens comprados por clientes semelhantes,  ajustado ao saldo da loja"),
		func(ctx context.Context, in *FiltroSugestao) (*httpapi.Corpo[SugestaoPedido], error) {
			r, err := s.SugestaoPedido(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("metas-ranking-campo", http.MethodGet, "/crm-campo/metas", "Metas do mês e ranking da equipe (o vendedor vê apenas a posição e o percentual dos colegas;  a própria comissão prevista)"),
		func(ctx context.Context, in *FiltroMetasRanking) (*httpapi.Corpo[MetasRanking], error) {
			r, err := s.MetasRanking(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("copiar-metas-campo", http.MethodPost, "/crm-campo/metas/copiar", "Copiar as metas dos vendedores de um mês para outro (as metas existentes são mantidas)"),
		func(ctx context.Context, in *httpapi.Corpo[CopiarMetasCampoInput]) (*httpapi.Corpo[MetasCampoCopiadas], error) {
			r, err := s.CopiarMetasCampo(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("metas-do-vendedor-campo", http.MethodGet, "/crm-campo/metas/{vendedor_id}", "As metas de um vendedor no mês, com a sugestão pelo histórico"),
		func(ctx context.Context, in *struct {
			VendedorID uuid.UUID `path:"vendedor_id"`
			Mes        string    `query:"mes" doc:"AAAA-MM. Padrão: o mês atual"`
		}) (*httpapi.Corpo[MetasVendedor], error) {
			r, err := s.MetasDoVendedor(ctx, in.VendedorID, in.Mes)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("definir-metas-vendedor-campo", http.MethodPut, "/crm-campo/metas/{vendedor_id}", "Definir as metas de um vendedor no mês: valor, positivação, mix, clientes novos e bônus"),
		func(ctx context.Context, in *struct {
			VendedorID uuid.UUID `path:"vendedor_id"`
			Body       MetasVendedorInput
		}) (*httpapi.Corpo[MetasVendedor], error) {
			r, err := s.DefinirMetasVendedor(ctx, in.VendedorID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("painel-supervisor-campo", http.MethodGet, "/crm-campo/painel", "Painel do dia: check-ins no mapa, visitas feitas e planejadas por vendedor, pedidos de hoje, alertas, positivação e ranking"),
		func(ctx context.Context, in *FiltroPainel) (*httpapi.Corpo[PainelSupervisor], error) {
			r, err := s.PainelSupervisor(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
}
