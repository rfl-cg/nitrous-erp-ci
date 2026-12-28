package relatorios

import (
	"context"

	"nitrous/api/internal/platform/authctx"
)

// relatoriosDeSuporte são os que o acesso de suporte (CD-17) gera: só os operacionais, sem pessoas, custo nem texto digitado.
// Relatório novo nasce fechado.
var relatoriosDeSuporte = map[string]bool{
	"estoque": true, "integridade-estoque": true, "produtos-vendidos": true, "servicos-prestados": true, "curva-abc-produtos": true,
}

func abertoAoSuporte(ctx context.Context, id string) bool {
	return authctx.Atual(ctx).Suporte == nil || relatoriosDeSuporte[id]
}
