package prospeccao

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

const base = "/campo/prospeccoes"

type idPath struct {
	ID uuid.UUID `path:"id"`
}
type situacaoIn struct {
	ID   uuid.UUID `path:"id"`
	Body SituacaoProspeccaoInput
}
type encaminharIn struct {
	ID   uuid.UUID `path:"id"`
	Body EncaminharProspeccao
}
type converterIn struct {
	ID   uuid.UUID `path:"id"`
	Body cadastros.PessoaInput
}

type MapaProspeccao struct {
	TilesURL   string   `json:"tiles_url"`
	PMTilesURL string   `json:"pmtiles_url"`
	Atribuicao string   `json:"atribuicao"`
	Ramos      []string `json:"ramos"`
}

type SituacaoProspeccaoInput struct {
	Acao string `json:"acao" enum:"visita,sem_interesse,reaberta"`
}

func (s *Service) Register(api huma.API) {
	op := func(id, method, sufixo, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: base + sufixo, Summary: summary, Tags: []string{"Prospecção"}, Security: httpapi.Bearer, MaxBodyBytes: 600000}
	}
	huma.Register(api, op("listar-prospeccoes", http.MethodGet, "", "Listar prospecções de todas as lojas da empresa"), func(ctx context.Context, in *FiltroProspeccao) (*httpapi.Corpo[httpapi.Page[Prospeccao]], error) {
		v, err := s.Listar(ctx, *in)
		return httpapi.Ok(ctx, v, err)
	})
	huma.Register(api, op("criar-prospeccao", http.MethodPost, "", "Registrar a prospecção com foto e coordenadas"), func(ctx context.Context, in *httpapi.Corpo[ProspeccaoInput]) (*httpapi.Corpo[Prospeccao], error) {
		v, err := s.Criar(ctx, in.Body)
		return httpapi.Ok(ctx, v, err)
	})
	huma.Register(api, op("ler-fachada-prospeccao", http.MethodPost, "/ler-fachada", "Sugerir nome, telefone, CNPJ e ramo lendo a foto da fachada por IA (nada é gravado)"), func(ctx context.Context, in *httpapi.Corpo[FachadaInput]) (*httpapi.Corpo[FachadaLida], error) {
		v, err := s.LerFachada(ctx, in.Body)
		return httpapi.Ok(ctx, v, err)
	})
	huma.Register(api, op("prospeccoes-proximas", http.MethodGet, "/proximas", "Conferir prospecções a até 50 m do ponto"), func(ctx context.Context, in *struct {
		Lat float64 `query:"lat" required:"true"`
		Lng float64 `query:"lng" required:"true"`
	}) (*httpapi.Corpo[[]Prospeccao], error) {
		v, err := s.Proximas(ctx, in.Lat, in.Lng)
		return httpapi.Ok(ctx, v, err)
	})
	huma.Register(api, op("mapa-prospeccao", http.MethodGet, "/mapa", "Obter configuração do mapa coletivo"), func(ctx context.Context, _ *struct{}) (*httpapi.Corpo[MapaProspeccao], error) {
		return httpapi.Ok(ctx, MapaProspeccao{TilesURL: s.tilesURL, PMTilesURL: s.pmtiles, Atribuicao: "© OpenStreetMap contributors", Ramos: Ramos}, perms.Require(ctx, PermVer))
	})
	huma.Register(api, op("vendedores-prospeccao", http.MethodGet, "/vendedores", "Listar vendedores para encaminhamento"), func(ctx context.Context, _ *struct{}) (*httpapi.Corpo[[]VendedorProspeccao], error) {
		v, err := s.Vendedores(ctx)
		return httpapi.Ok(ctx, v, err)
	})
	huma.Register(api, op("detalhe-prospeccao", http.MethodGet, "/{id}", "Obter ficha e histórico da prospecção"), func(ctx context.Context, in *idPath) (*httpapi.Corpo[ProspeccaoDetalhe], error) {
		v, err := s.Detalhe(ctx, in.ID)
		return httpapi.Ok(ctx, v, err)
	})
	huma.Register(api, op("foto-prospeccao", http.MethodGet, "/{id}/foto", "Obter a foto JPEG da fachada"), func(ctx context.Context, in *idPath) (*httpapi.ArquivoOut, error) {
		v, err := s.Foto(ctx, in.ID)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		return httpapi.Imagem("image/jpeg", v, httpapi.CacheNunca), nil
	})
	huma.Register(api, op("situacao-prospeccao", http.MethodPost, "/{id}/situacao", "Registrar visita, marcar sem interesse ou reabrir a prospecção"), func(ctx context.Context, in *situacaoIn) (*struct{}, error) {
		return nil, httpapi.Err(ctx, s.AtualizarSituacao(ctx, in.ID, in.Body.Acao))
	})
	huma.Register(api, op("encaminhar-prospeccao", http.MethodPost, "/{id}/encaminhar", "Atribuir a um vendedor e incluir na próxima rota"), func(ctx context.Context, in *encaminharIn) (*httpapi.Corpo[Prospeccao], error) {
		v, err := s.Encaminhar(ctx, in.ID, in.Body)
		return httpapi.Ok(ctx, v, err)
	})
	huma.Register(api, op("converter-prospeccao", http.MethodPost, "/{id}/cliente", "Criar um cliente da carteira do vendedor a partir da prospecção"), func(ctx context.Context, in *converterIn) (*httpapi.Corpo[cadastros.Pessoa], error) {
		v, err := s.Converter(ctx, in.ID, in.Body)
		return httpapi.Ok(ctx, v, err)
	})
	huma.Register(api, op("apagar-prospeccao", http.MethodDelete, "/{id}", "Apagar a prospecção, a foto e seu histórico (administrador)"), func(ctx context.Context, in *idPath) (*struct{}, error) {
		return nil, httpapi.Err(ctx, s.Apagar(ctx, in.ID))
	})
	s.registrarLeads(api)
}
