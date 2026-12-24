package agenda

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
)

// Recorrência (AG-07): subconjunto pequeno de RRULE (RFC 5545), sem biblioteca. Formato de texto, chaves separadas por «;»:
//
//	FREQ=DAILY|WEEKLY|MONTHLY|YEARLY           (obrigatória)
//	INTERVAL=n                                 (1 a 99; padrão 1)
//	BYDAY=MO,TU,WE,TH,FR,SA,SU                 (só WEEKLY; padrão: o dia da semana do início)
//	BYMONTHDAY=1..31 ou -1                     (MONTHLY; -1 = último dia; padrão: o dia do início)
//	BYMONTH=1..12 e BYMONTHDAY=1..31           (YEARLY; padrão: o mês e o dia do início)
//	BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1           (só MONTHLY: o último dia útil do mês)
//	COUNT=n ou UNTIL=AAAAMMDD                  (opcionais, nunca juntos; UNTIL é inclusive)
//
// Decisão: dia 31 (ou 30, ou 29 de fevereiro) num mês curto cai no último dia do mês, em vez de pular o mês como manda a RFC
// (para o comércio, «todo dia 31» quer dizer «fim do mês»). A regra que começa num dia desses carrega o dia na gravação e na
// leitura (semEncolher), para a tela não o trocar pelo dia encurtado de uma ocorrência. A hora é a do início da série, no fuso de Brasília; «dia todo» vale a meia-noite.

// Regra é a regra de repetição já validada.
type Regra struct {
	Freq          string // DAILY, WEEKLY, MONTHLY ou YEARLY
	Intervalo     int
	Dias          []time.Weekday // WEEKLY: os dias da semana (vazio: o do início)
	DiaMes        int            // MONTHLY ou YEARLY: 1..31 ou -1 (último dia, só MONTHLY); 0: o dia do início
	Mes           time.Month     // YEARLY: o mês (0: o do início)
	UltimoDiaUtil bool           // MONTHLY: o último dia útil (segunda a sexta) do mês
	Count         int            // 0: sem limite de vezes
	Ate           string         // AAAA-MM-DD (inclusive); vazio: sem data final
}

const (
	maxPeriodos = 20000 // trava de segurança da expansão (diária por ~54 anos)
	maxPorSerie = 400   // ocorrências de uma série devolvidas por consulta
)

type diaRRule struct {
	cod string
	dia time.Weekday
}

var diasRRule = []diaRRule{{"MO", time.Monday}, {"TU", time.Tuesday}, {"WE", time.Wednesday}, {"TH", time.Thursday}, {"FR", time.Friday}, {"SA", time.Saturday}, {"SU", time.Sunday}}

func codDia(d time.Weekday) string {
	for _, x := range diasRRule {
		if x.dia == d {
			return x.cod
		}
	}
	return ""
}

