package painel

import "testing"

// Decisão do Rafael (26/11/2026): «Clientes inativos» volta ao modelo Dono.
func TestModeloDonoTrazClientesInativos(t *testing.T) {
	for _, m := range modelosDef {
		if m.id != "dono" {
			continue
		}
		for _, it := range m.itens {
			if it.Tipo == "kpi_inativos" {
				return
			}
		}
		t.Fatal("modelo Dono sem kpi_inativos")
	}
	t.Fatal("modelo Dono não encontrado")
}
