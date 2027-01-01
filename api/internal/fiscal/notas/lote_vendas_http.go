package notas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarLoteVendas liga o lote de emissão (NF-e e NFC-e das vendas selecionadas) às rotas de Fiscal.
func (s *Service) registrarLoteVendas(api huma.API) {
	reg := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Fiscal: notas em lote"}, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, reg("criar-lote-notas", http.MethodPost, "/fiscal/notas-lote", "Gerar e emitir a NF-e ou a NFC-e de várias vendas de uma vez: a fila roda no servidor, uma venda por vez (na ordem da numeração), e o resultado de cada uma fica gravado", http.StatusAccepted),
		func(ctx context.Context, in *httpapi.Corpo[LoteNotasInput]) (*httpapi.Corpo[LoteNotas], error) {
			r, err := s.CriarLoteNotas(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("listar-lotes-notas", http.MethodGet, "/fiscal/notas-lote", "Lotes recentes de emissão (20 mais novos), com as contagens", 0),
		func(ctx context.Context, in *struct{}) (*httpapi.Corpo[[]LoteNotas], error) {
			r, err := s.ListarLotesNotas(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("ver-lote-notas", http.MethodGet, "/fiscal/notas-lote/{id}", "Andamento e resultado de cada venda do lote", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[LoteNotas], error) {
			r, err := s.ObterLoteNotas(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("cancelar-lote-notas", http.MethodPost, "/fiscal/notas-lote/{id}/cancelar", "Cancelar as vendas que ainda não foram processadas (a venda em processamento é concluída)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[LoteNotas], error) {
			r, err := s.CancelarLoteNotas(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("repetir-lote-notas", http.MethodPost, "/fiscal/notas-lote/{id}/repetir", "Tentar novamente as vendas rejeitadas do lote", http.StatusAccepted),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[LoteNotas], error) {
			r, err := s.RepetirLoteNotas(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
}
