package agendados

import (
	"time"

	"nitrous/api/internal/platform/br"
)

// regra é a parte do agendamento que diz quando rodar.
type regra struct {
	Frequencia string // diario, semanal ou mensal
	Hora       string // HH:MM, em Brasília
	DiaSemana  int    // 1 = segunda ... 7 = domingo (semanal)
	DiaMes     int    // 1 a 31; em mês curto vale o último dia (mensal)
}

// proximaExecucao devolve o primeiro horário da regra DEPOIS de apos (em Brasília). Nunca devolve apos nem uma hora anterior: por
// isso uma rodada que acaba de rodar não se repete.
func proximaExecucao(r regra, apos time.Time) time.Time {
	h, m := 0, 0
	if t, err := time.Parse("15:04", r.Hora); err == nil {
		h, m = t.Hour(), t.Minute()
	}
	base := apos.In(br.Fuso)
	em := func(ano int, mes time.Month, dia int) time.Time {
		return time.Date(ano, mes, dia, h, m, 0, 0, br.Fuso)
	}
	switch r.Frequencia {
	case "semanal":
		for i := 0; i <= 7; i++ {
			d := base.AddDate(0, 0, i)
			c := em(d.Year(), d.Month(), d.Day())
			if isoDia(c) == r.DiaSemana && c.After(apos) {
				return c
			}
		}
	case "mensal":
		for i := 0; i <= 13; i++ {
			primeiro := time.Date(base.Year(), base.Month()+time.Month(i), 1, 0, 0, 0, 0, br.Fuso)
			ultimo := br.FimMesEm(primeiro, br.Fuso).Day()
			dia := min(r.DiaMes, ultimo)
			if c := em(primeiro.Year(), primeiro.Month(), dia); c.After(apos) {
				return c
			}
		}
	}
	c := em(base.Year(), base.Month(), base.Day())
	if !c.After(apos) {
		c = em(base.Year(), base.Month(), base.Day()+1)
	}
	return c
}

func isoDia(t time.Time) int {
	if t.Weekday() == time.Sunday {
		return 7
	}
	return int(t.Weekday())
}
