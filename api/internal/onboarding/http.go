package onboarding

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

type statusOut struct{ Body StatusOnboarding }

// Register publica as rotas do «Configurar o Nitrous». Chamam o mesmo service da ferramenta MCP.
func (s *Service) Register(api huma.API) {
	tag := []string{"Configuração inicial"}
	huma.Register(api, huma.Operation{OperationID: "ler-onboarding", Method: "GET", Path: "/onboarding", Summary: "Ver o andamento da configuração inicial",
		Description: "Passos com o estado efetivo (marcado ou calculado dos dados), a porcentagem e onde a pessoa parou. Vale em qualquer aparelho.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*statusOut, error) {
			out, err := s.Status(ctx)
			return &statusOut{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "marcar-passo-onboarding", Method: "PUT", Path: "/onboarding/passos/{passo}", Summary: "Marcar um passo da configuração (feito, pulado ou pendente)",
		Description: "PassoOnboarding da empresa exige config.empresa e aplica-se a todos; foto, proteger, bolso e tour aplicam-se apenas ao usuário que marcou. convidado encerra o fluxo curto do convite (pulado marca as etapas pendentes como puladas).", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			PassoOnboarding string `path:"passo" enum:"ola,cnpj,segmento,lojas,marca,dados,receber,notas,equipe,conectar,foto,proteger,bolso,tour,pronto,convidado"`
			Body            struct {
				Estado string `json:"estado" enum:"feito,pulado,pendente"`
			}
		}) (*statusOut, error) {
			out, err := s.MarcarPasso(ctx, in.PassoOnboarding, in.Body.Estado)
			return &statusOut{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "definir-segmentos-onboarding", Method: "PUT", Path: "/onboarding/segmentos", Summary: "Definir os ramos de venda da empresa",
		Description: "Os ramos apenas reordenam e sugerem (dock, formas de pagamento, grupos de acesso); nada fica oculto. Exige config.empresa.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body SegmentosOnboardingInput }) (*statusOut, error) {
			out, err := s.DefinirSegmentos(ctx, in.Body)
			return &statusOut{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "concluir-onboarding", Method: "POST", Path: "/onboarding/concluir", Summary: "Concluir ou deixar para depois a configuração inicial",
		Description: "concluir marca «Tudo pronto»; dispensar apenas leva ao Início. Também encerra o primeiro acesso antigo (POST /primeiro-acesso/encerrar), se ainda estiver pendente.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body ConcluirOnboardingInput }) (*statusOut, error) {
			out, err := s.Concluir(ctx, in.Body)
			return &statusOut{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "pular-tudo-onboarding", Method: "POST", Path: "/onboarding/pular-tudo", Summary: "Pular toda a configuração inicial",
		Description: "Marca como pulado o que ainda estava pendente (nada é perdido: é possível retomar depois) e dispensa o primeiro acesso.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*statusOut, error) {
			out, err := s.PularTudo(ctx)
			return &statusOut{out}, httpapi.Err(ctx, err)
		})
}
