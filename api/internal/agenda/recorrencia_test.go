package agenda

import (
	"nitrous/api/internal/platform/num"

	"errors"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
)

func hora(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func dias(ts []time.Time) string {
	p := make([]string, len(ts))
	for i, t := range ts {
		p[i] = t.In(br.Fuso).Format("2006-01-02 15:04")
	}
	return strings.Join(p, ", ")
}

func TestRecorrenciaOcorrencias(t *testing.T) {
	casos := []struct {
		nome, regra, inicio, de, ate string
		quer                         string
	}{
		{"diaria", "FREQ=DAILY", "2026-12-03T09:00:00-03:00", "2026-12-03", "2026-12-05", "2026-12-03 09:00, 2026-12-04 09:00, 2026-12-05 09:00"},
		{"diaria a cada 2 dias", "FREQ=DAILY;INTERVAL=2", "2026-12-03T09:00:00-03:00", "2026-12-03", "2026-12-09", "2026-12-03 09:00, 2026-12-05 09:00, 2026-12-07 09:00, 2026-12-09 09:00"},
		{"semanal segunda e quarta", "FREQ=WEEKLY;BYDAY=MO,WE", "2026-12-07T10:30:00-03:00", "2026-12-07", "2026-12-20", "2026-12-07 10:30, 2026-12-09 10:30, 2026-12-14 10:30, 2026-12-16 10:30"},
		{"semanal começando no meio da semana não gera dia anterior ao início", "FREQ=WEEKLY;BYDAY=MO,WE", "2026-12-08T10:30:00-03:00", "2026-12-01", "2026-12-16", "2026-12-09 10:30, 2026-12-14 10:30, 2026-12-16 10:30"},
		{"semanal sem dia usa o do início", "FREQ=WEEKLY", "2026-12-03T08:00:00-03:00", "2026-12-01", "2026-12-20", "2026-12-03 08:00, 2026-12-10 08:00, 2026-12-17 08:00"},
		{"quinzenal terça", "FREQ=WEEKLY;INTERVAL=2;BYDAY=TU", "2026-12-01T08:00:00-03:00", "2026-12-01", "2027-01-05", "2026-12-01 08:00, 2026-12-15 08:00, 2026-12-29 08:00"},
		{"mensal dia 31 cai no fim dos meses curtos", "FREQ=MONTHLY", "2026-01-31T09:00:00-03:00", "2026-01-01", "2026-05-31", "2026-01-31 09:00, 2026-02-28 09:00, 2026-03-31 09:00, 2026-04-30 09:00, 2026-05-31 09:00"},
		{"mensal dia 5", "FREQ=MONTHLY;BYMONTHDAY=5", "2026-12-03T09:00:00-03:00", "2026-12-01", "2027-02-28", "2026-12-05 09:00, 2027-01-05 09:00, 2027-02-05 09:00"},
		{"mensal último dia", "FREQ=MONTHLY;BYMONTHDAY=-1", "2026-02-10T09:00:00-03:00", "2026-02-01", "2026-04-30", "2026-02-28 09:00, 2026-03-31 09:00, 2026-04-30 09:00"},
		{"último dia útil", "FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1", "2026-01-15T09:00:00-03:00", "2026-01-01", "2026-06-30", "2026-01-30 09:00, 2026-02-27 09:00, 2026-03-31 09:00, 2026-04-30 09:00, 2026-05-29 09:00, 2026-06-30 09:00"},
		{"anual", "FREQ=YEARLY", "2026-12-03T09:00:00-03:00", "2026-01-01", "2029-12-31", "2026-12-03 09:00, 2027-12-03 09:00, 2028-12-03 09:00, 2029-12-03 09:00"},
		{"anual 29 de fevereiro", "FREQ=YEARLY", "2028-02-29T09:00:00-03:00", "2028-01-01", "2032-12-31", "2028-02-29 09:00, 2029-02-28 09:00, 2030-02-28 09:00, 2031-02-28 09:00, 2032-02-29 09:00"},
		{"COUNT", "FREQ=DAILY;COUNT=3", "2026-12-03T09:00:00-03:00", "2026-12-01", "2026-12-31", "2026-12-03 09:00, 2026-12-04 09:00, 2026-12-05 09:00"},
		{"UNTIL inclusive", "FREQ=DAILY;UNTIL=20261205", "2026-12-03T09:00:00-03:00", "2026-12-01", "2026-12-31", "2026-12-03 09:00, 2026-12-04 09:00, 2026-12-05 09:00"},
		{"COUNT conta desde o início, não desde o intervalo", "FREQ=WEEKLY;COUNT=3", "2026-12-03T09:00:00-03:00", "2026-12-10", "2027-01-31", "2026-12-10 09:00, 2026-12-17 09:00"},
		{"23h30 de Brasília (já é o dia seguinte em UTC) não pula de dia", "FREQ=DAILY", "2026-12-04T02:30:00Z", "2026-12-03", "2026-12-05", "2026-12-03 23:30, 2026-12-04 23:30, 2026-12-05 23:30"},
		{"dia todo (meia-noite local)", "FREQ=WEEKLY;BYDAY=FR", "2026-12-04T00:00:00-03:00", "2026-12-04", "2026-12-18", "2026-12-04 00:00, 2026-12-11 00:00, 2026-12-18 00:00"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			r, err := ParseRegra(c.regra)
			if err != nil {
				t.Fatal(err)
			}
			if got := dias(r.Ocorrencias(hora(c.inicio), c.de, c.ate, 1000)); got != c.quer {
				t.Fatalf("\n got: %s\nwant: %s", got, c.quer)
			}
		})
	}
}

