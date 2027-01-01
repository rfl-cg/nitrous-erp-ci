package migracao

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type ConferenciaOut struct{ Body Conferencia }

type FiltroConferencias struct {
	httpapi.ListParams
	ExecucaoID string `query:"execucao_id" format:"uuid" doc:"Apenas as conferências desta execução"`
	Estado     string `query:"estado" enum:"ok,diferenca," doc:"Vazio: todas. Ordenação: criado_em (padrão, mais recente primeiro) ou diferencas"`
}

type RelatorioConferenciaIn struct {
	ID      string `path:"id" format:"uuid"`
	Formato string `query:"formato" enum:"pdf,csv" default:"pdf" doc:"pdf ou csv"`
}

func (s *Service) registrarConferencia(api huma.API, op func(id, method, path, summary string) huma.Operation) {
	huma.Register(api, op("conferir-migracao-gestaoclick-api", http.MethodPost, "/conferencias", "Conferir a migração: compara os totais e os valores da origem com o Nitrous (a última execução concluída, se não informada)"),
		func(ctx context.Context, in *struct{ Body ConferirInput }) (*ConferenciaOut, error) {
			c, err := s.Conferir(ctx, in.Body.ExecucaoID)
			return &ConferenciaOut{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("listar-conferencias-migracao-gestaoclick-api", http.MethodGet, "/conferencias", "Histórico das conferências da migração (sem as linhas)"),
		func(ctx context.Context, in *FiltroConferencias) (*httpapi.PageOutput[Conferencia], error) {
			p, err := s.ListarConferencias(ctx, *in)
			return &httpapi.PageOutput[Conferencia]{Body: p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("obter-conferencia-migracao-gestaoclick-api", http.MethodGet, "/conferencias/{id}", "Ver uma conferência com todas as linhas e os registros que divergem"),
		func(ctx context.Context, in *httpapi.IDPath) (*ConferenciaOut, error) {
			c, err := s.ObterConferencia(ctx, uuid.MustParse(in.ID))
			return &ConferenciaOut{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("relatorio-conferencia-migracao-gestaoclick-api", http.MethodGet, "/conferencias/{id}/relatorio", "Baixar o relatório da conferência (PDF ou CSV)"),
		func(ctx context.Context, in *RelatorioConferenciaIn) (*httpapi.FileOutput, error) {
			b, tipo, nome, err := s.RelatorioConferencia(ctx, uuid.MustParse(in.ID), in.Formato)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &httpapi.FileOutput{ContentType: tipo, ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
		})
	o := op("reprocessar-conferencia-migracao-gestaoclick-api", http.MethodPost, "/conferencias/{id}/reprocessar", "Reprocessar só os recursos com diferença (remove do mapa o que não existe mais no Nitrous e executa a migração novamente para esses recursos)")
	o.DefaultStatus = 202
	huma.Register(api, o, func(ctx context.Context, in *httpapi.IDPath) (*ExecucaoGCOut, error) {
		x, err := s.ReprocessarConferencia(ctx, uuid.MustParse(in.ID))
		return &ExecucaoGCOut{x}, httpapi.Err(ctx, err)
	})
}
