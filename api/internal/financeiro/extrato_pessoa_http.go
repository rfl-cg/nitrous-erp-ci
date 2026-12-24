package financeiro

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarExtratoPessoa expõe o extrato do cliente e do fornecedor (CAD-03): JSON, arquivo (PDF ou CSV) e envio por e-mail.
func (s *Service) registrarExtratoPessoa(api huma.API) {
	tag := []string{"Cadastros: Extrato da pessoa"}
	sec := httpapi.Bearer
	huma.Register(api, huma.Operation{OperationID: "extrato-pessoa", Method: http.MethodGet, Path: "/pessoas/{id}/extrato", Summary: "Extrato do cliente ou do fornecedor no período (contas, baixas, saldo, vencido e limite)", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			ExtratoPessoaInput
		}) (*httpapi.Corpo[ExtratoPessoa], error) {
			r, err := s.ExtratoDaPessoa(ctx, uuid.MustParse(in.ID), in.ExtratoPessoaInput)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, huma.Operation{OperationID: "extrato-pessoa-arquivo", Method: http.MethodGet, Path: "/pessoas/{id}/extrato/arquivo", Summary: "Baixar o extrato em PDF ou CSV", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			ExtratoPessoaInput
			Formato string `query:"formato" enum:"pdf,csv" default:"pdf"`
		}) (*httpapi.FileOutput, error) {
			b, nome, mime, err := s.ExtratoArquivo(ctx, uuid.MustParse(in.ID), in.ExtratoPessoaInput, in.Formato)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &httpapi.FileOutput{ContentType: mime, ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
		})
	huma.Register(api, huma.Operation{OperationID: "extrato-pessoa-email", Method: http.MethodPost, Path: "/pessoas/{id}/extrato/email", Summary: "Enviar o extrato em PDF por e-mail (até 5 por hora por cadastro)", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EnvioExtratoInput
		}) (*httpapi.Corpo[EnvioExtrato], error) {
			r, err := s.EnviarExtratoPessoa(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
}
