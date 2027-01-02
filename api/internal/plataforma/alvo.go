package plataforma

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// O alvo «todas» ou «algumas» empresas é o mesmo na faixa de avisos (CD-14), nas novidades e na pesquisa (CD-37).

// validarAlvo confere o alvo, grava o problema em erros e devolve a lista de empresas já sem repetidas (vazia quando o alvo é «todas»).
func validarAlvo(alvo string, empresas []uuid.UUID, erros apperr.Fields) []uuid.UUID {
	switch alvo {
	case "todas":
	case "algumas":
		if u := num.Unicos(empresas); len(u) > 0 {
			return u
		}
		erros["empresas"] = "Escolha pelo menos uma empresa."
	default:
		erros["alvo"] = "Alvo inválido."
	}
	return []uuid.UUID{}
}

// conferirAlvo recusa empresa que não existe.
func (s *Service) conferirAlvo(ctx context.Context, tx pgx.Tx, alvo string, empresas []uuid.UUID) error {
	if alvo != "algumas" {
		return nil
	}
	info, err := s.infoEmpresas(ctx, tx)
	if err != nil {
		return err
	}
	for _, id := range empresas {
		if _, ok := info[id]; !ok {
			return apperr.Invalid(map[string]string{"empresas": "Há empresa que não existe."})
		}
	}
	return nil
}
