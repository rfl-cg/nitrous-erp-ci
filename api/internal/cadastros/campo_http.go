package cadastros

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

func (s *Service) registrarCampo(api huma.API) {
	sec := httpapi.Bearer
	tag := []string{"Cadastros: Clientes"}
	huma.Register(api, huma.Operation{OperationID: "clientes-campo", Method: http.MethodGet, Path: "/campo/clientes", Summary: "Clientes para vender em campo (delta para o cache offline)", Tags: tag, Security: sec},
		func(ctx context.Context, in *FiltroClientesCampo) (*struct{ Body ClientesCampo }, error) {
			c, err := s.ObterClientesCampo(ctx, *in)
			return &struct{ Body ClientesCampo }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, idempotencia.Marcar(huma.Operation{OperationID: "cadastrar-cliente-campo", Method: http.MethodPost, Path: "/campo/clientes", Summary: "Cadastrar o cliente registrado sem conexão: confere o CPF/CNPJ e, se já existir, devolve o cadastro existente em vez de criar", Tags: tag, Security: sec}),
		func(ctx context.Context, in *struct{ Body ClienteCampoInput }) (*struct{ Body ClienteCampoResultado }, error) {
			r, err := s.CadastrarClienteCampo(ctx, in.Body)
			return &struct{ Body ClienteCampoResultado }{r}, httpapi.Err(ctx, err)
		})
}
