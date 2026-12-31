package painel

import (
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// TEST-117: contas puras do painel que decidem o ritmo da meta, a variação contra o período anterior e as séries por dia e mês.

// diasDoMes é a tabela do calendário escrita à mão (independente do br.FimMes que a produção usa).
func diasDoMes(t time.Time) int {
	switch t.Month() {
	case time.February:
		if a := t.Year(); a%4 == 0 && (a%100 != 0 || a%400 == 0) {
			return 29
		}
		return 28
	case time.April, time.June, time.September, time.November:
		return 30
	}
	return 31
}

func dataISO(t time.Time) string { return t.Format("2006-01-02") }

func percentualEsperado(passados, dias int) decimal.Decimal {
	return decimal.NewFromInt(int64(passados)).Div(decimal.NewFromInt(int64(dias))).Mul(decimal.NewFromInt(100))
}

// O mês corrente conta os dias até hoje (o relógio do servidor): o esperado do ritmo é dia/dias do mês.
func TestMesDoPeriodoNoMesCorrenteContaOsDiasAteHoje(t *testing.T) {
	h := hoje()
	dias := diasDoMes(h)
	casos := []struct {
		nome string
		ate  time.Time
	}{
		{"hoje", h},
		{"primeiro dia do mês", br.InicioMesEm(h, time.UTC)},
		{"último dia do mês", br.FimMes(br.InicioMesEm(h, time.UTC))},
		{"ano que vem (não passa de hoje)", h.AddDate(1, 0, 0)},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ini, fim, passados, esperado := mesDoPeriodo(dataISO(c.ate))
			if ini.Day() != 1 || ini.Month() != h.Month() || ini.Year() != h.Year() {
				t.Fatalf("início %s não é o 1º do mês corrente", ini)
			}
			if fim.Day() != dias || fim.Month() != h.Month() {
				t.Fatalf("fim %s: esperava o dia %d do mês corrente", fim, dias)
			}
			if passados != h.Day() {
				t.Fatalf("dias passados: %d, esperava %d", passados, h.Day())
			}
			if !esperado.Equal(percentualEsperado(h.Day(), dias)) {
				t.Fatalf("esperado %s%%, queria %s%%", esperado, percentualEsperado(h.Day(), dias))
			}
		})
	}
}

// Mês já fechado: o mês inteiro conta como passado (100 %), seja qual for o dia pedido dentro dele.
func TestMesDoPeriodoMesPassadoValeOMesInteiro(t *testing.T) {
	casos := []struct {
		nome, ate string
		dias      int
		fim       string
	}{
		{"mês de 31 dias, dia 1", "2024-03-01", 31, "2024-03-31"},
		{"mês de 31 dias, último dia", "2024-03-31", 31, "2024-03-31"},
		{"mês de 30 dias", "2024-04-15", 30, "2024-04-30"},
		{"fevereiro bissexto", "2024-02-10", 29, "2024-02-29"},
		{"fevereiro comum", "2023-02-10", 28, "2023-02-28"},
		{"fevereiro bissexto, dia 29", "2024-02-29", 29, "2024-02-29"},
		{"virada do ano", "2023-12-31", 31, "2023-12-31"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ini, fim, passados, esperado := mesDoPeriodo(c.ate)
			if ini.Day() != 1 || dataISO(fim) != c.fim {
				t.Fatalf("mês %s..%s, queria fim %s", dataISO(ini), dataISO(fim), c.fim)
			}
			if passados != c.dias {
				t.Fatalf("dias passados %d, queria %d", passados, c.dias)
			}
			if !esperado.Equal(decimal.NewFromInt(100)) {
				t.Fatalf("esperado %s%%, queria 100%%", esperado)
			}
		})
	}
}

