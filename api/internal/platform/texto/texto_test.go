package texto

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLimitar(t *testing.T) {
	casos := []struct {
		s    string
		n    int
		want string
	}{
		{"", 5, ""}, {"abc", 3, "abc"}, {"abcd", 3, "abc"}, {"ação", 3, "açã"}, {"ação", 4, "ação"},
		{"a😀b😀c", 3, "a😀b"}, {"😀😀", 1, "😀"}, {"  ab ", 3, "  a"}, {"abc", 0, ""}, {"abc", -1, ""}, {"", 0, ""},
	}
	for _, c := range casos {
		if got := Limitar(c.s, c.n); got != c.want {
			t.Errorf("Limitar(%q,%d)=%q, esperava %q", c.s, c.n, got, c.want)
		}
	}
}

// limitarAntigo é o Limitar de antes do ROB-38, guardado só para provar que texto válido sem NUL sai igual.
func limitarAntigo(s string, n int) string {
	if r := []rune(s); len(r) > n {
		if n < 0 {
			n = 0
		}
		return string(r[:n])
	}
	return s
}

// Texto UTF-8 válido sem NUL, com letras de 1 a 4 bytes caindo em todo ponto de corte: a saída é a mesma de antes (ROB-38).
func TestLimitarValidoIgualAoAntigo(t *testing.T) {
	s := strings.Repeat("Operação não autorizada: €uro, 😀 e ç. ", 12)
	if utf8.RuneCountInString(s) <= 400 {
		t.Fatalf("texto curto demais para o laço: %d runas", utf8.RuneCountInString(s))
	}
	for _, txt := range []string{s, s[:1], s[:7], ""} {
		for n := -2; n <= 400; n++ {
			if got, want := Limitar(txt, n), limitarAntigo(txt, n); got != want {
				t.Fatalf("n=%d: Limitar=%q, antigo=%q", n, got, want)
			}
		}
	}
}

// Bytes inválidos e NUL viram «�» (uma runa cada trecho inválido, uma por NUL), cabendo ou não; o corte continua em n runas
// (ROB-38).
func TestLimitarLimpa(t *testing.T) {
	casos := []struct {
		nome string
		s    string
		n    int
		want string
	}{
		{"NUL curto cabe", "a\x00b", 10, "a\uFFFDb"},
		{"só NUL", "\x00", 1, "\uFFFD"},
		{"NUL cortado fora", "ab\x00c", 2, "ab"},
		{"NUL no limite", "ab\x00c", 3, "ab\uFFFD"},
		{"Latin-1 curto", "Opera\xe7\xe3o", 50, "Opera\uFFFDo"},
		{"Latin-1 cortado no «�»", "Opera\xe7\xe3o", 6, "Opera\uFFFD"},
		{"trecho inválido conta uma runa", "\xff\xfe\xfdabc", 2, "\uFFFDa"},
		{"NUL e inválido juntos", "a\x00\xff\x00b", 20, "a\uFFFD\uFFFD\uFFFDb"},
		{"runa cortada no fim", "ab\xf0\x9f", 5, "ab\uFFFD"},
		{"NUL no começo de texto longo", "\x00" + strings.Repeat("a", 500), 3, "\uFFFDaa"},
		{"inválido longo no começo", strings.Repeat("\xff", 300) + "abc", 3, "\uFFFDab"},
		{"NUL longe do corte some", strings.Repeat("a", 10) + "\x00", 5, "aaaaa"},
	}
	for _, c := range casos {
		got := Limitar(c.s, c.n)
		if got != c.want {
			t.Errorf("%s: Limitar(%q,%d)=%q, esperava %q", c.nome, c.s, c.n, got, c.want)
		}
		if !utf8.ValidString(got) || strings.ContainsRune(got, 0) {
			t.Errorf("%s: saída inválida ou com NUL: %q", c.nome, got)
		}
	}
}

