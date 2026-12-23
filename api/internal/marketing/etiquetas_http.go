package marketing

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarEtiquetas(api huma.API) {
	const base = "/clientes/etiquetas"
	const vinculos = "/clientes/{id}/etiquetas"
	huma.Register(api, operacao("mk-listar-etiquetas", http.MethodGet, base, "Listar etiquetas de clientes"),
		func(ctx context.Context, in *httpapi.ListParams) (*httpapi.PageOutput[EtiquetaCliente], error) {
			out, err := s.Etiquetas(ctx, *in)
			return &httpapi.PageOutput[EtiquetaCliente]{Body: out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, operacao("mk-criar-etiqueta", http.MethodPost, base, "Criar etiqueta de cliente"),
		func(ctx context.Context, in *struct{ Body NomeEtiquetaCliente }) (*httpapi.Corpo[EtiquetaCliente], error) {
			out, err := s.SalvarEtiqueta(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-editar-etiqueta", http.MethodPut, base+"/{id}", "Renomear etiqueta de cliente"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body NomeEtiquetaCliente
		}) (*httpapi.Corpo[EtiquetaCliente], error) {
			out, err := s.SalvarEtiqueta(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-excluir-etiqueta", http.MethodDelete, base+"/{id}", "Excluir etiqueta de cliente"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirEtiqueta(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, operacao("mk-etiquetas-cliente", http.MethodGet, vinculos, "Listar etiquetas vinculadas ao cliente"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]EtiquetaCliente], error) {
			out, err := s.EtiquetasDoCliente(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-vincular-etiquetas-cliente", http.MethodPut, vinculos, "Atualizar etiquetas vinculadas ao cliente"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body VinculosEtiquetaCliente
		}) (*httpapi.Corpo[[]EtiquetaCliente], error) {
			out, err := s.VincularEtiquetas(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, out, err)
		})
}
