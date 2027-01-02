package dadosexemplo

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

type statusOut struct{ Body StatusDadosExemplo }
type cargaOut struct{ Body ResultadoCargaExemplo }
type remocaoOut struct{ Body ResultadoRemocaoExemplo }

// Register publica as rotas dos dados de exemplo. Chamam o mesmo service das ferramentas MCP. Ficam na tag «Configuração inicial»:
// são parte do «Configurar o Nitrous» e das Configurações da empresa.
func (s *Service) Register(api huma.API) {
	tag := []string{"Configuração inicial"}
	huma.Register(api, huma.Operation{OperationID: "status-dados-exemplo", Method: "GET", Path: "/dados-exemplo", Summary: "Ver os dados de exemplo da empresa",
		Description: "Quantos registros de exemplo (clientes, fornecedores, produtos, vendas e contas) existem agora e o que uma carga completa cria. Pede config.dados_exemplo.ver ou config.empresa.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*statusOut, error) {
			out, err := s.Status(ctx)
			return &statusOut{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "carregar-dados-exemplo", Method: "POST", Path: "/dados-exemplo/carregar", Summary: "Carregar dados de exemplo",
		Description: "Cria 20 produtos, 10 clientes, 2 fornecedores, 14 vendas e 6 contas dos últimos 30 dias, tudo marcado como exemplo, pelos mesmos services das telas (regras de estoque, numeração e fechamento são aplicadas). Não emite nota fiscal nem envia mensagem. Carregar novamente não duplica: o que já existe é ignorado. Pede config.dados_exemplo ou config.empresa, e a permissão de criar em cada módulo.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*cargaOut, error) {
			out, err := s.Carregar(ctx)
			return &cargaOut{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "remover-dados-exemplo", Method: "POST", Path: "/dados-exemplo/remover", Summary: "Remover os dados de exemplo",
		Description: "Exclui só o que a carga criou e ninguém alterou. O que foi alterado depois fica como está (passa a ser da empresa); produto ou cadastro já usado em algo real é só inativado. Pede config.dados_exemplo ou config.empresa, e excluir em cada módulo. Só pela tela e pela API: o agente MCP não remove.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*remocaoOut, error) {
			out, err := s.Remover(ctx)
			return &remocaoOut{out}, httpapi.Err(ctx, err)
		})
}
