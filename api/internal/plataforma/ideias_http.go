package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/storage"
)

// ComArquivos liga o armazenamento de arquivos (anexos das ideias).
func (s *Service) ComArquivos(st storage.Storage) *Service { s.arquivos = st; return s }

// registrarIdeias expõe as rotas do quadro «Ideias e novas funções» (CD-25).
func (s *Service) registrarIdeias(api huma.API) {
	huma.Register(api, opDono("plataforma-ideias", http.MethodGet, "/ideias", "CD-25: quadro de ideias e novas funções, com a situação de cada issue"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body IdeiasQuadro }, error) {
			q, err := s.Ideias(ctx)
			return &struct{ Body IdeiasQuadro }{q}, httpapi.Err(ctx, err)
		})
	nova := opDono("plataforma-ideia-nova", http.MethodPost, "/ideias", "CD-25: registrar uma ideia, com uma imagem e um áudio opcionais", http.StatusCreated)
	nova.MaxBodyBytes = 9 << 20
	huma.Register(api, nova, func(ctx context.Context, in *struct{ Body IdeiaNova }) (*struct{ Body IdeiaCartao }, error) {
		c, err := s.CriarIdeia(ctx, in.Body)
		return &struct{ Body IdeiaCartao }{c}, httpapi.Err(ctx, err)
	})
	huma.Register(api, opDono("plataforma-ideia", http.MethodGet, "/ideias/{id}", "CD-25: detalhe da ideia, com quem pediu e a resposta na issue"),
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*struct{ Body IdeiaDetalhe }, error) {
			d, err := s.Ideia(ctx, in.ID)
			return &struct{ Body IdeiaDetalhe }{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-ideia-editar", http.MethodPut, "/ideias/{id}", "CD-25: editar a ideia, o esforço, o valor e quem pediu"),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body IdeiaEdicao
		}) (*struct{ Body IdeiaCartao }, error) {
			c, err := s.EditarIdeia(ctx, in.ID, in.Body)
			return &struct{ Body IdeiaCartao }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-ideia-mover", http.MethodPost, "/ideias/{id}/mover", "CD-25: mover a ideia de coluna; «aprovada» abre a issue no GitHub"),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body IdeiaMovimento
		}) (*struct{ Body IdeiaCartao }, error) {
			c, err := s.MoverIdeia(ctx, in.ID, in.Body)
			return &struct{ Body IdeiaCartao }{c}, httpapi.Err(ctx, err)
		})
}
