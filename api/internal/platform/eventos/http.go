package eventos

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type listarIn struct {
	Tipo       string `query:"tipo" doc:"Tipo completo (venda.criada) ou apenas o grupo (venda)"`
	Agregado   string `query:"agregado" doc:"Ex.: pedido, nota_fiscal, lancamento"`
	AgregadoID string `query:"agregado_id" format:"uuid"`
	Apos       int64  `query:"apos" minimum:"0" doc:"Apenas eventos com seq maior que este (leitura incremental)"`
	Page       int    `query:"page" default:"1" minimum:"1"`
	PerPage    int    `query:"per_page" default:"25" minimum:"1" maximum:"500"`
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Eventos"}
	huma.Register(api, huma.Operation{OperationID: "listar-eventos", Method: http.MethodGet, Path: "/eventos", Summary: "Listar eventos do sistema",
		Description: "Fatos de negócio publicados pelo sistema (venda criada, nota autorizada, pagamento baixado…), do mais novo para o mais antigo. Requer config.eventos.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *listarIn) (*struct{ Body PaginaEventos }, error) {
			f := Filtro{Tipo: in.Tipo, Agregado: in.Agregado, Apos: in.Apos, Page: in.Page, PerPage: in.PerPage}
			if in.AgregadoID != "" {
				id, err := uuid.Parse(in.AgregadoID)
				if err != nil {
					return nil, huma.Error422UnprocessableEntity("agregado_id inválido")
				}
				f.AgregadoID = id
			}
			p, err := s.Listar(ctx, f)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &struct{ Body PaginaEventos }{p}, nil
		})
	huma.Register(api, huma.Operation{OperationID: "catalogo-de-eventos", Method: http.MethodGet, Path: "/eventos/catalogo", Summary: "Catálogo de tipos de evento",
		Description: "Todos os tipos que o sistema publica, com agregado, versão do formato e campos da carga. Requer config.eventos.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []TipoEvento }, error) {
			t, err := s.Tipos(ctx)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &struct{ Body []TipoEvento }{t}, nil
		})
}
