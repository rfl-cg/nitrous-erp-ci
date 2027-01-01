package conversa

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/platform/br"
)

// CO-02: datas e horas ditas em português («sexta 10h», «amanhã às 3 da tarde», «dia 15», «15/12», «daqui a 3 dias»). Trabalha sobre os
// tokens já normalizados (sem acento, minúsculos) e devolve quais posições consumiu, para o resto da frase virar título ou nome.

type quando struct {
	data    time.Time // dia, meia-noite de Brasília
	temData bool
	hora    int
	min     int
	temHora bool
}

var diasDaSemana = map[string]time.Weekday{
	"domingo": time.Sunday, "segunda": time.Monday, "segunda-feira": time.Monday, "terca": time.Tuesday, "terca-feira": time.Tuesday,
	"quarta": time.Wednesday, "quarta-feira": time.Wednesday, "quinta": time.Thursday, "quinta-feira": time.Thursday,
	"sexta": time.Friday, "sexta-feira": time.Friday, "sabado": time.Saturday,
}

var mesesDoAno = map[string]time.Month{
	"janeiro": 1, "fevereiro": 2, "marco": 3, "abril": 4, "maio": 5, "junho": 6, "julho": 7, "agosto": 8, "setembro": 9, "outubro": 10, "novembro": 11, "dezembro": 12,
	"jan": 1, "fev": 2, "mar": 3, "abr": 4, "mai": 5, "jun": 6, "jul": 7, "ago": 8, "set": 9, "out": 10, "nov": 11, "dez": 12,
}

