package financeiro

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
)

// FIN-02: achar o cadastro certo pelo nome dito na frase, com o motor único de busca do sistema (platform/busca). Nada de comparador próprio.

type candidato struct {
	ID   uuid.UUID
	Nome string
}

// especBusca descreve onde procurar: a tabela (alias x), a expressão do nome, a coluna de texto normalizado e o filtro fixo (constantes do código).
type especBusca struct {
	tabela, nome, col, filtro string
	args                      []any
	tolerante                 bool // aceita erro de digitação se a busca exata não achar nada (só quando a pessoa disse o nome)
}

const maxCandidatosRascunho = 30

// casarNoBanco acha o cadastro dito na frase pelo motor único de busca (platform/busca: Termos, texto sem acento, relevância Rank e,
// sem nenhum resultado exato, a segunda rodada por pg_trgm). Devolve o candidato único de melhor relevância; com empate no topo devolve
// os empatados (a pessoa escolhe). Nada achado devolve (nil, nil, nil).
func casarNoBanco(ctx context.Context, tx pgx.Tx, consulta string, e especBusca) (*candidato, []candidato, error) {
	termos := busca.Termos(consulta)
	if len(termos) == 0 {
		return nil, nil, nil
	}
	var achados []candidato
	var ranks []int
	for _, fuzzy := range []bool{false, true} {
		if fuzzy && (!e.tolerante || len(achados) > 0 || !busca.Tolera(termos)) {
			break
		}
		cond, args := busca.Todas(e.col, termos, fuzzy, false, append([]any{}, e.args...))
		exato := ""
		if strings.Contains(e.col, "app_norm(") { // nome inteiro igual ao dito vence o prefixo («loja 2» contra «loja 20»)
			pc := db.NovasCondicoes().ComArgs(args...)
			exato = e.col + " = " + pc.Param(busca.Norm(strings.Join(termos, " ")))
			args = pc.Args
		}
		rank, args := busca.Rank(e.col, exato, termos, args)
		q := "SELECT x.id, " + e.nome + ", " + rank + " FROM " + e.tabela + " x WHERE " + e.filtro + " AND " + cond + " ORDER BY 3, 2 LIMIT " + strconv.Itoa(maxCandidatosRascunho)
		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return nil, nil, err
		}
		achados, ranks = achados[:0], ranks[:0]
		for rows.Next() {
			var c candidato
			var r int
			if err := rows.Scan(&c.ID, &c.Nome, &r); err != nil {
				rows.Close()
				return nil, nil, err
			}
			achados, ranks = append(achados, c), append(ranks, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
	}
	if len(achados) == 0 {
		return nil, nil, nil
	}
	topo := []candidato{}
	for i, c := range achados {
		if ranks[i] == ranks[0] {
			topo = append(topo, c)
		}
	}
	if len(topo) == 1 {
		return &topo[0], nil, nil
	}
	if len(topo) > 5 {
		topo = topo[:5]
	}
	return nil, topo, nil
}

var reMilhar = regexp.MustCompile(`^(.*?\d)\s*(?:mil|k)(?:\s*reais)?$`)

var diasSemana = map[string]time.Weekday{"domingo": time.Sunday, "segunda": time.Monday, "terca": time.Tuesday, "quarta": time.Wednesday, "quinta": time.Thursday, "sexta": time.Friday, "sabado": time.Saturday}

func ultimoDiaDoMes(ano int, mes time.Month) int {
	return time.Date(ano, mes+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// resolverDataTexto entende a data dita («ontem», «sexta passada», «dia 15», «15/12», «há 3 dias») a partir de hoje (Brasília).
// passado diz que a conta já foi paga («paguei»): «sexta» e «dia 5» valem para trás; senão valem para a frente.
func resolverDataTexto(texto string, hj time.Time, passado bool) (time.Time, bool) {
	t := strings.TrimSpace(br.Normalize(texto))
	t = strings.ReplaceAll(t, "-feira", "")
	if t == "" {
		return time.Time{}, false
	}
	dia := func(n int) (time.Time, bool) { return hj.AddDate(0, 0, n), true }
	switch t {
	case "hoje":
		return dia(0)
	case "ontem":
		return dia(-1)
	case "anteontem":
		return dia(-2)
	case "amanha":
		return dia(1)
	case "depois de amanha":
		return dia(2)
	}
	ws := strings.Fields(t)
	// «todo dia 10», «todos os dias 10», «todo mês dia 10» (conta fixa): vale o dia
	for len(ws) > 1 && (ws[0] == "todo" || ws[0] == "todos" || ws[0] == "cada" || ws[0] == "os" || ws[0] == "mes" || ws[0] == "mensal") {
		ws = ws[1:]
	}
	if len(ws) == 2 && ws[0] == "dias" {
		ws[0] = "dia"
	}
	t = strings.Join(ws, " ")
	// «há 3 dias», «3 dias atrás», «daqui a 3 dias», «em 3 dias»
	if len(ws) >= 3 {
		var n int
		for i, w := range ws {
			if v, ok := atoiPequeno(w); ok && i+1 < len(ws) && strings.HasPrefix(ws[i+1], "dia") {
				n = v
				break
			}
		}
		if n > 0 && n <= 365 {
			if ws[0] == "ha" || strings.Contains(t, "atras") {
				return dia(-n)
			}
			if ws[0] == "daqui" || ws[0] == "em" {
				return dia(n)
			}
		}
	}
	// «próxima quarta», «última sexta», «na sexta»
	ant := ""
	for len(ws) > 1 && (ws[0] == "proxima" || ws[0] == "proximo" || ws[0] == "ultima" || ws[0] == "ultimo" || ws[0] == "na" || ws[0] == "no" || ws[0] == "esta" || ws[0] == "essa") {
		if ws[0] == "proxima" || ws[0] == "proximo" {
			ant = "que vem"
		} else if ws[0] == "ultima" || ws[0] == "ultimo" {
			ant = "passada"
		}
		ws = ws[1:]
	}
	if d, ok := diasSemana[ws[0]]; ok {
		rest := strings.TrimSpace(ant + " " + strings.Join(ws[1:], " "))
		atras := strings.Contains(rest, "passad") || (rest == "" && passado)
		var delta int
		if atras {
			delta = -(int(hj.Weekday()-d+7) % 7)
			if delta == 0 && rest != "" { // «sexta passada» dita numa sexta é a de uma semana atrás
				delta = -7
			}
		} else {
			delta = int(d-hj.Weekday()+7) % 7
			if delta == 0 && rest != "" { // «próxima sexta» dita numa sexta é a da semana que vem
				delta = 7
			}
		}
		return dia(delta)
	}
	if len(ws) == 2 && ws[0] == "dia" {
		if n, ok := atoiPequeno(ws[1]); ok && n >= 1 && n <= 31 {
			ano, mes := hj.Year(), hj.Month()
			switch {
			case passado && n > hj.Day():
				mes--
			case !passado && n < hj.Day():
				mes++
			}
			d := time.Date(ano, mes, 1, 0, 0, 0, 0, time.UTC)
			return time.Date(d.Year(), d.Month(), min(n, ultimoDiaDoMes(d.Year(), d.Month())), 0, 0, 0, 0, time.UTC), true // «dia 31» num mês curto vale o último dia
		}
	}
	if p := strings.Split(t, "/"); len(p) >= 2 && len(p) <= 3 {
		d, ok1 := atoiPequeno(p[0])
		m, ok2 := atoiPequeno(p[1])
		ano := hj.Year()
		ok3 := true
		if len(p) == 3 {
			var a int
			a, ok3 = atoiPequeno(p[2])
			if a < 100 {
				a += 2000
			}
			ano = a
		} else if passado && time.Date(ano, time.Month(m), d, 0, 0, 0, 0, time.UTC).After(hj) {
			ano-- // «paguei 15/12» dito em outubro é do ano passado
		} else if !passado && time.Date(ano, time.Month(m), d, 0, 0, 0, 0, time.UTC).Before(hj) {
			ano++ // «vence 15/01» dito em dezembro é do ano que vem
		}
		if ok1 && ok2 && ok3 && m >= 1 && m <= 12 && d >= 1 && d <= ultimoDiaDoMes(ano, time.Month(m)) {
			return time.Date(ano, time.Month(m), d, 0, 0, 0, 0, time.UTC), true
		}
	}
	return time.Time{}, false
}

func atoiPequeno(s string) (int, bool) {
	if s == "" || len(s) > 4 {
		return 0, false
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}

// valorDito converte «350», «350,50», «1.234,56» ou «R$ 1234.5» em «350.00» (duas casas); vazio ou não positivo é inválido.
func valorDito(s string) (string, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	// «1,2 mil», «2 mil», «2k»: o número vezes mil
	if m := reMilhar.FindStringSubmatch(s); m != nil {
		base, ok := valorDito(m[1])
		if !ok {
			return "", false
		}
		inteiro, frac, _ := strings.Cut(base, ".")
		cents, err := strconv.ParseInt(inteiro+frac, 10, 64)
		if err != nil || cents > 1_000_000_000_000 {
			return "", false
		}
		cents *= 1000
		return strconv.FormatInt(cents/100, 10) + "." + (strconv.FormatInt(cents%100+100, 10))[1:], true
	}
	s = strings.NewReplacer("r$", "", "reais", "", "real", "", " ", "").Replace(s)
	if s == "" {
		return "", false
	}
	pontos, virgulas := strings.Count(s, "."), strings.Count(s, ",")
	switch {
	case pontos > 0 && virgulas > 0:
		s = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
	case virgulas == 1:
		s = strings.ReplaceAll(s, ",", ".")
	case virgulas > 1:
		return "", false
	case pontos > 1:
		s = strings.ReplaceAll(s, ".", "")
	case pontos == 1 && len(s)-strings.Index(s, ".") == 4: // «1.234»: milhar
		s = strings.ReplaceAll(s, ".", "")
	}
	inteiro, frac, _ := strings.Cut(s, ".")
	if inteiro == "" || len(inteiro) > 12 || len(frac) > 2 {
		return "", false
	}
	for _, r := range inteiro + frac {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	frac = (frac + "00")[:2]
	if strings.Trim(inteiro+frac, "0") == "" {
		return "", false
	}
	if inteiro = strings.TrimLeft(inteiro, "0"); inteiro == "" {
		inteiro = "0"
	}
	return inteiro + "." + frac, true
}
