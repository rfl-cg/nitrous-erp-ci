package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

// PoliticaVersaoPath é o número da versão da política na rota.
type PoliticaVersaoPath struct {
	Versao int64 `path:"versao" minimum:"1"`
}

// registrarPolitica expõe o rascunho, o impacto, a publicação e as versões da política de acesso (PERM-24). Tudo exige config.grupos,
// declarado em cada rota; as que gravam são ação perigosa do PERM-19 (a confirmação reforçada vale como no resto da tela de grupos).
func (s *Service) registrarPolitica(api huma.API) {
	tag := []string{"Configurações"}
	meta := acesso.Declarar(nil, acaoAdministrarGrupo)
	huma.Register(api, huma.Operation{OperationID: "obter-rascunho-politica", Method: http.MethodGet, Path: "/acesso/politica/rascunho", Summary: "Meu rascunho de política de acesso", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PoliticaRascunho }, error) {
			r, err := s.ObterRascunho(ctx)
			return &struct{ Body PoliticaRascunho }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-rascunho-politica", Method: http.MethodPut, Path: "/acesso/politica/rascunho", Summary: "Alterar o meu rascunho de política de acesso", Tags: tag, Security: httpapi.Bearer, Metadata: meta,
		Description: "Substitui os grupos do rascunho (lista vazia descarta). Nada muda na empresa até a publicação; cada grupo passa pelas mesmas validações do PUT /grupos-acesso."},
		func(ctx context.Context, in *struct{ Body PoliticaRascunhoInput }) (*struct{ Body PoliticaRascunho }, error) {
			r, err := s.SalvarRascunho(ctx, in.Body)
			return &struct{ Body PoliticaRascunho }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "descartar-rascunho-politica", Method: http.MethodDelete, Path: "/acesso/politica/rascunho", Summary: "Descartar o meu rascunho de política de acesso", Tags: tag, Security: httpapi.Bearer, Metadata: meta, DefaultStatus: 204}),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.DescartarRascunho(ctx))
		})
	huma.Register(api, huma.Operation{OperationID: "obter-impacto-rascunho-politica", Method: http.MethodGet, Path: "/acesso/politica/rascunho/impacto", Summary: "Impacto do meu rascunho: permissões ganhas e perdidas por usuário, e os avisos", Tags: tag, Security: httpapi.Bearer, Metadata: meta,
		Description: "Calculado pelo mesmo motor do simulador, sem gravar nada."},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PoliticaImpacto }, error) {
			i, err := s.ImpactoRascunho(ctx, uuid.Nil)
			return &struct{ Body PoliticaImpacto }{i}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-revisoes-politica", Method: http.MethodGet, Path: "/acesso/politica/revisoes", Summary: "Rascunhos de outras pessoas que esperam a minha confirmação (publicação a quatro mãos)", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []PoliticaRascunho }, error) {
			l, err := s.ListarRevisoes(ctx)
			return &struct{ Body []PoliticaRascunho }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-rascunho-politica-de", Method: http.MethodGet, Path: "/acesso/politica/rascunhos/{id}", Summary: "Rascunho de política de uma pessoa (para a revisão)", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body PoliticaRascunho }, error) {
			r, err := s.ObterRascunhoDe(ctx, uuid.MustParse(in.ID))
			return &struct{ Body PoliticaRascunho }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-impacto-rascunho-politica-de", Method: http.MethodGet, Path: "/acesso/politica/rascunhos/{id}/impacto", Summary: "Impacto de um rascunho de política (para a revisão)", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body PoliticaImpacto }, error) {
			i, err := s.ImpactoRascunho(ctx, uuid.MustParse(in.ID))
			return &struct{ Body PoliticaImpacto }{i}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "publicar-rascunho-politica", Method: http.MethodPost, Path: "/acesso/politica/rascunhos/{id}/publicar", Summary: "Publicar o rascunho de política (ou enviá-lo à revisão, na publicação a quatro mãos)", Tags: tag, Security: httpapi.Bearer, Metadata: meta,
		Description: "Aplica todos os grupos de uma vez, cria a versão e avisa os administradores. 409 rascunho_desatualizado se um grupo mudou depois de entrar; 409 politica_tranca_empresa se a empresa ficaria sem quem administre os grupos; 403 se o rascunho concede o que o publicador não possui."},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body PoliticaPublicarInput
		}) (*struct{ Body PoliticaPublicacao }, error) {
			p, err := s.PublicarRascunho(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body PoliticaPublicacao }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-versoes-politica", Method: http.MethodGet, Path: "/acesso/politica/versoes", Summary: "Versões publicadas da política de acesso, com o diff de cada uma", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []PoliticaVersao }, error) {
			l, err := s.ListarVersoes(ctx)
			return &struct{ Body []PoliticaVersao }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-versao-politica", Method: http.MethodGet, Path: "/acesso/politica/versoes/{versao}", Summary: "Uma versão da política de acesso, com o snapshot", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *PoliticaVersaoPath) (*struct{ Body PoliticaVersaoDetalhe }, error) {
			v, err := s.ObterVersao(ctx, in.Versao)
			return &struct{ Body PoliticaVersaoDetalhe }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-impacto-versao-politica", Method: http.MethodGet, Path: "/acesso/politica/versoes/{versao}/impacto", Summary: "Impacto para os usuários caso a versão fosse restaurada agora", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *PoliticaVersaoPath) (*struct{ Body PoliticaImpacto }, error) {
			i, err := s.ImpactoVersao(ctx, in.Versao)
			return &struct{ Body PoliticaImpacto }{i}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "restaurar-versao-politica", Method: http.MethodPost, Path: "/acesso/politica/versoes/{versao}/restaurar", Summary: "Restaurar uma versão (publica o snapshot antigo como versão nova)", Tags: tag, Security: httpapi.Bearer, Metadata: meta,
		Description: "Nunca exclui histórico. Grupos que não existem mais e o grupo Administração não são alterados. Com a publicação a quatro mãos, torna-se o rascunho do solicitante e aguarda confirmação."},
		func(ctx context.Context, in *struct {
			PoliticaVersaoPath
			Body PoliticaPublicarInput
		}) (*struct{ Body PoliticaPublicacao }, error) {
			p, err := s.RestaurarVersao(ctx, in.Versao, in.Body)
			return &struct{ Body PoliticaPublicacao }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-config-politica", Method: http.MethodGet, Path: "/acesso/politica/configuracao", Summary: "Configuração de publicação da política (a quatro mãos)", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PoliticaConfig }, error) {
			c, err := s.ObterConfigPolitica(ctx)
			return &struct{ Body PoliticaConfig }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-config-politica", Method: http.MethodPut, Path: "/acesso/politica/configuracao", Summary: "Ativar ou desativar a publicação a quatro mãos", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *struct{ Body PoliticaConfig }) (*struct{ Body PoliticaConfig }, error) {
			c, err := s.SalvarConfigPolitica(ctx, in.Body)
			return &struct{ Body PoliticaConfig }{c}, httpapi.Err(ctx, err)
		})
}
