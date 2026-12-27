package agenda

import (
	"testing"
	"time"
)

func TestTextoDoAviso(t *testing.T) {
	casos := []struct {
		nome, titulo, tipo, local string
		inicio, agora             time.Time
		diaTodo                   bool
		querTitulo, querTexto     string
	}{
		{
			nome: "compromisso com local e antecedência em minutos", titulo: "Reunião", tipo: TipoCompromisso, local: "Sala 1",
			inicio: hora("2026-12-10T15:00:00-03:00"), agora: hora("2026-12-10T14:45:00-03:00"),
			querTitulo: "Reunião (em 15 min)", querTexto: "Compromisso · 10/12 às 15:00 · Sala 1",
		},
		{
			nome: "tarefa sem local, antecedência em horas cheias", titulo: "Conferir caixa", tipo: TipoTarefa,
			inicio: hora("2026-12-10T15:00:00-03:00"), agora: hora("2026-12-10T13:00:00-03:00"),
			querTitulo: "Conferir caixa (em 2 h)", querTexto: "Tarefa · 10/12 às 15:00",
		},
		{
			nome: "horas e minutos", titulo: "Ligar", tipo: TipoRetorno,
			inicio: hora("2026-12-10T15:00:00-03:00"), agora: hora("2026-12-10T13:30:00-03:00"),
			querTitulo: "Ligar (em 1 h 30 min)", querTexto: "Retorno · 10/12 às 15:00",
		},
		{
			nome: "lembrete: o tipo vira o nome", titulo: "Pagar boleto", tipo: TipoLembrete,
			inicio: hora("2026-12-10T08:00:00-03:00"), agora: hora("2026-12-10T08:00:00-03:00"),
			querTitulo: "Pagar boleto", querTexto: "Lembrete · 10/12 às 08:00",
		},
		{
			nome: "já começou (antecedência negativa): título sem «em»", titulo: "Reunião", tipo: TipoCompromisso,
			inicio: hora("2026-12-10T15:00:00-03:00"), agora: hora("2026-12-10T15:10:00-03:00"),
			querTitulo: "Reunião", querTexto: "Compromisso · 10/12 às 15:00",
		},
		{
			nome: "faltam 24 h ou mais: sem «em»", titulo: "Reunião", tipo: TipoCompromisso,
			inicio: hora("2026-12-11T15:00:00-03:00"), agora: hora("2026-12-10T15:00:00-03:00"),
			querTitulo: "Reunião", querTexto: "Compromisso · 11/12 às 15:00",
		},
		{
			nome: "faltam 23 h 59 min: ainda diz o «em»", titulo: "Reunião", tipo: TipoCompromisso,
			inicio: hora("2026-12-11T15:00:00-03:00"), agora: hora("2026-12-10T15:01:00-03:00"),
			querTitulo: "Reunião (em 23 h 59 min)", querTexto: "Compromisso · 11/12 às 15:00",
		},
		{
			nome: "dia inteiro: sem hora e sem «em»", titulo: "Feriado", tipo: TipoLembrete, diaTodo: true,
			inicio: hora("2026-12-25T00:00:00-03:00"), agora: hora("2026-12-24T22:00:00-03:00"),
			querTitulo: "Feriado", querTexto: "Lembrete · 25/12, o dia todo",
		},
		{
			nome: "dia inteiro com local", titulo: "Inventário", tipo: TipoTarefa, diaTodo: true, local: "Depósito",
			inicio: hora("2026-12-10T00:00:00-03:00"), agora: hora("2026-12-10T00:00:00-03:00"),
			querTitulo: "Inventário", querTexto: "Tarefa · 10/12, o dia todo · Depósito",
		},
		{
			// 02:30 UTC de 11/12 ainda é 23:30 de 10/12 em Brasília.
			nome: "UTC que cai no dia anterior em Brasília", titulo: "Fechamento", tipo: TipoCompromisso,
			inicio: time.Date(2026, 12, 11, 2, 30, 0, 0, time.UTC), agora: time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC),
			querTitulo: "Fechamento (em 30 min)", querTexto: "Compromisso · 10/12 às 23:30",
		},
		{
			nome: "meia-noite de Brasília (03:00 UTC) fica no dia certo", titulo: "Virada", tipo: TipoTarefa,
			inicio: time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC), agora: time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC),
			querTitulo: "Virada", querTexto: "Tarefa · 11/12 às 00:00",
		},
		{
			nome: "dia inteiro guardado em UTC (02:59) ainda é o dia anterior em Brasília", titulo: "Folga", tipo: TipoLembrete, diaTodo: true,
			inicio: time.Date(2026, 12, 11, 2, 59, 0, 0, time.UTC), agora: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
			querTitulo: "Folga", querTexto: "Lembrete · 10/12, o dia todo",
		},
		{
			nome: "virada de ano em Brasília", titulo: "Ceia", tipo: TipoCompromisso,
			inicio: time.Date(2027, 1, 1, 2, 59, 0, 0, time.UTC), agora: time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC),
			querTitulo: "Ceia (em 6 h 59 min)", querTexto: "Compromisso · 31/12 às 23:59",
		},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			titulo, texto := textoDoAviso(c.titulo, c.tipo, c.inicio, c.diaTodo, c.local, c.agora)
			if titulo != c.querTitulo {
				t.Errorf("título = %q, quer %q", titulo, c.querTitulo)
			}
			if texto != c.querTexto {
				t.Errorf("texto = %q, quer %q", texto, c.querTexto)
			}
		})
	}
}

func TestMinutos(t *testing.T) {
	for m, quer := range map[int]string{1: "1 min", 59: "59 min", 60: "1 h", 61: "1 h 1 min", 90: "1 h 30 min", 120: "2 h", 1439: "23 h 59 min"} {
		if got := minutos(m); got != quer {
			t.Errorf("minutos(%d) = %q, quer %q", m, got, quer)
		}
	}
}