// Quem chama (Service.Dados) já rejeita data fora do formato; a função em si cai em janeiro do ano 1 (mês fechado, 100 %).
func TestMesDoPeriodoDataForaDoFormatoCaiNoAnoUm(t *testing.T) {
	for _, ate := range []string{"", "15/12/2026", "2026-13-40", "abc"} {
		ini, fim, passados, esperado := mesDoPeriodo(ate)
		if ini.Year() != 1 || ini.Month() != time.January || fim.Day() != 31 || passados != 31 || !esperado.Equal(decimal.NewFromInt(100)) {
			t.Fatalf("%q: %s..%s, %d dias, %s%%", ate, ini, fim, passados, esperado)
		}
	}
}

func TestVariacao(t *testing.T) {
	casos := []struct {
		nome, valor, anterior, quer string
	}{
		{"alta", "110", "100", "10.0"},
		{"queda", "90", "100", "-10.0"},
		{"igual", "100", "100", "0.0"},
		{"zerou", "0", "100", "-100.0"},
		{"anterior zero não divide", "50", "0", ""},
		{"os dois zero", "0", "0", ""},
		{"anterior zero com casas", "0.00", "0.00", ""},
		{"anterior negativo usa o módulo (melhorou)", "-50", "-100", "50.0"},
		{"anterior negativo usa o módulo (piorou)", "-150", "-100", "-50.0"},
		{"anterior negativo e valor positivo", "20", "-100", "120.0"},
		{"arredonda em uma casa (queda)", "1", "3", "-66.7"},
		{"arredonda em uma casa (alta)", "4", "3", "33.3"},
		{"mais de 1000 %", "1010", "10", "10000.0"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := variacao(decimal.RequireFromString(c.valor), decimal.RequireFromString(c.anterior)); got != c.quer {
				t.Fatalf("variacao(%s, %s) = %q, queria %q", c.valor, c.anterior, got, c.quer)
			}
		})
	}
}

func TestSequenciaPorDia(t *testing.T) {
	casos := []struct {
		nome, de, ate string
		quer          []string
	}{
		{"um dia só", "2026-12-15", "2026-12-15", []string{"2026-12-15"}},
		{"cruza o ano", "2026-12-30", "2027-01-02", []string{"2026-12-30", "2026-12-31", "2027-01-01", "2027-01-02"}},
		{"fevereiro bissexto", "2028-02-27", "2028-03-01", []string{"2028-02-27", "2028-02-28", "2028-02-29", "2028-03-01"}},
		{"fevereiro comum", "2027-02-27", "2027-03-01", []string{"2027-02-27", "2027-02-28", "2027-03-01"}},
		{"fim antes do início", "2026-12-15", "2026-12-14", nil},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := sequencia(c.de, c.ate, "dia"); !slices.Equal(got, c.quer) {
				t.Fatalf("sequencia(%s, %s) = %v, queria %v", c.de, c.ate, got, c.quer)
			}
		})
	}
}

func TestSequenciaPorMes(t *testing.T) {
	casos := []struct {
		nome, de, ate string
		quer          []string
	}{
		{"mesmo mês, dias no meio", "2026-12-10", "2026-12-20", []string{"2026-12"}},
		{"cruza o ano (começa no meio do mês)", "2026-11-15", "2027-02-03", []string{"2026-11", "2026-12", "2027-01", "2027-02"}},
		{"ano inteiro", "2027-01-01", "2027-12-31", []string{"2027-01", "2027-02", "2027-03", "2027-04", "2027-05", "2027-06", "2027-07", "2027-08", "2027-09", "2027-10", "2027-11", "2027-12"}},
		{"último dia de um mês até o 1º do seguinte", "2026-12-31", "2027-01-01", []string{"2026-12", "2027-01"}},
		{"fim antes do início", "2026-12-15", "2026-11-30", nil},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := sequencia(c.de, c.ate, "mes"); !slices.Equal(got, c.quer) {
				t.Fatalf("sequencia(%s, %s) = %v, queria %v", c.de, c.ate, got, c.quer)
			}
		})
	}
}

