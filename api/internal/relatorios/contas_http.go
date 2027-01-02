package relatorios

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// Rotas da conta da venda, da simulação por item e das alíquotas da loja: só traduzem HTTP; a regra e o banco
// ficam nos métodos do Service (aliquotas.go, conta_simulacao.go, conta_venda.go). ARQ-05 (TD-RULE1-relatorios).

func (s *Service) registrarAliquotas(api huma.API) {
	sec := httpapi.Bearer
	tag := []string{"Relatórios"}
	huma.Register(api, huma.Operation{OperationID: "aliquotas-loja", Method: http.MethodGet, Path: "/lojas/{id}/aliquotas", Summary: "Alíquotas de imposto da loja (estimativa da margem)", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*struct{ Body AliquotasLoja }, error) {
			r, err := s.Aliquotas(ctx, in.ID)
			return &struct{ Body AliquotasLoja }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-aliquotas-loja", Method: http.MethodPut, Path: "/lojas/{id}/aliquotas", Summary: "Alterar as alíquotas de imposto da loja", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body AliquotasLojaEntrada
		}) (*struct{ Body AliquotasLoja }, error) {
			r, err := s.SalvarAliquotas(ctx, in.ID, in.Body)
			return &struct{ Body AliquotasLoja }{r}, httpapi.Err(ctx, err)
		})
}

func (s *Service) registrarSimulacao(api huma.API) {
	sec := httpapi.Bearer
	tag := []string{"Vendas: Campo"}
	huma.Register(api, huma.Operation{OperationID: "simular-conta-item", Method: http.MethodPost, Path: "/vendas/simulacao-item", Summary: "Conta da venda de um item a um preço (sem pedido): margem, mínimo sem prejuízo e preço para uma margem", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct{ Body SimulacaoEntrada }) (*struct{ Body SimulacaoConta }, error) {
			r, err := s.SimularItem(ctx, in.Body)
			return &struct{ Body SimulacaoConta }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-perfis-percentuais", Method: http.MethodGet, Path: "/campo/perfis-percentuais", Summary: "Perfis salvos de percentuais da Conta da venda (do usuário conectado)", Tags: tag, Security: sec},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []PerfilPercentuais }, error) {
			r, err := s.ListarPerfis(ctx)
			return &struct{ Body []PerfilPercentuais }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-perfil-percentuais", Method: http.MethodPost, Path: "/campo/perfis-percentuais", Summary: "Salvar um perfil de percentuais (o mesmo nome substitui os percentuais)", Tags: tag, Security: sec, DefaultStatus: 201},
		func(ctx context.Context, in *struct{ Body PerfilPercentuaisEntrada }) (*struct{ Body PerfilPercentuais }, error) {
			r, err := s.SalvarPerfil(ctx, in.Body)
			return &struct{ Body PerfilPercentuais }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "apagar-perfil-percentuais", Method: http.MethodDelete, Path: "/campo/perfis-percentuais/{id}", Summary: "Excluir um perfil de percentuais", Tags: tag, Security: sec, DefaultStatus: 204},
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ApagarPerfil(ctx, in.ID))
		})
}

func (s *Service) registrarConta(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "conta-da-venda", Method: http.MethodGet, Path: "/vendas/{id}/conta", Summary: "Conta da venda: custo, impostos da loja, comissão, taxas e margem", Tags: []string{"Relatórios"}, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*struct{ Body ContaVenda }, error) {
			r, err := s.ContaDaVenda(ctx, in.ID)
			return &struct{ Body ContaVenda }{r}, httpapi.Err(ctx, err)
		})
}
