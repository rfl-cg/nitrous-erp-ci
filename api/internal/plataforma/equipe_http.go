package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarEquipe(api huma.API) {
	type saida = struct{ Body ConsoleEquipe }
	huma.Register(api, opDono("plataforma-equipe", http.MethodGet, "/equipe", "CD-44: pessoas com acesso limitado ao console"),
		func(ctx context.Context, _ *httpapi.Empty) (*saida, error) {
			v, err := s.Equipe(ctx)
			return &saida{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-equipe-incluir", http.MethodPost, "/equipe", "CD-44: incluir na equipe um usuário do ERP da sua empresa (com motivo; nenhuma mensagem é enviada)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body ConsoleEquipeInclusao }) (*saida, error) {
			v, err := s.IncluirNaEquipe(ctx, in.Body)
			return &saida{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-equipe-papel", http.MethodPut, "/equipe/{id}", "CD-44: alterar o papel de uma pessoa da equipe (com motivo)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ConsoleEquipeTroca
		}) (*saida, error) {
			v, err := s.AlterarPapelNaEquipe(ctx, uuid.MustParse(in.ID), in.Body)
			return &saida{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-equipe-remover", http.MethodPost, "/equipe/{id}/remover", "CD-44: retirar uma pessoa da equipe (com motivo; vale na requisição seguinte)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ConsoleEquipeRetirada
		}) (*saida, error) {
			v, err := s.RemoverDaEquipe(ctx, uuid.MustParse(in.ID), in.Body)
			return &saida{v}, httpapi.Err(ctx, err)
		})
}
