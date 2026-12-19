package br

import (
	"regexp"
	"slices"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// Casos plantados (QUAL-25): cada guarda de regex de platform/br (as de data, a do acento, a do laço de dígitos e a do fuso, todas
// por achadosEm; a da vírgula tem o seu em virgula_test.go) vê o defeito num fonte escrito aqui, deixa passar o mesmo trecho num
// arquivo com exceção justificada e não acusa o que só se parece (outra função, outro nome, texto dentro de comentário).

type casoBR struct {
	nome string
	src  string // corpo do arquivo (depois de «package x»)
	acha int    // quantos usos a guarda deve contar
}

// rodaPlantadasBR confere cada caso em dois arquivos: «x.go», sem exceção (achado se acha > 0), e «libera.go», cuja exceção tem a
// contagem exata e um motivo (passa); e confere que uma exceção com a contagem errada não passa.
func rodaPlantadasBR(t *testing.T, re *regexp.Regexp, casos []casoBR) {
	t.Helper()
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			src := "package x\n\n" + c.src + "\n"
			sem := arqtest.Plantada(t, "x.go", src)
			fora, achou := achadosEm(t, []arqtest.Fonte{sem}, re, nil)
			if achou["x.go"] != c.acha {
				t.Fatalf("contou %d uso(s), queria %d", achou["x.go"], c.acha)
			}
			if got := len(fora) > 0; got != (c.acha > 0) {
				t.Errorf("sem exceção: fora = %v, queria achado = %v", fora, c.acha > 0)
			}
			if c.acha == 0 {
				return
			}
			libera := arqtest.Plantada(t, "libera.go", src)
			ok := map[string]excecao{"libera.go": {c.acha, "motivo escrito"}}
			if fora, _ := achadosEm(t, []arqtest.Fonte{libera}, re, ok); len(fora) != 0 {
				t.Errorf("exceção com a contagem exata e motivo não liberou: %v", fora)
			}
			// um uso a mais do que a exceção cobre: a exceção não cobre o que vier depois
			if fora := foraComExcecaoErrada(t, libera, re, c.acha-1); !slices.Equal(fora, []string{"libera.go"}) {
				t.Errorf("exceção com contagem menor não pode cobrir o arquivo: fora = %v", fora)
			}
		})
	}
}

// foraComExcecaoErrada roda a guarda com uma exceção de n usos (a errada) sem derrubar o teste de quem chama: ConfereExcecoes
// também reclama da contagem que não bate, e aqui isso é o esperado.
func foraComExcecaoErrada(t *testing.T, f arqtest.Fonte, re *regexp.Regexp, n int) []string {
	t.Helper()
	fora, _ := achadosEm(sub{t}, []arqtest.Fonte{f}, re, map[string]excecao{f.Rel: {n, "motivo escrito"}})
	return fora
}

// sub é um testing.TB que não reprova: guarda as reclamações em vez de falhar o teste que está conferindo a reclamação.
type sub struct{ testing.TB }

func (sub) Errorf(string, ...any) {}
func (sub) Error(...any)          {}

func TestGuardaAcentoPlantada(t *testing.T) {
	rodaPlantadasBR(t, acentoNaMao, []casoBR{
		{"NFD", "import \"golang.org/x/text/unicode/norm\"\nfunc f(s string) string { return norm.NFD.String(s) }", 1},
		{"NFKD", "func f(s string) string { return norm.NFKD.String(s) }", 1},
		{"NFC", "func f(s string) string { return norm.NFC.String(s) }", 1},
		{"unicode.Mn", "func f(r rune) bool { return unicode.Is(unicode.Mn, r) }", 1},
		{"Replacer com letra acentuada", "var r = strings.NewReplacer(\"á\", \"a\", \"é\", \"e\")", 1},
		{"dois usos no arquivo", "func f(s string) { norm.NFD.String(s); norm.NFC.String(s) }", 2},
		{"br.SemAcento", "func f(s string) string { return br.SemAcento(s) }", 0},
		{"Replacer sem acento", "var r = strings.NewReplacer(\"a\", \"b\")", 0},
		{"outro nome em unicode", "func f(r rune) bool { return unicode.Mnemonico(r) }", 0},
		{"norm local sem NFC/NFD", "func f(norm string) string { return norm }", 0},
		{"texto em comentário de linha", "// usa norm.NFD.String e unicode.Mn\nfunc f() {}", 0},
		{"texto em comentário de bloco", "/* strings.NewReplacer(\"á\", \"a\") */\nfunc f() {}", 0},
		{"texto em comentário no fim da linha", "func f(s string) string { return s } // era norm.NFC.String(s)", 0},
	})
}

