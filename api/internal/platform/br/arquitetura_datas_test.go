package br

import (
	"go/ast"
	"go/types"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/arqtest"
)

type excecao = struct {
	n      int
	motivo string
}

// contaRegex conta quantas vezes re casa no código da fonte (os comentários não contam: o mesmo texto numa explicação não é uso).
func contaRegex(re *regexp.Regexp) func(arqtest.Fonte) int {
	return func(f arqtest.Fonte) int { return len(re.FindAll(arqtest.SemComentarios(f.Texto), -1)) }
}

// achadosPor conta, por arquivo, os achados de conta e confere com as exceções permitidas (contagem exata, motivo escrito).
// Devolve, em ordem, os arquivos com achado que nenhuma exceção cobre, e as contagens. É a regra de todas as guardas de
// platform/br (QUAL-25: testável sobre fontes plantadas, sem andar pelo código real).
func achadosPor(t testing.TB, fontes []arqtest.Fonte, conta func(arqtest.Fonte) int, permitidas map[string]excecao) (fora []string, achou map[string]int) {
	t.Helper()
	achou = map[string]int{}
	for _, src := range fontes {
		if n := conta(src); n > 0 {
			achou[src.Rel] = n
		}
	}
	ex := make(map[string]arqtest.Excecao, len(permitidas))
	for rel, e := range permitidas {
		ex[rel] = arqtest.Excecao{N: e.n, Motivo: e.motivo}
	}
	return arqtest.ConfereExcecoes(t, achou, ex), achou
}

// achadosEm é achadosPor para as guardas de regex.
func achadosEm(t testing.TB, fontes []arqtest.Fonte, re *regexp.Regexp, permitidas map[string]excecao) (fora []string, achou map[string]int) {
	t.Helper()
	return achadosPor(t, fontes, contaRegex(re), permitidas)
}

// guardaDeFontes percorre api/internal (fora de platform/br e dos testes) e reprova os arquivos em que re casa um número de
// vezes diferente do que permitidas aceita; também reprova exceção que deixou de ser usada. Compartilhado pelas guardas de data.
func guardaDeFontes(t *testing.T, re *regexp.Regexp, permitidas map[string]excecao, orientacao string) {
	t.Helper()
	guardaDeFontesCom(t, true, contaRegex(re), permitidas, orientacao)
}

// guardaDeFontesCom é o corpo comum de guardaDeFontes: conta conta os achados de cada arquivo; semParse falso entrega a Fonte
// com a árvore (guardas de AST, DUP-96).
func guardaDeFontesCom(t *testing.T, semParse bool, conta func(arqtest.Fonte) int, permitidas map[string]excecao, orientacao string) {
	t.Helper()
	raiz := filepath.Join("..", "..") // api/internal
	fontes := arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/br/"}, SemParse: semParse})
	fora, achou := achadosPor(t, fontes, conta, permitidas)
	for _, rel := range fora {
		t.Errorf("%s: %d uso(s) na mão: %s (ou justifique na lista de exceções)", rel, achou[rel], orientacao)
	}
}

// Exceções justificadas: leem os 10 primeiros caracteres do dhEmi (data com fuso) do XML da nota e não mudam de caminho.
// A contagem é exata: um segundo uso no mesmo arquivo reprova.
var datasISOPermitidas = map[string]excecao{
	"estoque/xml.go":               {1, "dataXML: recorte de AAAA-MM-DD do dhEmi do XML da NF-e"},
	"fiscal/notas/manifestacao.go": {1, "recorte de AAAA-MM-DD do dhEmi do documento distribuído pela SEFAZ"},
}

var parseDataISO = regexp.MustCompile(`time\.Parse(InLocation)?\(\s*(br\.)?([lL]ayoutData|time\.DateOnly|"2006-01-02")`)

// Guarda de arquitetura (DUP-08b, ampliada no DUP-226): ninguém abre time.Parse("2006-01-02", ...) (nem com LayoutData ou
// time.DateOnly) fora daqui; use DataISO, DataISOOu ou ParseData. Com fuso explícito, o mesmo vale para time.ParseInLocation: use
// DataISOEm ou DataISOEmOu. Quem só precisa de «hoje» não passa por texto: HojeData, DiaEmBrasilia ou HojeEm.
func TestNinguemAbreParseDeDataISO(t *testing.T) {
	guardaDeFontes(t, parseDataISO, datasISOPermitidas, "troque time.Parse de data ISO por br.DataISO, br.DataISOOu ou br.ParseData")
}