func TestRecorrenciaCincoAnosNaoExplode(t *testing.T) {
	r, _ := ParseRegra("FREQ=DAILY")
	ini := hora("2026-01-01T09:00:00-03:00")
	inicio := time.Now()
	oc := r.Ocorrencias(ini, "2031-01-01", "2031-04-04", maxPorSerie)
	if len(oc) != 94 || dias(oc[:1]) != "2031-01-01 09:00" {
		t.Fatalf("ocorrências de 2031: %d (%s)", len(oc), dias(oc[:1]))
	}
	if d := time.Since(inicio); d > time.Second {
		t.Fatalf("expansão lenta: %s", d)
	}
	// O limite por consulta vale mesmo que o intervalo seja enorme.
	if n := len(r.Ocorrencias(ini, "2026-01-01", "2031-12-31", maxPorSerie)); n != maxPorSerie {
		t.Fatalf("limite por série: %d", n)
	}
}

func TestRecorrenciaIndiceEDividir(t *testing.T) {
	r, _ := ParseRegra("FREQ=WEEKLY;BYDAY=MO,WE;COUNT=6")
	ini := hora("2026-12-07T10:00:00-03:00") // seg 7, qua 9, seg 14, qua 16, seg 21, qua 23
	if i := r.Indice(ini, "2026-12-14"); i != 2 {
		t.Fatalf("índice de 14/12: %d", i)
	}
	if i := r.Indice(ini, "2026-12-15"); i != -1 {
		t.Fatalf("15/12 não é ocorrência: %d", i)
	}
	if i := r.Indice(ini, "2026-12-28"); i != -1 {
		t.Fatalf("depois do COUNT: %d", i)
	}
	mae, filha, err := r.Dividir(ini, "2026-12-16")
	if err != nil {
		t.Fatal(err)
	}
	if mae.String() != "FREQ=WEEKLY;BYDAY=MO,WE;UNTIL=20261215" {
		t.Fatalf("mãe: %s", mae)
	}
	if filha.String() != "FREQ=WEEKLY;BYDAY=MO,WE;COUNT=3" {
		t.Fatalf("filha: %s", filha)
	}
	// A mãe termina na véspera e a filha recomeça no dia: juntas dão a série original.
	juntas := append(mae.Ocorrencias(ini, "2026-12-01", "2027-01-31", 100), filha.Ocorrencias(hora("2026-12-16T10:00:00-03:00"), "2026-12-01", "2027-01-31", 100)...)
	if got, want := dias(juntas), dias(r.Ocorrencias(ini, "2026-12-01", "2027-01-31", 100)); got != want {
		t.Fatalf("\n got: %s\nwant: %s", got, want)
	}
	if _, _, err := r.Dividir(ini, "2026-12-07"); err == nil {
		t.Fatal("dividir na primeira ocorrência deveria falhar")
	}
	if _, _, err := r.Dividir(ini, "2026-12-08"); err == nil {
		t.Fatal("dividir num dia sem ocorrência deveria falhar")
	}
}

