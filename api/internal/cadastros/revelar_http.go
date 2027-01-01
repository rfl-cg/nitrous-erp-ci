package cadastros

// Rota do «Mostrar» (revelar.go).

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

// permRevelar são as permissões de ver de cada cadastro: a rota exige uma delas e o Obter, a do cadastro pedido.
const permRevelar = "cadastros.clientes.ver|cadastros.fornecedores.ver|cadastros.transportadoras.ver|cadastros.funcionarios.ver"

func (s *Service) registrarRevelar(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "revelar-campo-sensivel", Method: http.MethodPost, Path: "/acesso/revelar", Summary: "Mostrar um campo mascarado de um cadastro (com registro)", Tags: []string{"Cadastros: privacidade"}, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, permRevelar),
		Description: "Só para quem tem o modo «revelar» na classe do campo, e só pelo usuário conectado (chave de API e agente recebem 403). O acesso fica no histórico do cadastro."},
		func(ctx context.Context, in *struct{ Body RevelarInput }) (*struct{ Body CampoRevelado }, error) {
			v, err := s.Revelar(ctx, in.Body)
			return &struct{ Body CampoRevelado }{v}, httpapi.Err(ctx, err)
		})
}
