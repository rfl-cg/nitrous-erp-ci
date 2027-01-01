package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// registrarCadastroOpcoes: a escolha de plano no cadastro público (SAAS-04).
func (s *Service) registrarCadastroOpcoes(api huma.API) {
	huma.Register(api, opDono("plataforma-cadastro-planos", http.MethodGet, "/cadastro-planos", "SAAS-04: estado da escolha de plano no cadastro"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body CadastroPlanos }, error) {
			c, err := s.CadastroComPlanos(ctx)
			return &struct{ Body CadastroPlanos }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-cadastro-planos-salvar", http.MethodPut, "/cadastro-planos", "SAAS-04: ativar ou desativar a escolha de plano no cadastro"),
		func(ctx context.Context, in *struct{ Body CadastroPlanosEntrada }) (*struct{ Body CadastroPlanos }, error) {
			c, err := s.SalvarCadastroComPlanos(ctx, in.Body)
			return &struct{ Body CadastroPlanos }{c}, httpapi.Err(ctx, err)
		})
}