func TestDataISOOu(t *testing.T) {
	pad, _ := DataISO("2015-01-01")
	if got := DataISOOu("2026-03-04", pad); got.Format(LayoutData) != "2026-03-04" || got.Location().String() != "UTC" {
		t.Fatal(got)
	}
	for _, s := range []string{"", "x", "2026-02-30"} {
		if got := DataISOOu(s, pad); !got.Equal(pad) {
			t.Fatalf("%q: %v", s, got)
		}
	}
}

// Guarda de arquitetura (DUP-08c/d): ninguém formata dd/mm/aaaa (nem dd/mm/aaaa hh:mm) na mão fora daqui; use DataBR (texto
// AAAA-MM-DD), DataBRDe/DataBREm (time.Time) ou DataHoraBRDe/DataHoraBREm (com hora). Vale para qualquer literal que comece
// com "02/01/2006" ou "02/01 às" e para as constantes LayoutDataBR e LayoutDataHoraBR usadas fora do pacote. Exceções: só quem
// LÊ datas de formato externo ou um formato curto sem ano (com o motivo e a contagem exata).
var formatoBRPermitido = map[string]excecao{
	"cadastros/planilhas_xlsx.go":          {1, "lê datas de planilha em vários formatos (parser, não formata)"},
	"integracoes/mercadopago/relatorio.go": {1, "lê datas do relatório do Mercado Pago em vários formatos (parser, não formata)"},
	"agenda/lembretes.go":                  {1, "aviso curto sem ano («02/01 às 15:04»), formato próprio do lembrete"},
}

var formatDataBR = regexp.MustCompile(`"02/01/2006[^"]*"|"02/01 às[^"]*"|br\.LayoutData(Hora)?BR\b`)

func TestNinguemFormataDataBRNaMao(t *testing.T) {
	guardaDeFontes(t, formatDataBR, formatoBRPermitido, "troque por br.DataBR, DataBRDe/DataBREm ou DataHoraBRDe/DataHoraBREm")
}

// Guarda de arquitetura (DUP-08d): ninguém guarda o layout ISO numa constante ou variável própria (const layout = "2006-01-02"
// e variantes com hora) para usar em Format/Parse: use br.LayoutData e os helpers (DataISO, DataEm...). O Parse por constante
// escapava da guarda do DUP-08b, que só vê o literal na chamada. DUP-08e: também pega «layout := "2006-01-02"», «layout = ...» e
// as linhas de um bloco const ( ... ) / var ( ... ).
var layoutISONomeado = regexp.MustCompile(`(?m)^\s*(?:(?:const|var)\s+)?\w+\s*(?::=|=)\s*"2006-01-02[^"]*"`)

var layoutISONomeadoPermitido = map[string]excecao{
	"fiscal/nfse/dps.go":                              {1, "formato de dhEmi/dhEvento do XML da DPS (padrão nacional): data e hora com fuso, formato externo"},
	"canais/nuvemshop/nuvemshopfake/nuvemshopfake.go": {1, "formato de data e hora com fuso da API da Nuvemshop (externo, imita o servidor)"},
	"itens/promocoes_aparelho.go":                     {1, "instante em UTC com microssegundos e largura fixa: o aparelho compara o texto para desempatar promoções; não é data do dia"},
}

func TestNinguemNomeiaLayoutISO(t *testing.T) {
	guardaDeFontes(t, layoutISONomeado, layoutISONomeadoPermitido, "use br.LayoutData em vez de uma constante própria")
}

// Guarda de arquitetura (DUP-16): ninguém calcula o primeiro/último dia do mês na mão fora daqui. Reprova «x.AddDate(0, 1, -1)» e
// time.Date(x.Year(), x.Month()[+-1], 0|1, 0, ...); use br.InicioMes/FimMes/MesDe (fuso do valor) ou InicioMesEm/FimMesEm (outro fuso,
// mesmo dia civil). Exceções: só calendário próprio que não parte de time.Time (com o motivo e a contagem exata).
var limiteMesNaMao = regexp.MustCompile(`AddDate\(0, 1, -1\)|time\.Date\(\w+\.Year\(\), \w+\.Month\(\)(?:[+-]1)?, [01], 0, 0, 0, 0,`)

var limiteMesPermitido = map[string]excecao{}

func TestNinguemCalculaLimiteDeMesNaMao(t *testing.T) {
	guardaDeFontes(t, limiteMesNaMao, limiteMesPermitido, "troque por br.InicioMes, br.FimMes, br.MesDe (ou InicioMesEm/FimMesEm)")
}

// Guarda de arquitetura (DUP-40, ampliada no DUP-93): ninguém escreve o laço de «manter só os dígitos» (if r >= '0' && r <= '9' { ... })
// fora daqui; use br.Digits (só ASCII 0-9). Pega «if» e «case» com a faixa de dígitos sozinha na condição, por rune (r) ou por byte
// com índice (s[i]); as faixas misturadas com letras (slug, ID seguro) não casam. Exceção: quem aceita outros caracteres além dos
// dígitos (com o motivo e a contagem exata).
var lacoSoDigitos = regexp.MustCompile(`\b\w+(?:\[\w+\])? >= '0' && \w+(?:\[\w+\])? <= '9'\s*[{:]`)

