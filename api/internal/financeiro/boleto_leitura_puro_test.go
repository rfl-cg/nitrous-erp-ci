package financeiro

import (
	"bytes"
	"testing"

	"nitrous/api/internal/financeiro/cnab"
)

// TEST-124: a leitura do código de barras pronta para o formulário e a limpeza do arquivo de retorno.

func TestParaLido(t *testing.T) {
	venc := diaBR(2026, 3, 5)
	valor, centavo, redondo := dec("1234.56"), dec("0.01"), dec("10")
	for _, c := range []struct {
		nome string
		l    cnab.Leitura
		quer CodigoBarrasLido
	}{
		{"banco com data e valor", cnab.Leitura{Tipo: "banco", CodigoBarras: "c", Linha: "l", Banco: "341", Vencimento: &venc, Valor: &valor},
			CodigoBarrasLido{Tipo: "banco", CodigoBarras: "c", LinhaDigitavel: "l", Banco: "341", BancoNome: "Itaú", Vencimento: "2026-03-05", Valor: "1234.56"}},
		{"sem data nem valor", cnab.Leitura{Tipo: "banco", Banco: "001"},
			CodigoBarrasLido{Tipo: "banco", Banco: "001", BancoNome: "Banco do Brasil"}},
		{"banco desconhecido fica com o código; um centavo", cnab.Leitura{Tipo: "banco", Banco: "999", Valor: &centavo},
			CodigoBarrasLido{Tipo: "banco", Banco: "999", BancoNome: "999", Valor: "0.01"}},
		{"convênio dá o segmento, não o banco", cnab.Leitura{Tipo: "convenio", Segmento: "3", Valor: &redondo},
			CodigoBarrasLido{Tipo: "convenio", BancoNome: "Energia elétrica e gás", Valor: "10.00"}},
		{"segmento desconhecido", cnab.Leitura{Tipo: "convenio", Segmento: "8"}, CodigoBarrasLido{Tipo: "convenio"}},
		{"leitura vazia", cnab.Leitura{}, CodigoBarrasLido{}},
	} {
		if got := paraLido(c.l); got != c.quer {
			t.Errorf("%s:\n got %+v\nquer %+v", c.nome, got, c.quer)
		}
	}
}

func TestAsciiSeguro(t *testing.T) {
	for _, c := range []struct {
		nome       string
		entra, sai []byte
	}{
		{"nil", nil, []byte{}},
		{"vazio", []byte{}, []byte{}},
		{"ASCII e quebras de linha passam", []byte("341 ABC\r\n~\x7f"), []byte("341 ABC\r\n~\x7f")},
		{"NUL vira branco", []byte{'a', 0, 'b'}, []byte("a b")},
		{"Latin-1: um byte, uma posição", []byte{'J', 'O', 'S', 0xC9}, []byte("JOS?")},
		{"UTF-8: um «?» por byte", []byte("é"), []byte("??")},
		{"limites do ASCII", []byte{0x7f, 0x80, 0xff}, []byte{0x7f, '?', '?'}},
	} {
		original := bytes.Clone(c.entra)
		got := asciiSeguro(c.entra)
		if !bytes.Equal(got, c.sai) || len(got) != len(c.entra) {
			t.Errorf("%s: asciiSeguro(%q) = %q, esperava %q", c.nome, c.entra, got, c.sai)
		}
		if !bytes.Equal(c.entra, original) { // o hash do arquivo é tirado do conteúdo original
			t.Errorf("%s: mudou a entrada", c.nome)
		}
	}
}
