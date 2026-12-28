package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarDelegacoes(api huma.API) {
	tag := []string{"Acesso: delegação"}
	huma.Register(api, huma.Operation{OperationID: "listar-delegacoes", Method: http.MethodGet, Path: "/delegacoes", Summary: "Delegações da pessoa (dadas e recebidas) ou, com config.grupos, as da empresa", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Todas bool `query:"todas" doc:"Todas as delegações da empresa (exige config.grupos)"`
		}) (*struct{ Body []DelegacaoAcesso }, error) {
			l, err := s.ListarDelegacoes(ctx, in.Todas)
			return &struct{ Body []DelegacaoAcesso }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-pessoas-delegacao", Method: http.MethodGet, Path: "/delegacoes/pessoas", Summary: "Pessoas ativas que podem receber uma delegação", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []PessoaDelegacao }, error) {
			l, err := s.PessoasParaDelegar(ctx)
			return &struct{ Body []PessoaDelegacao }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "criar-delegacao", Method: http.MethodPost, Path: "/delegacoes", DefaultStatus: http.StatusCreated, Summary: "Delegar parte do acesso a outra pessoa por até 30 dias",
		Description: "Aplica-se apenas com o módulo «delegacao» em «ativo». O delegante só repassa o que possui; administrar grupos, chaves de API e emergência não se delegam. Aplica-se apenas à sessão de tela do usuário (nunca chave de API ou MCP).",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body DelegacaoAcessoIn }) (*struct{ Body DelegacaoAcesso }, error) {
			d, err := s.CriarDelegacao(ctx, in.Body)
			return &struct{ Body DelegacaoAcesso }{d}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "revogar-delegacao", Method: http.MethodPost, Path: "/delegacoes/{id}/revogar", DefaultStatus: http.StatusNoContent, Summary: "Encerrar uma delegação imediatamente", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RevogarDelegacao(ctx, uuid.MustParse(in.ID)))
		})
}
