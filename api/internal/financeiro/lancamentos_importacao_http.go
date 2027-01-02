package financeiro

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/httpapi"
)

type importacaoUpload struct {
	RawBody huma.MultipartFormFiles[struct {
		Arquivo huma.FormFile `form:"arquivo" required:"true"`
	}]
}

func registrarImportacaoLancamentos(api huma.API, s *Service, reg func(tag, id, method, path, summary string, status int) huma.Operation) {
	for _, tipo := range []string{Pagar, Receber} {
		tipo := tipo
		base := map[string]string{Pagar: "/financeiro/contas-a-pagar", Receber: "/financeiro/contas-a-receber"}[tipo]
		tag := nomeTipoPlural(tipo)
		n := map[string]string{Pagar: "pagar", Receber: "receber"}[tipo]
		huma.Register(api, reg(tag, "modelo-importacao-contas-a-"+n, http.MethodGet, base+"/importacoes/modelo", "Baixar a planilha modelo da importação", 0),
			func(ctx context.Context, _ *httpapi.Empty) (*httpapi.FileOutput, error) {
				b, nome, err := s.ModeloImportacaoLancamentos(ctx, tipo)
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				return &httpapi.FileOutput{ContentType: xlsxMime, ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
			})
		huma.Register(api, reg(tag, "iniciar-importacao-contas-a-"+n, http.MethodPost, base+"/importacoes", "Enviar a planilha (passo 1 da importação)", 201),
			func(ctx context.Context, in *importacaoUpload) (*httpapi.Corpo[cadastros.Importacao], error) {
				f := in.RawBody.Data().Arquivo
				b, err := httpapi.LerUpload(f, cadastros.MaxImportacao)
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				imp, err := s.IniciarImportacaoLancamentos(ctx, tipo, f.Filename, b)
				return httpapi.Ok(ctx, imp, err)
			})
		huma.Register(api, reg(tag, "historico-importacoes-contas-a-"+n, http.MethodGet, base+"/importacoes", "Histórico de importações", 0),
			func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]cadastros.Importacao], error) {
				l, err := s.HistoricoImportacoesLancamentos(ctx, tipo)
				return httpapi.Ok(ctx, l, err)
			})
	}
	huma.Register(api, reg("importação de lançamentos", "obter-importacao-lancamentos", http.MethodGet, "/importacoes-financeiro/{id}", "Ver importação de lançamentos", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[cadastros.Importacao], error) {
			imp, err := s.ObterImportacaoLancamentos(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, imp, err)
		})
	huma.Register(api, reg("importação de lançamentos", "mapear-importacao-lancamentos", http.MethodPut, "/importacoes-financeiro/{id}/mapeamento", "Vincular colunas aos campos e conferir linha a linha (passos 2 e 3)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body struct {
				Mapeamento map[string]string `json:"mapeamento"`
			}
		}) (*httpapi.Corpo[PreviaLancamentos], error) {
			p, err := s.MapearImportacaoLancamentos(ctx, uuid.MustParse(in.ID), in.Body.Mapeamento)
			return httpapi.Ok(ctx, p, err)
		})
	huma.Register(api, reg("importação de lançamentos", "confirmar-importacao-lancamentos", http.MethodPost, "/importacoes-financeiro/{id}/confirmar", "Importar as linhas válidas (passo 4); as recusadas ficam no relatório", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[cadastros.Importacao], error) {
			imp, err := s.ConfirmarImportacaoLancamentos(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, imp, err)
		})
}
