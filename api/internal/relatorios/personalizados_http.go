package relatorios

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
)

type PersonalizadoID struct {
	ID string `path:"id" doc:"Id do relatório personalizado"`
}

func idPersonalizado(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, apperr.NotFound("Relatório personalizado")
	}
	return id, nil
}

type PaginaPersonalizada struct {
	Page    int `query:"page" default:"1" minimum:"1"`
	PerPage int `query:"per_page" default:"100" minimum:"1" maximum:"500"`
}

func (s *Service) registrarPersonalizados(api huma.API) {
	sec := httpapi.Bearer
	tag := []string{"Relatórios personalizados"}
	op := func(id, method, path, resumo string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: resumo, Tags: tag, Security: sec, DefaultStatus: status}
	}
	huma.Register(api, op("listar-fontes-personalizados", http.MethodGet, "/relatorios-personalizados/fontes", "Fontes, colunas e filtros disponíveis para montar um relatório personalizado", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []FontePersonalizada }, error) {
			l, err := s.Fontes(ctx)
			return &struct{ Body []FontePersonalizada }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("listar-grupos-compartilhar-personalizados", http.MethodGet, "/relatorios-personalizados/grupos", "Grupos de acesso para compartilhar um relatório", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []GrupoCompartilhar }, error) {
			l, err := s.GruposParaCompartilhar(ctx)
			return &struct{ Body []GrupoCompartilhar }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("listar-relatorios-personalizados", http.MethodGet, "/relatorios-personalizados", "Relatórios personalizados salvos que o usuário pode abrir (os próprios e os compartilhados)", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []RelatorioPersonalizado }, error) {
			l, err := s.ListarPersonalizados(ctx)
			return &struct{ Body []RelatorioPersonalizado }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("criar-relatorio-personalizado", http.MethodPost, "/relatorios-personalizados", "Salvar um relatório personalizado", 201),
		func(ctx context.Context, in *struct{ Body PersonalizadoEntrada }) (*struct{ Body RelatorioPersonalizado }, error) {
			r, err := s.CriarPersonalizado(ctx, in.Body)
			return &struct{ Body RelatorioPersonalizado }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(op("gerar-previa-personalizado", http.MethodPost, "/relatorios-personalizados/gerar", "Gerar a prévia de uma receita ainda não salva", 200)),
		func(ctx context.Context, in *struct {
			PaginaPersonalizada
			Body PersonalizadoEntrada
		}) (*struct{ Body ResultadoPersonalizado }, error) {
			r, err := s.GerarDef(ctx, in.Body, in.Page, in.PerPage)
			return &struct{ Body ResultadoPersonalizado }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("pedir-exportacao-previa-personalizado", http.MethodPost, "/relatorios-personalizados/exportar/aprovacao", "Pedir aprovação para exportar uma receita ainda não salva", 204),
		func(ctx context.Context, in *struct {
			Body struct {
				Motivo  string               `json:"motivo" minLength:"1" maxLength:"300"`
				Receita PersonalizadoEntrada `json:"receita"`
			}
		}) (*struct{}, error) {
			_, _, err := s.ExportarDef(ctx, in.Body.Receita, "xlsx", Pedido{MotivoExportacao: in.Body.Motivo, pedirAprovacao: true})
			return nil, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("pedir-exportacao-personalizado", http.MethodPost, "/relatorios-personalizados/{id}/exportar/aprovacao", "Pedir aprovação para exportar um relatório personalizado salvo", 204),
		func(ctx context.Context, in *struct {
			PersonalizadoID
			Body struct {
				Motivo string `json:"motivo" minLength:"1" maxLength:"300"`
			}
		}) (*struct{}, error) {
			id, err := idPersonalizado(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			_, _, err = s.ExportarPersonalizado(ctx, id, "xlsx", Pedido{MotivoExportacao: in.Body.Motivo, pedirAprovacao: true})
			return nil, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(op("autorizar-impressao-personalizado", http.MethodPost, "/relatorios-personalizados/impressao", "Autorizar a impressão pela tela do relatório que está montado (motivo, aprovação e identificação)", 200)),
		func(ctx context.Context, in *struct {
			Motivo string `header:"X-Motivo-Exportacao" maxLength:"3605"`
			Body   PersonalizadoEntrada
		}) (*struct{ Body ImpressaoAutorizada }, error) {
			r, err := s.AutorizarImpressaoDef(ctx, in.Body, Pedido{MotivoExportacao: in.Motivo})
			return &struct{ Body ImpressaoAutorizada }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(op("exportar-previa-personalizado", http.MethodPost, "/relatorios-personalizados/exportar", "Exportar uma receita ainda não salva (xlsx ou csv)", 200)),
		func(ctx context.Context, in *struct {
			Motivo  string `header:"X-Motivo-Exportacao" maxLength:"3605"`
			Formato string `query:"formato" enum:"xlsx,csv" default:"xlsx"`
			Body    PersonalizadoEntrada
		}) (*httpapi.FileOutput, error) {
			b, nome, err := s.ExportarDef(ctx, in.Body, in.Formato, Pedido{MotivoExportacao: in.Motivo})
			return arquivoPersonalizado(ctx, b, nome, in.Formato, err)
		})
	huma.Register(api, op("obter-relatorio-personalizado", http.MethodGet, "/relatorios-personalizados/{id}", "Ver a receita de um relatório personalizado", 0),
		func(ctx context.Context, in *PersonalizadoID) (*struct{ Body RelatorioPersonalizado }, error) {
			id, err := idPersonalizado(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			r, err := s.ObterPersonalizado(ctx, id)
			return &struct{ Body RelatorioPersonalizado }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("atualizar-relatorio-personalizado", http.MethodPut, "/relatorios-personalizados/{id}", "Alterar um relatório personalizado (somente o autor)", 0),
		func(ctx context.Context, in *struct {
			PersonalizadoID
			Body PersonalizadoEntrada
		}) (*struct{ Body RelatorioPersonalizado }, error) {
			id, err := idPersonalizado(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			r, err := s.AtualizarPersonalizado(ctx, id, in.Body)
			return &struct{ Body RelatorioPersonalizado }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("excluir-relatorio-personalizado", http.MethodDelete, "/relatorios-personalizados/{id}", "Excluir um relatório personalizado (somente o autor)", 204),
		func(ctx context.Context, in *PersonalizadoID) (*struct{}, error) {
			id, err := idPersonalizado(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return nil, httpapi.Err(ctx, s.ExcluirPersonalizado(ctx, id))
		})
	huma.Register(api, op("duplicar-relatorio-personalizado", http.MethodPost, "/relatorios-personalizados/{id}/duplicar", "Copiar um relatório personalizado para o usuário (apenas do usuário)", 201),
		func(ctx context.Context, in *PersonalizadoID) (*struct{ Body RelatorioPersonalizado }, error) {
			id, err := idPersonalizado(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			r, err := s.DuplicarPersonalizado(ctx, id)
			return &struct{ Body RelatorioPersonalizado }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("gerar-relatorio-personalizado", http.MethodGet, "/relatorios-personalizados/{id}/gerar", "Abrir um relatório personalizado salvo (executa a fonte com as permissões de quem abre)", 0),
		func(ctx context.Context, in *struct {
			PersonalizadoID
			PaginaPersonalizada
		}) (*struct{ Body ResultadoPersonalizado }, error) {
			id, err := idPersonalizado(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			r, err := s.GerarPersonalizado(ctx, id, in.Page, in.PerPage)
			return &struct{ Body ResultadoPersonalizado }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("exportar-relatorio-personalizado", http.MethodGet, "/relatorios-personalizados/{id}/exportar", "Exportar um relatório personalizado salvo (xlsx ou csv)", 0),
		func(ctx context.Context, in *struct {
			PersonalizadoID
			Motivo  string `header:"X-Motivo-Exportacao" maxLength:"3605"`
			Formato string `query:"formato" enum:"xlsx,csv" default:"xlsx"`
		}) (*httpapi.FileOutput, error) {
			id, err := idPersonalizado(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			b, nome, err := s.ExportarPersonalizado(ctx, id, in.Formato, Pedido{MotivoExportacao: in.Motivo})
			return arquivoPersonalizado(ctx, b, nome, in.Formato, err)
		})
}

func arquivoPersonalizado(ctx context.Context, b []byte, nome, formato string, err error) (*httpapi.FileOutput, error) {
	if err != nil {
		return nil, httpapi.Err(ctx, err)
	}
	mime := xlsxMime
	if formato == "csv" {
		mime = "text/csv; charset=utf-8"
	}
	return &httpapi.FileOutput{ContentType: mime, ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
}