var lacoSoDigitosPermitido = map[string]excecao{
	"platform/whatsapp/whatsapp.go": {1, "Normalizar aceita «+» inicial, espaço e pontuação e recusa o resto: não é só «manter dígitos»"},
}

func TestNinguemEscreveLacoDeSoDigitos(t *testing.T) {
	guardaDeFontes(t, lacoSoDigitos, lacoSoDigitosPermitido, "troque o laço por br.Digits")
}

func TestLacoDeSoDigitosPegaOLaco(t *testing.T) {
	for _, src := range []string{
		"for _, r := range s {\n\t\tif r >= '0' && r <= '9' {\n\t\t\tb.WriteRune(r)\n\t\t}\n\t}",
		"strings.Map(func(c rune) rune {\n\t\tif c >= '0' && c <= '9' {\n\t\t\treturn c\n\t\t}",
		"switch {\n\tcase r >= '0' && r <= '9':",
		"for i := 0; i < len(s); i++ {\n\t\tif s[i] >= '0' && s[i] <= '9' {\n\t\t\tb.WriteByte(s[i])\n\t\t}\n\t}",
	} {
		if !lacoSoDigitos.MatchString(src) {
			t.Errorf("a guarda deixaria passar: %q", src)
		}
	}
	for _, src := range []string{
		"if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {",
		"if !(r >= '0' && r <= '9' || r == '_') {",
		"if r < '0' || r > '9' {",
		"if (s[i] >= 'a' && s[i] <= 'z') || (s[i] >= '0' && s[i] <= '9') {",
	} {
		if lacoSoDigitos.MatchString(src) {
			t.Errorf("a guarda reprovaria sem motivo: %q", src)
		}
	}
}

func TestDigits(t *testing.T) {
	casos := []struct{ in, want string }{
		{"", ""},
		{"123.456.789-09", "12345678909"},
		{"  (11) 98765-4321 ", "11987654321"},
		{"açúcar 42", "42"},
		{"x²y³", ""}, // sobrescrito não é dígito ASCII
		{"٣٤٥", ""},  // dígitos árabe-índicos
		{"１２３", ""},  // dígitos de largura total
		{"a1b٣2²3", "123"},
		{"00123", "00123"},
	}
	for _, c := range casos {
		if got := Digits(c.in); got != c.want {
			t.Errorf("Digits(%q) = %q, queria %q", c.in, got, c.want)
		}
	}
}

// cnabDigitosAntigo é o cnab.Digitos que o DUP-93 apagou, guardado como era para provar a mesma resposta de br.Digits (regra 11):
// o laço por byte e o por rune só deixam passar '0'-'9', porque byte de UTF-8 de vários bytes (e byte inválido, que o range lê
// como U+FFFD de 1 byte) nunca fica entre '0' e '9'.
func cnabDigitosAntigo(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' { // guardado de propósito: é o laço que a guarda pega
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func TestTrocaDoDUP93DaAMesmaResposta(t *testing.T) {
	entradas := []string{"", "123.456.789-09", "  (11) 98765-4321 ", "açúcar 42", "x²y³", "٣٤٥", "１２３", "a1b٣2²3", "00123",
		"\xff1\xfe2", "\xe2\x821", "1\xc3", "\xc3\xa93", "0\x009", "\xef\xbc\x91\xef\xbc\x92", "1\n2\t3"}
	for b := 0; b < 256; b++ { // cada byte solto, válido ou não como UTF-8
		entradas = append(entradas, string([]byte{byte(b)}), "7"+string([]byte{byte(b)})+"8")
	}
	for _, s := range entradas {
		if antes, agora := cnabDigitosAntigo(s), Digits(s); antes != agora {
			t.Errorf("%q: antes %q, agora %q", s, antes, agora)
		}
	}
}

// Exceção justificada: o fuso do emitente vem do nome na nota (UF do emitente: Manaus, Cuiabá, Rio Branco...), não é o de Brasília.
// Contagem exata: LoadLocation e o FixedZone de reserva do mesmo arquivo.
var fusoPermitidos = map[string]excecao{
	"fiscal/notas/emissao_emissor.go": {2, "fuso do emitente por nome (UF da nota), com reserva de deslocamento fixo se o tzdata faltar"},
}

var fusoNaMao = regexp.MustCompile(`time\.(LoadLocation|FixedZone)\(`)

// Guarda de arquitetura (DUP-41): o horário de Brasília só é carregado aqui; os demais pacotes chamam br.Local().
func TestNinguemCarregaFusoNaMao(t *testing.T) {
	guardaDeFontes(t, fusoNaMao, fusoPermitidos, "use br.Local() em vez de time.LoadLocation/time.FixedZone")
}

// Conferência do DUP-41 (regra 11). Os 6 pontos que trocaram FixedZone("BRT", -3h) / America/Bahia por br.Local() (America/Sao_Paulo)
// só processam datas de agora (arquivos de adquirente do dia, pedidos da Tray, rota de entrega, fila de marketing, resumo da
// plataforma, sincronização de cartões). O horário de verão acabou em fev/2019; desde então os dois fusos coincidem, então nenhuma
// data atual muda. E o tzdata nunca falta: a imagem instala tzdata, o binário embute time/tzdata e carregarFuso cai para -03:00.
func TestLocalSemHorarioDeVeraoDesde2019(t *testing.T) {
	if Local() != Fuso || Local().String() == "UTC" {
		t.Fatalf("Local() = %v", Local())
	}
	for _, d := range []time.Time{
		time.Date(2019, 2, 20, 12, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC), // verão de hemisfério sul
		time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC),
	} {
		if _, off := d.In(Local()).Zone(); off != -3*3600 {
			t.Errorf("%s: deslocamento %d, esperava -10800", d.Format(LayoutData), off)
		}
	}
}

