package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type termosConsoleOut struct{ Body TermosConsole }

func (s *Service) registrarTermos(api huma.API) {
	huma.Register(api, opDono("plataforma-termos", http.MethodGet, "/termos", "CD-46: versões dos termos e número de aceites"),
		func(ctx context.Context, _ *httpapi.Empty) (*termosConsoleOut, error) {
			v, err := s.TermosDoConsole(ctx)
			return &termosConsoleOut{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-termos-publicar", http.MethodPost, "/termos", "CD-46: publicar uma nova versão dos termos (com motivo)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body PublicarTermosEntrada }) (*termosConsoleOut, error) {
			v, err := s.PublicarTermos(ctx, in.Body)
			return &termosConsoleOut{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-termos-retirar", http.MethodPost, "/termos/{id}/retirar", "CD-46: retirar uma versão publicada (com motivo)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RetirarTermosEntrada
		}) (*termosConsoleOut, error) {
			v, err := s.RetirarTermos(ctx, uuid.MustParse(in.ID), in.Body.Motivo)
			return &termosConsoleOut{v}, httpapi.Err(ctx, err)
		})

	// ERP: a pessoa lê e aceita. Vale também com o teste vencido, em emergência e em aparelho ainda não confiável.
	tags := []string{"Termos de uso"}
	huma.Register(api, huma.Operation{OperationID: "termos-pendentes", Method: http.MethodGet, Path: "/termos/pendente", Summary: "Termos de uso que o usuário ainda não aceitou", Tags: tags, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body TermosPendentes }, error) {
			v, err := s.TermosPendentes(ctx)
			return &struct{ Body TermosPendentes }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "termos-aceitar", Method: http.MethodPost, Path: "/termos/{id}/aceitar", Summary: "Registrar o aceite da versão vigente", Tags: tags, Security: httpapi.Bearer,
		DefaultStatus: http.StatusNoContent, Metadata: map[string]any{httpapi.MetaAparelhoRestrito: true, httpapi.MetaSemGuardaLoja: true}}),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.AceitarTermos(ctx, uuid.MustParse(in.ID)))
		})
}