var (
	reHoraH    = regexp.MustCompile(`^(\d{1,2})h(\d{2})?$`)
	reDataBarr = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})(?:/(\d{2,4}))?$`)
	reInt12    = regexp.MustCompile(`^\d{1,2}$`)
	reInt3     = regexp.MustCompile(`^\d{1,3}$`)
)

func diaDe(t time.Time) time.Time {
	t = t.In(br.Fuso)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, br.Fuso)
}

// dataDoDia monta o dia e diz se ele existe no mês (31/11 não existe; time.Date daria 01/12). O mês pode passar de 12.
func dataDoDia(ano int, mes time.Month, dia int) (time.Time, bool) {
	d := time.Date(ano, mes, dia, 0, 0, 0, 0, br.Fuso)
	return d, d.Day() == dia
}

func ehHoraUnidade(s string) bool { return s == "h" || s == "hora" || s == "horas" }

// lerQuando procura data e hora nos tokens a partir de `de`. Devolve o que achou e as posições consumidas.
func lerQuando(t []string, de int, agora time.Time) (quando, map[int]bool) {
	var q quando
	usados := map[int]bool{}
	hoje := diaDe(agora)
	marca := func(ii ...int) {
		for _, i := range ii {
			usados[i] = true
		}
	}
	setData := func(d time.Time) {
		if !q.temData {
			q.data, q.temData = d, true
		}
	}
	for i := de; i < len(t); i++ {
		w := t[i]
		switch {
		case w == "hoje":
			setData(hoje)
			marca(i)
		case w == "amanha":
			setData(hoje.AddDate(0, 0, 1))
			marca(i)
		case w == "depois" && i+2 < len(t) && t[i+1] == "de" && t[i+2] == "amanha":
			setData(hoje.AddDate(0, 0, 2))
			marca(i, i+1, i+2)
			i += 2
		case w == "daqui" && i+3 < len(t) && t[i+1] == "a" && reInt12.MatchString(t[i+2]) && strings.HasPrefix(t[i+3], "dia"):
			n, _ := strconv.Atoi(t[i+2])
			setData(hoje.AddDate(0, 0, n))
			marca(i, i+1, i+2, i+3)
			i += 3
		case w == "semana" && i+2 < len(t) && t[i+1] == "que" && t[i+2] == "vem":
			setData(hoje.AddDate(0, 0, 7))
			marca(i, i+1, i+2)
			i += 2
		default:
			if wd, ok := diasDaSemana[w]; ok {
				alvo := int(wd)
				d := (alvo - int(hoje.Weekday()) + 7) % 7
				if d == 0 {
					d = 7
				}
				setData(hoje.AddDate(0, 0, d))
				marca(i)
				if i > de && (t[i-1] == "proxima" || t[i-1] == "proximo") {
					marca(i - 1)
				}
				if i+1 < len(t) && t[i+1] == "feira" {
					marca(i + 1)
					i++
				}
				if i+2 < len(t) && t[i+1] == "que" && t[i+2] == "vem" {
					marca(i+1, i+2)
					i += 2
				}
				continue
			}
			if m := reDataBarr.FindStringSubmatch(w); m != nil {
				dia, _ := strconv.Atoi(m[1])
				mes, _ := strconv.Atoi(m[2])
				ano := hoje.Year()
				if m[3] != "" {
					ano, _ = strconv.Atoi(m[3])
					if ano < 100 {
						ano += 2000
					}
				}
				if dia >= 1 && dia <= 31 && mes >= 1 && mes <= 12 {
					d, existe := dataDoDia(ano, time.Month(mes), dia)
					if m[3] == "" && (!existe || d.Before(hoje)) {
						d, existe = dataDoDia(ano+1, time.Month(mes), dia)
					}
					if existe {
						setData(d)
						marca(i)
					}
				}
				continue
			}
			if w == "dia" && i+1 < len(t) && reInt12.MatchString(t[i+1]) {
				dia, _ := strconv.Atoi(t[i+1])
				if dia < 1 || dia > 31 {
					continue
				}
				mes, ano := hoje.Month(), hoje.Year()
				fim := i + 1
				if i+3 < len(t) && t[i+2] == "de" {
					if mm, ok := mesesDoAno[t[i+3]]; ok {
						mes = mm
						fim = i + 3
						d, existe := dataDoDia(ano, mes, dia)
						if !existe || d.Before(hoje) {
							d, existe = dataDoDia(ano+1, mes, dia)
						}
						if existe {
							setData(d)
							marca(i, i+1, i+2, i+3)
						}
						i = fim
						continue
					}
				}
				d, existe := dataDoDia(ano, mes, dia)
				for !existe || d.Before(hoje) { // «dia 31» num mês de 30 dias é o próximo mês que tem 31
					mes++
					d, existe = dataDoDia(ano, mes, dia)
				}
				setData(d)
				marca(i, i+1)
				i = fim
				continue
			}
			if m := reHoraH.FindStringSubmatch(w); m != nil && !q.temHora {
				h, _ := strconv.Atoi(m[1])
				mi := 0
				if m[2] != "" {
					mi, _ = strconv.Atoi(m[2])
				}
				if h <= 23 && mi <= 59 {
					q.hora, q.min, q.temHora = h, mi, true
					marca(i)
					i += q.ajustaPeriodo(t, i+1, usados)
				}
				continue
			}
			if (w == "as" || w == "a") && i+1 < len(t) && reInt12.MatchString(t[i+1]) && !q.temHora && (w == "as" || (i+2 < len(t) && ehHoraUnidade(t[i+2]))) {
				h, _ := strconv.Atoi(t[i+1])
				if h <= 23 {
					q.hora, q.min, q.temHora = h, 0, true
					marca(i, i+1)
					j := i + 2
					if j < len(t) && ehHoraUnidade(t[j]) {
						marca(j)
						j++
					}
					if j+1 < len(t) && t[j] == "e" {
						if t[j+1] == "meia" {
							q.min = 30
							marca(j, j+1)
							j += 2
						} else if reInt12.MatchString(t[j+1]) {
							if mi, _ := strconv.Atoi(t[j+1]); mi <= 59 {
								q.min = mi
								marca(j, j+1)
								j += 2
							}
						}
					}
					i = j - 1 + q.ajustaPeriodo(t, j, usados)
				}
				continue
			}
			if reInt12.MatchString(w) && i+1 < len(t) && ehHoraUnidade(t[i+1]) && !q.temHora {
				if h, _ := strconv.Atoi(w); h <= 23 {
					q.hora, q.min, q.temHora = h, 0, true
					marca(i, i+1)
					i += 1 + q.ajustaPeriodo(t, i+2, usados)
				}
				continue
			}
			if w == "meio" && i+1 < len(t) && t[i+1] == "dia" && !q.temHora {
				q.hora, q.temHora = 12, true
				marca(i, i+1)
				i++
				continue
			}
			if w == "meia" && i+1 < len(t) && t[i+1] == "noite" && !q.temHora {
				q.hora, q.temHora = 0, true
				marca(i, i+1)
				i++
			}
		}
	}
	return q, usados
}

// ajustaPeriodo lê «da manhã / da tarde / da noite» depois da hora e acerta o relógio de 12 horas. Devolve quantos tokens consumiu.
func (q *quando) ajustaPeriodo(t []string, i int, usados map[int]bool) int {
	if i+1 < len(t) && (t[i] == "da" || t[i] == "de" || t[i] == "pela") {
		switch t[i+1] {
		case "tarde", "noite":
			if q.hora < 12 {
				q.hora += 12
			}
			usados[i], usados[i+1] = true, true
			return 2
		case "manha", "madrugada":
			usados[i], usados[i+1] = true, true
			return 2
		}
	}
	return 0
}

// resolver devolve o instante (e se vale o dia todo). Só hora: hoje, ou amanhã se a hora já passou. Só data: o dia todo.
func (q quando) resolver(agora time.Time) (time.Time, bool, bool) {
	hoje := diaDe(agora)
	if !q.temData && !q.temHora {
		return time.Time{}, false, false
	}
	d := q.data
	if !q.temData {
		d = hoje
		if time.Date(d.Year(), d.Month(), d.Day(), q.hora, q.min, 0, 0, br.Fuso).Before(agora) {
			d = d.AddDate(0, 0, 1)
		}
	}
	if !q.temHora {
		return d, true, true
	}
	return time.Date(d.Year(), d.Month(), d.Day(), q.hora, q.min, 0, 0, br.Fuso), false, true
}

// ---------- prazos («em 15 dias», «daqui a duas semanas», «mês que vem») — CRM-G08 ----------

// lerPrazo acha um DIA nos tokens normalizados de uma frase da Visita ditada: primeiro os prazos relativos («em 15 dias», «uma semana»,
// «mês que vem»), depois tudo o que a Agenda já entende (lerQuando: «sexta», «semana que vem», «dia 5», «15/12», «amanhã»). Devolve o
// dia (meia-noite de Brasília) e as posições dos tokens usados. Sem data: ok falso.
func lerPrazo(t []string, agora time.Time) (time.Time, bool, map[int]bool) {
	hoje := diaDe(agora)
	for i := 0; i < len(t); i++ {
		j, ini := i, false
		switch {
		case t[i] == "em" || t[i] == "dentro":
			j = i + 1
			if t[i] == "dentro" {
				if i+1 >= len(t) || t[i+1] != "de" {
					continue
				}
				j = i + 2
			}
			ini = true
		case t[i] == "daqui" && i+1 < len(t) && t[i+1] == "a":
			j, ini = i+2, true
		case t[i] == "mais":
			j, ini = i+1, true
		}
		if !ini || j >= len(t) {
			continue
		}
		n, gasto := lerInteiro(t, j)
		if gasto == 0 || j+gasto >= len(t) {
			continue
		}
		u := t[j+gasto]
		var d time.Time
		switch {
		case strings.HasPrefix(u, "dia"):
			d = hoje.AddDate(0, 0, n)
		case strings.HasPrefix(u, "semana"):
			d = hoje.AddDate(0, 0, 7*n)
		case strings.HasPrefix(u, "quinzena"):
			d = hoje.AddDate(0, 0, 15*n)
		case u == "mes" || u == "meses":
			d = somaMeses(hoje, n)
		default:
			continue
		}
		usados := map[int]bool{}
		for k := i; k <= j+gasto; k++ {
			usados[k] = true
		}
		return d, true, usados
	}
	for i := 0; i+1 < len(t); i++ {
		if (t[i] == "mes" && i+2 < len(t) && t[i+1] == "que" && t[i+2] == "vem") || (t[i] == "proximo" && t[i+1] == "mes") {
			fim := i + 1
			if t[i] == "mes" {
				fim = i + 2
			}
			usados := map[int]bool{}
			for k := i; k <= fim; k++ {
				usados[k] = true
			}
			return somaMeses(hoje, 1), true, usados
		}
	}
	q, usados := lerQuando(t, 0, agora)
	if !q.temData {
		return time.Time{}, false, nil
	}
	return q.data, true, usados
}

// lerInteiro lê um número no token i: dígitos, «quinze», «vinte e cinco». Devolve o valor e quantos tokens gastou (0 = não é número).
func lerInteiro(t []string, i int) (int, int) {
	if i >= len(t) {
		return 0, 0
	}
	if reInt3.MatchString(t[i]) {
		n, _ := strconv.Atoi(t[i])
		return n, 1
	}
	if v, ok := dezenasNum[t[i]]; ok {
		if i+2 < len(t) && t[i+1] == "e" {
			if u, ok := unidadesNum[t[i+2]]; ok && u > 0 && u < 10 {
				return v + u, 3
			}
		}
		return v, 1
	}
	if v, ok := unidadesNum[t[i]]; ok {
		return v, 1
	}
	return 0, 0
}

// somaMeses soma meses sem estourar o fim do mês (31/01 + 1 mês = 28/02, não 03/03).
func somaMeses(d time.Time, n int) time.Time {
	alvo := time.Date(d.Year(), d.Month()+time.Month(n), 1, 0, 0, 0, 0, br.Fuso)
	ultimo := br.FimMesEm(alvo, br.Fuso).Day()
	dia := d.Day()
	if dia > ultimo {
		dia = ultimo
	}
	return time.Date(alvo.Year(), alvo.Month(), dia, 0, 0, 0, 0, br.Fuso)
}
