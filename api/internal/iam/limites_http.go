package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

type AcessoLimitesSujeitoQuery struct {
	SujeitoTipo string    `query:"sujeito_tipo" enum:"empresa,loja,grupo,usuario"`
	SujeitoID   uuid.UUID `query:"sujeito_id" required:"false" format:"uuid" doc:"Obrigatório para loja, grupo e pessoa; na empresa fica vazio"`
}

type AcessoLimitesLojaQuery struct {
	LojaID uuid.UUID `query:"loja_id" required:"false" format:"uuid" doc:"Loja em que a pessoa trabalha: com ela valem o padrão e o teto da loja"`
}

// opcionalID: parâmetro de consulta ausente chega como uuid.Nil; o serviço quer nil.
func opcionalID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// registrarLimites expõe os limites de valor (PERM-08): o catálogo, o editor por empresa, loja, grupo e pessoa, o efetivo de uma pessoa com a
// origem de cada número e o «meus limites» de quem pergunta. Administrar exige config.grupos (declarado na rota); ler os próprios não exige nada.
func (s *Service) registrarLimites(api huma.API) {
	tag := []string{"Configurações"}
	admin := acesso.Declarar(nil, acaoAdministrarGrupo)
	huma.Register(api, huma.Operation{OperationID: "catalogo-limites", Method: http.MethodGet, Path: "/acesso/limites/catalogo", Summary: "Catálogo das chaves de limite de valor", Tags: tag, Security: httpapi.Bearer, Metadata: admin},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []acesso.ChaveLimite }, error) {
			l, err := s.CatalogoLimites(ctx)
			return &struct{ Body []acesso.ChaveLimite }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-limites", Method: http.MethodGet, Path: "/acesso/limites", Summary: "Limites configurados da empresa, de uma loja, de um grupo ou de uma pessoa", Tags: tag, Security: httpapi.Bearer, Metadata: admin},
		func(ctx context.Context, in *AcessoLimitesSujeitoQuery) (*struct{ Body AcessoLimitesSujeito }, error) {
			l, err := s.ListarLimites(ctx, in.SujeitoTipo, opcionalID(in.SujeitoID))
			return &struct{ Body AcessoLimitesSujeito }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-limites", Method: http.MethodPut, Path: "/acesso/limites", Summary: "Alterar os limites configurados de um sujeito", Tags: tag, Security: httpapi.Bearer, Metadata: admin,
		Description: "Substitui a lista (vazia = nenhum). Cada limite tem o valor livre e o teto; acima do livre pede aprovação e acima do teto é negado. Faixas invertidas e percentual acima de 100 são recusados (422). Desconto máximo do funcionário e alçada vêm do cadastro de origem (409 limite_legado). Ninguém altera os próprios limites nem eleva o próprio limite efetivo (403 acesso_proprio) e ninguém dá um limite maior que o seu (403 limite_acima_do_seu); usuários com «*» ficam isentos. Aplicam-se apenas aos módulos em modo ativo."},
		func(ctx context.Context, in *struct{ Body AcessoLimitesInput }) (*struct{ Body AcessoLimitesSujeito }, error) {
			l, err := s.SalvarLimites(ctx, in.Body)
			return &struct{ Body AcessoLimitesSujeito }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-limites-efetivos-pessoa", Method: http.MethodGet, Path: "/acesso/pessoas/{id}/limites", Summary: "Limites efetivos de uma pessoa: o que vale, o que foi configurado e a origem", Tags: tag, Security: httpapi.Bearer, Metadata: admin},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			AcessoLimitesLojaQuery
		}) (*struct{ Body AcessoLimitesEfetivos }, error) {
			l, err := s.LimitesEfetivosPessoa(ctx, uuid.MustParse(in.ID), opcionalID(in.LojaID))
			return &struct{ Body AcessoLimitesEfetivos }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "meus-limites", Method: http.MethodGet, Path: "/eu/limites", Summary: "Limites de valor do usuário conectado, com a origem de cada número", Tags: tag, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, "*"),
		Description: "Aplica-se ao usuário conectado e, na chave de API, ao criador dela. Exibe apenas os próprios limites; não exige permissão."},
		func(ctx context.Context, in *AcessoLimitesLojaQuery) (*struct{ Body AcessoLimitesEfetivos }, error) {
			l, err := s.MeusLimites(ctx, opcionalID(in.LojaID))
			return &struct{ Body AcessoLimitesEfetivos }{l}, httpapi.Err(ctx, err)
		})
}