// Dividir numa data que a regra encurtou (dia 31 em fevereiro, 29/02 em ano comum): a filha mantém o dia e o mês da regra da mãe.
func TestRecorrenciaDividirEmDataEncurtada(t *testing.T) {
	mensal, _ := ParseRegra("FREQ=MONTHLY")
	ini := hora("2026-01-31T18:00:00-03:00")
	mae, filha, err := mensal.Dividir(ini, "2026-02-28")
	if err != nil {
		t.Fatal(err)
	}
	if filha.String() != "FREQ=MONTHLY;BYMONTHDAY=31" || mae.String() != "FREQ=MONTHLY;UNTIL=20260227" {
		t.Fatalf("mensal: mãe %s, filha %s", mae, filha)
	}
	if got, want := dias(filha.Ocorrencias(hora("2026-02-28T18:00:00-03:00"), "2026-02-01", "2026-05-31", 10)), "2026-02-28 18:00, 2026-03-31 18:00, 2026-04-30 18:00, 2026-05-31 18:00"; got != want {
		t.Fatalf("\n got: %s\nwant: %s", got, want)
	}
	anual, _ := ParseRegra("FREQ=YEARLY")
	ini = hora("2028-02-29T09:00:00-03:00")
	_, filha, err = anual.Dividir(ini, "2029-02-28")
	if err != nil {
		t.Fatal(err)
	}
	if filha.String() != "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29" {
		t.Fatalf("anual: %s", filha)
	}
	if got, want := dias(filha.Ocorrencias(hora("2029-02-28T09:00:00-03:00"), "2029-01-01", "2032-12-31", 10)), "2029-02-28 09:00, 2030-02-28 09:00, 2031-02-28 09:00, 2032-02-29 09:00"; got != want {
		t.Fatalf("\n got: %s\nwant: %s", got, want)
	}
	if r, err := ParseRegra(filha.String()); err != nil || r.String() != filha.String() {
		t.Fatalf("a regra da filha deveria reler: %v", err)
	}
	for _, ruim := range []string{"FREQ=MONTHLY;BYMONTH=2", "FREQ=YEARLY;BYMONTH=13", "FREQ=YEARLY;BYMONTHDAY=-1"} {
		if _, err := ParseRegra(ruim); err == nil {
			t.Fatalf("%q deveria ser recusada", ruim)
		}
	}
}

