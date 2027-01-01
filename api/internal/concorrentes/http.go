package concorrentes

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type MonitorNomeIn struct {
	Nome  string `json:"nome" maxLength:"120"`
	Ativo *bool  `json:"ativo,omitempty" required:"false" doc:"Só na edição; vazio mantém ativado"`
}

type MonitorTetoIn struct {
	TetoDiarioMicroUSD int64 `json:"teto_diario_microusd" minimum:"0" maximum:"1000000000" doc:"Teto diário de gasto de IA, em micro-dólares (1 US$ = 1.000.000). Zero desativa a leitura por IA"`
}

type MonitorLigarIn struct {
	ItemID *uuid.UUID `json:"item_id,omitempty" required:"false" doc:"Vazio remove o vínculo"`
}

// MonitorIDPath é o {id} da rota (exportado: o Huma não preenche campos de tipo embutido não exportado).
type MonitorIDPath struct {
	ID uuid.UUID `path:"id"`
}

type uploadPagina struct {
	RawBody huma.MultipartFormFiles[struct {
		Arquivo huma.FormFile `form:"arquivo" required:"true"`
	}]
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Preços dos concorrentes"}
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/precos-concorrentes" + path, Summary: summary, Tags: tag, Security: httpapi.Bearer}
	}

	huma.Register(api, op("listar-concorrentes", http.MethodGet, "/empresas", "Listar os concorrentes monitorados"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []MonitorEmpresa }, error) {
			v, err := s.ListarEmpresas(ctx)
			return &struct{ Body []MonitorEmpresa }{v}, httpapi.Err(ctx, err)
		})
	creat := op("criar-concorrente", http.MethodPost, "/empresas", "Cadastrar um concorrente")
	creat.DefaultStatus = 201
	huma.Register(api, creat, func(ctx context.Context, in *struct{ Body MonitorNomeIn }) (*struct{ Body MonitorEmpresa }, error) {
		v, err := s.CriarEmpresa(ctx, in.Body.Nome)
		return &struct{ Body MonitorEmpresa }{v}, httpapi.Err(ctx, err)
	})
	huma.Register(api, op("editar-concorrente", http.MethodPut, "/empresas/{id}", "Renomear, ativar ou desativar um concorrente"),
		func(ctx context.Context, in *struct {
			MonitorIDPath
			Body MonitorNomeIn
		}) (*struct{ Body MonitorEmpresa }, error) {
			ativo := in.Body.Ativo == nil || *in.Body.Ativo
			v, err := s.EditarEmpresa(ctx, in.ID, in.Body.Nome, ativo)
			return &struct{ Body MonitorEmpresa }{v}, httpapi.Err(ctx, err)
		})

	huma.Register(api, op("gasto-ia-concorrentes", http.MethodGet, "/gasto", "Gasto de IA de hoje e do mês contra o teto diário"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body MonitorGasto }, error) {
			v, err := s.Gasto(ctx)
			return &struct{ Body MonitorGasto }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("definir-teto-ia-concorrentes", http.MethodPut, "/gasto/teto", "Definir o teto diário de gasto de IA do monitor"),
		func(ctx context.Context, in *struct{ Body MonitorTetoIn }) (*struct{ Body MonitorGasto }, error) {
			v, err := s.DefinirTeto(ctx, in.Body.TetoDiarioMicroUSD)
			return &struct{ Body MonitorGasto }{v}, httpapi.Err(ctx, err)
		})

	huma.Register(api, op("listar-envios-concorrentes", http.MethodGet, "/envios", "Listar os envios de encarte e o gasto do mês"),
		func(ctx context.Context, in *struct {
			EmpresaID uuid.UUID `query:"empresa_id" doc:"Só os envios deste concorrente"`
			Page      int       `query:"page" default:"1" minimum:"1"`
			PerPage   int       `query:"per_page" default:"25" minimum:"1" maximum:"100"`
		}) (*struct{ Body MonitorEnviosPagina }, error) {
			v, err := s.ListarEnvios(ctx, in.EmpresaID, in.Page, in.PerPage)
			return &struct{ Body MonitorEnviosPagina }{v}, httpapi.Err(ctx, err)
		})
	cria := op("criar-envio-concorrente", http.MethodPost, "/envios", "Abrir um envio de encarte (rascunho)")
	cria.DefaultStatus = 201
	huma.Register(api, cria, func(ctx context.Context, in *struct{ Body MonitorEnvioIn }) (*struct{ Body MonitorEnvio }, error) {
		v, err := s.CriarEnvio(ctx, in.Body)
		return &struct{ Body MonitorEnvio }{v}, httpapi.Err(ctx, err)
	})
	huma.Register(api, op("obter-envio-concorrente", http.MethodGet, "/envios/{id}", "Ver um envio (com as linhas à espera de conferência)"),
		func(ctx context.Context, in *MonitorIDPath) (*struct{ Body MonitorEnvio }, error) {
			v, err := s.Envio(ctx, in.ID)
			return &struct{ Body MonitorEnvio }{v}, httpapi.Err(ctx, err)
		})
	del := op("excluir-envio-concorrente", http.MethodDelete, "/envios/{id}", "Excluir um envio e os preços que ele gravou")
	del.DefaultStatus = 204
	huma.Register(api, del, func(ctx context.Context, in *MonitorIDPath) (*struct{}, error) {
		return nil, httpapi.Err(ctx, s.Excluir(ctx, in.ID))
	})
	pg := op("anexar-pagina-concorrente", http.MethodPost, "/envios/{id}/paginas", "Anexar uma página (foto, print ou PDF) ao envio")
	pg.MaxBodyBytes = maxArquivo + 1<<20
	pg.DefaultStatus = 201
	huma.Register(api, pg, func(ctx context.Context, in *struct {
		MonitorIDPath
		uploadPagina
	}) (*struct{ Body MonitorEnvio }, error) {
		f := in.RawBody.Data().Arquivo
		b, err := httpapi.LerUpload(f, maxArquivo)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		v, err := s.AnexarPagina(ctx, in.ID, f.Filename, b)
		return &struct{ Body MonitorEnvio }{v}, httpapi.Err(ctx, err)
	})
	huma.Register(api, op("obter-pagina-concorrente", http.MethodGet, "/envios/{id}/paginas/{ordem}", "Baixar uma página do encarte enviado"),
		func(ctx context.Context, in *struct {
			MonitorIDPath
			Ordem int `path:"ordem" minimum:"1"`
		}) (*httpapi.ArquivoOut, error) {
			b, mime, err := s.Pagina(ctx, in.ID, in.Ordem)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			disp := httpapi.Disposicao("inline", "encarte")
			if mime == "application/pdf" {
				disp = httpapi.Disposicao("attachment", "encarte.pdf")
			}
			return &httpapi.ArquivoOut{ContentType: mime, ContentDisposition: disp, CacheControl: "private, no-store", ReferrerPolicy: "no-referrer",
				CSP: "default-src 'none'; img-src 'self' data:; sandbox", NoSniff: "nosniff", Body: b}, nil
		})
	huma.Register(api, op("ler-envio-concorrente", http.MethodPost, "/envios/{id}/ler", "Ler o encarte com a IA (nada é gravado antes da conferência)"),
		func(ctx context.Context, in *MonitorIDPath) (*struct{ Body MonitorEnvio }, error) {
			v, err := s.Ler(ctx, in.ID)
			return &struct{ Body MonitorEnvio }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("gravar-envio-concorrente", http.MethodPost, "/envios/{id}/gravar", "Gravar as linhas conferidas como preços"),
		func(ctx context.Context, in *struct {
			MonitorIDPath
			Body MonitorGravarIn
		}) (*struct{ Body MonitorEnvio }, error) {
			v, err := s.Gravar(ctx, in.ID, in.Body)
			return &struct{ Body MonitorEnvio }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("descartar-envio-concorrente", http.MethodPost, "/envios/{id}/descartar", "Descartar o envio sem gravar preço"),
		func(ctx context.Context, in *MonitorIDPath) (*struct{ Body MonitorEnvio }, error) {
			v, err := s.Descartar(ctx, in.ID)
			return &struct{ Body MonitorEnvio }{v}, httpapi.Err(ctx, err)
		})

	huma.Register(api, op("comparar-precos-concorrentes", http.MethodGet, "/itens", "Nosso preço contra o menor preço dos concorrentes, por item"),
		func(ctx context.Context, in *struct {
			Busca     string `query:"busca"`
			MaisCaros bool   `query:"mais_caros" doc:"Somente onde o nosso preço é maior"`
			Page      int    `query:"page" default:"1" minimum:"1"`
			PerPage   int    `query:"per_page" default:"25" minimum:"1" maximum:"200"`
		}) (*struct{ Body MonitorComparadosPagina }, error) {
			v, err := s.Comparados(ctx, FiltroComparados{Busca: in.Busca, MaisCaros: in.MaisCaros, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body MonitorComparadosPagina }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("ranking-preco-concorrentes", http.MethodGet, "/itens/{id}", "Top-3 dos concorrentes, últimos preços e histórico de um item"),
		func(ctx context.Context, in *MonitorIDPath) (*struct{ Body MonitorRanking }, error) {
			v, err := s.Ranking(ctx, in.ID)
			return &struct{ Body MonitorRanking }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("listar-produtos-sem-ligacao-concorrentes", http.MethodGet, "/sem-ligacao", "Produtos de concorrentes ainda não vinculados a um item do cadastro"),
		func(ctx context.Context, in *struct {
			Busca   string `query:"busca"`
			Page    int    `query:"page" default:"1" minimum:"1"`
			PerPage int    `query:"per_page" default:"25" minimum:"1" maximum:"200"`
		}) (*struct{ Body MonitorSemLigacaoPagina }, error) {
			v, err := s.SemLigacao(ctx, in.Busca, in.Page, in.PerPage)
			return &struct{ Body MonitorSemLigacaoPagina }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("ligar-produto-concorrente", http.MethodPut, "/produtos/{id}/item", "Vincular (ou desvincular) um produto de concorrente a um item do cadastro"),
		func(ctx context.Context, in *struct {
			MonitorIDPath
			Body MonitorLigarIn
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.LigarProduto(ctx, in.ID, in.Body.ItemID))
		})
}
