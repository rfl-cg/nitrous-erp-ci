package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

// registrarStepup expõe a confirmação reforçada (PERM-19): resolver o desafio de uma ação perigosa e configurar quais ações a empresa protege.
// POST /auth/confirmar é da própria pessoa (sessão do navegador): chave de API e agente não confirmam (o MCP converte em aprovação humana).
func (s *Service) registrarStepup(api huma.API) {
	tag := []string{"Autenticação"}
	confirmar := httpapi.SemGuardaPlano(huma.Operation{OperationID: "confirmar-acao-perigosa", Method: http.MethodPost, Path: "/auth/confirmar", Tags: tag, Security: httpapi.Bearer,
		Summary:     "Confirmar uma ação perigosa (confirmação reforçada)",
		Description: "Resolve o desafio devolvido pelo 403 `confirmacao-necessaria` e devolve a prova opaca de uso único, que a requisição original repete no cabeçalho `X-Prova-Acesso`. A prova só vale para a mesma ação, o mesmo alvo e os mesmos argumentos."})
	confirmar.Metadata = acesso.Declarar(confirmar.Metadata, "*")
	huma.Register(api, confirmar, func(ctx context.Context, in *struct{ Body ConfirmarDesafioInput }) (*struct{ Body ConfirmarDesafioOut }, error) {
		o, err := s.ConfirmarDesafio(ctx, in.Body)
		return &struct{ Body ConfirmarDesafioOut }{o}, httpapi.Err(ctx, err)
	})

	cfg := []string{"Configurações"}
	ler := huma.Operation{OperationID: "listar-acoes-perigosas", Method: http.MethodGet, Path: "/configuracoes/acoes-perigosas", Tags: cfg, Security: httpapi.Bearer,
		Summary: "Ações perigosas e a confirmação reforçada de cada uma"}
	ler.Metadata = acesso.Declarar(ler.Metadata, "config.grupos")
	huma.Register(api, ler, func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body AcoesPerigosasOut }, error) {
		o, err := s.ListarAcoesPerigosas(ctx)
		return &struct{ Body AcoesPerigosasOut }{o}, httpapi.Err(ctx, err)
	})
	salvar := huma.Operation{OperationID: "salvar-acoes-perigosas", Method: http.MethodPut, Path: "/configuracoes/acoes-perigosas", Tags: cfg, Security: httpapi.Bearer,
		Summary:     "Ativar ou desativar a confirmação reforçada de ações sensíveis",
		Description: "Aplica-se apenas com o módulo da ação em modo `ativo` (compat e sombra não alteram nada)."}
	salvar.Metadata = acesso.Declarar(salvar.Metadata, "config.grupos")
	huma.Register(api, salvar, func(ctx context.Context, in *struct{ Body AcoesPerigosasInput }) (*struct{ Body AcoesPerigosasOut }, error) {
		o, err := s.SalvarAcoesPerigosas(ctx, in.Body)
		return &struct{ Body AcoesPerigosasOut }{o}, httpapi.Err(ctx, err)
	})
}
