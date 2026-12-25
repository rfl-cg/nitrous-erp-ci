package financeiro

import (
	"testing"
	"time"
)

func dia(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestRefDaCompra(t *testing.T) {
	for _, c := range []struct {
		compra     string
		fechamento int
		ref        string
	}{
		{"2020-03-05", 10, "2020-03-01"},
		{"2020-03-10", 10, "2020-03-01"}, // no dia do fechamento ainda entra
		{"2020-03-11", 10, "2020-04-01"},
		{"2020-12-20", 10, "2021-01-01"}, // vira o ano
		{"2021-02-28", 31, "2021-02-01"}, // fevereiro não tem 31: fecha no 28
		{"2021-03-01", 31, "2021-03-01"},
		{"2024-02-29", 30, "2024-02-01"}, // bissexto
	} {
		if got := refDaCompra(dia(c.compra), c.fechamento).Format("2006-01-02"); got != c.ref {
			t.Errorf("compra %s fechamento %d: ref %s, esperava %s", c.compra, c.fechamento, got, c.ref)
		}
	}
}

func TestDatasDaFatura(t *testing.T) {
	for _, c := range []struct {
		ref              string
		fecha, vence     int
		wantFech, wantVc string
	}{
		{"2020-03-01", 10, 20, "2020-03-10", "2020-03-20"},
		{"2020-03-01", 20, 10, "2020-03-20", "2020-04-10"}, // vence antes de fechar: mês seguinte
		{"2020-03-01", 10, 10, "2020-03-10", "2020-04-10"}, // mesmo dia: mês seguinte
		{"2021-02-01", 31, 5, "2021-02-28", "2021-03-05"},
		{"2020-12-01", 25, 5, "2020-12-25", "2021-01-05"}, // vira o ano
		{"2021-01-01", 15, 31, "2021-01-15", "2021-01-31"},
		{"2021-02-01", 15, 31, "2021-02-15", "2021-02-28"}, // vencimento 31 em fevereiro
	} {
		f, v := datasDaFatura(dia(c.ref), c.fecha, c.vence)
		if f.Format("2006-01-02") != c.wantFech || v.Format("2006-01-02") != c.wantVc {
			t.Errorf("ref %s (%d/%d): %s e %s, esperava %s e %s", c.ref, c.fecha, c.vence, f.Format("2006-01-02"), v.Format("2006-01-02"), c.wantFech, c.wantVc)
		}
	}
}
