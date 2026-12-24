package financeiro

import (
	"testing"
	"time"
)

func fixaDia(a, m, d int) time.Time { return time.Date(a, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

// TEST-116: o próximo vencimento da conta fixa. Mês e ano respeitam o último dia do mês (31/01 + 1 mês = 28/02).
func TestSomarVencimentoDaContaFixa(t *testing.T) {
	casos := []struct {
		nome      string
		base      time.Time
		n, interv int
		unidade   string
		quer      time.Time
	}{
		{"31/01 + 1 mês cai em 28/02", fixaDia(2026, 1, 31), 1, 1, "mes", fixaDia(2026, 2, 28)},
		{"31/01 + 1 mês em ano bissexto cai em 29/02", fixaDia(2028, 1, 31), 1, 1, "mes", fixaDia(2028, 2, 29)},
		{"31/01 + 13 meses cai em 28/02 do ano seguinte", fixaDia(2026, 1, 31), 13, 1, "mes", fixaDia(2027, 2, 28)},
		{"31/12 + 1 mês cai em 31/01", fixaDia(2026, 12, 31), 1, 1, "mes", fixaDia(2027, 1, 31)},
		{"30/01 + 1 mês cai em 28/02", fixaDia(2026, 1, 30), 1, 1, "mes", fixaDia(2026, 2, 28)},
		{"31/03 + 1 mês cai em 30/04", fixaDia(2026, 3, 31), 1, 1, "mes", fixaDia(2026, 4, 30)},
		{"31/05 + 1 mês cai em 30/06", fixaDia(2026, 5, 31), 1, 1, "mes", fixaDia(2026, 6, 30)},
		{"15/01 + 1 mês mantém o dia", fixaDia(2026, 1, 15), 1, 1, "mes", fixaDia(2026, 2, 15)},
		{"31/01 + 2 meses (intervalo 2, n 1) cai em 31/03", fixaDia(2026, 1, 31), 1, 2, "mes", fixaDia(2026, 3, 31)},
		{"31/01 + 1 mês com intervalo 3 cai em 30/04", fixaDia(2026, 1, 31), 1, 3, "mes", fixaDia(2026, 4, 30)},
		{"unidade vazia vale mês", fixaDia(2026, 1, 31), 1, 1, "", fixaDia(2026, 2, 28)},
		{"a partir do dia 28 cai sempre no 28", fixaDia(2026, 2, 28), 1, 1, "mes", fixaDia(2026, 3, 28)},
		{"ano: 29/02/2028 + 1 ano cai em 28/02/2029", fixaDia(2028, 2, 29), 1, 1, "ano", fixaDia(2029, 2, 28)},
		{"ano: 29/02/2028 + 4 anos volta ao 29/02/2032", fixaDia(2028, 2, 29), 4, 1, "ano", fixaDia(2032, 2, 29)},
		{"ano: 15/06/2026 + 1 ano", fixaDia(2026, 6, 15), 1, 1, "ano", fixaDia(2027, 6, 15)},
		{"ano: intervalo 2", fixaDia(2026, 6, 15), 1, 2, "ano", fixaDia(2028, 6, 15)},
		{"semana: 7 dias", fixaDia(2026, 1, 28), 1, 1, "semana", fixaDia(2026, 2, 4)},
		{"semana: intervalo 2 e n 3 (42 dias)", fixaDia(2026, 12, 20), 3, 2, "semana", fixaDia(2027, 1, 31)},
		{"dia: vira o mês", fixaDia(2026, 1, 31), 1, 1, "dia", fixaDia(2026, 2, 1)},
		{"dia: 29/02/2028 + 1", fixaDia(2028, 2, 28), 1, 1, "dia", fixaDia(2028, 2, 29)},
		{"dia: intervalo 10 e n 2", fixaDia(2026, 12, 25), 2, 10, "dia", fixaDia(2027, 1, 14)},
		{"n = 0 não anda (mês)", fixaDia(2026, 1, 31), 0, 1, "mes", fixaDia(2026, 1, 31)},
		{"n = 0 não anda (dia)", fixaDia(2026, 1, 31), 0, 1, "dia", fixaDia(2026, 1, 31)},
		{"intervalo 0 não anda (mês)", fixaDia(2026, 1, 31), 5, 0, "mes", fixaDia(2026, 1, 31)},
		{"intervalo 0 não anda (semana)", fixaDia(2026, 1, 31), 5, 0, "semana", fixaDia(2026, 1, 31)},
		{"intervalo 0 não anda (ano)", fixaDia(2028, 2, 29), 5, 0, "ano", fixaDia(2028, 2, 29)},
	}
	for _, c := range casos {
		if got := somar(c.base, c.n, c.interv, c.unidade); !got.Equal(c.quer) || got.Location() != time.UTC {
			t.Errorf("%s: %s, queria %s", c.nome, got.Format("2006-01-02"), c.quer.Format("2006-01-02"))
		}
	}
}

// A n-ésima parcela sai sempre da data-base (não da anterior): 31/01 → 28/02 → 31/03, sem «encolher» para o dia 28.
func TestSomarSempreAPartirDaBase(t *testing.T) {
	base := fixaDia(2026, 1, 31)
	quer := []string{"2026-01-31", "2026-02-28", "2026-03-31", "2026-04-30", "2026-05-31", "2026-06-30", "2026-07-31", "2026-08-31", "2026-09-30", "2026-10-31", "2026-11-30", "2026-12-31", "2027-01-31", "2027-02-28"}
	for n, q := range quer {
		if got := somar(base, n, 1, "mes").Format("2006-01-02"); got != q {
			t.Errorf("n=%d: %s, queria %s", n, got, q)
		}
	}
}

// O resultado fica à meia-noite em UTC mesmo que a base venha com hora (os vencimentos são colunas date).
func TestSomarZeraAHoraNoMesEAno(t *testing.T) {
	base := time.Date(2026, 1, 31, 15, 30, 0, 0, time.UTC)
	for _, u := range []string{"mes", "ano"} {
		if got := somar(base, 1, 1, u); got.Hour() != 0 || got.Minute() != 0 {
			t.Errorf("%s: %v", u, got)
		}
	}
}

// Recuar (n negativo) também respeita o último dia do mês.
func TestSomarNegativoRecua(t *testing.T) {
	casos := []struct {
		base time.Time
		n    int
		quer time.Time
	}{
		{fixaDia(2026, 3, 31), -1, fixaDia(2026, 2, 28)},
		{fixaDia(2026, 1, 31), -2, fixaDia(2025, 11, 30)},
		{fixaDia(2026, 2, 28), -13, fixaDia(2025, 1, 28)},
	}
	for _, c := range casos {
		if got := somar(c.base, c.n, 1, "mes"); !got.Equal(c.quer) {
			t.Errorf("%s %+d mês: %s, queria %s", c.base.Format("2006-01-02"), c.n, got.Format("2006-01-02"), c.quer.Format("2006-01-02"))
		}
	}
}
