package prospeccao

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/httpapi"
)

const (
	baseLeads = base + "/leads"
	xlsxMime  = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
)

type LeadTokenPath struct {
	Token string `path:"token" minLength:"20" maxLength:"64" doc:"Link do formulário (opaco)"`
}

// publicoLeadOut leva os cabeçalhos das páginas públicas com link secreto: nada em cache, fora dos buscadores, sem referência.
type publicoLeadOut[T any] struct {
	CacheControl   string `header:"Cache-Control"`
	XRobotsTag     string `header:"X-Robots-Tag"`
	ReferrerPolicy string `header:"Referrer-Policy"`
	Body           T
}

func publicoLead[T any](v T) *publicoLeadOut[T] {
	return &publicoLeadOut[T]{CacheControl: "no-store", XRobotsTag: "noindex, nofollow", ReferrerPolicy: "no-referrer", Body: v}
}

type mapearLeadsIn struct {
	httpapi.IDPath
	Body struct {
		Mapeamento map[string]string `json:"mapeamento"`
	}
}

func (s *Service) registrarLeads(api huma.API) {
	op := func(id, method, caminho, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: baseLeads + caminho, Summary: summary, Tags: []string{"Prospecção"}, Security: httpapi.Bearer, MaxBodyBytes: 16 << 10}
	}
	huma.Register(api, op("config-leads", http.MethodGet, "/config", "Ver a configuração da entrada de leads"), func(ctx context.Context, _ *struct{}) (*httpapi.Corpo[ConfigLeads], error) {
		v, err := s.ConfigLeads(ctx)
		return httpapi.Ok(ctx, v, err)
	})
	huma.Register(api, op("salvar-config-leads", http.MethodPut, "/config", "Salvar a configuração da entrada de leads (administrador)"), func(ctx context.Context, in *httpapi.Corpo[ConfigLeadsEntrada]) (*httpapi.Corpo[ConfigLeads], error) {
		v, err := s.SalvarConfigLeads(ctx, in.Body)
		return httpapi.Ok(ctx, v, err)
	})
	huma.Register(api, op("gerar-link-leads", http.MethodPost, "/config/link", "Gerar o link do formulário público; o anterior é invalidado (administrador)"), func(ctx context.Context, _ *struct{}) (*httpapi.Corpo[LinkLeads], error) {
		v, err := s.GerarLinkLeads(ctx)
		return httpapi.Ok(ctx, v, err)
	})
	huma.Register(api, op("criar-lead", http.MethodPost, "", "Registrar um lead (mesma ficha da prospecção; vai ao vendedor da região)"), func(ctx context.Context, in *httpapi.Corpo[LeadInput]) (*httpapi.Corpo[ResultadoLead], error) {
		v, err := s.CriarLead(ctx, in.Body)
		return httpapi.Ok(ctx, v, err)
	})

	// importação por planilha (mesmo assistente de Cadastros e Itens)
	huma.Register(api, op("modelo-importacao-leads", http.MethodGet, "/importacoes/modelo", "Baixar a planilha modelo de leads"), func(ctx context.Context, _ *httpapi.Empty) (*httpapi.FileOutput, error) {
		b, nome, err := s.ModeloPlanilhaLeads(ctx)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		return &httpapi.FileOutput{ContentType: xlsxMime, ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
	})
	o := op("iniciar-importacao-leads", http.MethodPost, "/importacoes", "Enviar a planilha de leads (passo 1)")
	o.DefaultStatus, o.MaxBodyBytes = 201, cadastros.MaxImportacao+(1<<20)
	huma.Register(api, o, func(ctx context.Context, in *cadastros.UploadIn) (*httpapi.Corpo[cadastros.Importacao], error) {
		arq := in.RawBody.Data().Arquivo
		b, err := httpapi.LerUpload(arq, cadastros.MaxImportacao)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		v, err := s.IniciarImportacaoLeads(ctx, arq.Filename, b)
		return httpapi.Ok(ctx, v, err)
	})
	huma.Register(api, op("historico-importacoes-leads", http.MethodGet, "/importacoes", "Histórico das importações de leads"), func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]cadastros.Importacao], error) {
		v, err := s.HistoricoImportacoesLeads(ctx)
		return httpapi.Ok(ctx, v, err)
	})
	itag := []string{"Prospecção"}
	huma.Register(api, huma.Operation{OperationID: "obter-importacao-leads", Method: http.MethodGet, Path: "/importacoes-leads/{id}", Summary: "Ver a importação de leads", Tags: itag, Security: httpapi.Bearer},
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[cadastros.Importacao], error) {
			v, err := s.ObterImportacaoLeads(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, huma.Operation{OperationID: "mapear-importacao-leads", Method: http.MethodPut, Path: "/importacoes-leads/{id}/mapeamento", Summary: "Vincular as colunas aos campos e conferir (etapas 2 e 3)", Tags: itag, Security: httpapi.Bearer, MaxBodyBytes: 16 << 10},
		func(ctx context.Context, in *mapearLeadsIn) (*httpapi.Corpo[PreviaLeads], error) {
			v, err := s.MapearImportacaoLeads(ctx, uuid.MustParse(in.ID), in.Body.Mapeamento)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, huma.Operation{OperationID: "confirmar-importacao-leads", Method: http.MethodPost, Path: "/importacoes-leads/{id}/confirmar", Summary: "Importar as linhas válidas (passo 4)", Tags: itag, Security: httpapi.Bearer},
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[cadastros.Importacao], error) {
			v, err := s.ConfirmarImportacaoLeads(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, v, err)
		})

	// formulário público (sem login): o link é opaco e todo link que não vale dá o mesmo 404
	pub := func(id, method, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/publico/leads/{token}", Summary: summary, Tags: []string{"Prospecção"}, MaxBodyBytes: 8 << 10, Errors: []int{404, 422, 429}}
	}
	huma.Register(api, pub("formulario-lead-publico", http.MethodGet, "Textos e campos do formulário público de leads"), func(ctx context.Context, in *LeadTokenPath) (*publicoLeadOut[FormularioLeadPublico], error) {
		v, err := s.FormularioPublico(ctx, in.Token)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		return publicoLead(v), nil
	})
	huma.Register(api, pub("enviar-formulario-lead", http.MethodPost, "Enviar o formulário público de leads"), func(ctx context.Context, in *struct {
		LeadTokenPath
		Body FormularioLeadEntrada
	}) (*publicoLeadOut[FormularioLeadResposta], error) {
		v, err := s.EnviarFormulario(ctx, in.Token, in.Body)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		return publicoLead(v), nil
	})
}
