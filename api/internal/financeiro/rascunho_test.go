package financeiro

import (
	"testing"
)

// hoje fixo: quarta-feira, 2 de dezembro de 2026
func TestResolverDataTexto(t *testing.T) {
	hj := dia("2026-12-02")
	casos := []struct {
		txt     string
		passado bool
		quer    string
	}{
		{"hoje", false, "2026-12-02"}, {"ontem", true, "2026-12-01"}, {"anteontem", true, "2026-11-30"}, {"amanhã", false, "2026-12-03"},
		{"sexta passada", true, "2026-11-27"}, {"quarta passada", true, "2026-11-25"}, {"segunda-feira passada", true, "2026-11-30"},
		{"sexta", false, "2026-12-04"}, {"sexta", true, "2026-11-27"}, {"quarta", true, "2026-12-02"},
		{"próxima quarta", false, "2026-12-09"}, {"sábado que vem", false, "2026-12-05"},
		{"dia 15", false, "2026-12-15"}, {"dia 1", false, "2027-01-01"}, {"dia 5", true, "2026-11-05"}, {"dia 2", true, "2026-12-02"},
		{"15/12", false, "2026-12-15"}, {"15/12", true, "2025-12-15"}, {"10/01/2027", false, "2027-01-10"}, {"3/4/27", false, "2027-04-03"},
		{"todo dia 10", false, "2026-12-10"}, {"todos os dias 1", false, "2027-01-01"}, {"todo mês dia 2", false, "2026-12-02"}, {"dia 31", true, "2026-11-30"},
		{"há 3 dias", true, "2026-11-29"}, {"3 dias atrás", true, "2026-11-29"}, {"daqui a 10 dias", false, "2026-12-12"}, {"em 7 dias", false, "2026-12-09"},
	}
	for _, c := range casos {
		got, ok := resolverDataTexto(c.txt, hj, c.passado)
		if !ok || got.Format("2006-01-02") != c.quer {
			t.Errorf("%q (passado=%v): veio %v %v, esperava %s", c.txt, c.passado, got.Format("2006-01-02"), ok, c.quer)
		}
	}
	for _, ruim := range []string{"", "qualquer dia", "dia 32", "31/02", "30/13"} {
		if _, ok := resolverDataTexto(ruim, hj, false); ok {
			t.Errorf("%q não deveria virar data", ruim)
		}
	}
}

// virada de ano: quinta-feira, 31 de dezembro de 2026
func TestResolverDataTextoViradaDeAno(t *testing.T) {
	hj := dia("2026-12-31")
	casos := []struct {
		txt     string
		passado bool
		quer    string
	}{
		{"ontem", true, "2026-12-30"}, {"amanhã", false, "2027-01-01"}, {"dia 31", false, "2026-12-31"}, {"dia 31", true, "2026-12-31"},
		{"dia 15", false, "2027-01-15"}, {"dia 15", true, "2026-12-15"}, {"sexta passada", true, "2026-12-25"}, {"sexta", false, "2027-01-01"},
		{"quinta passada", true, "2026-12-24"}, {"15/01", false, "2027-01-15"}, {"31/12", true, "2026-12-31"}, {"daqui a 2 dias", false, "2027-01-02"},
	}
	for _, c := range casos {
		got, ok := resolverDataTexto(c.txt, hj, c.passado)
		if !ok || got.Format("2006-01-02") != c.quer {
			t.Errorf("%q (passado=%v): veio %v %v, esperava %s", c.txt, c.passado, got.Format("2006-01-02"), ok, c.quer)
		}
	}
	// mês curto: «dia 31» dito em 1.º de março, de quem já pagou, é o último dia de fevereiro
	if got, ok := resolverDataTexto("dia 31", dia("2027-03-01"), true); !ok || got.Format("2006-01-02") != "2027-02-28" {
		t.Errorf("dia 31 em fevereiro: %v %v", got, ok)
	}
}

func TestValorDito(t *testing.T) {
	casos := map[string]string{"350": "350.00", "350,5": "350.50", "1.234,56": "1234.56", "R$ 1234.5": "1234.50", "1.234": "1234.00", "12.345.678": "12345678.00", "0,99": "0.99", "45,90 reais": "45.90", "10.5": "10.50", "1,2 mil": "1200.00", "2k": "2000.00", "2 mil": "2000.00", "1.5k": "1500.00", "2,5 mil reais": "2500.00", "R$ 3k": "3000.00", "0,5 mil": "500.00"}
	for in, quer := range casos {
		if got, ok := valorDito(in); !ok || got != quer {
			t.Errorf("%q: veio %q %v, esperava %q", in, got, ok, quer)
		}
	}
	for _, ruim := range []string{"", "abc", "0", "0,00", "1,2,3", "-5", "12,345", "mil", "k", "abc mil", "0 mil"} {
		if v, ok := valorDito(ruim); ok {
			t.Errorf("%q não deveria virar valor (%q)", ruim, v)
		}
	}
}

func TestLimpaRecorrencia(t *testing.T) {
	for in, quer := range map[string]string{"luz todo": "luz", "luz todo mês": "luz", "Aluguel todos os dias": "Aluguel", "luz, mensal": "luz", "internet mensalmente": "internet", "todo o estoque": "todo o estoque", "luz": "luz", "": ""} {
		if got := limpaRecorrencia(in); got != quer {
			t.Errorf("%q: veio %q, esperava %q", in, got, quer)
		}
	}
}
