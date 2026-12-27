package texto

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNomeArquivo(t *testing.T) {
	longo := strings.Repeat("ç", 300)
	casos := []struct{ nome, quer string }{
		{"a.pdf", "a.pdf"},
		{`C:\x\a.pdf`, "a.pdf"},
		{"../../a.pdf", "a.pdf"},
		{"a/b/c.pdf", "c.pdf"},
		{"  a b.pdf  ", "a b.pdf"},
		{"pasta/a.pdf/", "a.pdf"},
		{" / ", "pad"},
		{"", "pad"},
		{"   ", "pad"},
		{".", "pad"},
		{"..", "pad"},
		{"a\x00b.pdf", "ab.pdf"},
		{"a\r\nb.pdf", "ab.pdf"},
		{"nota\u202efdp.exe", "notafdp.exe"}, // inversão de direção: o nome não pode parecer outro
		{"a\u2066b\u200f.pdf", "ab.pdf"},
		{"x/a\x00.pdf", "a.pdf"},
		{"nota fiscal ção.xml", "nota fiscal ção.xml"},
		{longo, strings.Repeat("ç", 120)},
	}
	for _, c := range casos {
		if got := NomeArquivo(c.nome, "pad", 120); got != c.quer {
			t.Errorf("NomeArquivo(%q) = %q, queria %q", c.nome, got, c.quer)
		}
	}
	if got := NomeArquivo(longo, "pad", 120); !utf8.ValidString(got) || utf8.RuneCountInString(got) != 120 {
		t.Errorf("corte por runas: %d runas, válido=%v", utf8.RuneCountInString(got), utf8.ValidString(got))
	}
	if got := NomeArquivo(longo, "pad", 0); got != longo {
		t.Error("maxRunas 0 não deve limitar")
	}
}

// Cópias das implementações antigas (antes do DUP-128): a regra 11 pede que o nome que era aceito continue igual.
func antigoBase(nome string) string { return filepath.Base(nome) }

func antigoConciliacao(nome string) string {
	nome = filepath.Base(strings.ReplaceAll(strings.TrimSpace(nome), "\\", "/"))
	if nome == "." || nome == "/" || nome == "" {
		return "extrato.ofx"
	}
	if r := []rune(nome); len(r) > 120 {
		nome = string(r[:120])
	}
	return nome
}

func antigoCartao(nome string) string {
	nome = strings.TrimSpace(nome)
	if i := strings.LastIndexAny(nome, `/\`); i >= 0 {
		nome = nome[i+1:]
	}
	if r := []rune(nome); len(r) > 120 {
		nome = string(r[:120])
	}
	return nome
}

// TestNomeArquivoIgualAoAntigo: para os nomes comuns (sem controle, sem espaço nas pontas, sem barra no fim, sem «.»/«..»)
// o resultado é idêntico ao de cada implementação antiga; as diferenças conhecidas estão em TestNomeArquivoDiferencas.
func TestNomeArquivoIgualAoAntigo(t *testing.T) {
	nomes := []string{
		"a.pdf", "extrato.ofx", "Relatório São João.xlsx", "a b c.csv", "a/b/c.pdf", `a\b\c.pdf`, `C:\Users\x\a.pdf`, "../../etc/passwd",
		"/abs/a.pdf", "a.tar.gz", ".gitignore", "a..b", "x/.hidden", strings.Repeat("ç", 300), strings.Repeat("a", 120), strings.Repeat("a", 121),
		"dir/" + strings.Repeat("é", 150) + ".pdf", "日本語/ファイル.csv",
	}
	for _, n := range nomes {
		got := NomeArquivo(n, "pad", 120)
		if strings.ContainsRune(n, '\\') {
			// filepath.Base (anexos, logo, fotos) não separa «\» no Linux: é a correção do DUP-128; só conciliação e cartão separavam.
			if w := antigoConciliacao(n); got != w {
				t.Errorf("conciliação %q: %q != %q", n, got, w)
			}
			if w := antigoCartao(n); got != w {
				t.Errorf("cartão %q: %q != %q", n, got, w)
			}
			continue
		}
		for nome, w := range map[string]string{"base": antigoBase(n), "conciliação": antigoConciliacao(n), "cartão": antigoCartao(n)} {
			if nome == "base" && utf8.RuneCountInString(w) > 120 {
				continue // a Base antiga não limitava o tamanho (fica limitado, como o spec manda)
			}
			if got != w {
				t.Errorf("%s %q: %q != %q", nome, n, got, w)
			}
		}
	}
}

// TestNomeArquivoDiferencas documenta, com a implementação antiga ao lado, cada entrada cujo resultado muda (e por quê).
func TestNomeArquivoDiferencas(t *testing.T) {
	casos := []struct {
		nome, novo, base, conc, cartao string
		porque                         string
	}{
		{"", "pad", ".", "extrato.ofx", "", "vazio vira o padrão (Base dava «.», cartão gravava vazio)"},
		{"..", "pad", "..", "..", "..", "«..» vira o padrão"},
		{`C:\x\a.pdf`, "a.pdf", `C:\x\a.pdf`, "a.pdf", "a.pdf", "Base não separa «barra invertida» no Linux (perigoso); conciliação e cartão já separavam"},
		{"a\x00b.pdf", "ab.pdf", "a\x00b.pdf", "a\x00b.pdf", "a\x00b.pdf", "controle e \\x00 saem (o Postgres recusa \\x00)"},
		{" a.pdf ", "a.pdf", " a.pdf ", "a.pdf", "a.pdf", "espaços das pontas saem (anexo/logo/foto não aparavam)"},
		{"x/ a.pdf", "a.pdf", " a.pdf", " a.pdf", " a.pdf", "espaço no começo do último trecho sai"},
		{"pasta/", "pasta", "pasta", "pasta", "", "barra no fim é ignorada como na Base e na conciliação; o cartão gravava vazio"},
	}
	for _, c := range casos {
		if got := NomeArquivo(c.nome, "pad", 120); got != c.novo {
			t.Errorf("novo %q = %q, queria %q (%s)", c.nome, got, c.novo, c.porque)
		}
		if c.base != "." || c.nome != "" {
			if got := antigoBase(c.nome); got != c.base {
				t.Errorf("Base antiga %q = %q, documentado %q", c.nome, got, c.base)
			}
		}
		if got := antigoConciliacao(c.nome); got != c.conc {
			t.Errorf("conciliação antiga %q = %q, documentado %q", c.nome, got, c.conc)
		}
		if got := antigoCartao(c.nome); got != c.cartao {
			t.Errorf("cartão antigo %q = %q, documentado %q", c.nome, got, c.cartao)
		}
	}
}
