package agendados

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

func em(ano int, mes time.Month, dia, h, m int) time.Time {
	return time.Date(ano, mes, dia, h, m, 0, 0, br.Fuso)
}

func TestProximaExecucao(t *testing.T) {
	casos := []struct {
		nome string
		r    regra
		apos time.Time
		quer time.Time
	}{
		{"diário, ainda hoje", regra{Frequencia: "diario", Hora: "08:00"}, em(2026, 12, 2, 7, 59), em(2026, 12, 2, 8, 0)},
		{"diário, exatamente na hora vai para amanhã (não repete)", regra{Frequencia: "diario", Hora: "08:00"}, em(2026, 12, 2, 8, 0), em(2026, 12, 3, 8, 0)},
		{"diário, depois da hora", regra{Frequencia: "diario", Hora: "08:00"}, em(2026, 12, 2, 8, 1), em(2026, 12, 3, 8, 0)},
		{"diário, virada de ano", regra{Frequencia: "diario", Hora: "23:30"}, em(2026, 12, 31, 23, 30), em(2027, 1, 1, 23, 30)},
		{"semanal, segunda a partir de quarta", regra{Frequencia: "semanal", Hora: "09:15", DiaSemana: 1}, em(2026, 12, 2, 10, 0), em(2026, 12, 7, 9, 15)},
		{"semanal, domingo (7)", regra{Frequencia: "semanal", Hora: "09:00", DiaSemana: 7}, em(2026, 12, 2, 10, 0), em(2026, 12, 6, 9, 0)},
		{"semanal, mesmo dia antes da hora", regra{Frequencia: "semanal", Hora: "18:00", DiaSemana: 3}, em(2026, 12, 2, 10, 0), em(2026, 12, 2, 18, 0)},
		{"semanal, mesmo dia depois da hora", regra{Frequencia: "semanal", Hora: "08:00", DiaSemana: 3}, em(2026, 12, 2, 10, 0), em(2026, 12, 9, 8, 0)},
		{"mensal, dia 15 ainda neste mês", regra{Frequencia: "mensal", Hora: "07:00", DiaMes: 15}, em(2026, 12, 2, 10, 0), em(2026, 12, 15, 7, 0)},
		{"mensal, dia 1 vai para o mês que vem", regra{Frequencia: "mensal", Hora: "07:00", DiaMes: 1}, em(2026, 12, 2, 10, 0), em(2027, 1, 1, 7, 0)},
		{"mensal, dia 31 em fevereiro vira o último dia", regra{Frequencia: "mensal", Hora: "07:00", DiaMes: 31}, em(2027, 2, 1, 0, 0), em(2027, 2, 28, 7, 0)},
		{"mensal, dia 31 em ano bissexto", regra{Frequencia: "mensal", Hora: "07:00", DiaMes: 31}, em(2028, 2, 1, 0, 0), em(2028, 2, 29, 7, 0)},
	}
	for _, c := range casos {
		got := proximaExecucao(c.r, c.apos)
		if !got.Equal(c.quer) {
			t.Errorf("%s: veio %s, queria %s", c.nome, got.In(br.Fuso), c.quer)
		}
		if !got.After(c.apos) {
			t.Errorf("%s: o próximo envio tem de ser depois de %s", c.nome, c.apos)
		}
	}
}

// O horário é o de Brasília, não o de UTC: 23:30 em Brasília já é o dia seguinte em UTC, e as 08:00 de Brasília são 11:00 UTC.
func TestProximaExecucaoFusoBrasilia(t *testing.T) {
	apos := time.Date(2026, 12, 3, 2, 0, 0, 0, time.UTC) // 23:00 de 02/12 em Brasília
	got := proximaExecucao(regra{Frequencia: "diario", Hora: "23:30"}, apos)
	if want := time.Date(2026, 12, 3, 2, 30, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("23:30 de Brasília: veio %s UTC, queria %s", got.UTC(), want)
	}
	got = proximaExecucao(regra{Frequencia: "diario", Hora: "08:00"}, time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC))
	if want := time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("08:00 de Brasília: veio %s UTC, queria %s", got.UTC(), want)
	}
}
