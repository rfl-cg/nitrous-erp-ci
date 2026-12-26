package app_test

import (
	"sync"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

// TEST-06: relógio dos testes. Quem lê time.Now() mais de uma vez num teste pode ver dois dias diferentes se a execução
// cruzar a meia-noite de Brasília: as datas do preparo e a data passada ao serviço ficam fora de sincronia.

var (
	relogiosMu   sync.Mutex
	relogiosFixo = map[*testing.T]time.Time{}
)

// meioDiaBrasilia devolve o meio-dia de Brasília do dia de t.
func meioDiaBrasilia(t time.Time) time.Time {
	d := t.In(br.Fuso)
	return time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, br.Fuso)
}

// relogioFixo lê o relógio uma só vez por teste e devolve o meio-dia de Brasília desse dia: chamadas seguintes do mesmo
// teste devolvem o mesmo valor. Vale para as datas do preparo e para os serviços com relógio injetável (ex.:
// cobranca.Service.DefinirHoje). Um serviço que lê o relógio real continua vendo o dia de verdade.
func relogioFixo(t *testing.T) time.Time {
	t.Helper()
	relogiosMu.Lock()
	defer relogiosMu.Unlock()
	if v, ok := relogiosFixo[t]; ok {
		return v
	}
	v := meioDiaBrasilia(time.Now())
	relogiosFixo[t] = v
	t.Cleanup(func() {
		relogiosMu.Lock()
		delete(relogiosFixo, t)
		relogiosMu.Unlock()
	})
	return v
}

// relogioDia é o meio-dia do dia de Brasília agora, lido a cada chamada, para helpers sem *testing.T. Como o serviço
// real, acompanha a virada do dia; use só para datas (AAAA-MM-DD, competência), nunca para instantes.
func relogioDia() time.Time { return meioDiaBrasilia(time.Now()) }

// diaApos devolve a data (AAAA-MM-DD, Brasília) n dias depois de base.
func diaApos(base time.Time, n int) string { return br.DataEm(base.AddDate(0, 0, n)) }

// diaRelogio devolve a data de Brasília n dias a partir de hoje.
func diaRelogio(n int) string { return diaApos(relogioDia(), n) }
