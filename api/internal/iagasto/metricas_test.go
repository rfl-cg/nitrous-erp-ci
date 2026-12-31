package iagasto

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/metricas"
)

// PERM-41b: o sub-teto da origem conta à parte do teto da empresa.
func TestMedirTetoSeparaEmpresaDaOrigem(t *testing.T) {
	medirTeto(apperr.ConflictCode(CodigoTeto, "x"), "app")
	medirTeto(apperr.ConflictCode(CodigoTetoOrigem, "x"), "app")
	saida := metricas.Coletar()
	for _, linha := range []string{`nivel="empresa",canal="app"} 1`, `nivel="origem",canal="app"} 1`} {
		if !strings.Contains(saida, "nitrous_ia_teto_recusas_total{"+linha) {
			t.Errorf("faltou %s em:\n%s", linha, saida)
		}
	}
}