func TestParseRegra(t *testing.T) {
	boas := map[string]string{
		"freq=weekly;byday=we,mo":                       "FREQ=WEEKLY;BYDAY=MO,WE",
		"FREQ=MONTHLY;BYMONTHDAY=31;UNTIL=2027-03-31":   "FREQ=MONTHLY;BYMONTHDAY=31;UNTIL=20270331",
		"FREQ=DAILY;INTERVAL=1":                         "FREQ=DAILY",
		"FREQ=MONTHLY;BYSETPOS=-1;BYDAY=FR,MO,TU,WE,TH": "FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1",
		"FREQ=YEARLY;INTERVAL=2;COUNT=5":                "FREQ=YEARLY;INTERVAL=2;COUNT=5",
	}
	for in, quer := range boas {
		r, err := ParseRegra(in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if r.String() != quer {
			t.Fatalf("%s: %s, queria %s", in, r, quer)
		}
		if _, err := ParseRegra(r.String()); err != nil {
			t.Fatalf("a forma canônica %s não relê: %v", r, err)
		}
	}
	for _, ruim := range []string{"", "FREQ=HOURLY", "BYDAY=MO", "FREQ=DAILY;COUNT=2;UNTIL=20261231", "FREQ=DAILY;BYDAY=MO", "FREQ=WEEKLY;BYMONTHDAY=3",
		"FREQ=MONTHLY;BYMONTHDAY=32", "FREQ=DAILY;INTERVAL=0", "FREQ=DAILY;COUNT=1000", "FREQ=DAILY;UNTIL=hoje", "FREQ=DAILY;FREQ=WEEKLY", "FREQ=DAILY;BYHOUR=3",
		"FREQ=MONTHLY;BYSETPOS=1;BYDAY=MO,TU,WE,TH,FR", "FREQ=MONTHLY;BYSETPOS=-1;BYDAY=MO"} {
		if _, err := ParseRegra(ruim); err == nil {
			t.Fatalf("%q deveria ser recusada", ruim)
		}
	}
}

func TestExpandirComExcecoes(t *testing.T) {
	r, _ := ParseRegra("FREQ=DAILY")
	ini := hora("2026-12-07T09:00:00-03:00")
	fim := ini.Add(time.Hour)
	titulo := "Reunião especial"
	novo := hora("2026-12-09T15:00:00-03:00")
	conc := hora("2026-12-08T12:00:00Z")
	exc := map[string]excecao{
		"2026-12-08": {Acao: acaoCancelada},
		"2026-12-09": {Acao: acaoAlterada, Inicio: &novo, Titulo: &titulo},
		"2026-12-10": {Acao: acaoAlterada, ConcluidoEm: &conc},
		// movida de um dia fora do intervalo para dentro dele
		"2026-12-02": {Acao: acaoAlterada, Inicio: num.Ptr(hora("2026-12-11T18:00:00-03:00"))},
	}
	got := expandir(r, ini, &fim, exc, "2026-12-07", "2026-12-12")
	var linhas []string
	for _, o := range got {
		linhas = append(linhas, o.Dia+"@"+o.Inicio.In(br.Fuso).Format("02 15:04")+"-"+o.Fim.In(br.Fuso).Format("15:04"))
	}
	want := "2026-12-07@07 09:00-10:00 2026-12-09@09 15:00-16:00 2026-12-10@10 09:00-10:00 2026-12-11@11 09:00-10:00 2026-12-02@11 18:00-19:00 2026-12-12@12 09:00-10:00"
	// ordem por início: 07, 09 (15h), 10, 11 09h, 11 18h, 12
	if s := strings.Join(linhas, " "); s != want {
		t.Fatalf("\n got: %s\nwant: %s", s, want)
	}
	if got[1].Titulo == nil || *got[1].Titulo != titulo || got[2].ConcluidoEm == nil {
		t.Fatal("exceção alterada deveria levar título e conclusão")
	}
}

// UX-74: a regra sem o dia, de série que um mês curto encurtaria, carrega o dia na gravação e na leitura.
func TestRecorrenciaRegraGravadaSemEncolher(t *testing.T) {
	casos := []struct{ regra, inicio, quer string }{
		{"FREQ=MONTHLY", "2027-01-31", "FREQ=MONTHLY;BYMONTHDAY=31"},
		{"FREQ=MONTHLY;INTERVAL=2;COUNT=5", "2027-01-29", "FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=29;COUNT=5"},
		{"FREQ=MONTHLY", "2027-01-28", "FREQ=MONTHLY"},
		{"FREQ=MONTHLY;BYMONTHDAY=-1", "2027-01-31", "FREQ=MONTHLY;BYMONTHDAY=-1"},
		{"FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1", "2027-01-29", "FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1"},
		{"FREQ=YEARLY", "2028-02-29", "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29"},
		{"FREQ=YEARLY", "2027-01-31", "FREQ=YEARLY"},
		{"FREQ=WEEKLY", "2027-01-31", "FREQ=WEEKLY"},
		{"", "2027-01-31", ""},
		{"FREQ=HOURLY", "2027-01-31", "FREQ=HOURLY"},
	}
	for _, c := range casos {
		if got := regraGravada(c.regra, hora(c.inicio+"T10:00:00-03:00")); got != c.quer {
			t.Errorf("%q de %s: %q, queria %q", c.regra, c.inicio, got, c.quer)
		}
	}
}

// UX-74: «este e os próximos» com a regra remontada pela tela, que repete o número de vezes da série antiga.
func TestRecorrenciaAPartirDeLevaOQueSobra(t *testing.T) {
	antiga, _ := ParseRegra("FREQ=DAILY;COUNT=10")
	_, filha, err := antiga.Dividir(hora("2027-03-01T09:00:00-03:00"), "2027-03-04")
	if err != nil {
		t.Fatal(err)
	}
	casos := []struct{ nova, quer string }{
		{"FREQ=DAILY;INTERVAL=2;COUNT=10", "FREQ=DAILY;INTERVAL=2;COUNT=7"},
		{"FREQ=DAILY;COUNT=4", "FREQ=DAILY;COUNT=4"},
		{"FREQ=DAILY", "FREQ=DAILY"},
		{"FREQ=DAILY;UNTIL=20270401", "FREQ=DAILY;UNTIL=20270401"},
	}
	for _, c := range casos {
		nova, _ := ParseRegra(c.nova)
		if got := nova.aPartirDe(antiga, filha).String(); got != c.quer {
			t.Errorf("%q: %q, queria %q", c.nova, got, c.quer)
		}
	}
}

// UX-74 e ROB-149: mudada só a data (sem mandar a repetição), a regra acompanha o que tirava do início antigo: o dia do mês
// (e o mês, na anual) ou, na semanal com um dia só, o dia da semana. «Último dia», vários dias da semana e regra que já não
// seguia o início ficam como estão; COUNT e UNTIL seguem.
func TestRecorrenciaAcompanharInicioAoMudarAData(t *testing.T) {
	casos := []struct{ nome, regra, serie, antes, depois, quer string }{
		{"mensal 31 vira dia 15", "FREQ=MONTHLY;BYMONTHDAY=31;COUNT=3", "2027-01-31", "2027-01-31", "2027-01-15", "FREQ=MONTHLY;COUNT=3"},
		{"mensal sem mudar a data", "FREQ=MONTHLY;BYMONTHDAY=31", "2027-01-31", "2027-01-31", "2027-01-31", "FREQ=MONTHLY;BYMONTHDAY=31"},
		{"mensal cujo dia já não era o do início", "FREQ=MONTHLY;BYMONTHDAY=31", "2027-04-30", "2027-04-30", "2027-04-15", "FREQ=MONTHLY;BYMONTHDAY=31"},
		{"mensal dia 10 vai para 12", "FREQ=MONTHLY;BYMONTHDAY=10;COUNT=4;INTERVAL=2", "2027-05-10", "2027-05-10", "2027-05-12", "FREQ=MONTHLY;INTERVAL=2;COUNT=4"},
		{"mensal sem dia na regra vai para 12", "FREQ=MONTHLY", "2027-05-10", "2027-05-10", "2027-05-12", "FREQ=MONTHLY"},
		{"mensal último dia fica", "FREQ=MONTHLY;BYMONTHDAY=-1", "2027-01-31", "2027-01-31", "2027-01-15", "FREQ=MONTHLY;BYMONTHDAY=-1"},
		{"mensal último dia útil fica", "FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1", "2027-01-29", "2027-01-29", "2027-01-15", "FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1"},
		{"anual 29/02 vira 10/03", "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29", "2028-02-29", "2028-02-29", "2028-03-10", "FREQ=YEARLY"},
		{"anual 10/05 vira 12/06", "FREQ=YEARLY;BYMONTH=5;BYMONTHDAY=10;UNTIL=20300101", "2027-05-10", "2027-05-10", "2027-06-12", "FREQ=YEARLY;UNTIL=20300101"},
		{"anual só com o mês do início vai para 12/06", "FREQ=YEARLY;BYMONTH=5", "2027-05-10", "2027-05-10", "2027-06-12", "FREQ=YEARLY"},
		{"anual só com o dia do início vai para 12/06", "FREQ=YEARLY;BYMONTHDAY=10", "2027-05-10", "2027-05-10", "2027-06-12", "FREQ=YEARLY"},
		{"anual com o mês de outro mês fica", "FREQ=YEARLY;BYMONTH=7", "2027-05-10", "2027-05-10", "2027-06-12", "FREQ=YEARLY;BYMONTH=7"},
		{"anual que não seguia o início fica", "FREQ=YEARLY;BYMONTH=5;BYMONTHDAY=10", "2027-05-11", "2027-05-11", "2027-06-12", "FREQ=YEARLY;BYMONTH=5;BYMONTHDAY=10"},
		{"semanal segunda vira quarta", "FREQ=WEEKLY;BYDAY=MO;COUNT=5", "2027-05-10", "2027-05-10", "2027-05-12", "FREQ=WEEKLY;BYDAY=WE;COUNT=5"},
		{"semanal sem BYDAY segue o início", "FREQ=WEEKLY", "2027-05-10", "2027-05-10", "2027-05-12", "FREQ=WEEKLY"},
		{"semanal vários dias fica", "FREQ=WEEKLY;BYDAY=MO,WE", "2027-05-10", "2027-05-10", "2027-05-13", "FREQ=WEEKLY;BYDAY=MO,WE"},
		{"semanal cujo dia já não era o do início fica", "FREQ=WEEKLY;BYDAY=MO", "2027-05-11", "2027-05-11", "2027-05-13", "FREQ=WEEKLY;BYDAY=MO"},
		{"diária fica", "FREQ=DAILY;COUNT=3", "2027-05-10", "2027-05-10", "2027-05-12", "FREQ=DAILY;COUNT=3"},
		// «Este e os próximos»: a ocorrência de origem (antes) não é o início da série (serie); a regra leva o dia da série.
		{"esta e próximas: mensal 10 da série, ocorrência 10/07 vai para 12/07", "FREQ=MONTHLY;BYMONTHDAY=10", "2027-05-10", "2027-07-10", "2027-07-12", "FREQ=MONTHLY"},
		{"esta e próximas: mesmo dia, só a hora", "FREQ=MONTHLY;BYMONTHDAY=31", "2027-01-31", "2027-02-28", "2027-02-28", "FREQ=MONTHLY;BYMONTHDAY=31"},
		{"vazio", "", "2027-01-31", "2027-01-31", "2027-01-15", ""},
	}
	for _, c := range casos {
		got := acompanharInicio(c.regra, hora(c.serie+"T10:00:00-03:00"), hora(c.antes+"T10:00:00-03:00"), hora(c.depois+"T10:00:00-03:00"))
		if got != c.quer {
			t.Errorf("%s: %q de %s para %s: %q, queria %q", c.nome, c.regra, c.antes, c.depois, got, c.quer)
		}
	}
}

// Série criada às 23h30 de Brasília (o dia seguinte em UTC, como o banco devolve): excluída a primeira data, a segunda segue
// válida para «esta e as próximas». O 404 «Ocorrência da agenda» só vale para a data excluída, a que a tela velha ainda mostrava.
func TestOcorrenciaAs23h30DeBrasiliaDepoisDeExcluirAPrimeira(t *testing.T) {
	r, _ := ParseRegra("FREQ=DAILY;COUNT=4")
	atual := AgendaItem{Inicio: hora("2026-12-16T02:30:00Z")} // 15/12, 23h30 de Brasília
	exc := map[string]excecao{"2026-12-15": {Acao: acaoCancelada}}

	var na *apperr.Error
	if _, err := ocorrenciaValida(atual, r, exc, "2026-12-15"); !errors.As(err, &na) || na.Kind != apperr.KindNotFound {
		t.Fatalf("data excluída: %v, quero «não encontrado»", err)
	}
	ini, err := ocorrenciaValida(atual, r, exc, "2026-12-16")
	if err != nil || !ini.Equal(hora("2026-12-16T23:30:00-03:00")) {
		t.Fatalf("segunda data: %v %v", ini, err)
	}
	mae, filha, err := r.Dividir(atual.Inicio, "2026-12-16")
	if err != nil || mae.Ate != "2026-12-15" || filha.Count != 3 {
		t.Fatalf("divisão: mãe %q, filha %q, %v", mae, filha, err)
	}
}
