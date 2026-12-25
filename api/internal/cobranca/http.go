package cobranca

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
)

// Register põe a régua de cobrança na API (Financeiro: Cobrança). O MCP chama os mesmos métodos do Service.
func (s *Service) Register(api huma.API) {
	tag := []string{"Financeiro: Cobrança"}
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: tag, Security: httpapi.Bearer}
	}
	huma.Register(api, op("ler-cobranca-config", "GET", "/financeiro/cobranca/config", "Consultar multa, juros e a régua de cobrança"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[ConfigCobranca], error) {
			resultado, err := s.Ler(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("salvar-cobranca-config", "PUT", "/financeiro/cobranca/config", "Salvar as alterações de lojas e da régua de cobrança em conjunto"),
		func(ctx context.Context, in *httpapi.Corpo[AlteracoesCobranca]) (*httpapi.Corpo[struct{}], error) {
			return httpapi.Ok(ctx, struct{}{}, s.SalvarConfig(ctx, in.Body))
		})
	huma.Register(api, op("salvar-cobranca-loja", "PUT", "/financeiro/cobranca/lojas/{id}", "Salvar multa, juros e régua de uma loja"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EntradaLoja
		}) (*httpapi.Corpo[ConfigLoja], error) {
			resultado, err := s.SalvarLoja(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("salvar-cobranca-passos", "PUT", "/financeiro/cobranca/passos", "Substituir os passos da régua de cobrança"),
		func(ctx context.Context, in *httpapi.Corpo[EntradaPassos]) (*httpapi.Corpo[[]Passo], error) {
			resultado, err := s.SalvarPassos(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("sugerir-encargos-cobranca", "GET", "/financeiro/cobranca/contas/{id}/encargos", "Sugerir multa e juros de atraso de uma conta a receber"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Data  string `query:"data" required:"false" doc:"AAAA-MM-DD. Vazio = hoje"`
			Valor string `query:"valor" required:"false" doc:"Quanto da conta será pago. Vazio = o saldo"`
		}) (*httpapi.Corpo[Encargos], error) {
			resultado, err := s.Encargos(ctx, uuid.MustParse(in.ID), in.Data, in.Valor)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("ver-cobranca-conta", "GET", "/financeiro/cobranca/contas/{id}", "Ver a cobrança de uma conta a receber (histórico, mensagem e link do WhatsApp)"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CobrancaConta], error) {
			resultado, err := s.Conta(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("registrar-contato-cobranca", "POST", "/financeiro/cobranca/contas/{id}/contatos", "Registrar um contato de cobrança feito por uma pessoa"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EntradaContato
		}) (*httpapi.Corpo[Envio], error) {
			resultado, err := s.RegistrarContato(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("sair-cobranca-cliente", "PUT", "/financeiro/cobranca/clientes/{id}/saida", "Tirar o cliente da cobrança automática, ou colocá-lo de volta"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body struct {
				edicao.Precondicao
				Sair   bool   `json:"sair" doc:"true: não recebe mais e-mail da régua; false: volta a receber"`
				Motivo string `json:"motivo,omitempty" required:"false" maxLength:"300"`
			}
		}) (*struct{ Body struct{} }, error) {
			return &struct{ Body struct{} }{}, httpapi.Err(ctx, s.SairDaCobranca(ctx, uuid.MustParse(in.ID), in.Body.Sair, in.Body.Motivo, in.Body.Versao))
		})
}
