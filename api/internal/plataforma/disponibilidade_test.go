package plataforma

import (
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

// CD-31: a conta da disponibilidade mensal, com relógio fixo.
func TestDisponibilidadeMensal(t *testing.T) {
	data := func(mes time.Month, dia, hora, min int) time.Time {
		return time.Date(2030, mes, dia, hora, min, 0, 0, br.Local())
	}
	// dia monta um dia medido a partir de intervalos [de, ate) em minutos desde a meia-noite
	dia := func(mes time.Month, d int, intervalos ...[2]int) diaMedido {
		b := []byte(strings.Repeat("0", minutosPorDia))
		for _, i := range intervalos {
			for m := i[0]; m < i[1]; m++ {
				b[m] = '1'
			}
		}
		return diaMedido{dia: data(mes, d, 0, 0), medidos: string(b)}
	}
	agora := data(time.April, 2, 0, 0)
	// medição desde 31/03 às 23:00, com os últimos 15 minutos sem registro; em 01/04, sem registro das 10:00 às 12:00 (a
	// manutenção) e por mais 24 minutos
	dias := []diaMedido{dia(time.March, 31, [2]int{1380, 1425}), dia(time.April, 1, [2]int{0, 600}, [2]int{720, 1416})}
	// manutenção de duas horas em abril, com duas janelas que se cruzam
	js := []periodoManutencao{{data(time.April, 1, 10, 0), data(time.April, 1, 11, 30)}, {data(time.April, 1, 11, 0), data(time.April, 1, 12, 0)}}

	got := calcularDisponibilidade(dias, js, agora)
	if len(got) != 2 || got[0].Mes != "2030-04" || got[1].Mes != "2030-03" {
		t.Fatalf("meses: %+v", got)
	}
	abril, marco := got[0], got[1]
	// 1440 min no dia, 120 em manutenção: 1320 cobrados, 24 fora
	if abril.MinutosManutencao != 120 || abril.MinutosFora != 24 || abril.Percentual != 98.18 || !abril.Parcial {
		t.Fatalf("abril: %+v", abril)
	}
	if marco.MinutosFora != 15 || marco.Percentual != 75 || marco.MinutosManutencao != 0 || !marco.Parcial {
		t.Fatalf("março: %+v", marco)
	}
	// sem a manutenção, os mesmos minutos sem registro voltam a contar
	if sem := calcularDisponibilidade(dias, nil, agora); sem[0].MinutosFora != 144 {
		t.Fatalf("sem manutenção: %+v", sem[0])
	}
	if n := len(calcularDisponibilidade(nil, nil, agora)); n != 0 {
		t.Fatalf("sem medição não há mês: %d", n)
	}
	// o minuto corrente já medido não encobre o minuto que faltou
	corrente := calcularDisponibilidade([]diaMedido{dia(time.April, 1, [2]int{600, 601}, [2]int{602, 603})}, nil, data(time.April, 1, 10, 2).Add(30*time.Second))
	if corrente[0].MinutosFora != 1 {
		t.Fatalf("minuto corrente: %+v", corrente)
	}
}

// N4: manutenção nunca encerrada não sai da conta para sempre.
func TestJanelaDeManutencaoTemTeto(t *testing.T) {
	inicio := time.Date(2030, time.April, 1, 10, 0, 0, 0, br.Local())
	js := janelasDeManutencao(documentoStatus{Incidentes: []incidenteStatus{{Tipo: statusManutencao, Inicio: inicio}}}, inicio.Add(72*time.Hour))
	if len(js) != 1 || !js[0].ate.Equal(inicio.Add(12*time.Hour)) {
		t.Fatalf("janelas: %+v", js)
	}
}
