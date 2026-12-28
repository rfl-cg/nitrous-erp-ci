package exportacao

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// zipOut entrega o ZIP em fluxo, sem juntá-lo na memória (a impressão SHA-256 vai num cabeçalho).
func zipOut(a Arquivo) *huma.StreamResponse {
	return httpapi.ArquivoFluxo("application/zip", a.Nome, a.Tamanho, a.Corpo, map[string]string{"X-Content-SHA256": a.SHA256})
}

// Register expõe as rotas. Todas exigem administrador logado no navegador; não há ferramenta MCP (dado sensível).
func (s *Service) Register(api huma.API) {
	tag := []string{"Configurações: exportação dos dados da empresa"}
	reg := func(id, method, path, resumo string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: resumo, Tags: tag, Security: httpapi.Bearer}
	}
	type corpo[T any] = struct{ Body T }
	huma.Register(api, reg("situacao-exportacao-empresa", http.MethodGet, "/configuracoes/exportacao-empresa", "Histórico das exportações dos dados da empresa e quando é possível solicitar novamente"),
		func(ctx context.Context, _ *httpapi.Empty) (*corpo[Situacao], error) {
			r, err := s.Estado(ctx)
			return &corpo[Situacao]{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("pedir-exportacao-empresa", http.MethodPost, "/configuracoes/exportacao-empresa", "Solicitar a exportação de todos os dados da empresa (reconfirma a senha; um pedido por dia)"),
		func(ctx context.Context, in *corpo[PedirInput]) (*corpo[Exportacao], error) {
			r, err := s.Pedir(ctx, in.Body)
			return &corpo[Exportacao]{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("ver-exportacao-empresa", http.MethodGet, "/configuracoes/exportacao-empresa/{id}", "Ver uma exportação (progresso e situação)"),
		func(ctx context.Context, in *httpapi.IDPath) (*corpo[Exportacao], error) {
			r, err := s.Obter(ctx, uuid.MustParse(in.ID))
			return &corpo[Exportacao]{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("autorizar-download-exportacao-empresa", http.MethodPost, "/configuracoes/exportacao-empresa/{id}/baixar", "Reconfirmar a identidade e receber o link de uso único que baixa o ZIP (só quem solicitou)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body PedirInput
		}) (*corpo[LinkDownload], error) {
			r, err := s.AutorizarDownload(ctx, uuid.MustParse(in.ID), in.Body)
			return &corpo[LinkDownload]{r}, httpapi.Err(ctx, err)
		})
	// O link de uso único (sem login: o navegador baixa por endereço): o token assinado resolve a empresa, vale poucos minutos e uma vez só.
	op := httpapi.OperacaoArquivo(huma.Operation{OperationID: "baixar-exportacao-empresa", Method: http.MethodGet, Path: "/publico/exportacao-empresa/{token}", Summary: "Baixar o ZIP da exportação pelo link de uso único (vale poucos minutos)", Tags: tag}, "application/zip", "Arquivo ZIP com os dados da empresa")
	huma.Register(api, op, func(ctx context.Context, in *struct {
		Token string `path:"token"`
	}) (*huma.StreamResponse, error) {
		a, err := s.BaixarPorLink(ctx, in.Token)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		return zipOut(a), nil
	})
}
