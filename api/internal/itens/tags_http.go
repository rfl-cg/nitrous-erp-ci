package itens

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type tagItemOut struct{ Body TagItem }
type tagsItemOut struct{ Body []TagItem }

// registrarTags expõe as tags do produto (TAG-01). As rotas literais convivem com `/produtos/{id}`.
func (s *Service) registrarTags(api huma.API) {
	tag := []string{"Itens: tags do produto"}
	op := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: tag, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, op("listar-tags-produto", http.MethodGet, "/produtos/tags", "Listar as tags de produto", 0),
		func(ctx context.Context, in *httpapi.ListParams) (*httpapi.PageOutput[TagItem], error) {
			out, err := s.Tags(ctx, *in)
			return &httpapi.PageOutput[TagItem]{Body: out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("criar-tag-produto", http.MethodPost, "/produtos/tags", "Criar tag de produto", 201),
		func(ctx context.Context, in *struct{ Body TagItemInput }) (*tagItemOut, error) {
			out, err := s.SalvarTag(ctx, uuid.Nil, in.Body)
			return &tagItemOut{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("atualizar-tag-produto", http.MethodPut, "/produtos/tags/{id}", "Renomear tag de produto ou mudar a cor", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body TagItemInput
		}) (*tagItemOut, error) {
			out, err := s.SalvarTag(ctx, uuid.MustParse(in.ID), in.Body)
			return &tagItemOut{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("excluir-tag-produto", http.MethodDelete, "/produtos/tags/{id}", "Excluir tag de produto (remove os vínculos)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirTag(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, op("tags-em-massa-produtos", http.MethodPost, "/produtos/tags/em-massa", "Acrescentar ou retirar tags de vários produtos", 0),
		func(ctx context.Context, in *struct{ Body TagsEmMassaItens }) (*afetadosOut, error) {
			n, err := s.TagsEmMassa(ctx, in.Body)
			return afetados(n), httpapi.Err(ctx, err)
		})
	huma.Register(api, op("listar-tags-do-produto", http.MethodGet, "/produtos/{id}/tags", "Tags vinculadas ao produto", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*tagsItemOut, error) {
			out, err := s.TagsDoItem(ctx, uuid.MustParse(in.ID))
			return &tagsItemOut{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("vincular-tags-do-produto", http.MethodPut, "/produtos/{id}/tags", "Substituir as tags do produto pela lista", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body VinculosTagItem
		}) (*tagsItemOut, error) {
			out, err := s.VincularTags(ctx, uuid.MustParse(in.ID), in.Body)
			return &tagsItemOut{out}, httpapi.Err(ctx, err)
		})
}
