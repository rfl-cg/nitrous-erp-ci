package estoque

import (
	"strings"
	"testing"
	"time"
)

// UX-67: o PDF do recall diz «1 venda» no singular; de zero e de dois para cima segue como era.
func TestSubtituloRastroPlural(t *testing.T) {
	agora := time.Date(2026, 12, 1, 15, 4, 0, 0, time.UTC)
	for _, c := range []struct {
		n    int
		quer string
	}{{1, "1 venda em posse dos clientes"}, {0, "0 vendas em posse dos clientes"}, {2, "2 vendas em posse dos clientes"}, {80, "80 vendas em posse dos clientes"}} {
		r := RastroLote{ItemNome: "Produto", ItemCodigo: "P01", Clientes: make([]RastroCliente, c.n)}
		if got := subtituloRastro(r, agora); !strings.HasPrefix(got, "Produto (P01) · gerado em ") || !strings.HasSuffix(got, c.quer) {
			t.Errorf("n=%d: %q", c.n, got)
		}
	}
}
