package cadastros

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarSituacaoVenda põe a rota de CAD-04 ao lado das do cliente; `op` é o montador de operação do laço de Register.
func (s *Service) registrarSituacaoVenda(api huma.API, op func(id, method, path, summary string) huma.Operation) {
	huma.Register(api, op("situacao-venda", http.MethodPut, "/clientes/{id}/situacao-venda", "Definir a situação de venda do cliente (liberado, em espera ou bloqueado)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body SituacaoVendaInput
		}) (*struct{ Body Pessoa }, error) {
			p, err := s.DefinirSituacaoVenda(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body Pessoa }{p}, httpapi.Err(ctx, err)
		})
}
