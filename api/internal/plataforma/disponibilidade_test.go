package plataforma

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

// CD-31: a conta da disponibilidade mensal, com relógio fixo.
func TestDisponibilidadeMensal(t *testing.T) {
	data := func(mes time.Month, dia, hora, min int) time.Time {
		return time.Date(2030, mes, dia, hora, min, 0, 0, br.Local())
	}
	agora := data(time.April, 2, 0, 0)
	// medição desde 31/03 às 23:00 (60 minutos em março) e o dia 01/04 inteiro mais nada do dia 02
	dias := []diaMedido{{primeiro: data(time.March, 31, 23, 0), ok: 45}, {primeiro: data(time.April, 1, 0, 0), ok: 1296}}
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
	if n := len(calcularDisponibilidade(nil, nil, agora)); n != 0 {
		t.Fatalf("sem medição não há mês: %d", n)
	}
	// o minuto corrente já medido não encobre o minuto que faltou
	corrente := calcularDisponibilidade([]diaMedido{{primeiro: data(time.April, 1, 10, 0), ultimo: data(time.April, 1, 10, 2), ok: 2}}, nil, data(time.April, 1, 10, 2).Add(30*time.Second))
	if corrente[0].MinutosFora != 1 {
		t.Fatalf("minuto corrente: %+v", corrente)
	}
	// mais registros que minutos decorridos não passa de 100%
	cheio := calcularDisponibilidade([]diaMedido{{primeiro: data(time.April, 1, 23, 58), ok: 3}}, nil, agora)
	if cheio[0].Percentual != 100 || cheio[0].MinutosFora != 0 {
		t.Fatalf("teto: %+v", cheio)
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