// ParseRegra lê e valida o texto da regra.
func ParseRegra(s string) (Regra, error) {
	r := Regra{Intervalo: 1}
	erro := func(msg string) (Regra, error) {
		return Regra{}, apperr.Invalid(map[string]string{"repetir": msg})
	}
	var setpos string
	vistas := map[string]bool{}
	for _, par := range strings.Split(strings.TrimSpace(s), ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(par), "=")
		k = strings.ToUpper(strings.TrimSpace(k))
		v = strings.ToUpper(strings.TrimSpace(v))
		if !ok || v == "" || vistas[k] {
			return erro("Regra de repetição inválida.")
		}
		vistas[k] = true
		switch k {
		case "FREQ":
			if !slices.Contains([]string{"DAILY", "WEEKLY", "MONTHLY", "YEARLY"}, v) {
				return erro("Repetição: use DAILY, WEEKLY, MONTHLY ou YEARLY.")
			}
			r.Freq = v
		case "INTERVAL":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 99 {
				return erro("O intervalo da repetição vai de 1 a 99.")
			}
			r.Intervalo = n
		case "BYDAY":
			for _, c := range strings.Split(v, ",") {
				i := slices.IndexFunc(diasRRule, func(x diaRRule) bool { return x.cod == c })
				if i < 0 || slices.Contains(r.Dias, diasRRule[i].dia) {
					return erro("Dias da semana inválidos (MO, TU, WE, TH, FR, SA, SU).")
				}
				r.Dias = append(r.Dias, diasRRule[i].dia)
			}
		case "BYMONTHDAY":
			n, err := strconv.Atoi(v)
			if err != nil || (n != -1 && (n < 1 || n > 31)) {
				return erro("Dia do mês inválido (1 a 31, ou -1 para o último dia).")
			}
			r.DiaMes = n
		case "BYMONTH":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 12 {
				return erro("Mês inválido (1 a 12).")
			}
			r.Mes = time.Month(n)
		case "BYSETPOS":
			setpos = v
		case "COUNT":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 999 {
				return erro("O número de repetições vai de 1 a 999.")
			}
			r.Count = n
		case "UNTIL":
			d, err := time.Parse("20060102", strings.ReplaceAll(v, "-", ""))
			if err != nil {
				return erro("Data final inválida (AAAAMMDD).")
			}
			r.Ate = d.Format(time.DateOnly)
		default:
			return erro("A repetição não aceita «" + k + "».")
		}
	}
	switch {
	case r.Freq == "":
		return erro("Informe a frequência (FREQ).")
	case r.Count > 0 && r.Ate != "":
		return erro("Use o número de repetições ou a data final, não os dois.")
	case len(r.Dias) > 0 && r.Freq != "WEEKLY" && !(r.Freq == "MONTHLY" && setpos != ""):
		return erro("Os dias da semana valem só na repetição semanal.")
	case r.DiaMes != 0 && r.Freq != "MONTHLY" && !(r.Freq == "YEARLY" && r.DiaMes > 0):
		return erro("O dia do mês vale só na repetição mensal ou anual.")
	case r.Mes != 0 && r.Freq != "YEARLY":
		return erro("O mês vale só na repetição anual.")
	}
	if setpos != "" {
		util := []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}
		ordenados := slices.Clone(r.Dias)
		slices.Sort(ordenados)
		if r.Freq != "MONTHLY" || setpos != "-1" || !slices.Equal(ordenados, util) || r.DiaMes != 0 {
			return erro("Só o último dia útil do mês é aceito (BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1).")
		}
		r.UltimoDiaUtil, r.Dias = true, nil
	}
	return r, nil
}

// String devolve a forma canônica da regra (a que fica gravada).
func (r Regra) String() string {
	p := []string{"FREQ=" + r.Freq}
	if r.Intervalo > 1 {
		p = append(p, "INTERVAL="+strconv.Itoa(r.Intervalo))
	}
	if len(r.Dias) > 0 {
		dias := slices.Clone(r.Dias)
		slices.SortFunc(dias, func(a, b time.Weekday) int { return (int(a)+6)%7 - (int(b)+6)%7 })
		cods := make([]string, len(dias))
		for i, d := range dias {
			cods[i] = codDia(d)
		}
		p = append(p, "BYDAY="+strings.Join(cods, ","))
	}
	if r.UltimoDiaUtil {
		p = append(p, "BYDAY=MO,TU,WE,TH,FR", "BYSETPOS=-1")
	}
	if r.Mes != 0 {
		p = append(p, "BYMONTH="+strconv.Itoa(int(r.Mes)))
	}
	if r.DiaMes != 0 {
		p = append(p, "BYMONTHDAY="+strconv.Itoa(r.DiaMes))
	}
	if r.Count > 0 {
		p = append(p, "COUNT="+strconv.Itoa(r.Count))
	}
	if r.Ate != "" {
		p = append(p, "UNTIL="+strings.ReplaceAll(r.Ate, "-", ""))
	}
	return strings.Join(p, ";")
}

// fixarDia põe na regra o dia do mês (na anual, também o mês) que ela tirava do início da série.
func (r Regra) fixarDia(inicio time.Time) Regra {
	ini := dataCivil(inicio)
	switch {
	case r.Freq == "MONTHLY" && r.DiaMes == 0 && !r.UltimoDiaUtil:
		r.DiaMes = ini.Day()
	case r.Freq == "YEARLY":
		if r.DiaMes == 0 {
			r.DiaMes = ini.Day()
		}
		if r.Mes == 0 {
			r.Mes = ini.Month()
		}
	}
	return r
}

