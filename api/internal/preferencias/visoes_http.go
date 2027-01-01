package preferencias

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarVisoes publica as rotas das visões salvas (chamado por Register).
func (s *Service) registrarVisoes(api huma.API) {
	tag := []string{"Preferências"}
	huma.Register(api, huma.Operation{OperationID: "listar-visoes-lista", Method: "GET", Path: "/eu/visoes", Summary: "Visões salvas de uma lista",
		Description: "As suas e as compartilhadas pela equipe. Exige a permissão de ver a lista. A visão padrão de cada pessoa é a preferência «visoes_padrao».", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Tela string `query:"tela" required:"true" enum:"orcamentos,vendas,clientes,fornecedores,produtos,pagar,receber,notas" doc:"Lista"`
		}) (*struct{ Body []VisaoLista }, error) {
			out, err := s.ListarVisoes(ctx, in.Tela)
			return &struct{ Body []VisaoLista }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "criar-visao-lista", Method: "POST", Path: "/eu/visoes", Summary: "Salvar uma visão de lista",
		Description: "Filtros, colunas e ordem com nome. Compartilhar com a equipe exige visoes.compartilhar.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 201},
		func(ctx context.Context, in *struct{ Body VisaoListaIn }) (*struct{ Body VisaoLista }, error) {
			out, err := s.CriarVisao(ctx, in.Body)
			return &struct{ Body VisaoLista }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-visao-lista", Method: "PUT", Path: "/eu/visoes/{id}", Summary: "Alterar uma visão de lista sua",
		Description: "Apenas o criador altera. A lista (tela) não pode ser alterada.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body VisaoListaIn
		}) (*struct{ Body VisaoLista }, error) {
			out, err := s.SalvarVisao(ctx, in.ID, in.Body)
			return &struct{ Body VisaoLista }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "apagar-visao-lista", Method: "DELETE", Path: "/eu/visoes/{id}", Summary: "Excluir uma visão de lista sua",
		Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204},
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*httpapi.Empty, error) {
			return &httpapi.Empty{}, httpapi.Err(ctx, s.ApagarVisao(ctx, in.ID))
		})
}
