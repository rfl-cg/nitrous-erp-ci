package cupons

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
)

// PreviaCupomEntrada é o que a tela de cadastro manda para conferir um cupom antes de criar a conta.
type PreviaCupomEntrada struct {
	Codigo string `json:"codigo" maxLength:"64" doc:"Código do cupom"`
	Plano  string `json:"plano,omitempty" maxLength:"32" doc:"Plano escolhido no cadastro"`
	Ciclo  string `json:"ciclo,omitempty" enum:"mensal,anual," doc:"Ciclo escolhido no cadastro"`
	CNPJ   string `json:"cnpj,omitempty" maxLength:"20"`
}

// Register expõe as rotas públicas dos cupons.
func (s *Service) Register(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "conferir-cupom", Method: http.MethodPost, Path: "/auth/cupom", Summary: "Conferir um cupom do Nitrous antes do cadastro",
		Description: "Público. Não reserva o uso. Cupom inexistente, vencido, pausado, esgotado ou de outro plano têm a mesma resposta; cinco códigos errados levam a 429.", Tags: []string{"Autenticação"}},
		func(ctx context.Context, in *struct{ Body PreviaCupomEntrada }) (*struct{ Body iam.BeneficioCupom }, error) {
			b, err := s.Previa(ctx, authctx.IP(ctx), in.Body.Codigo, in.Body.Plano, in.Body.Ciclo, in.Body.CNPJ)
			return &struct{ Body iam.BeneficioCupom }{b}, httpapi.Err(ctx, err)
		})
}