// semEncolher fixa o dia só quando um mês curto o encurtaria: mensal que começa do dia 29 ao 31 e anual de 29 de fevereiro.
func (r Regra) semEncolher(inicio time.Time) Regra {
	ini := dataCivil(inicio)
	if (r.Freq == "MONTHLY" && ini.Day() > 28) || (r.Freq == "YEARLY" && ini.Month() == time.February && ini.Day() == 29) {
		return r.fixarDia(inicio)
	}
	return r
}

// regraGravada é o texto da regra como a API o devolve, também para o que foi gravado sem o dia. Texto que não é regra volta igual.
func regraGravada(s string, inicio time.Time) string {
	r, err := ParseRegra(s)
	if err != nil {
		return s
	}
	return r.semEncolher(inicio).String()
}

// acompanhar solta da regra o que ela tirava do início da série (serie) quando a data da ocorrência muda de antes para depois
// sem a repetição ter sido mexida: o dia do mês (mensal), o mês e o dia (anual) ou o dia da semana (semanal com um só), para a
// série andar junto com a data nova em vez de seguir no dia antigo. O que a regra só carregava por causa do início (semEncolher)
// sai e volta a ser recolocado na gravação. «Último dia», «último dia útil», vários dias da semana e regra cujo dia já não era
// o do início ficam como estão, e COUNT, UNTIL e INTERVAL seguem.
func (r Regra) acompanhar(serie, antes, depois time.Time) Regra {
	ini, de, para := dataCivil(serie), dataCivil(antes), dataCivil(depois)
	if de.Equal(para) {
		return r
	}
	switch {
	case r.Freq == "MONTHLY" && r.DiaMes > 0 && r.DiaMes == ini.Day():
		r.DiaMes = 0
	case r.Freq == "YEARLY" && (r.Mes == 0 || r.Mes == ini.Month()) && (r.DiaMes == 0 || r.DiaMes == ini.Day()): // o que falta já vem do início
		r.Mes, r.DiaMes = 0, 0
	case r.Freq == "WEEKLY" && len(r.Dias) == 1 && r.Dias[0] == ini.Weekday():
		r.Dias = []time.Weekday{para.Weekday()}
	}
	return r
}

// acompanharInicio é o acompanhar sobre o texto da regra: regra vazia ou inválida volta igual.
func acompanharInicio(regra string, serie, antes, depois time.Time) string {
	r, err := ParseRegra(regra)
	if err != nil {
		return regra
	}
	novo := r.acompanhar(serie, antes, depois)
	if novo.String() == r.String() {
		return regra
	}
	return novo.String()
}

// aPartirDe ajusta a regra que veio em «este e os próximos»: com o mesmo número de vezes da antiga (a tela remonta o que leu),
// a série nova leva o que sobrou, como na divisão sem mexer na repetição (filha, de Dividir). Outro número vale como veio.
func (r Regra) aPartirDe(antiga, filha Regra) Regra {
	if r.Count > 0 && r.Count == antiga.Count {
		r.Count = filha.Count
	}
	return r
}

