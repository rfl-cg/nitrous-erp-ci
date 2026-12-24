package br

import "time"

// Calendário de dias úteis para prazos fiscais.
//
// Feriados nacionais (Lei 662/1949, na redação da Lei 10.607/2002; Lei 9.093/1995, art. 2º, para a Sexta-feira da Paixão; e
// Lei 14.759/2023 para o Dia da Consciência Negra): 1/1, Sexta-feira Santa, 21/4, 1/5, 7/9, 12/10, 2/11, 15/11, 20/11 e 25/12.
// Feriados estaduais (Lei 9.093/1995, art. 1º, II: a data magna do estado, fixada em lei estadual): BA tem o 2 de julho.
// Pontos facultativos (Carnaval, Corpus Christi, 28/10) NÃO entram: um prazo que os tratasse como folga venceria mais tarde do que
// a SEFAZ conta quando o órgão funciona, e o lado seguro é o prazo mais curto. Feriados municipais (ex.: Salvador) também ficam de fora,
// porque o calendário é por UF.

var feriadosEstaduais = map[string][][2]int{ // mês, dia
	"BA": {{7, 2}},
}

func pascoa(ano int) time.Time {
	a, b, c := ano%19, ano/100, ano%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	mes := (h + l - 7*m + 114) / 31
	dia := (h+l-7*m+114)%31 + 1
	return time.Date(ano, time.Month(mes), dia, 0, 0, 0, 0, time.UTC)
}

// Feriado diz se a data (só ano, mês e dia contam) é feriado nacional ou estadual da UF.
func Feriado(t time.Time, uf string) bool {
	ano, mes, dia := t.Date()
	for _, f := range [][2]int{{1, 1}, {4, 21}, {5, 1}, {9, 7}, {10, 12}, {11, 2}, {11, 15}, {12, 25}} {
		if int(mes) == f[0] && dia == f[1] {
			return true
		}
	}
	if int(mes) == 11 && dia == 20 && ano >= 2024 {
		return true
	}
	for _, f := range feriadosEstaduais[uf] {
		if int(mes) == f[0] && dia == f[1] {
			return true
		}
	}
	sexta := pascoa(ano).AddDate(0, 0, -2)
	return mes == sexta.Month() && dia == sexta.Day()
}

// DiaUtil diz se a data é segunda a sexta e não é feriado da UF.
func DiaUtil(t time.Time, uf string) bool {
	w := t.Weekday()
	return w != time.Saturday && w != time.Sunday && !Feriado(t, uf)
}

// ProximoDiaUtil devolve o primeiro dia útil estritamente depois de t (meia-noite do dia, no fuso de t).
func ProximoDiaUtil(t time.Time, uf string) time.Time {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location()).AddDate(0, 0, 1)
	for !DiaUtil(d, uf) {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

// FimDoProximoDiaUtil é o último instante do primeiro dia útil seguinte a t: o prazo da NFC-e em contingência offline
// (RICMS-BA, art. 107-G, II: «até o 1º dia útil subsequente contado a partir de sua emissão»).
func FimDoProximoDiaUtil(t time.Time, uf string) time.Time {
	return ProximoDiaUtil(t, uf).AddDate(0, 0, 1).Add(-time.Second)
}

// DiaUtilNoDia devolve o dia indicado do mês, ou o próximo dia útil se ele cair em folga.
func DiaUtilNoDia(ano int, mes time.Month, dia int, uf string, loc *time.Location) time.Time {
	d := time.Date(ano, mes, dia, 0, 0, 0, 0, loc)
	for !DiaUtil(d, uf) {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

// DiaUtilAnteriorOuIgual devolve a própria data se for dia útil na UF, ou o primeiro dia útil que a antecede (prazo «antecipado»,
// como no parágrafo único do art. 1º da Lei 11.933/2009 para o PIS/Cofins). É o espelho de DiaUtilNoDia, que prorroga.
func DiaUtilAnteriorOuIgual(t time.Time, uf string) time.Time {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	for !DiaUtil(d, uf) {
		d = d.AddDate(0, 0, -1)
	}
	return d
}
