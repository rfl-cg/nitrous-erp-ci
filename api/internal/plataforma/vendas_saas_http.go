package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarVendasSaas: CD-39 (implantação guiada) e CD-40 (vendas do Nitrous).
func (s *Service) registrarVendasSaas(api huma.API) {
	huma.Register(api, opDono("plataforma-implantacao", http.MethodGet, "/clientes/implantacao", "CD-39: em que passo da implantação cada empresa parou"),
		func(ctx context.Context, in *FiltroImplantacao) (*struct{ Body ImplantacaoDosClientes }, error) {
			r, err := s.ImplantacaoDosClientes(ctx, *in)
			return &struct{ Body ImplantacaoDosClientes }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-interessados", http.MethodGet, "/vendas/interessados", "CD-40: interessados, com o estágio de cada negociação"),
		func(ctx context.Context, in *FiltroInteressados) (*struct{ Body Interessados }, error) {
			r, err := s.Interessados(ctx, *in)
			return &struct{ Body Interessados }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-interessado", http.MethodGet, "/vendas/interessados/{id}", "CD-40: um interessado"),
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*struct{ Body Interessado }, error) {
			r, err := s.Interessado(ctx, in.ID)
			return &struct{ Body Interessado }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-interessado-criar", http.MethodPost, "/vendas/interessados", "CD-40: cadastrar um interessado", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body InteressadoEntrada }) (*struct{ Body Interessado }, error) {
			r, err := s.CriarInteressado(ctx, in.Body)
			return &struct{ Body Interessado }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-interessado-salvar", http.MethodPut, "/vendas/interessados/{id}", "CD-40: alterar um interessado"),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body InteressadoEdicao
		}) (*struct{ Body Interessado }, error) {
			r, err := s.SalvarInteressado(ctx, in.ID, in.Body)
			return &struct{ Body Interessado }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-interessado-excluir", http.MethodPost, "/vendas/interessados/{id}/excluir", "CD-40: excluir um interessado e os dados dele", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body struct {
				Motivo string `json:"motivo" enum:"pedido_do_interessado,cadastro_duplicado,cadastro_indevido"`
			}
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirInteressado(ctx, in.ID, in.Body.Motivo))
		})
	huma.Register(api, opDono("plataforma-origens", http.MethodGet, "/vendas/origens", "CD-40: origem de cada cliente"),
		func(ctx context.Context, in *struct{ httpapi.ListParams }) (*httpapi.PageOutput[OrigemDoCliente], error) {
			r, err := s.OrigemDosClientes(ctx, in.ListParams)
			return &httpapi.PageOutput[OrigemDoCliente]{Body: r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-cadastro-publico", http.MethodGet, "/cadastro-publico", "CD-40: o cadastro público está aberto?"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body CadastroPublico }, error) {
			c, err := s.CadastroPublico(ctx)
			return &struct{ Body CadastroPublico }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-cadastro-publico-salvar", http.MethodPut, "/cadastro-publico", "CD-40: abrir ou fechar o cadastro público"),
		func(ctx context.Context, in *struct{ Body CadastroPublicoEntrada }) (*struct{ Body CadastroPublico }, error) {
			c, err := s.SalvarCadastroPublico(ctx, in.Body)
			return &struct{ Body CadastroPublico }{c}, httpapi.Err(ctx, err)
		})
}