func TestGuardaParseDeDataISOPlantada(t *testing.T) {
	rodaPlantadasBR(t, parseDataISO, []casoBR{
		{"literal", "func f(s string) { time.Parse(\"2006-01-02\", s) }", 1},
		{"LayoutData do br", "func f(s string) { time.Parse(br.LayoutData, s) }", 1},
		{"layoutData local", "func f(s string) { time.Parse(layoutData, s) }", 1},
		{"abre a chamada em outra linha", "func f(s string) {\n\ttime.Parse(\n\t\t\"2006-01-02\", s)\n}", 1},
		{"time.DateOnly", "func f(s string) { time.Parse(time.DateOnly, s) }", 1},
		{"ParseInLocation com o literal", "func f(s string) { time.ParseInLocation(\"2006-01-02\", s, loc) }", 1},
		{"ParseInLocation com time.DateOnly", "func f(s string) { time.ParseInLocation(time.DateOnly, s, loc) }", 1},
		{"ParseInLocation com LayoutData do br", "func f(s string) { time.ParseInLocation(br.LayoutData, s, loc) }", 1},
		{"time.DateTime não casa", "func f(s string) { time.Parse(time.DateTime, s) }", 0},
		{"ParseInLocation com outro layout", "func f(s string) { time.ParseInLocation(time.DateTime, s, loc) }", 0},
		{"br.DataISOEm", "func f(s string) { br.DataISOEm(s, loc) }", 0},
		{"outro layout", "func f(s string) { time.Parse(time.RFC3339, s) }", 0},
		{"br.DataISO", "func f(s string) { br.DataISO(s) }", 0},
		{"Format com o layout ISO", "func f(d time.Time) string { return d.Format(\"2006-01-02\") }", 0},
		{"texto em comentário", "// time.Parse(\"2006-01-02\", s)\nfunc f() {}", 0},
	})
}

func TestGuardaFormatoDataBRPlantada(t *testing.T) {
	rodaPlantadasBR(t, formatDataBR, []casoBR{
		{"dd/mm/aaaa", "func f(d time.Time) string { return d.Format(\"02/01/2006\") }", 1},
		{"com hora", "func f(d time.Time) string { return d.Format(\"02/01/2006 15:04\") }", 1},
		{"aviso curto", "func f(d time.Time) string { return d.Format(\"02/01 às 15:04\") }", 1},
		{"LayoutDataBR", "func f(d time.Time) string { return d.Format(br.LayoutDataBR) }", 1},
		{"LayoutDataHoraBR", "func f(d time.Time) string { return d.Format(br.LayoutDataHoraBR) }", 1},
		{"br.DataBRDe", "func f(d time.Time) string { return br.DataBRDe(d) }", 0},
		{"layout ISO", "func f(d time.Time) string { return d.Format(\"2006-01-02\") }", 0},
		{"outra constante br", "func f(d time.Time) string { return d.Format(br.LayoutDataBRx) }", 0},
		{"outro ano na barra", "var s = \"02/01/2007\"", 0},
		{"texto em comentário", "// formata com \"02/01/2006\" e br.LayoutDataBR\nfunc f() {}", 0},
	})
}

func TestGuardaLayoutISONomeadoPlantada(t *testing.T) {
	rodaPlantadasBR(t, layoutISONomeado, []casoBR{
		{"const", "const layout = \"2006-01-02\"", 1},
		{"var com hora", "var layout = \"2006-01-02 15:04\"", 1},
		{"curto em linha própria", "func f() {\n\tlayout := \"2006-01-02\"\n\t_ = layout\n}", 1},
		{"atribuição", "func f() {\n\tlayout = \"2006-01-02\"\n}", 1},
		{"linha de um bloco const", "const (\n\tlayout = \"2006-01-02\"\n\toutro  = 1\n)", 1},
		{"Format direto com o literal", "func f(d time.Time) string {\n\treturn d.Format(\"2006-01-02\")\n}", 0},
		{"comparação", "func f(x string) bool {\n\treturn x == \"2006-01-02\"\n}", 0},
		{"outro texto", "const nome = \"2006\"", 0},
		{"texto em comentário", "// layout = \"2006-01-02\"\nfunc f() {}", 0},
	})
}

