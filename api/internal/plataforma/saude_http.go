package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarSaude(api huma.API) {
	huma.Register(api, opDono("plataforma-clientes-saude", http.MethodGet, "/clientes/saude", "CD-38: empresas por nota de saúde, com os motivos e a próxima ação"),
		func(ctx context.Context, in *struct {
			httpapi.ListParams
			Filtro string `query:"filtro" enum:"hoje,risco,todos" default:"hoje" doc:"hoje: contatos sugeridos para hoje; risco: nota abaixo de 40"`
		}) (*struct{ Body SaudeDosClientes }, error) {
			r, err := s.SaudeDosClientes(ctx, in.ListParams, in.Filtro)
			return &struct{ Body SaudeDosClientes }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-clientes-contatos", http.MethodGet, "/clientes/{id}/contatos", "CD-38: histórico de contatos com a empresa"),
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
			httpapi.ListParams
		}) (*httpapi.PageOutput[ContatoComEmpresa], error) {
			r, err := s.ContatosDaEmpresa(ctx, in.ID, in.ListParams)
			return &httpapi.PageOutput[ContatoComEmpresa]{Body: r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-clientes-contato-registrar", http.MethodPost, "/clientes/{id}/contatos", "CD-38: registrar um contato com a empresa (vai para a auditoria)", http.StatusCreated),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body ContatoEntrada
		}) (*struct{ Body ContatoComEmpresa }, error) {
			r, err := s.RegistrarContato(ctx, in.ID, in.Body)
			return &struct{ Body ContatoComEmpresa }{r}, httpapi.Err(ctx, err)
		})
}
