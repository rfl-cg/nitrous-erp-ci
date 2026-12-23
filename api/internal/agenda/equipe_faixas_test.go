package agenda

import (
	"testing"
	"time"
)

func TestJuntarFaixas(t *testing.T) {
	f := func(ini, fim string, dia bool) AgendaFaixa {
		return AgendaFaixa{Inicio: hora(ini), Fim: hora(fim), DiaTodo: dia}
	}
	casos := []struct {
		nome string
		in   []AgendaFaixa
		quer []AgendaFaixa
	}{
		{"sem faixas devolve lista vazia, não nula", nil, []AgendaFaixa{}},
		{"uma faixa passa igual", []AgendaFaixa{f("2026-12-10T09:00:00-03:00", "2026-12-10T10:00:00-03:00", false)},
			[]AgendaFaixa{f("2026-12-10T09:00:00-03:00", "2026-12-10T10:00:00-03:00", false)}},
		{"ordena as que vieram fora de ordem", []AgendaFaixa{
			f("2026-12-10T14:00:00-03:00", "2026-12-10T15:00:00-03:00", false),
			f("2026-12-10T09:00:00-03:00", "2026-12-10T10:00:00-03:00", false),
		}, []AgendaFaixa{
			f("2026-12-10T09:00:00-03:00", "2026-12-10T10:00:00-03:00", false),
			f("2026-12-10T14:00:00-03:00", "2026-12-10T15:00:00-03:00", false),
		}},
		{"funde as que se tocam (fim == início)", []AgendaFaixa{
			f("2026-12-10T09:00:00-03:00", "2026-12-10T10:00:00-03:00", false),
			f("2026-12-10T10:00:00-03:00", "2026-12-10T11:00:00-03:00", false),
		}, []AgendaFaixa{f("2026-12-10T09:00:00-03:00", "2026-12-10T11:00:00-03:00", false)}},
		{"funde as que se sobrepõem", []AgendaFaixa{
			f("2026-12-10T09:00:00-03:00", "2026-12-10T10:30:00-03:00", false),
			f("2026-12-10T10:00:00-03:00", "2026-12-10T11:00:00-03:00", false),
		}, []AgendaFaixa{f("2026-12-10T09:00:00-03:00", "2026-12-10T11:00:00-03:00", false)}},
		{"faixa contida em outra não encurta o fim", []AgendaFaixa{
			f("2026-12-10T09:00:00-03:00", "2026-12-10T12:00:00-03:00", false),
			f("2026-12-10T10:00:00-03:00", "2026-12-10T11:00:00-03:00", false),
		}, []AgendaFaixa{f("2026-12-10T09:00:00-03:00", "2026-12-10T12:00:00-03:00", false)}},
		{"não funde as que têm vão de um minuto", []AgendaFaixa{
			f("2026-12-10T09:00:00-03:00", "2026-12-10T10:00:00-03:00", false),
			f("2026-12-10T10:01:00-03:00", "2026-12-10T11:00:00-03:00", false),
		}, []AgendaFaixa{
			f("2026-12-10T09:00:00-03:00", "2026-12-10T10:00:00-03:00", false),
			f("2026-12-10T10:01:00-03:00", "2026-12-10T11:00:00-03:00", false),
		}},
		{"encadeia várias (A toca B, B sobrepõe C) e deixa a última à parte", []AgendaFaixa{
			f("2026-12-10T13:00:00-03:00", "2026-12-10T14:00:00-03:00", false),
			f("2026-12-10T10:30:00-03:00", "2026-12-10T11:30:00-03:00", false),
			f("2026-12-10T09:00:00-03:00", "2026-12-10T10:00:00-03:00", false),
			f("2026-12-10T10:00:00-03:00", "2026-12-10T10:45:00-03:00", false),
		}, []AgendaFaixa{
			f("2026-12-10T09:00:00-03:00", "2026-12-10T11:30:00-03:00", false),
			f("2026-12-10T13:00:00-03:00", "2026-12-10T14:00:00-03:00", false),
		}},
		{"funde atravessando a meia-noite de Brasília (02:30 UTC)", []AgendaFaixa{
			f("2026-12-10T23:30:00-03:00", "2026-12-11T00:15:00-03:00", false),
			f("2026-12-11T00:00:00-03:00", "2026-12-11T00:45:00-03:00", false),
		}, []AgendaFaixa{f("2026-12-10T23:30:00-03:00", "2026-12-11T00:45:00-03:00", false)}},
		{"mesmo instante em fusos diferentes conta como tocar", []AgendaFaixa{
			f("2026-12-10T23:00:00-03:00", "2026-12-11T00:00:00-03:00", false),
			f("2026-12-11T03:00:00Z", "2026-12-11T04:00:00Z", false),
		}, []AgendaFaixa{f("2026-12-10T23:00:00-03:00", "2026-12-11T04:00:00Z", false)}},
		{"dia todo só continua dia todo se todas as fundidas forem", []AgendaFaixa{
			f("2026-12-10T00:00:00-03:00", "2026-12-11T00:00:00-03:00", true),
			f("2026-12-10T09:00:00-03:00", "2026-12-10T10:00:00-03:00", false),
		}, []AgendaFaixa{f("2026-12-10T00:00:00-03:00", "2026-12-11T00:00:00-03:00", false)}},
		{"duas de dia todo seguidas continuam dia todo", []AgendaFaixa{
			f("2026-12-10T00:00:00-03:00", "2026-12-11T00:00:00-03:00", true),
			f("2026-12-11T00:00:00-03:00", "2026-12-12T00:00:00-03:00", true),
		}, []AgendaFaixa{f("2026-12-10T00:00:00-03:00", "2026-12-12T00:00:00-03:00", true)}},
		{"virada de ano", []AgendaFaixa{
			f("2026-12-31T23:00:00-03:00", "2027-01-01T00:00:00-03:00", false),
			f("2027-01-01T00:00:00-03:00", "2027-01-01T01:00:00-03:00", false),
		}, []AgendaFaixa{f("2026-12-31T23:00:00-03:00", "2027-01-01T01:00:00-03:00", false)}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got := juntarFaixas(c.in)
			if got == nil {
				t.Fatal("devolveu nil")
			}
			if len(got) != len(c.quer) {
				t.Fatalf("%d faixas, quer %d: %+v", len(got), len(c.quer), got)
			}
			for i := range got {
				if !got[i].Inicio.Equal(c.quer[i].Inicio) || !got[i].Fim.Equal(c.quer[i].Fim) || got[i].DiaTodo != c.quer[i].DiaTodo {
					t.Errorf("faixa %d = %+v, quer %+v", i, got[i], c.quer[i])
				}
			}
			// Nenhuma faixa de saída se toca nem se sobrepõe, e todas estão em ordem.
			for i := 1; i < len(got); i++ {
				if !got[i].Inicio.After(got[i-1].Fim) {
					t.Errorf("faixas %d e %d ainda se tocam", i-1, i)
				}
			}
		})
	}
}

// OcupadoMin soma a duração das faixas já juntadas: sobreposição não pode contar em dobro.
func TestJuntarFaixasNaoContaEmDobro(t *testing.T) {
	fs := juntarFaixas([]AgendaFaixa{
		{Inicio: hora("2026-12-10T09:00:00-03:00"), Fim: hora("2026-12-10T10:00:00-03:00")},
		{Inicio: hora("2026-12-10T09:30:00-03:00"), Fim: hora("2026-12-10T10:30:00-03:00")},
	})
	min := 0
	for _, f := range fs {
		min += int(f.Fim.Sub(f.Inicio) / time.Minute)
	}
	if min != 90 {
		t.Errorf("minutos = %d, quer 90", min)
	}
}