func TestGuardaLimiteDeMesPlantada(t *testing.T) {
	rodaPlantadasBR(t, limiteMesNaMao, []casoBR{
		{"AddDate(0, 1, -1)", "func f(d time.Time) time.Time { return d.AddDate(0, 1, -1) }", 1},
		{"primeiro dia do mês", "func f(d time.Time) time.Time { return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, loc) }", 1},
		{"dia zero do mês seguinte", "func f(d time.Time) time.Time { return time.Date(d.Year(), d.Month()+1, 0, 0, 0, 0, 0, loc) }", 1},
		{"mês anterior", "func f(d time.Time) time.Time { return time.Date(d.Year(), d.Month()-1, 1, 0, 0, 0, 0, loc) }", 1},
		{"AddDate de um mês sem recuo", "func f(d time.Time) time.Time { return d.AddDate(0, 1, 0) }", 0},
		{"AddDate(0, 0, -1)", "func f(d time.Time) time.Time { return d.AddDate(0, 0, -1) }", 0},
		{"data fixa", "var d = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)", 0},
		{"outro dia do mês", "func f(d time.Time) time.Time { return time.Date(d.Year(), d.Month(), 15, 0, 0, 0, 0, loc) }", 0},
		{"br.FimMes", "func f(d time.Time) time.Time { return br.FimMes(d) }", 0},
		{"texto em comentário", "// d.AddDate(0, 1, -1) dá o último dia\nfunc f() {}", 0},
	})
}

func TestGuardaLacoDeSoDigitosPlantada(t *testing.T) {
	rodaPlantadasBR(t, lacoSoDigitos, []casoBR{
		{"if", "func f(r rune) bool {\n\tif r >= '0' && r <= '9' {\n\t\treturn true\n\t}\n\treturn false\n}", 1},
		{"case", "func f(r rune) bool {\n\tswitch {\n\tcase r >= '0' && r <= '9':\n\t\treturn true\n\t}\n\treturn false\n}", 1},
		{"dígito misturado com letra", "func f(r rune) bool { return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') }", 0},
		{"negação com outro caractere", "func f(r rune) bool {\n\tif !(r >= '0' && r <= '9' || r == '_') {\n\t\treturn true\n\t}\n\treturn false\n}", 0},
		{"fora da faixa", "func f(r rune) bool {\n\tif r < '0' || r > '9' {\n\t\treturn true\n\t}\n\treturn false\n}", 0},
		{"br.Digits", "func f(s string) string { return br.Digits(s) }", 0},
		{"texto em comentário", "// if r >= '0' && r <= '9' {\nfunc f() {}", 0},
	})
}

func TestGuardaFusoNaMaoPlantada(t *testing.T) {
	rodaPlantadasBR(t, fusoNaMao, []casoBR{
		{"LoadLocation", "func f() { time.LoadLocation(\"America/Sao_Paulo\") }", 1},
		{"FixedZone", "func f() { time.FixedZone(\"BRT\", -3*3600) }", 1},
		{"os dois no mesmo arquivo", "func f() { time.LoadLocation(\"America/Cuiaba\"); time.FixedZone(\"AMT\", -4*3600) }", 2},
		{"br.Local", "func f(d time.Time) time.Time { return d.In(br.Local()) }", 0},
		{"time.UTC", "func f(d time.Time) time.Time { return d.In(time.UTC) }", 0},
		{"outro método LoadLocation", "func f(c Cache) { c.LoadLocation(\"x\") }", 0},
		{"texto em comentário", "// time.LoadLocation(\"America/Sao_Paulo\") e time.FixedZone(\"BRT\", 0)\nfunc f() {}", 0},
	})
}
