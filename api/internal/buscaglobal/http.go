package buscaglobal

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

// Register publica a busca geral.
func (s *Service) Register(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "busca-geral", Method: "GET", Path: "/busca-global", Tags: []string{"Busca"}, Security: httpapi.Bearer,
		Summary: "Busca geral: clientes, produtos, vendas, contas, notas e mais, em uma única requisição",
		Description: "Até 5 resultados por grupo,  o mais parecido primeiro (código ou número exato, começo, trecho, parecido: erro de digitação; em produtos, serviços, clientes e fornecedores também o som). " +
			"Só são retornados os grupos que a pessoa pode ver e que têm resultados; documentos são os da loja atual. Grupo que falhar ou passar do tempo vem em incompletos.",
		Metadata: acesso.Declarar(nil, Permissoes())},
		func(ctx context.Context, in *struct {
			Q string `query:"q" maxLength:"200" doc:"Texto, número ou código. Vazio não procura nada"`
		}) (*struct{ Body ResultadoBuscaGlobal }, error) {
			out, err := s.Buscar(ctx, in.Q, nil)
			return &struct{ Body ResultadoBuscaGlobal }{out}, httpapi.Err(ctx, err)
		})
}
