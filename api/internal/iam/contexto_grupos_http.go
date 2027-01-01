package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarContexto(api huma.API) {
	tag := []string{"Configurações"}
	meta := acesso.Declarar(nil, acaoAdministrarGrupo)
	huma.Register(api, huma.Operation{OperationID: "listar-redes-conhecidas", Method: http.MethodGet, Path: "/acesso/redes", Summary: "Redes conhecidas da empresa", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []RedeConhecida }, error) {
			l, err := s.ListarRedesConhecidas(ctx)
			return &struct{ Body []RedeConhecida }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "criar-rede-conhecida", Method: http.MethodPost, Path: "/acesso/redes", DefaultStatus: http.StatusCreated, Summary: "Cadastrar uma rede conhecida", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *struct{ Body RedeConhecidaInput }) (*struct{ Body RedeConhecida }, error) {
			r, err := s.CriarRedeConhecida(ctx, in.Body)
			return &struct{ Body RedeConhecida }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "excluir-rede-conhecida", Method: http.MethodDelete, Path: "/acesso/redes/{id}", DefaultStatus: http.StatusNoContent, Summary: "Excluir uma rede conhecida", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirRedeConhecida(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, huma.Operation{OperationID: "obter-contexto-grupo", Method: http.MethodGet, Path: "/acesso/grupos/{id}/contexto", Summary: "Horário, rede e canal de um grupo", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body ContextoDoGrupo }, error) {
			c, err := s.ObterContextoGrupo(ctx, uuid.MustParse(in.ID))
			return &struct{ Body ContextoDoGrupo }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-contexto-grupo", Method: http.MethodPut, Path: "/acesso/grupos/{id}/contexto", Summary: "Alterar o horário, a rede e o canal de um grupo", Tags: tag, Security: httpapi.Bearer, Metadata: meta,
		Description: "Aplica-se apenas com o módulo «config» em «ativo». As restrições do usuário (horário e IPs do cadastro) continuam aplicadas; o dono nunca é restringido. Recusa alterações que deixariam o próprio usuário sem acesso (409 contexto_tranca_voce)."},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body acesso.ContextoGrupo
		}) (*struct{ Body ContextoDoGrupo }, error) {
			c, err := s.SalvarContextoGrupo(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body ContextoDoGrupo }{c}, httpapi.Err(ctx, err)
		})
}
