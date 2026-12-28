package vendas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarFechamentoComissoes (COMIS-01): prévia, fechamento, lista e desfazer, todos no mesmo service do MCP.
func (s *Service) registrarFechamentoComissoes(api huma.API, reg func(tag, id, method, path, summary string, status int) huma.Operation) {
	huma.Register(api, reg("Comissões", "previa-fechamento-comissoes", http.MethodGet, "/vendas/comissoes/fechamento/previa", "Prévia do fechamento de comissões de um período (não salva nada)", 0),
		func(ctx context.Context, in *FiltroPreviaFechamento) (*httpapi.Corpo[PreviaFechamento], error) {
			r, err := s.PreviaFechamento(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("Comissões", "fechar-comissoes", http.MethodPost, "/vendas/comissoes/fechamento", "Fecha as comissões de um período: uma conta a pagar por vendedor", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body FecharComissoesInput }) (*httpapi.Corpo[ResultadoFechamento], error) {
			r, err := s.FecharComissoes(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("Comissões", "listar-fechamentos-comissoes", http.MethodGet, "/vendas/comissoes/fechamentos", "Fechamentos de comissões (o vendedor vê apenas os próprios)", 0),
		func(ctx context.Context, in *FiltroFechamentos) (*httpapi.Corpo[[]FechamentoComissao], error) {
			r, err := s.ListarFechamentos(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("Comissões", "desfazer-fechamento-comissoes", http.MethodPost, "/vendas/comissoes/fechamentos/{id}/desfazer", "Desfaz o fechamento enquanto a conta a pagar não tiver baixa", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[FechamentoComissao], error) {
			r, err := s.DesfazerFechamento(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
}
