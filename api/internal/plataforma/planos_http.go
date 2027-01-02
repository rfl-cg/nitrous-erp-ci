package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// PlanoCaminho é o «{codigo}» das rotas. Precisa ser exportado: o Huma ignora struct embutida não exportada e o código chegaria vazio.
type PlanoCaminho struct {
	Codigo string `path:"codigo"`
}

// registrarPlanos: ciclo de vida dos planos e catálogo de serviços (SAAS-01A). Listar e salvar plano ficam em Register.
func (s *Service) registrarPlanos(api huma.API) {
	s.registrarSimulacao(api)
	huma.Register(api, opDono("plataforma-plano-duplicar", http.MethodPost, "/planos/{codigo}/duplicar", "SAAS-01A: copiar um plano (mesmos limites e serviços, sem empresas)"),
		func(ctx context.Context, in *struct {
			PlanoCaminho
			Body PlanoDuplicarEntrada
		}) (*struct{ Body CatalogoPlanos }, error) {
			c, err := s.DuplicarPlano(ctx, in.Codigo, in.Body)
			return &struct{ Body CatalogoPlanos }{c}, httpapi.Err(ctx, err)
		})
	for _, r := range []struct {
		id, caminho, resumo string
		ativo               bool
	}{
		{"plataforma-plano-arquivar", "/planos/{codigo}/arquivar", "SAAS-01A: tirar o plano do cadastro; quem já usa continua", false},
		{"plataforma-plano-reativar", "/planos/{codigo}/reativar", "SAAS-01A: voltar a oferecer um plano arquivado", true},
	} {
		huma.Register(api, opDono(r.id, http.MethodPost, r.caminho, r.resumo),
			func(ctx context.Context, in *struct {
				PlanoCaminho
				Body PlanoMotivoEntrada
			}) (*struct{ Body CatalogoPlanos }, error) {
				c, err := s.ArquivarPlano(ctx, in.Codigo, r.ativo, in.Body)
				return &struct{ Body CatalogoPlanos }{c}, httpapi.Err(ctx, err)
			})
	}
	huma.Register(api, opDono("plataforma-plano-realinhar", http.MethodPost, "/planos/{codigo}/realinhar", "SAAS-01B: aplicar as condições atuais a quem mantém condições anteriores do plano"),
		func(ctx context.Context, in *struct {
			PlanoCaminho
			Body PlanoRealinharEntrada
		}) (*struct{ Body CatalogoPlanos }, error) {
			c, err := s.RealinharPlano(ctx, in.Codigo, in.Body)
			return &struct{ Body CatalogoPlanos }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-plano-excluir", http.MethodPost, "/planos/{codigo}/excluir", "SAAS-01A: excluir um plano; as empresas vão para o destino (exige o código do autenticador)"),
		func(ctx context.Context, in *struct {
			PlanoCaminho
			Body PlanoExcluirEntrada
		}) (*struct{ Body CatalogoPlanos }, error) {
			c, err := s.ExcluirPlano(ctx, in.Codigo, in.Body)
			return &struct{ Body CatalogoPlanos }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-plano-previa", http.MethodPost, "/planos/{codigo}/previa", "SAAS-01A: empresas afetadas por uma mudança ou exclusão, sem gravar"),
		func(ctx context.Context, in *struct {
			PlanoCaminho
			Body PlanoPreviaEntrada
		}) (*struct{ Body PlanoPrevia }, error) {
			p, err := s.PreviaPlano(ctx, in.Codigo, in.Body)
			return &struct{ Body PlanoPrevia }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-servicos", http.MethodGet, "/servicos", "SAAS-01A: catálogo de serviços e os planos que incluem cada um"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body CatalogoServicos }, error) {
			c, err := s.Servicos(ctx)
			return &struct{ Body CatalogoServicos }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-servico-salvar", http.MethodPut, "/servicos/{codigo}", "SAAS-01A: criar, alterar ou arquivar um serviço do catálogo"),
		func(ctx context.Context, in *struct {
			PlanoCaminho
			Body ServicoEntrada
		}) (*struct{ Body CatalogoServicos }, error) {
			c, err := s.SalvarServico(ctx, in.Codigo, in.Body)
			return &struct{ Body CatalogoServicos }{c}, httpapi.Err(ctx, err)
		})
}
