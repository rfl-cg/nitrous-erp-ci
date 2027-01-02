package app

import (
	"context"

	"github.com/google/uuid"

	"nitrous/api/internal/painel"
	dono "nitrous/api/internal/plataforma"
)

// passosDoConsole entrega ao console (CD-39) o checklist de implantação do ERP, só com o que o console mostra.
func passosDoConsole(p *painel.Service) dono.PassosDaImplantacao {
	return func(ctx context.Context, empresa uuid.UUID) ([]dono.PassoDeImplantacao, error) {
		passos, err := p.PassosDaEmpresa(ctx, empresa)
		out := make([]dono.PassoDeImplantacao, len(passos))
		for i, x := range passos {
			out[i] = dono.PassoDeImplantacao{ID: x.ID, Titulo: x.Titulo, Feito: x.Feito}
		}
		return out, err
	}
}
