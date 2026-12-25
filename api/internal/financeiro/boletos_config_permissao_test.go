package financeiro

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// SEG-51: quem edita opções auxiliares sem «ver» recebe o 403 antes de gravar (o Service sem banco derrubaria o teste se passasse).
func TestSalvarBoletoConfigExigeVerAntesDeGravar(t *testing.T) {
	ctx := authctx.With(context.Background(), authctx.Principal{Perms: []string{"financeiro.auxiliares.editar"}})
	var s Service
	_, err := s.SalvarBoletoConfig(ctx, uuid.New(), BoletoConfigInput{Formato: formatoAPI, Banco: "077"})
	if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindForbidden {
		t.Fatalf("sem ver boletos nem opções auxiliares esperava 403, veio %v", err)
	}
}