// Bytes aleatórios (com NUL): a saída é sempre as n primeiras runas do texto todo limpo, mesmo quando só o começo é limpo.
func TestLimitarAleatorio(t *testing.T) {
	r := rand.New(rand.NewSource(38))
	b := make([]byte, 200)
	for range 20000 {
		b = b[:r.Intn(len(b)+1)]
		for i := range b {
			if r.Intn(8) == 0 {
				b[i] = 0
			} else {
				b[i] = byte(r.Intn(256))
			}
		}
		s, n := string(b), r.Intn(80)-5
		got, want := Limitar(s, n), limitarAntigo(limpar(s), n)
		if n <= 0 {
			want = ""
		}
		if got != want || !utf8.ValidString(got) || strings.ContainsRune(got, 0) {
			t.Fatalf("Limitar(%q,%d)=%q, esperava %q", s, n, got, want)
		}
	}
}

func BenchmarkLimitar(b *testing.B) {
	for range b.N {
		_ = Limitar(corpoBench, 300)
	}
}

func BenchmarkLimitarAntigo(b *testing.B) {
	for range b.N {
		_ = limitarAntigo(corpoBench, 300)
	}
}

func TestLimitarBytes(t *testing.T) {
	casos := []struct {
		s    string
		n    int
		want string
	}{
		{"", 5, ""}, {"abc", 3, "abc"}, {"abcd", 3, "abc"},
		{"ação", 3, "aç"},  // a(1)+ç(2) cabem em 3
		{"ação", 4, "aç"},  // o 4º byte é metade de 'ã': recua
		{"ação", 5, "açã"}, // exato
		{"😀", 3, ""},       // runa de 4 bytes não cabe
		{"😀a", 4, "😀"},     // no limite
		{"abc", 0, ""}, {"abc", -2, ""},
	}
	for _, c := range casos {
		if got := LimitarBytes(c.s, c.n); got != c.want {
			t.Errorf("LimitarBytes(%q,%d)=%q, esperava %q", c.s, c.n, got, c.want)
		}
	}
}

