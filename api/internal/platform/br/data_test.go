package br

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

// Às 22h de Brasília já é o dia seguinte em UTC; a data de negócio tem de ser a de Brasília.
func TestDataEmBrasilia(t *testing.T) {
	casos := map[string]string{
		"2026-11-10T01:00:00Z": "2026-11-09", // 22h de 09/11 em Brasília
		"2026-11-10T02:59:59Z": "2026-11-09",
		"2026-11-10T03:00:00Z": "2026-11-10", // meia-noite em Brasília
		"2026-11-09T12:00:00Z": "2026-11-09",
	}
	for utc, quer := range casos {
		tm, _ := time.Parse(time.RFC3339, utc)
		if got := DataEm(tm); got != quer {
			t.Errorf("DataEm(%s) = %s, quer %s", utc, got, quer)
		}
	}
}

func TestDataISOEParseData(t *testing.T) {
	validas := map[string]string{ // texto -> data esperada somando 1 dia
		"2028-02-28": "2028-02-29", "2028-02-29": "2028-03-01", "2026-12-31": "2027-01-01", "2027-02-28": "2027-03-01",
	}
	for s, depois := range validas {
		a, ok := DataISO(s)
		if !ok || a.Format("2006-01-02") != s || a.Location() != time.UTC || a.AddDate(0, 0, 1).Format("2006-01-02") != depois {
			t.Fatalf("%s: %v %v", s, a, ok)
		}
	}
	for _, s := range []string{"2027-02-29", "2026-13-01", "", "01/02/2026", "2026-12-31T10:00"} {
		if _, ok := DataISO(s); ok {
			t.Fatalf("%q devia ser inválida", s)
		}
		f := apperr.Fields{}
		ParseData(f, "de", s)
		if f["de"] != "Data inválida (use AAAA-MM-DD)." {
			t.Fatalf("%q: mensagem %q", s, f["de"])
		}
	}
	f := apperr.Fields{}
	ParseDataMsg(f, "x", "ruim", "Use AAAA-MM-DD.")
	if f["x"] != "Use AAAA-MM-DD." {
		t.Fatal(f)
	}
	if Local() != Fuso {
		t.Fatal("Local deve ser o Fuso")
	}
}

func TestReais(t *testing.T) {
	casos := map[string]string{"0": "R$ 0,00", "1234.5": "R$ 1.234,50", "-10.005": "R$ -10,01", "1000000": "R$ 1.000.000,00"}
	for in, want := range casos {
		d, _ := decimal.NewFromString(in)
		if got := Reais(d); got != want {
			t.Errorf("%s: %q != %q", in, got, want)
		}
	}
}

// brlAntigo é a cópia que existia em cobranca/mensagem.go: o helper tem de dar a mesma saída.
func brlAntigo(d decimal.Decimal) string {
	s := d.StringFixed(2)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	i, f, _ := strings.Cut(s, ".")
	var b strings.Builder
	for k, c := range i {
		if k > 0 && (len(i)-k)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	out := "R$ " + b.String() + "," + f
	if neg {
		return "-" + out
	}
	return out
}

func TestReaisSinalAntesIgualCopiaAntiga(t *testing.T) {
	for _, in := range []string{"0", "-0.001", "0.005", "999.999", "-1234567.891", "12", "-5", "100000.5"} {
		d, _ := decimal.NewFromString(in)
		if got, want := ReaisSinalAntes(d), brlAntigo(d); got != want {
			t.Errorf("%s: %q != %q", in, got, want)
		}
	}
}

func TestHojeDataEVirada(t *testing.T) {
	h := HojeData()
	if h.Location() != time.UTC || h.Format("2006-01-02") != Hoje() {
		t.Fatalf("HojeData %v", h)
	}
	a, _ := DataISO("2028-02-28")
	if a.AddDate(0, 0, 1).Format("2006-01-02") != "2028-02-29" {
		t.Fatal("bissexto")
	}
	if _, ok := DataISO("2027-02-29"); ok {
		t.Fatal("2027 não é bissexto")
	}
}

// DUP-08c: as três cópias antigas de dataBR (cobranca, conversa/notificacoes, fechamento) e o DataBR do FIN-07 dão a mesma saída.
func TestDataBR(t *testing.T) {
	casos := map[string]string{
		"2026-12-03":           "03/12/2026",
		"2026-12-03T10:00:00Z": "03/12/2026", // instante RFC 3339 (cobranca e notificacoes cortavam os 10 primeiros)
		"":                     "",
		"abc":                  "abc",
		"03/12/2026":           "03/12/2026",
		"2026-13-45":           "2026-13-45",
	}
	for in, quer := range casos {
		if got := DataBR(in); got != quer {
			t.Errorf("DataBR(%q) = %q, quer %q", in, got, quer)
		}
	}
}

func TestDataBRDeEEm(t *testing.T) {
	tm := time.Date(2026, 12, 4, 1, 30, 0, 0, time.UTC) // 22h30 de 03/12 em Brasília
	if got := DataBRDe(tm); got != "04/12/2026" {
		t.Errorf("DataBRDe mantém o fuso de t: %s", got)
	}
	if got := DataBREm(tm); got != "03/12/2026" {
		t.Errorf("DataBREm usa Brasília: %s", got)
	}
}

func TestDataHoraBR(t *testing.T) {
	utc := time.Date(2026, 12, 4, 1, 5, 0, 0, time.UTC) // 22h05 de 03/12 em Brasília
	if got := DataHoraBREm(utc); got != "03/12/2026 22:05" {
		t.Errorf("DataHoraBREm = %q", got)
	}
	if got := DataHoraBRDe(utc); got != "04/12/2026 01:05" {
		t.Errorf("DataHoraBRDe (UTC) = %q", got)
	}
	sp := utc.In(Fuso)
	if got := DataHoraBRDe(sp); got != "03/12/2026 22:05" {
		t.Errorf("DataHoraBRDe (Brasília) = %q", got)
	}
	// Fuso fixo -3 de antes (seguranca/consumidor, plataforma/ia) dá o mesmo texto de Brasília desde o fim do horário de verão (2019).
	fixo := time.FixedZone("BRT", -3*3600)
	for _, s := range []string{"2026-01-15T12:30:00Z", "2026-07-01T00:00:00Z", "2026-12-31T23:59:00Z"} {
		tm, _ := time.Parse(time.RFC3339, s)
		if a, b := tm.In(fixo).Format(LayoutDataHoraBR), DataHoraBREm(tm); a != b {
			t.Errorf("%s: fuso fixo %q, Brasília %q", s, a, b)
		}
	}
}

// DUP-114: DiaCivil mantém o dia do valor; DiaEmBrasilia troca para o dia de Brasília antes. Ambos à meia-noite em UTC.
func TestDiaCivilEDiaEmBrasilia(t *testing.T) {
	menos3 := time.FixedZone("-03", -3*3600)
	casos := []struct {
		nome          string
		t             time.Time
		civil, brasil string
	}{
		{"02:59 UTC do dia 10 é dia 9 em Brasília", time.Date(2026, 12, 10, 2, 59, 0, 0, time.UTC), "2026-12-10", "2026-12-09"},
		{"23:00 em -03:00 é o mesmo dia", time.Date(2026, 12, 9, 23, 0, 0, 0, menos3), "2026-12-09", "2026-12-09"},
		{"31/12 às 23:30 em Brasília", time.Date(2026, 12, 31, 23, 30, 0, 0, Fuso), "2026-12-31", "2026-12-31"},
		{"meia-noite de Brasília (03:00 UTC) é o próprio dia", time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC), "2027-01-01", "2027-01-01"},
		{"valor zero", time.Time{}, "0001-01-01", "0000-12-31"},
	}
	for _, c := range casos {
		if got := DiaCivil(c.t); got.Location() != time.UTC || got.Format(LayoutData) != c.civil {
			t.Errorf("%s: DiaCivil = %v, quer %s à meia-noite UTC", c.nome, got, c.civil)
		}
		if got := DiaEmBrasilia(c.t); got.Location() != time.UTC || got.Format(LayoutData) != c.brasil {
			t.Errorf("%s: DiaEmBrasilia = %v, quer %s à meia-noite UTC", c.nome, got, c.brasil)
		}
	}
}

