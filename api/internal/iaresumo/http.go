package iaresumo

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
	"time"
)

type respostaResumo struct{ Body IAResumo }

func (s *Service) Register(api huma.API) {
	tags := []string{"IA"}
	huma.Register(api, huma.Operation{OperationID: "ler-ia-resumo-config", Method: "GET", Path: "/ia/resumo/config", Summary: "Consultar a configuração do resumo diário", Tags: tags, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body IAResumoConfigResposta }, error) {
			out, err := s.LerConfig(ctx)
			return &struct{ Body IAResumoConfigResposta }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-ia-resumo-config", Method: "PUT", Path: "/ia/resumo/config", Summary: "Salvar a configuração do resumo diário", Tags: tags, Security: httpapi.Bearer,
		Metadata: acesso.Declarar(nil, PermConfig)}, // o service confere com exigir(), que a tabela derivada de perms.Require não enxerga
		func(ctx context.Context, in *struct{ Body IAResumoConfig }) (*struct{ Body IAResumoConfigResposta }, error) {
			out, err := s.SalvarConfig(ctx, in.Body)
			return &struct{ Body IAResumoConfigResposta }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "previa-ia-resumo", Method: "POST", Path: "/ia/resumo/previa", Summary: "Gerar uma prévia do resumo diário apenas para mim", Tags: tags, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*respostaResumo, error) {
			out, err := s.Previa(ctx)
			return &respostaResumo{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "ultimo-ia-resumo", Method: "GET", Path: "/ia/resumo/ultimo", Summary: "Consultar o último resumo diário da pessoa", Tags: tags, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*respostaResumo, error) {
			out, err := s.Ultimo(ctx)
			return &respostaResumo{out}, httpapi.Err(ctx, err)
		})
}

// RegisterTeste só existe em dev e test: roda o resumo da empresa na hora (ignora o horário e a janela), para os testes de ponta a ponta.
func (s *Service) RegisterTeste(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "executar-ia-resumo-teste", Method: "POST", Path: "/ia/resumo/executar", Summary: "Executar o resumo diário da empresa imediatamente (só dev/test)", Tags: []string{"IA"}, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body struct{} }, error) {
			if err := exigir(ctx, PermConfig); err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &struct{ Body struct{} }{}, httpapi.Err(ctx, s.RodarEmpresa(ctx, time.Now(), true))
		})
}