// limitarBytesAntigo é o LimitarBytes de antes do ROB-36, guardado só para provar que texto válido sai igual.
func limitarBytesAntigo(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n < 0 {
		n = 0
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// Texto UTF-8 válido, com letras de 1 a 4 bytes caindo em todo ponto de corte: a saída é a mesma de antes (ROB-36).
func TestLimitarBytesValidoIgualAoAntigo(t *testing.T) {
	s := strings.Repeat("Operação não autorizada: €uro, 😀 e ç. ", 12) // > 400 bytes
	if len(s) <= 400 {
		t.Fatalf("texto curto demais para o laço: %d bytes", len(s))
	}
	for n := -2; n <= 400; n++ {
		got, want := LimitarBytes(s, n), limitarBytesAntigo(s, n)
		if got != want {
			t.Fatalf("n=%d: LimitarBytes=%q, antigo=%q", n, got, want)
		}
		if !utf8.ValidString(got) || len(got) > max(n, 0) {
			t.Fatalf("n=%d: saída inválida ou longa demais (%d bytes)", n, len(got))
		}
	}
}

// Byte inválido vira «�» antes de medir, cabendo ou não; o corte continua com até n bytes mesmo quando o «�» (3 bytes)
// deixa o texto maior que o original (ROB-36).
func TestLimitarBytesInvalido(t *testing.T) {
	latin1 := "Opera\xe7\xe3o n\xe3o autorizada" // resposta curta em Latin-1: antes ia crua para o Postgres
	casos := []struct {
		nome string
		s    string
		n    int
		want string
	}{
		{"Latin-1 curto cabe e fica válido", latin1, 300, "Opera\uFFFDo n\uFFFDo autorizada"},
		{"Latin-1 cortado", latin1, 9, "Opera\uFFFDo"}, // «Opera» 5 + «�» 3 + «o» 1 = 9 bytes exatos
		{"Latin-1 cortado no «�»", latin1, 7, "Opera"}, // o «�» não cabe inteiro: sai todo
		{"inválido sozinho cabe", "\xff", 3, "\uFFFD"},
		{"«�» não cabe em 2 bytes", "\xff", 2, ""},
		{"«�» cresce o texto e é cortado inteiro", "ab\xe9", 3, "ab"},
		{"inválido no limite exato", "ab\xe9", 5, "ab\uFFFD"},
		{"runa cortada ao meio na entrada", "a\xc3", 10, "a\uFFFD"},
		{"trecho inválido longo vira um «�» só (janela dobra)", strings.Repeat("\xff", 1000) + "abcdefghij", 10, "\uFFFDabcdefg"},
		{"runa válida na borda da janela", "abcdefgh😀z", 12, "abcdefgh😀"},
		{"n enorme", "a\xff", int(^uint(0) >> 1), "a\uFFFD"},
		{"n zero", "\xff", 0, ""},
		{"n zero válido", "abc", 0, ""},
		{"n negativo", "abc", -1, ""},
		{"n negativo inválido", "\xffabc", -5, ""},
		{"vazio com n negativo", "", -1, ""},
		{"vazio com n zero", "", 0, ""},
	}
	for _, c := range casos {
		got := LimitarBytes(c.s, c.n)
		if got != c.want {
			t.Errorf("%s: LimitarBytes(%q,%d)=%q, esperava %q", c.nome, c.s, c.n, got, c.want)
		}
		if !utf8.ValidString(got) || len(got) > max(c.n, 0) {
			t.Errorf("%s: saída inválida ou longa demais: %q", c.nome, got)
		}
	}
}

// NUL (\x00) é UTF-8 válido, mas o Postgres recusa em text: vira «�» como byte inválido, em texto curto e longo, no limite
// do corte e misturado com bytes inválidos (ROB-37). Sem NUL, nada muda (os testes de ROB-36 acima seguem valendo).
func TestLimitarBytesNUL(t *testing.T) {
	longo := strings.Repeat("x", 100) + "\x00" + strings.Repeat("y", 400)
	casos := []struct {
		nome string
		s    string
		n    int
		want string
	}{
		{"NUL curto cabe", "a\x00b", 10, "a\uFFFDb"},
		{"só NUL cabe", "\x00", 3, "\uFFFD"},
		{"só NUL não cabe em 2", "\x00", 2, ""},
		{"NUL no limite exato", "ab\x00", 5, "ab\uFFFD"},
		{"NUL cortado: não cabe, sai todo", "ab\x00c", 4, "ab"},
		{"NUL na fronteira, n=5 não cabe", "abc\x00def", 5, "abc"},
		{"NUL na fronteira, n=6 cabe", "abc\x00def", 6, "abc\uFFFD"},
		{"NUL longo cortado depois dele", longo, 300, strings.Repeat("x", 100) + "\uFFFD" + strings.Repeat("y", 197)},
		{"NUL longo cortado antes dele", longo, 50, strings.Repeat("x", 50)},
		{"só NULs: cada um vira 3 bytes", strings.Repeat("\x00", 400), 300, strings.Repeat("\uFFFD", 100)},
		{"NUL com runa válida na borda", "abcdefgh😀\x00z", 12, "abcdefgh😀"},
		{"NUL e byte inválido juntos", "a\x00\xff\x00b", 20, "a\uFFFD\uFFFD\uFFFDb"},
		{"byte inválido e NUL encostados", "\xff\x00\xff", 20, "\uFFFD\uFFFD\uFFFD"},
		{"NUL em meio a runa cortada", "a\x00\xc3", 10, "a\uFFFD\uFFFD"},
		{"NUL no começo de texto longo", "\x00" + strings.Repeat("a", 500), 5, "\uFFFDaa"},
	}
	for _, c := range casos {
		got := LimitarBytes(c.s, c.n)
		if got != c.want {
			t.Errorf("%s: LimitarBytes(%q,%d)=%q, esperava %q", c.nome, c.s, c.n, got, c.want)
		}
		if !utf8.ValidString(got) || len(got) > max(c.n, 0) || strings.ContainsRune(got, 0) {
			t.Errorf("%s: saída inválida, longa demais ou com NUL: %q", c.nome, got)
		}
	}
}

// Um byte inválido no começo (ou na posição 5) de um corpo de 300 bytes não apaga o resto: antes o corte tirava bytes do
// fim até o texto todo valer e sobravam 0 ou 5 bytes; agora o resultado fica a até 3 bytes de n (ROB-36).
func TestLimitarBytesInvalidoNoComecoMantemTamanho(t *testing.T) {
	for _, pos := range []int{0, 5} {
		s := strings.Repeat("a", pos) + "\xff" + strings.Repeat("ação ", 60)
		s = s[:300]
		for _, n := range []int{10, 100, 200, 299} {
			got := LimitarBytes(s, n)
			if !utf8.ValidString(got) || len(got) > n || len(got) < n-3 {
				t.Errorf("pos=%d n=%d: %d bytes (válido=%v), esperava entre %d e %d", pos, n, len(got), utf8.ValidString(got), n-3, n)
			}
			if antigo := limitarBytesAntigo(s, n); len(antigo) > pos {
				t.Errorf("pos=%d n=%d: a função antiga devia encolher até o byte inválido, deu %d bytes", pos, n, len(antigo))
			}
		}
	}
}

// Bytes aleatórios: a saída é sempre UTF-8 válido, com até n bytes, e é prefixo do texto já limpo.
func TestLimitarBytesAleatorio(t *testing.T) {
	r := rand.New(rand.NewSource(36))
	b := make([]byte, 200)
	for range 20000 {
		b = b[:r.Intn(len(b)+1)]
		for i := range b {
			b[i] = byte(r.Intn(256))
		}
		s, n := string(b), r.Intn(120)-5
		got := LimitarBytes(s, n)
		if !utf8.ValidString(got) || len(got) > max(n, 0) || !strings.HasPrefix(limpar(s), got) || strings.ContainsRune(got, 0) {
			t.Fatalf("LimitarBytes(%q,%d)=%q", s, n, got)
		}
		if limpo := limpar(s); n > 0 && len(got) < min(n, len(limpo))-3 {
			t.Fatalf("LimitarBytes(%q,%d)=%q apagou demais", s, n, got)
		}
	}
}

// corpo de 10 KB com byte inválido no início, cortado em 300 (o caso das mensagens de parceiro).
var corpoBench = "\xff" + LimitarBytes(strings.Repeat("Operação não autorizada. ", 420), 10*1024-1)

func BenchmarkLimitarBytes(b *testing.B) {
	for range b.N {
		_ = LimitarBytes(corpoBench, 300)
	}
}

func BenchmarkLimitarBytesAntigo(b *testing.B) {
	for range b.N {
		_ = limitarBytesAntigo(corpoBench, 300)
	}
}

func TestMascararEmail(t *testing.T) {
	casos := []struct{ in, tela, aud string }{
		{"admin@loja.com.br", "a•••@loja.com.br", "a***@loja.com.br"},
		{"r@x.com", "r•••@x.com", "r***@x.com"},
		{"a@b@c.com", "a•••@c.com", "a***@c.com"},
		{"semarroba", "••••", "***"},
		{"@x.com", "••••", "***"},
		{"", "••••", "***"},
		// primeira letra com acento ou emoji: a máscara corta na runa inteira (ROB-31), nunca no meio dela
		{"élida@nitrous.test", "é•••@nitrous.test", "é***@nitrous.test"},
		{"ção@nitrous.test", "ç•••@nitrous.test", "ç***@nitrous.test"},
		{"😀@nitrous.test", "😀•••@nitrous.test", "😀***@nitrous.test"},
		// parte local entre aspas com «@» dentro (aceita pelo mail.ParseAddress): mascara a última «@», como o resto
		{`"a@b"@x.com`, `"•••@x.com`, `"***@x.com`},
	}
	for _, c := range casos {
		if got := MascararEmail(c.in); got != c.tela {
			t.Errorf("MascararEmail(%q)=%q, esperava %q", c.in, got, c.tela)
		} else if !utf8.ValidString(got) {
			t.Errorf("MascararEmail(%q)=%q não é UTF-8 válido", c.in, got)
		}
		if got := MascararEmailASCII(c.in); got != c.aud {
			t.Errorf("MascararEmailASCII(%q)=%q, esperava %q", c.in, got, c.aud)
		} else if !utf8.ValidString(got) {
			t.Errorf("MascararEmailASCII(%q)=%q não é UTF-8 válido", c.in, got)
		}
	}
}

func TestPrimeiro(t *testing.T) {
	casos := []struct {
		in   []string
		want string
	}{
		{nil, ""}, {[]string{"", "  ", "\t"}, ""}, {[]string{"", "a", "b"}, "a"}, {[]string{"  ", " b "}, "b"}, {[]string{" a ", "b"}, "a"},
	}
	for _, c := range casos {
		if got := Primeiro(c.in...); got != c.want {
			t.Errorf("Primeiro(%q)=%q, esperava %q", c.in, got, c.want)
		}
	}
}

func TestPrimeiroSemAparar(t *testing.T) {
	casos := []struct {
		in   []string
		want string
	}{
		{nil, ""}, {[]string{"", ""}, ""}, {[]string{"", " a ", "b"}, " a "}, {[]string{"  ", "b"}, "  "},
	}
	for _, c := range casos {
		if got := PrimeiroSemAparar(c.in...); got != c.want {
			t.Errorf("PrimeiroSemAparar(%q)=%q, esperava %q", c.in, got, c.want)
		}
	}
}

// Cópias antigas de corta (DUP-25) para provar a mesma saída nas bordas.
func cortaReticenciasAntigo(s string, n int) string { // notificacoes, seguranca
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func cortaSeparacaoAntigo(s string, n int) string { // canais/separacao
	r := []rune(s)
	if len(r) <= n || n < 4 {
		return s
	}
	return string(r[:n-1]) + "…"
}

func TestReticencias(t *testing.T) {
	for _, s := range []string{"", "abc", "abcd", "abcde", "ação…ção", "日本語のテキスト", "…"} {
		for n := 1; n <= 9; n++ {
			got := Reticencias(s, n)
			if want := cortaSeparacaoAntigo(s, n); got != want {
				t.Errorf("Reticencias(%q,%d)=%q, canais antigo=%q", s, n, got, want)
			}
			if n >= 4 {
				if want := cortaReticenciasAntigo(s, n); got != want {
					t.Errorf("Reticencias(%q,%d)=%q, antigo=%q", s, n, got, want)
				}
				if len([]rune(got)) > n {
					t.Errorf("Reticencias(%q,%d) passou do limite: %q", s, n, got)
				}
			}
		}
	}
}

// As cópias de corte seco (aprovacaomcp, migracao, estoque; c6 apara antes) viraram Limitar.
func TestLimitar_IgualAoCorteSecoAntigo(t *testing.T) {
	antigo := func(s string, n int) string {
		if r := []rune(s); len(r) > n {
			return string(r[:n])
		}
		return s
	}
	for _, s := range []string{"", "abc", "ação", " espaço ", "日本語"} {
		for n := 0; n <= 5; n++ {
			if got, want := Limitar(s, n), antigo(s, n); got != want {
				t.Errorf("Limitar(%q,%d)=%q, antigo=%q", s, n, got, want)
			}
		}
	}
}

func TestLimitarAparando(t *testing.T) {
	casos := []struct {
		in   string
		n    int
		want string
	}{{"  abc  ", 5, "abc"}, {"  abcdef ", 3, "abc"}, {"", 3, ""}, {"   ", 3, ""}, {"ação", 3, "açã"}}
	for _, c := range casos {
		if got := LimitarAparando(c.in, c.n); got != c.want {
			t.Errorf("LimitarAparando(%q,%d)=%q, esperava %q", c.in, c.n, got, c.want)
		}
	}
}

func TestPreencherTags(t *testing.T) {
	vars := map[string]string{"nome_cliente": "[entregador]", "entregador": "Rui", "situacao": "Aprovada", "Situação": "Aprovada"}
	for i := 0; i < 100; i++ {
		if got := PreencherTags("Oi [nome_cliente], é o [entregador]", vars); got != "Oi [entregador], é o Rui" {
			t.Fatalf("valor expandido: %q", got)
		}
	}
	casos := map[string]string{
		"[Entregador] e [entregador]": "Rui e Rui",
		"[Situação] [Situacao]":       "Aprovada Aprovada",
		"[desconhecida] fica":         "[desconhecida] fica",
		"sem tags":                    "sem tags",
		"[] [a":                       "[] [a",
	}
	for in, want := range casos {
		if got := PreencherTags(in, vars); got != want {
			t.Errorf("%q: %q, quero %q", in, got, want)
		}
	}
}

func TestSemBOM(t *testing.T) {
	casos := []struct{ nome, in, quer string }{
		{"com BOM", BOM + "a;b", "a;b"},
		{"sem BOM", "a;b", "a;b"},
		{"só o BOM", BOM, ""},
		{"vazio", "", ""},
		{"BOM no meio fica", "a" + BOM, "a" + BOM},
		{"só um BOM sai", BOM + BOM + "x", BOM + "x"},
	}
	for _, c := range casos {
		if got := SemBOM(c.in); got != c.quer {
			t.Errorf("SemBOM %s: %q, quer %q", c.nome, got, c.quer)
		}
		if got := string(SemBOMBytes([]byte(c.in))); got != c.quer {
			t.Errorf("SemBOMBytes %s: %q, quer %q", c.nome, got, c.quer)
		}
	}
	if SemBOMBytes(nil) != nil {
		t.Error("SemBOMBytes(nil) deveria devolver nil")
	}
}

func TestFinal(t *testing.T) {
	for s, want := range map[string]string{"9912345678": "…5678", " 11222333000181 ": "…0181", "1234": "1234", "": "", "ação12": "…ão12"} {
		if got := Final(s, 4); got != want {
			t.Errorf("Final(%q,4)=%q, queria %q", s, got, want)
		}
	}
}

func TestPlural(t *testing.T) {
	casos := []struct {
		n    int
		want string
	}{
		{0, "0 notas"}, {1, "1 nota"}, {2, "2 notas"}, {1000, "1000 notas"}, {-1, "-1 notas"},
	}
	for _, c := range casos {
		if got := Plural(c.n, "nota", "notas"); got != c.want {
			t.Errorf("Plural(%d) = %q; quer %q", c.n, got, c.want)
		}
	}
}

func TestForma(t *testing.T) {
	for n, quer := range map[int]string{0: "precisam", 1: "precisa", 2: "precisam", -1: "precisam"} {
		if got := Forma(n, "precisa", "precisam"); got != quer {
			t.Errorf("Forma(%d) = %q; quer %q", n, got, quer)
		}
	}
}

func TestUmaLinha(t *testing.T) {
	casos := map[string]string{
		"Olá\r\nBcc: x@y.z\n  fim":  "Olá Bcc: x@y.z fim",
		"a\x00b\x7fc\u2028d\u2029e": "a b c d e",
		"  já  limpo ":              "já limpo",
		"a\u0085b\u200bc\u202ed":    "a b c d",
		"família 👨\u200d👩\u200d👧":   "família 👨\u200d👩\u200d👧",
	}
	for in, want := range casos {
		if got := UmaLinha(in); got != want {
			t.Errorf("UmaLinha(%q)=%q, esperava %q", in, got, want)
		}
	}
}

// DUP-71: Capitalizar substitui as cópias do emailconfig, do financeiro e dos webhooks (as outras saem no DUP-73). A primeira letra vai para maiúscula por
// runa; o resto fica como está, e o que não tem maiúscula (número, emoji, vazio) não muda.
func TestCapitalizar(t *testing.T) {
	casos := map[string]string{
		"":                "",
		"a":               "A",
		"abc def":         "Abc def",
		"Abc":             "Abc",
		"1 erro":          "1 erro",
		"érro ao salvar":  "Érro ao salvar",
		"ação":            "Ação",
		"Ótimo":           "Ótimo",
		"éé":              "Éé",
		"😀 ok":            "😀 ok",
		"x.":              "X.",
		"dns não resolve": "Dns não resolve",
		"a b":             "A b",
	}
	for in, want := range casos {
		if got := Capitalizar(in); got != want {
			t.Errorf("Capitalizar(%q)=%q, esperava %q", in, got, want)
		}
	}
}

// DUP-73: InicialMinuscula é o contrário de Capitalizar, por runa; ASCII sai igual ao corte por byte que o «Quem agendou» usava.
func TestInicialMinuscula(t *testing.T) {
	casos := map[string]string{
		"":               "",
		"A":              "a",
		"Abc Def":        "abc Def",
		"abc":            "abc",
		"1 erro":         "1 erro",
		"Érro ao salvar": "érro ao salvar",
		"ÁGUA":           "áGUA",
		"😀 Ok":           "😀 Ok",
	}
	for in, want := range casos {
		if got := InicialMinuscula(in); got != want {
			t.Errorf("InicialMinuscula(%q)=%q, esperava %q", in, got, want)
		}
	}
}