// DUP-114: ninguém escreve time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, time.UTC) na mão fora daqui: use br.DiaCivil (o
// dia do valor como ele vem) ou br.DiaEmBrasilia (o dia de Brasília do instante). Pela árvore do Go (não por texto), então
// comentário e string não contam. Em br.Fuso (ou qualquer outro fuso) não reprova: é outro dia, outra representação.
// Sem exceções: a conta é a mesma em qualquer pacote.
func TestNinguemFazDiaCivilNaMao(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	var achou []string
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/br/"}}) {
		achou = append(achou, diaCivilNaMao(src)...)
	}
	for _, a := range achou {
		t.Errorf("%s: dia civil escrito na mão; use br.DiaCivil (ou br.DiaEmBrasilia)", a)
	}
}

// diaCivilNaMao devolve as linhas (caminho:linha) das chamadas time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, time.UTC).
func diaCivilNaMao(src arqtest.Fonte) []string {
	var out []string
	ast.Inspect(src.Arquivo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || !ehSeletor(c.Fun, "time", "Date") || len(c.Args) != 8 {
			return true
		}
		x := ""
		for i, nome := range []string{"Year", "Month", "Day"} {
			sel, ok := c.Args[i].(*ast.CallExpr)
			if !ok || len(sel.Args) != 0 {
				return true
			}
			f, ok := sel.Fun.(*ast.SelectorExpr)
			if !ok || f.Sel.Name != nome {
				return true
			}
			if i == 0 {
				x = types.ExprString(f.X)
			} else if types.ExprString(f.X) != x {
				return true
			}
		}
		for _, a := range c.Args[3:7] {
			if lit, ok := a.(*ast.BasicLit); !ok || lit.Value != "0" {
				return true
			}
		}
		if !ehSeletor(c.Args[7], "time", "UTC") {
			return true
		}
		out = append(out, arqtest.Achado(src, c.Pos(), "time.Date(…) do dia civil de "+x))
		return true
	})
	return out
}

func ehSeletor(e ast.Expr, pacote, nome string) bool {
	s, ok := e.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != nome {
		return false
	}
	id, ok := s.X.(*ast.Ident)
	return ok && id.Name == pacote
}

func TestGuardaDiaCivilPegaOCaso(t *testing.T) {
	ruim := arqtest.Plantada(t, "x.go", `package x
import ("time"; "nitrous/api/internal/platform/br")
func f(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
func g(c C) time.Time { return time.Date(c.RecebidoEm.Year(), c.RecebidoEm.Month(), c.RecebidoEm.Day(), 0, 0, 0, 0, time.UTC) }
`)
	if n := len(diaCivilNaMao(ruim)); n != 2 {
		t.Fatalf("a guarda achou %d no caso plantado, esperava 2", n)
	}
	ok := arqtest.Plantada(t, "y.go", `package y
import ("time"; "nitrous/api/internal/platform/br")
// time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) num comentário não conta
var s = "time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)"
func f(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, br.Fuso) }
func g(t, u time.Time) time.Time { return time.Date(t.Year(), u.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
`)
	if n := len(diaCivilNaMao(ok)); n != 0 {
		t.Fatalf("a guarda reprovou o que não é dia civil: %v", diaCivilNaMao(ok))
	}
}
