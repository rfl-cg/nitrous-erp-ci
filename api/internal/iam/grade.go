package iam

import (
	"strings"
	"time"
)

// Grade de horários de acesso (YT-11): 7 dias × 48 faixas de meia hora, em uma cadeia de 336 caracteres '0'/'1'.
// Posição = dia*48 + faixa; dia 0 = domingo; faixa 0 = 00:00 às 00:29. Faixa '1' = acesso permitido.
// Faixas que cruzam a meia-noite (ex.: sábado 22:00 até domingo 02:00) são só faixas marcadas nos dois dias.
const (
	GradeFaixas = 48
	GradeTotal  = 7 * GradeFaixas
)

// GradeSempre é a grade de quem pode acessar em qualquer horário.
var GradeSempre = strings.Repeat("1", GradeTotal)

// GradeValida confere o tamanho e os caracteres da cadeia.
func GradeValida(g string) bool {
	if len(g) != GradeTotal {
		return false
	}
	for i := 0; i < len(g); i++ {
		if g[i] != '0' && g[i] != '1' {
			return false
		}
	}
	return true
}

// GradePermite diz se o instante t (já no fuso da empresa) cai numa faixa marcada.
func GradePermite(g string, t time.Time) bool {
	if len(g) != GradeTotal {
		return false
	}
	return g[gradePos(t)] == '1'
}

func gradePos(t time.Time) int {
	return int(t.Weekday())*GradeFaixas + (t.Hour()*60+t.Minute())/30
}

// GradeFimDaJanela devolve quando termina a sequência de faixas marcadas em que t está (a próxima faixa fechada,
// contando a virada do dia). ok=false se t está fora da janela ou se a grade nunca fecha (sempre aberta).
func GradeFimDaJanela(g string, t time.Time) (time.Time, bool) {
	if !GradePermite(g, t) {
		return time.Time{}, false
	}
	pos := gradePos(t)
	ini := t.Truncate(time.Minute)
	ini = ini.Add(-time.Duration(ini.Minute()%30) * time.Minute)
	for i := 1; i <= GradeTotal; i++ {
		if g[(pos+i)%GradeTotal] == '0' {
			return ini.Add(time.Duration(i) * 30 * time.Minute), true
		}
	}
	return time.Time{}, false
}

// GradeDeLegado converte o formato antigo (entrada, almoço, saída, dias) na grade. A faixa só é marcada se cabe inteira
// na janela e não encosta no almoço: minutos fora da meia hora arredondam para dentro. Igual a app_grade_legado (migration 0205).
// Os horários são minutos desde 00:00; saída vale até o último minuto inclusive.
func GradeDeLegado(entrada, iniAlm, fimAlm, saida int, dias int16) string {
	b := make([]byte, GradeTotal)
	for d := 0; d < 7; d++ {
		for f := 0; f < GradeFaixas; f++ {
			ini, fim := f*30, f*30+29
			on := dias&(1<<d) != 0 && ini >= entrada && fim <= saida &&
				!(iniAlm < fimAlm && ini < fimAlm && fim >= iniAlm)
			b[d*GradeFaixas+f] = '0'
			if on {
				b[d*GradeFaixas+f] = '1'
			}
		}
	}
	return string(b)
}

// GradeLegado resume a grade no formato antigo (para as colunas de compatibilidade e para clientes antigos): a menor entrada e a maior
// saída da semana, o primeiro intervalo fechado no meio do dia (almoço) e os dias com alguma faixa marcada.
// Formato HH:MM. Grade vazia: 00:00, 00:00, 00:00, 00:01 e nenhum dia.
func GradeLegado(g string) (entrada, iniAlm, fimAlm, saida string, dias int16) {
	menor, maior := GradeFaixas, -1
	almIni, almFim := -1, -1
	for d := 0; d < 7; d++ {
		linha := g[d*GradeFaixas : (d+1)*GradeFaixas]
		pri := strings.IndexByte(linha, '1')
		if pri < 0 {
			continue
		}
		dias |= 1 << d
		ult := strings.LastIndexByte(linha, '1')
		menor, maior = min(menor, pri), max(maior, ult)
		if almIni < 0 {
			if buraco := strings.Index(linha[pri:ult+1], "0"); buraco >= 0 {
				almIni = pri + buraco
				almFim = almIni + strings.IndexByte(linha[almIni:], '1')
			}
		}
	}
	if maior < 0 {
		return "00:00", "00:00", "00:00", "00:01", 0
	}
	hm := func(min int) string {
		if min > 23*60+59 {
			min = 23*60 + 59
		}
		return time.Date(2000, 1, 1, min/60, min%60, 0, 0, time.UTC).Format("15:04")
	}
	entrada, saida = hm(menor*30), hm((maior+1)*30)
	if almIni >= 0 {
		return entrada, hm(almIni * 30), hm(almFim * 30), saida, dias
	}
	return entrada, "12:00", "12:00", saida, dias
}
