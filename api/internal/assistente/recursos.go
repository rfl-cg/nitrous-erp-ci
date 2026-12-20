package assistente

import (
	"context"
	"slices"

	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"

	"github.com/jackc/pgx/v5"
)

// IARecursos são os recursos novos do Assistente (IA-V2) ligados na empresa. Lista vazia: o Assistente se comporta como antes.
type IARecursos struct {
	Ligados     []string `json:"ligados" doc:"Recursos ligados, na ordem do catálogo"`
	Disponiveis []string `json:"disponiveis" doc:"Todos os recursos que existem (nomes estáveis)"`
}

// IARecursosInput troca a lista inteira de recursos ligados.
type IARecursosInput struct {
	Ligados []string `json:"ligados" maxItems:"16" doc:"Recursos a ligar; os que ficarem de fora são desligados"`
}

// recursos devolve os recursos ligados da empresa como conjunto de consulta rápida.
func (s *Service) recursos(ctx context.Context) recursosLigados {
	l, err := s.ledger.LerRecursos(ctx)
	if err != nil {
		return nil // na dúvida, o comportamento de sempre
	}
	return recursosLigados(l)
}

type recursosLigados []string

func (r recursosLigados) tem(nome string) bool { return slices.Contains(r, nome) }

func (s *Service) LerRecursos(ctx context.Context) (IARecursos, error) {
	if err := perms.Require(ctx, "ia.usar|ia.ver|config.ia"); err != nil {
		return IARecursos{}, err
	}
	l, err := s.ledger.LerRecursos(ctx)
	return IARecursos{Ligados: l, Disponiveis: slices.Clone(iagasto.RecursosV2)}, err
}

func (s *Service) SalvarRecursos(ctx context.Context, in IARecursosInput) (IARecursos, error) {
	if err := perms.RequireHumano(ctx, "config.ia", "Só uma pessoa logada pode ligar os recursos do Assistente."); err != nil {
		return IARecursos{}, err
	}
	for _, r := range in.Ligados {
		if !iagasto.RecursoValido(r) {
			return IARecursos{}, apperr.Invalid(map[string]string{"ligados": "Recurso desconhecido: " + limpar(r, 40)})
		}
	}
	if err := s.ledger.SalvarRecursos(ctx, in.Ligados); err != nil {
		return IARecursos{}, err
	}
	l, err := s.ledger.LerRecursos(ctx)
	if err != nil {
		return IARecursos{}, err
	}
	pr := authctx.Atual(ctx)
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "ia", pr.UserID, "recursos", map[string]any{"ligados": l})
	})
	return IARecursos{Ligados: l, Disponiveis: slices.Clone(iagasto.RecursosV2)}, nil
}