// civil é uma data de calendário sem hora (meia-noite UTC, só para a aritmética de dias).
func civil(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func ultimoDia(y int, m time.Month) int { return civil(y, m+1, 0).Day() }

// periodo devolve as datas (em ordem) do k-ésimo período da regra, contado a partir do período do início.
func (r Regra) periodo(ini time.Time, k int) []time.Time {
	n := k * r.Intervalo
	switch r.Freq {
	case "DAILY":
		return []time.Time{ini.AddDate(0, 0, n)}
	case "WEEKLY":
		segunda := ini.AddDate(0, 0, -((int(ini.Weekday())+6)%7)+7*n)
		dias := r.Dias
		if len(dias) == 0 {
			dias = []time.Weekday{ini.Weekday()}
		}
		out := make([]time.Time, 0, len(dias))
		for _, d := range dias {
			out = append(out, segunda.AddDate(0, 0, (int(d)+6)%7))
		}
		slices.SortFunc(out, func(a, b time.Time) int { return a.Compare(b) })
		return out
	case "MONTHLY":
		mes := civil(ini.Year(), ini.Month()+time.Month(n), 1)
		ult := ultimoDia(mes.Year(), mes.Month())
		dia := r.DiaMes
		switch {
		case r.UltimoDiaUtil:
			dia = ult
			for civil(mes.Year(), mes.Month(), dia).Weekday() == time.Saturday || civil(mes.Year(), mes.Month(), dia).Weekday() == time.Sunday {
				dia--
			}
		case dia == 0:
			dia = ini.Day()
		}
		if dia == -1 || dia > ult {
			dia = ult
		}
		return []time.Time{civil(mes.Year(), mes.Month(), dia)}
	default: // YEARLY
		y := ini.Year() + n
		mes, dia := ini.Month(), ini.Day()
		if r.Mes != 0 {
			mes = r.Mes
		}
		if r.DiaMes > 0 {
			dia = r.DiaMes
		}
		return []time.Time{civil(y, mes, min(dia, ultimoDia(y, mes)))}
	}
}

// cada percorre as datas da regra em ordem, a partir do dia do início, até a regra acabar ou fn devolver false.
func (r Regra) cada(ini time.Time, fn func(time.Time) bool) {
	n := 0
	for k := 0; k < maxPeriodos; k++ {
		for _, d := range r.periodo(ini, k) {
			if d.Before(ini) {
				continue
			}
			if (r.Ate != "" && d.Format(time.DateOnly) > r.Ate) || (r.Count > 0 && n >= r.Count) {
				return
			}
			n++
			if !fn(d) {
				return
			}
		}
	}
}

// naHora monta o instante local (Brasília) de uma data civil, na hora do início da série.
func naHora(d, modelo time.Time) time.Time {
	m := modelo.In(br.Fuso)
	return time.Date(d.Year(), d.Month(), d.Day(), m.Hour(), m.Minute(), m.Second(), m.Nanosecond(), br.Fuso)
}

func dataCivil(t time.Time) time.Time {
	l := t.In(br.Fuso)
	return civil(l.Year(), l.Month(), l.Day())
}

// Ocorrencias devolve os inícios das ocorrências cujo dia de Brasília está entre de e ate (AAAA-MM-DD, inclusive), até o limite.
func (r Regra) Ocorrencias(inicio time.Time, de, ate string, limite int) []time.Time {
	out := []time.Time{}
	r.cada(dataCivil(inicio), func(d time.Time) bool {
		dia := d.Format(time.DateOnly)
		if dia > ate || len(out) >= limite {
			return false
		}
		if dia >= de {
			out = append(out, naHora(d, inicio))
		}
		return true
	})
	return out
}

// Indice devolve a posição (a partir de 0) do dia entre as ocorrências da regra, ou -1 se a regra não gera ocorrência nesse dia.
func (r Regra) Indice(inicio time.Time, dia string) int {
	idx, achou := 0, -1
	r.cada(dataCivil(inicio), func(d time.Time) bool {
		s := d.Format(time.DateOnly)
		if s == dia {
			achou = idx
			return false
		}
		idx++
		return s < dia
	})
	return achou
}

// Dividir corta a regra no dia da ocorrência (AAAA-MM-DD): a primeira devolvida (a «mãe») acaba na véspera; a segunda recomeça no dia.
// Com COUNT, a segunda leva as repetições que sobraram. Falha se o dia não é uma ocorrência ou é a primeira (aí vale «todas»).
func (r Regra) Dividir(inicio time.Time, dia string) (mae, filha Regra, err error) {
	i := r.Indice(inicio, dia)
	if i < 0 {
		return r, r, apperr.Invalid(map[string]string{"ocorrencia": "Esse dia não é uma ocorrência da repetição."})
	}
	if i == 0 {
		return r, r, apperr.Invalid(map[string]string{"escopo": "É a primeira ocorrência: use «todas»."})
	}
	d := br.DataISOOu(dia, time.Time{})
	// A filha começa num dia que pode ter sido encurtado (31 → 28 de fevereiro): fixa o dia e o mês da regra da mãe, para ela não «encolher».
	mae, filha = r, r.fixarDia(inicio)
	mae.Count, mae.Ate = 0, d.AddDate(0, 0, -1).Format(time.DateOnly)
	if r.Count > 0 {
		filha.Count = r.Count - i
	}
	return mae, filha, nil
}
