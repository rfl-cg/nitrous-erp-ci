package vendas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/httpapi"
)

const xlsxMime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// registrarImportacao expõe a importação de orçamentos e vendas por planilha (V-02b), com o mesmo desenho das importações de Cadastros e
// Itens: modelo, envio, histórico por etapa e, por id, ver, mapear (e conferir) e confirmar.
func (s *Service) registrarImportacao(api huma.API) {
	sec := httpapi.Bearer
	for _, etapa := range []string{Orcamento, Venda} {
		etapa := etapa
		base := map[string]string{Orcamento: "/orcamentos", Venda: "/vendas"}[etapa]
		tag := []string{"Vendas: " + map[string]string{Orcamento: "Orçamentos", Venda: "Vendas"}[etapa] + " (importação)"}
		op := func(id, method, path, summary string) huma.Operation {
			return huma.Operation{OperationID: id + "-" + etapa, Method: method, Path: path, Summary: summary, Tags: tag, Security: sec}
		}
		huma.Register(api, op("modelo-importacao-pedidos", http.MethodGet, base+"/importacoes/modelo", "Baixar planilha modelo"),
			func(ctx context.Context, _ *httpapi.Empty) (*httpapi.FileOutput, error) {
				b, nome, err := s.ModeloImportacao(ctx, etapa)
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				return &httpapi.FileOutput{ContentType: xlsxMime, ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
			})
		o := op("iniciar-importacao-pedidos", http.MethodPost, base+"/importacoes", "Enviar planilha para importar (passo 1)")
		o.DefaultStatus = 201
		huma.Register(api, o, func(ctx context.Context, in *cadastros.UploadIn) (*httpapi.Corpo[cadastros.Importacao], error) {
			arq := in.RawBody.Data().Arquivo
			b, err := httpapi.LerUpload(arq, cadastros.MaxImportacao)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			imp, err := s.IniciarImportacao(ctx, etapa, arq.Filename, b)
			return httpapi.Ok(ctx, imp, err)
		})
		huma.Register(api, op("historico-importacoes-pedidos", http.MethodGet, base+"/importacoes", "Histórico de importações"),
			func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]cadastros.Importacao], error) {
				h, err := s.HistoricoImportacoes(ctx, etapa)
				return httpapi.Ok(ctx, h, err)
			})
	}

	tag := []string{"Vendas: importação de pedidos"}
	huma.Register(api, huma.Operation{OperationID: "obter-importacao-pedidos", Method: http.MethodGet, Path: "/importacoes-pedidos/{id}", Summary: "Ver importação de orçamentos ou vendas", Tags: tag, Security: sec},
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[cadastros.Importacao], error) {
			imp, err := s.ObterImportacao(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, imp, err)
		})
	huma.Register(api, huma.Operation{OperationID: "mapear-importacao-pedidos", Method: http.MethodPut, Path: "/importacoes-pedidos/{id}/mapeamento", Summary: "Vincular colunas aos campos, salvar o mapeamento da empresa e conferir (etapas 2 e 3)", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body struct {
				Mapeamento map[string]string `json:"mapeamento"`
				Renumerar  bool              `json:"renumerar,omitempty" required:"false" doc:"Ignora os números da planilha e numera na sequência do sistema (o número original vai nas observações internas)"`
			}
		}) (*httpapi.Corpo[PreviaImportacaoPedidos], error) {
			p, err := s.MapearImportacao(ctx, uuid.MustParse(in.ID), in.Body.Mapeamento, in.Body.Renumerar)
			return httpapi.Ok(ctx, p, err)
		})
	huma.Register(api, huma.Operation{OperationID: "confirmar-importacao-pedidos", Method: http.MethodPost, Path: "/importacoes-pedidos/{id}/confirmar", Summary: "Importar os documentos válidos como histórico (passo 4), em partes: repita enquanto o status for «importando». Não altera estoque nem financeiro", Tags: tag, Security: sec},
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[cadastros.Importacao], error) {
			imp, err := s.ConfirmarImportacao(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, imp, err)
		})
}
