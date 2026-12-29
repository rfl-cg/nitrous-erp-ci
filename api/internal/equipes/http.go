package equipes

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
)

// Register põe as rotas /equipes (tag «Equipes»). Cada rota declara a ação que exige (platform/acesso); o service confere de novo.
func (s *Service) Register(api huma.API) {
	tag := []string{"Equipes"}
	ver := func(op huma.Operation) huma.Operation { op.Metadata = acesso.Declarar(op.Metadata, permVer); return op }
	gerir := func(op huma.Operation) huma.Operation {
		op.Metadata = acesso.Declarar(op.Metadata, permGerir)
		return op
	}

	huma.Register(api, ver(huma.Operation{OperationID: "listar-equipes", Method: http.MethodGet, Path: "/equipes", Summary: "Listar as equipes (árvore plana)", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, in *struct {
			GeridaPor string `query:"gerida_por" format:"uuid" doc:"Só as equipes que esta pessoa (usuário) gerencia, diretamente ou por uma equipe superior"`
		}) (*struct{ Body []Equipe }, error) {
			var gerida *uuid.UUID
			if in.GeridaPor != "" {
				id, err := uuid.Parse(in.GeridaPor)
				if err != nil {
					return nil, httpapi.Err(ctx, apperr.Invalid(map[string]string{"gerida_por": "Informe o id do usuário."}))
				}
				gerida = &id
			}
			out, err := s.Listar(ctx, gerida)
			return &struct{ Body []Equipe }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, ver(huma.Operation{OperationID: "usuarios-das-equipes", Method: http.MethodGet, Path: "/equipes/usuarios", Summary: "Usuários ativos que podem entrar numa equipe", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []UsuarioEquipe }, error) {
			out, err := s.Usuarios(ctx)
			return &struct{ Body []UsuarioEquipe }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, ver(huma.Operation{OperationID: "obter-equipe", Method: http.MethodGet, Path: "/equipes/{id}", Summary: "Visualizar a equipe com os integrantes", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body EquipeDetalhe }, error) {
			d, err := s.Obter(ctx, uuid.MustParse(in.ID))
			return &struct{ Body EquipeDetalhe }{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, gerir(huma.Operation{OperationID: "criar-equipe", Method: http.MethodPost, Path: "/equipes", Summary: "Criar equipe", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusCreated}),
		func(ctx context.Context, in *struct{ Body EquipeInput }) (*struct{ Body EquipeDetalhe }, error) {
			d, err := s.Criar(ctx, in.Body)
			return &struct{ Body EquipeDetalhe }{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, gerir(huma.Operation{OperationID: "atualizar-equipe", Method: http.MethodPut, Path: "/equipes/{id}", Summary: "Editar a equipe (nome, loja, pai e ativa)", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EquipeEdicao
		}) (*struct{ Body EquipeDetalhe }, error) {
			d, err := s.Atualizar(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body EquipeDetalhe }{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, gerir(huma.Operation{OperationID: "mover-equipe", Method: http.MethodPost, Path: "/equipes/{id}/mover", Summary: "Mover a equipe (com as subequipes) para dentro de outra", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body MoverEquipe
		}) (*struct{ Body EquipeDetalhe }, error) {
			d, err := s.Mover(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body EquipeDetalhe }{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, gerir(huma.Operation{OperationID: "excluir-equipe", Method: http.MethodDelete, Path: "/equipes/{id}", Summary: "Excluir a equipe sem subequipes", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent}),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return &struct{}{}, httpapi.Err(ctx, s.Excluir(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, gerir(huma.Operation{OperationID: "adicionar-integrante-equipe", Method: http.MethodPost, Path: "/equipes/{id}/integrantes", Summary: "Incluir um usuário na equipe como membro ou supervisor", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body IntegranteInput
		}) (*struct{ Body EquipeDetalhe }, error) {
			d, err := s.AdicionarIntegrante(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body EquipeDetalhe }{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, gerir(huma.Operation{OperationID: "remover-integrante-equipe", Method: http.MethodDelete, Path: "/equipes/{id}/integrantes/{usuario_id}/{papel}", Summary: "Remover o papel de um usuário na equipe", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			UsuarioID string `path:"usuario_id" format:"uuid"`
			Papel     string `path:"papel" enum:"membro,supervisor"`
		}) (*struct{ Body EquipeDetalhe }, error) {
			d, err := s.RemoverIntegrante(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.UsuarioID), in.Papel)
			return &struct{ Body EquipeDetalhe }{d}, httpapi.Err(ctx, err)
		})
	s.registrarEscopos(api, tag)
}
