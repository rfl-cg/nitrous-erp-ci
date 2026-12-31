package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

// registrarSimulador expõe o simulador, o «explicar» e as capacidades (PERM-29, §22.1). As rotas POST só leem: levam a marca de «sem
// confirmação reforçada» (MetaConfirmacao «*») para a simulação não pedir o passo extra das ações perigosas de config.grupos.
func (s *Service) registrarSimulador(api huma.API) {
	tag := []string{"Configurações"}
	admin := acesso.Declarar(nil, acaoAdministrarGrupo)
	leitura := acesso.Declarar(map[string]any{acesso.MetaConfirmacao: "*"}, acaoAdministrarGrupo)
	eu := acesso.Declarar(nil, "*")
	huma.Register(api, huma.Operation{OperationID: "obter-meu-acesso", Method: http.MethodGet, Path: "/eu/acesso", Summary: "O que eu posso fazer: ações em vigor, de onde vêm e meus limites", Tags: tag, Security: httpapi.Bearer, Metadata: eu},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EuAcesso }, error) {
			o, err := s.EuAcesso(ctx)
			return &struct{ Body EuAcesso }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "explicar-meu-acesso", Method: http.MethodGet, Path: "/eu/acesso/explicar", Summary: "Por que eu posso (ou não) uma ação", Tags: tag, Security: httpapi.Bearer, Metadata: eu,
		Description: "Explica a decisão de uma ação para o usuário conectado, com o mesmo motor da API. Apenas a própria decisão. (Não há identificador de decisão armazenado: a explicação é recalculada.)"},
		func(ctx context.Context, in *struct {
			Acao string `query:"acao" minLength:"3" maxLength:"120" doc:"Chave da ação, ex.: vendas.vendas.excluir"`
		}) (*struct{ Body EuExplicacao }, error) {
			o, err := s.EuExplicar(ctx, in.Acao)
			return &struct{ Body EuExplicacao }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "capacidades-pessoa", Method: http.MethodGet, Path: "/acesso/pessoas/{id}/capacidades", Summary: "Matriz completa de capacidades de uma pessoa", Tags: tag, Security: httpapi.Bearer, Metadata: admin},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body AcessoEfetivo }, error) {
			o, err := s.Capacidades(ctx, uuid.MustParse(in.ID))
			return &struct{ Body AcessoEfetivo }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "simular-acesso", Method: http.MethodPost, Path: "/acesso/simular", Summary: "Simular uma decisão de acesso, sem efeito", Tags: tag, Security: httpapi.Bearer, Metadata: leitura,
		Description: "Avalia uma ação para um usuário, para o usuário com outros grupos e ajustes, ou com o seu rascunho. Nunca cria aprovação, consome limite nem notifica; só registra o evento «simulacao»."},
		func(ctx context.Context, in *struct{ Body SimuladorEntrada }) (*struct{ Body SimuladorResultado }, error) {
			o, err := s.Simular(ctx, in.Body)
			return &struct{ Body SimuladorResultado }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "comparar-acesso", Method: http.MethodPost, Path: "/acesso/comparar", Summary: "Comparar o acesso de dois sujeitos: permissões ganhas e perdidas", Tags: tag, Security: httpapi.Bearer, Metadata: leitura},
		func(ctx context.Context, in *struct{ Body SimuladorComparacaoEntrada }) (*struct{ Body SimuladorComparacao }, error) {
			o, err := s.Comparar(ctx, in.Body)
			return &struct{ Body SimuladorComparacao }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "impacto-politica-simulado", Method: http.MethodPost, Path: "/acesso/impacto", Summary: "Impacto de um rascunho de política (a mesma conta da publicação)", Tags: tag, Security: httpapi.Bearer, Metadata: leitura},
		func(ctx context.Context, in *struct{ Body SimuladorImpactoEntrada }) (*struct{ Body PoliticaImpacto }, error) {
			o, err := s.ImpactoSimulado(ctx, in.Body)
			return &struct{ Body PoliticaImpacto }{o}, httpapi.Err(ctx, err)
		})
}