// As três frases «use AAAA-MM-DD» são lidas pela pessoa como estão: o texto não muda (DUP-213, regra 11).
func TestFrasesDaDataNaoMudam(t *testing.T) {
	casos := []struct{ nome, got, quer string }{
		{"MsgDataFormato", MsgDataFormato, "Use o formato AAAA-MM-DD."},
		{"MsgDataCurta", MsgDataCurta, "Use AAAA-MM-DD."},
		{"MsgDataNoFormato", MsgDataNoFormato, "Use a data no formato AAAA-MM-DD."},
		{"MsgDataInvalida", MsgDataInvalida, "Data inválida (use AAAA-MM-DD)."},
	}
	for _, c := range casos {
		if c.got != c.quer {
			t.Errorf("%s = %q, queria %q", c.nome, c.got, c.quer)
		}
		f := apperr.Fields{}
		ParseDataMsg(f, "x", "ruim", c.got)
		if f["x"] != c.quer {
			t.Errorf("%s: o campo ficou com %q", c.nome, f["x"])
		}
	}
}

func TestDataISOEm(t *testing.T) {
	d, ok := DataISOEm("2026-03-04", Fuso)
	if !ok || d.Format(LayoutData) != "2026-03-04" || d.Location() != Fuso || d.Hour() != 0 {
		t.Fatal(d, ok)
	}
	// Meia-noite em Brasília é 03:00 em UTC; DataISO continua em UTC.
	if u, _ := DataISO("2026-03-04"); !d.Equal(u.Add(3 * time.Hour)) {
		t.Fatalf("%v x %v", d, u)
	}
	for _, s := range []string{"", "x", "2026-02-30", "2026-03-04T10:00:00Z"} {
		if _, ok := DataISOEm(s, Fuso); ok {
			t.Fatalf("%q devia ser inválida", s)
		}
	}
}

func TestDataISOEmOu(t *testing.T) {
	pad := time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC)
	if got := DataISOEmOu("2026-03-04", Fuso, pad); got.Format(LayoutData) != "2026-03-04" || got.Location() != Fuso {
		t.Fatal(got)
	}
	if got := DataISOEmOu("x", Fuso, pad); !got.Equal(pad) {
		t.Fatal(got)
	}
	if got := DataISOEmOu("x", Fuso, time.Time{}); !got.IsZero() {
		t.Fatal(got)
	}
}

func TestHojeEm(t *testing.T) {
	got := HojeEm(Fuso)
	if got.Location() != Fuso || got.Hour() != 0 || got.Format(LayoutData) != Hoje() {
		t.Fatal(got, Hoje())
	}
	if u := HojeEm(time.UTC); !u.Equal(HojeData()) {
		t.Fatal(u, HojeData())
	}
}
