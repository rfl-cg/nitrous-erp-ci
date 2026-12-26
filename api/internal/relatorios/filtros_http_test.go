package relatorios

import "testing"

// TestFiltrosDoCatalogoChegamPeloHTTP: todo filtro declarado num relatório precisa de um parâmetro de query em RelatorioParams;
// sem ele a tela e a API HTTP mandam o filtro e o relatório nunca o recebe (o «loja» e o «ano» do Orçado × realizado ficaram assim).
func TestFiltrosDoCatalogoChegamPeloHTTP(t *testing.T) {
	recebidos := RelatorioParams{}.pedido().Filtros
	for _, d := range catalogoPadrao() {
		for _, f := range d.Info.Filtros {
			if _, ok := recebidos[f.ID]; !ok {
				t.Errorf("relatório %s: o filtro %q não tem parâmetro em RelatorioParams (http.go)", d.Info.ID, f.ID)
			}
		}
	}
}
