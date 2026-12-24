package relatorios

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/br"

	"github.com/shopspring/decimal"
)

func TestFormulaAvalia(t *testing.T) {
	vals := map[string]decimal.Decimal{"a": decimal.NewFromInt(10), "b": decimal.NewFromInt(4), "z": decimal.Zero}
	tem := map[string]bool{"a": true, "b": true, "z": true}
	casos := map[string]string{
		"[a]+[b]*2": "18", "([a]+[b])*2": "28", "-[a]+[b]": "-6", "[a]/[b]": "2.5", "round([a]/3;2)": "3.33", "max([a];[b])": "10", "min([a],[b],1)": "1",
		"media([a];[b])": "7", "abs([b]-[a])": "6", "2,5*2": "5", "--[a]": "10", "[a]-[b]-1": "5", "[a]/[b]/5": "0.5", "max(1,5)": "5", "max(5,[a])": "10", "min(2,5;1)": "1", "round(2.567;2)": "2.57", "max(1,5)+2,5": "7.5",
	}
	for expr, esperado := range casos {
		f, err := LerFormula(expr)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
			continue
		}
		v, ok := f.Avaliar(vals, tem)
		if !ok || v.String() != esperado {
			t.Errorf("%s = %v (ok=%v), esperava %s", expr, v, ok, esperado)
		}
	}
	for _, expr := range []string{"[a]/[z]", "[a]/([b]-[b])", "[a]+[sem_valor]", "round([a];-1)", "round([a];20)", "[a]*1000000000000000", "[a]*[a]*[a]*[a]*[a]*[a]*[a]*[a]*[a]*[a]*[a]*[a]*[a]*[a]*[a]*[a]*[a]*[a]*[a]*[a]"} {
		f, err := LerFormula(expr)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
			continue
		}
		if _, ok := f.Avaliar(vals, tem); ok {
			t.Errorf("%s deveria dar «sem valor»", expr)
		}
	}
	for _, expr := range []string{"", "   ", "1+", "(1", "1)", "[a", "[A]", "[a b]", "foo(1)", "abs()", "abs(1;2)", "round(1;2;3)", "'x'", "1 2", "a+1", "[a]=1", "1;2", "[a]@2", "0x10", "1.2.3", "99999999999999999999"} {
		if _, err := LerFormula(expr); err == nil {
			t.Errorf("%q deveria ser recusada", expr)
		}
	}
}

func TestPeriodoRelativo(t *testing.T) {
	for _, p := range []string{"mes_atual", "mes_anterior", "ultimos_30", "ano_atual"} {
		de, ate, ok := periodoRelativo(p)
		if !ok || len(de) != 10 || len(ate) != 10 || de > ate {
			t.Errorf("%s: %s %s %v", p, de, ate, ok)
		}
	}
	if _, _, ok := periodoRelativo("fixo"); ok {
		t.Error("fixo não troca as datas")
	}
}

// FIX-01: quem chama PeriodoRelativoEm (relatorios/agendados e periodoRelativo) passa o dia civil de Brasília (br.DataISO(br.DataEm(agora)) /
// br.HojeData), meia-noite UTC. Perto da meia-noite o mês tem de ser o de Brasília, não o de UTC.
func TestPeriodoRelativoEmPertoDaMeiaNoite(t *testing.T) {
	casos := []struct {
		nome    string
		agora   time.Time
		periodo string
		de, ate string
	}{
		{"30/11 22h30 Brasília = 01/12 01:30 UTC", time.Date(2026, 12, 1, 1, 30, 0, 0, time.UTC), "mes_atual", "2026-11-01", "2026-11-30"},
		{"mes_anterior no mesmo instante", time.Date(2026, 12, 1, 1, 30, 0, 0, time.UTC), "mes_anterior", "2026-10-01", "2026-10-31"},
		{"31/12 23h59 Brasília = 01/01 02:59 UTC", time.Date(2027, 1, 1, 2, 59, 0, 0, time.UTC), "mes_atual", "2026-12-01", "2026-12-31"},
		{"ano_atual na virada", time.Date(2027, 1, 1, 2, 59, 0, 0, time.UTC), "ano_atual", "2026-01-01", "2026-12-31"},
		{"01/01 00h01 Brasília", time.Date(2027, 1, 1, 3, 1, 0, 0, time.UTC), "mes_anterior", "2026-12-01", "2026-12-31"},
		{"ultimos_7 na virada", time.Date(2027, 1, 1, 2, 59, 0, 0, time.UTC), "ultimos_7", "2026-12-25", "2026-12-31"},
		{"ontem em 01/03 bissexto (29/02 21h Brasília = 01/03 00h UTC)", time.Date(2028, 3, 1, 0, 0, 0, 0, time.UTC), "ontem", "2028-02-28", "2028-02-28"},
		{"fevereiro bissexto", time.Date(2028, 2, 29, 15, 0, 0, 0, time.UTC), "mes_atual", "2028-02-01", "2028-02-29"},
	}
	for _, c := range casos {
		hoje, _ := br.DataISO(br.DataEm(c.agora))
		de, ate, ok := PeriodoRelativoEm(c.periodo, hoje)
		if !ok || de != c.de || ate != c.ate {
			t.Errorf("%s: %s..%s (%v), esperado %s..%s", c.nome, de, ate, ok, c.de, c.ate)
		}
	}
}
