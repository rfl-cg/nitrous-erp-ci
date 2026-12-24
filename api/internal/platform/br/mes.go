package br

import "time"

// Limites do mês, num só lugar (DUP-16). Regra do fuso: estes helpers trabalham na DATA CIVIL de t, no fuso que t já tem, e
// devolvem meia-noite nesse mesmo fuso. Uma data de coluna «date» (meia-noite UTC) segue em UTC e continua sendo o mesmo dia;
// quem parte de um instante (time.Now, created_at) converte antes: InicioMes(t.In(br.Fuso)), senão depois das 21h de 31/12
// o mês já seria o seguinte em UTC. Para trocar de fuso mantendo o dia civil (ex.: coluna date lida como dia de Brasília), use
// InicioMesEm e FimMesEm.

// InicioMes é o primeiro dia do mês de t, à meia-noite, no fuso de t.
func InicioMes(t time.Time) time.Time { return InicioMesEm(t, t.Location()) }

// FimMes é o último dia do mês de t, à meia-noite (não o último instante), no fuso de t.
func FimMes(t time.Time) time.Time { return FimMesEm(t, t.Location()) }

// MesDe devolve o primeiro e o último dia do mês de t, no fuso de t.
func MesDe(t time.Time) (inicio, fim time.Time) { return InicioMes(t), FimMes(t) }

// InicioMesEm é o primeiro dia do mês civil de t, à meia-noite em loc (o dia civil não muda; só o fuso do resultado).
func InicioMesEm(t time.Time, loc *time.Location) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
}

// FimMesEm é o último dia do mês civil de t, à meia-noite em loc.
func FimMesEm(t time.Time, loc *time.Location) time.Time {
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, loc)
}

// DiaNoMes é o dia pedido do mês (meia-noite UTC), ou o último dia dele quando o mês é menor (31 em fevereiro = 28 ou 29).
func DiaNoMes(ano int, mes time.Month, dia int) time.Time {
	ultimo := time.Date(ano, mes+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return time.Date(ano, mes, min(dia, ultimo), 0, 0, 0, 0, time.UTC)
}

// SomarMeses soma meses (também negativos) à data civil d, em UTC, sem estourar o fim do mês: 31/01 + 1 mês = 28 ou 29/02.
func SomarMeses(d time.Time, meses int) time.Time {
	alvo := time.Date(d.Year(), d.Month()+time.Month(meses), 1, 0, 0, 0, 0, time.UTC)
	return DiaNoMes(alvo.Year(), alvo.Month(), d.Day())
}
