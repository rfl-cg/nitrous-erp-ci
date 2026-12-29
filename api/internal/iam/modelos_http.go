package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
)

// registrarModelos expõe os modelos de grupo, a atualização por modelo e a exportação e importação (PERM-23). Tudo exige config.grupos.
func (s *Service) registrarModelos(api huma.API) {
	tag := []string{"Configurações"}
	meta := acesso.Declarar(nil, acaoAdministrarGrupo)
	huma.Register(api, huma.Operation{OperationID: "listar-modelos-grupo", Method: http.MethodGet, Path: "/acesso/modelos", Summary: "Modelos de grupo do sistema e os grupos da empresa que vieram deles", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []ModeloGrupo }, error) {
			l, err := s.ListarModelos(ctx)
			return &struct{ Body []ModeloGrupo }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "instanciar-modelo-grupo", Method: http.MethodPost, Path: "/acesso/modelos/{chave}/instanciar", Summary: "Criar um grupo da empresa a partir de um modelo", Tags: tag, Security: httpapi.Bearer, Metadata: meta, DefaultStatus: 201,
		Description: "Copia o modelo sem vínculo vivo. O usuário só concede o que possui (403 caso contrário)."},
		func(ctx context.Context, in *struct {
			Chave string `path:"chave" maxLength:"60"`
			Body  ModeloInstanciarInput
		}) (*struct{ Body Grupo }, error) {
			g, err := s.InstanciarModelo(ctx, in.Chave, in.Body)
			return &struct{ Body Grupo }{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "atualizar-grupo-do-modelo", Method: http.MethodPost, Path: "/acesso/modelos/grupos/{id}/atualizar", Summary: "Aceitar, item a item, o que o modelo ganhou", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ModeloAtualizarInput
		}) (*struct{ Body Grupo }, error) {
			g, err := s.AtualizarGrupoDoModelo(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body Grupo }{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "exportar-politica", Method: http.MethodGet, Path: "/acesso/modelos/exportar", Summary: "Exportar grupos em JSON (nitrous.politica/v1)", Tags: tag, Security: httpapi.Bearer, Metadata: meta,
		Description: "Sem grupo_id, exporta todos os que não são de sistema. O arquivo leva chaves do catálogo, nunca ids de pessoas."},
		func(ctx context.Context, in *struct {
			GrupoID []string `query:"grupo_id" maxItems:"200" format:"uuid"`
		}) (*struct{ Body PoliticaExportada }, error) {
			ids := make([]uuid.UUID, 0, len(in.GrupoID))
			for _, x := range in.GrupoID {
				id, err := uuid.Parse(x)
				if err != nil {
					return nil, httpapi.Err(ctx, apperr.Invalid(map[string]string{"grupo_id": "Id de grupo inválido."}))
				}
				ids = append(ids, id)
			}
			e, err := s.ExportarPolitica(ctx, ids)
			return &struct{ Body PoliticaExportada }{e}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "importar-politica", Method: http.MethodPost, Path: "/acesso/modelos/importar", Summary: "Importar grupos de um arquivo nitrous.politica/v1 (ou apenas ver a prévia)", Tags: tag, Security: httpapi.Bearer, Metadata: meta,
		Description: "422 lista todas as chaves desconhecidas; 403 se o arquivo concede mais do que o importador possui. Tudo ou nada."},
		func(ctx context.Context, in *struct{ Body PoliticaImportacaoInput }) (*struct{ Body PoliticaImportacao }, error) {
			r, err := s.ImportarPolitica(ctx, in.Body)
			return &struct{ Body PoliticaImportacao }{r}, httpapi.Err(ctx, err)
		})
}
