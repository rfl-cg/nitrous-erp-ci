package seguranca

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

type listarIn struct {
	Tipo       string `query:"tipo" doc:"Chave do tipo de alerta. Vazio: todos"`
	Severidade string `query:"severidade" enum:"alta,media,baixa," doc:"Vazio: todas"`
	De         string `query:"de" doc:"AAAA-MM-DD (Brasília)"`
	Ate        string `query:"ate" doc:"AAAA-MM-DD, inclusive"`
	Page       int    `query:"page" default:"1" minimum:"1"`
	PerPage    int    `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Segurança"}
	huma.Register(api, huma.Operation{OperationID: "listar-alertas-seguranca", Method: "GET", Path: "/seguranca/alertas", Summary: "Listar os alertas de segurança da empresa",
		Description: "Tentativas de invasão e mudanças sensíveis, mais recentes primeiro. Mantidos por 90 dias; o IP é mascarado.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *listarIn) (*struct{ Body AlertasSegurancaPagina }, error) {
			out, err := s.Listar(ctx, Filtro{Tipo: in.Tipo, Severidade: in.Severidade, De: in.De, Ate: in.Ate, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body AlertasSegurancaPagina }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "ler-config-seguranca", Method: "GET", Path: "/config/seguranca", Summary: "Consultar quais alertas de segurança a empresa recebe e seus destinatários", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body ConfigSeguranca }, error) {
			out, err := s.LerConfig(ctx)
			return &struct{ Body ConfigSeguranca }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-config-seguranca", Method: "PUT", Path: "/config/seguranca", Summary: "Escolher os alertas de segurança e seus destinatários", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body ConfigSegurancaIn }) (*struct{ Body ConfigSeguranca }, error) {
			out, err := s.SalvarConfig(ctx, in.Body)
			return &struct{ Body ConfigSeguranca }{out}, httpapi.Err(ctx, err)
		})
	s.registrarTrilha(api)     // PERM-27
	s.registrarEmergencia(api) // PERM-26
	s.registrarAnomalias(api)  // PERM-28
}
