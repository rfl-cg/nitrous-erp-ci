package num

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

// DUP-249: DescontoAntecipacao (antes duas cópias em estoque/compras.go e vendas/pedidos.go; OE-11). Sem banco.
func TestDescontoAntecipacao(t *testing.T) {
	venc := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	casos := []struct {
		nome, pct, ate string
		wantPct        string
		wantAte        string // vazio = data zero
		erros          []string
	}{
		{"vazio: a parcela não tem", "", "", "0", "", nil},
		{"espaços contam como vazio", "  ", " ", "0", "", nil},
		{"válido", "2.5", "2026-12-20", "2.5", "2026-12-20", nil},
		{"no dia do vencimento", "10", "2026-12-31", "10", "2026-12-31", nil},
		{"data inválida: devolve zero", "5", "ontem", "0", "", []string{"parcelas.0.desconto_ate"}},
		{"passa do vencimento", "5", "2027-01-02", "5", "2027-01-02", []string{"parcelas.0.desconto_ate"}},
		{"cem por cento", "100", "2026-12-20", "100", "2026-12-20", []string{"parcelas.0.desconto_pct"}},
		{"zero por cento", "0", "2026-12-20", "0", "2026-12-20", []string{"parcelas.0.desconto_pct"}},
		{"três casas", "1.234", "2026-12-20", "1.234", "2026-12-20", []string{"parcelas.0.desconto_pct"}},
		{"só o percentual: falta o dia, devolve zero", "5", "", "0", "", []string{"parcelas.0.desconto_ate"}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := apperr.Fields{}
			p, d := DescontoAntecipacao(f, "parcelas.0", c.pct, c.ate, venc)
			if !p.Equal(decimal.RequireFromString(c.wantPct)) && c.wantPct != "0" {
				t.Fatalf("percentual %s; esperava %s", p, c.wantPct)
			}
			if c.wantAte == "" && !d.IsZero() {
				t.Fatalf("data %v; esperava zero", d)
			}
			if c.wantAte != "" && d.Format("2006-01-02") != c.wantAte {
				t.Fatalf("data %v; esperava %s", d, c.wantAte)
			}
			if len(f) != len(c.erros) {
				t.Fatalf("erros %v; esperava %v", f, c.erros)
			}
			for _, campo := range c.erros {
				if f[campo] == "" {
					t.Fatalf("erros %v; faltou %s", f, campo)
				}
			}
		})
	}
}