// O painel só tem dia e mês: qualquer outro agrupamento (como «semana») cai na série diária, sem erro.
func TestSequenciaAgrupamentoDesconhecidoViraDia(t *testing.T) {
	got := sequencia("2026-12-01", "2026-12-08", "semana")
	if len(got) != 8 || got[0] != "2026-12-01" || got[7] != "2026-12-08" {
		t.Fatalf("agrupamento desconhecido: %v", got)
	}
}

func TestSequenciaAgrupamentoAuto(t *testing.T) {
	casos := []struct {
		nome, de, ate, escolha, quer string
	}{
		{"escolha dia vale mesmo com período longo", "2026-01-01", "2026-12-31", "dia", "dia"},
		{"escolha mês vale mesmo com período curto", "2026-12-01", "2026-12-07", "mes", "mes"},
		{"auto curto", "2026-12-01", "2026-12-31", "auto", "dia"},
		{"auto até 92 dias fica em dia", "2026-01-01", "2026-04-03", "auto", "dia"},
		{"auto acima de 92 dias vira mês", "2026-01-01", "2026-04-04", "auto", "mes"},
		{"valor desconhecido segue o auto", "2026-01-01", "2026-12-31", "semana", "mes"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := agrupamentoAuto(c.de, c.ate, c.escolha); got != c.quer {
				t.Fatalf("agrupamentoAuto = %q, queria %q", got, c.quer)
			}
		})
	}
}

func TestSequenciaRotuloPonto(t *testing.T) {
	if got := rotuloPonto("2026-12-05", "dia"); got != "05/12" {
		t.Fatalf("dia: %q", got)
	}
	if got := rotuloPonto("2026-12", "mes"); got != "12/2026" {
		t.Fatalf("mês: %q", got)
	}
}

func TestOrdenarPontos(t *testing.T) {
	ponto := func(rotulo, valor string) PainelPontoSerie { return PainelPontoSerie{Rotulo: rotulo, Valor: valor} }
	rotulos := func(p []PainelPontoSerie) []string {
		var out []string
		for _, x := range p {
			out = append(out, x.Rotulo)
		}
		return out
	}
	t.Run("maior valor primeiro", func(t *testing.T) {
		p := []PainelPontoSerie{ponto("a", "10.00"), ponto("b", "250.50"), ponto("c", "99.99")}
		ordenarPontos(p)
		if got := rotulos(p); !slices.Equal(got, []string{"b", "c", "a"}) {
			t.Fatalf("ordem %v", got)
		}
	})
	t.Run("compara como número, não como texto", func(t *testing.T) {
		p := []PainelPontoSerie{ponto("a", "9.00"), ponto("b", "100.00")}
		ordenarPontos(p)
		if got := rotulos(p); !slices.Equal(got, []string{"b", "a"}) {
			t.Fatalf("ordem %v", got)
		}
	})
	t.Run("empate pelo rótulo", func(t *testing.T) {
		p := []PainelPontoSerie{ponto("z", "5.00"), ponto("a", "5.00"), ponto("m", "5.00")}
		ordenarPontos(p)
		if got := rotulos(p); !slices.Equal(got, []string{"a", "m", "z"}) {
			t.Fatalf("ordem %v", got)
		}
	})
	t.Run("negativos ficam por último e valor ilegível vale zero", func(t *testing.T) {
		p := []PainelPontoSerie{ponto("neg", "-3.00"), ponto("ruim", "abc"), ponto("pos", "1.00")}
		ordenarPontos(p)
		if got := rotulos(p); !slices.Equal(got, []string{"pos", "ruim", "neg"}) {
			t.Fatalf("ordem %v", got)
		}
	})
	t.Run("vazio e um só item", func(t *testing.T) {
		ordenarPontos(nil)
		um := []PainelPontoSerie{ponto("a", "1.00")}
		ordenarPontos(um)
		if um[0].Rotulo != "a" {
			t.Fatal("um só item mudou")
		}
	})
}
