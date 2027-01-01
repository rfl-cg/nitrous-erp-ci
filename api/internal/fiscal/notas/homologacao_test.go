package notas

import (
	"context"
	"nitrous/api/internal/platform/apperr"
	"testing"
)

func TestHomologacaoRecusaEmissorProducaoMesmoComSimulado(t *testing.T) {
	s := &Service{}
	s.ConfigurarEmissao(ConfigEmissao{Simulado: true})
	ctx := context.WithValue(context.Background(), contextoHomologacao{}, true)
	cfg := FiscalConfig{FiscalConfigDados: FiscalConfigDados{NFe: FiscalConfigNFe{Ambiente: 2}, NFCe: FiscalConfigNFCe{Ambiente: 2}}}
	for _, modelo := range []int{55, 65} {
		_, err := s.emissorDaLoja(ctx, nil, cfg, modelo, 1)
		e, ok := apperr.As(err)
		if !ok || e.Kind != apperr.KindConflict {
			t.Fatalf("produção aceita: %v", err)
		}
	}
	cfg.NFCe.Ambiente = 1
	_, err := s.emissorDaLoja(ctx, nil, cfg, 55, 2)
	e, ok := apperr.As(err)
	if !ok || e.Kind != apperr.KindConflict {
		t.Fatalf("mudança de ambiente aceita: %v", err)
	}
}
