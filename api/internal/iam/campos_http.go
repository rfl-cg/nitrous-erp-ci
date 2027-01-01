package iam

// Rotas dos campos sensíveis (campos.go).

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarCampos(api huma.API) {
	s.registrarPerfilIA(api)
	tag := []string{"Configurações"}
	admin := acesso.Declarar(nil, acaoAdministrarGrupo)
	huma.Register(api, huma.Operation{OperationID: "catalogo-campos-sensiveis", Method: http.MethodGet, Path: "/acesso/campos/catalogo", Summary: "Classes de campo sensível e os modos de cada uma", Tags: tag, Security: httpapi.Bearer, Metadata: admin},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []acesso.InfoClasse }, error) {
			l, err := s.CatalogoCampos(ctx)
			return &struct{ Body []acesso.InfoClasse }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-campos-sensiveis", Method: http.MethodGet, Path: "/acesso/campos", Summary: "Modos de campo sensível da empresa, de um grupo ou de uma pessoa", Tags: tag, Security: httpapi.Bearer, Metadata: admin},
		func(ctx context.Context, in *struct {
			SujeitoTipo string    `query:"sujeito_tipo" enum:"empresa,grupo,usuario"`
			SujeitoID   uuid.UUID `query:"sujeito_id" required:"false" format:"uuid" doc:"Obrigatório para grupo e pessoa; na empresa fica vazio"`
		}) (*struct{ Body AcessoCamposSujeito }, error) {
			l, err := s.ListarCampos(ctx, in.SujeitoTipo, opcionalID(in.SujeitoID))
			return &struct{ Body AcessoCamposSujeito }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-campos-sensiveis", Method: http.MethodPut, Path: "/acesso/campos", Summary: "Alterar os modos de campo sensível de um sujeito", Tags: tag, Security: httpapi.Bearer, Metadata: admin,
		Description: "Substitui a lista (vazia = tudo herdado). Valores em dinheiro, percentuais e horários aceitam apenas «ver» ou «ocultar». Ninguém altera os próprios campos (403 acesso_proprio) nem abre para outros o que não vê (403 campo_acima_do_seu); usuários com «*» ficam isentos. Aplicam-se apenas aos módulos em modo ativo."},
		func(ctx context.Context, in *struct{ Body AcessoCamposInput }) (*struct{ Body AcessoCamposSujeito }, error) {
			l, err := s.SalvarCampos(ctx, in.Body)
			return &struct{ Body AcessoCamposSujeito }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "meus-campos-protegidos", Method: http.MethodGet, Path: "/eu/campos", Summary: "Campos sensíveis com restrição para o usuário conectado", Tags: tag, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, "*")},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body AcessoMeusCampos }, error) {
			l, err := s.MeusCampos(ctx)
			return &struct{ Body AcessoMeusCampos }{l}, httpapi.Err(ctx, err)
		})
}
