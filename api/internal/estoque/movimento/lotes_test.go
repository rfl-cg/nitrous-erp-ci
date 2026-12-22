package movimento

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func TestNormalizarCodigo(t *testing.T) {
	casos := []struct{ in, quer string }{
		{"abc123", "ABC123"},
		{"  lote-1  ", "LOTE-1"},
		{"\tl1\n", "L1"},
		{"a b", "A B"}, // espaço interno fica
		{"", ""},
		{"   ", ""},
		{"INICIAL", LoteInicial},
		{"inicial", LoteInicial},
		{"lote ação", "LOTE AÇÃO"}, // acento é mantido (e maiúsculo)
		{"ção", "ÇÃO"},
	}
	for _, c := range casos {
		if got := NormalizarCodigo(c.in); got != c.quer {
			t.Errorf("NormalizarCodigo(%q) = %q, quer %q", c.in, got, c.quer)
		}
	}
}

func TestNormalizarCodigoIdempotente(t *testing.T) {
	for _, s := range []string{" x ", "Lote ação", "", "a\tb", "ÀÉ"} {
		um := NormalizarCodigo(s)
		if dois := NormalizarCodigo(um); dois != um {
			t.Errorf("NormalizarCodigo não é idempotente para %q: %q -> %q", s, um, dois)
		}
	}
}

func TestErroVencido(t *testing.T) {
	msg := erroVencido("L-77")
	for _, parte := range []string{"lote L-77 vencido", "Venda bloqueada pela regra do produto", "dê baixa como perda"} {
		if !strings.Contains(msg, parte) {
			t.Errorf("mensagem sem %q: %s", parte, msg)
		}
	}
	if msg == erroVencido("L-78") {
		t.Error("a mensagem não cita o código do lote")
	}
}

// ROB-114: o limite do código do lote conta caracteres (como o length() do CHECK da migration 0094), não bytes.
func TestCodigoLoteLongoContaCaracteres(t *testing.T) {
	casos := []struct {
		codigo string
		longo  bool
	}{
		{"", false},
		{strings.Repeat("A", 40), false},
		{strings.Repeat("A", 41), true},
		{strings.Repeat("Ç", 21), false}, // 42 bytes, 21 caracteres
		{strings.Repeat("Ç", 40), false},
		{strings.Repeat("Ç", 41), true},
	}
	for _, c := range casos {
		if got := CodigoLoteLongo(c.codigo); got != c.longo {
			t.Errorf("CodigoLoteLongo(%d caracteres, %d bytes) = %v, quer %v", len([]rune(c.codigo)), len(c.codigo), got, c.longo)
		}
	}
}

// ROB-129: o mesmo lote repetido vira uma entrada só, com a soma, na ordem da primeira ocorrência.
func TestJuntarLotes(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	lq := func(id uuid.UUID, qtd string) LoteQtd {
		return LoteQtd{LoteID: id, Qtd: decimal.RequireFromString(qtd)}
	}
	texto := func(ls []LoteQtd) []string {
		out := []string{}
		for _, l := range ls {
			out = append(out, l.LoteID.String()+"="+l.Qtd.String())
		}
		return out
	}
	casos := []struct {
		nome     string
		in, quer []LoteQtd
	}{
		{"vazia", nil, nil},
		{"um de cada não muda", []LoteQtd{lq(b, "2.500"), lq(a, "1")}, []LoteQtd{lq(b, "2.500"), lq(a, "1")}},
		{"repetido soma", []LoteQtd{lq(a, "2"), lq(a, "3")}, []LoteQtd{lq(a, "5")}},
		{"intercalado mantém a primeira ocorrência", []LoteQtd{lq(c, "1"), lq(a, "2"), lq(c, "3"), lq(b, "4"), lq(a, "5")},
			[]LoteQtd{lq(c, "4"), lq(a, "7"), lq(b, "4")}},
		{"decimal exato", []LoteQtd{lq(a, "0.1"), lq(a, "0.2"), lq(a, "0.0001")}, []LoteQtd{lq(a, "0.3001")}},
	}
	for _, caso := range casos {
		antes := texto(caso.in)
		got := JuntarLotes(caso.in)
		if got == nil {
			t.Errorf("%s: lista nil", caso.nome)
		}
		if !slices.Equal(texto(got), texto(caso.quer)) {
			t.Errorf("%s: %v, esperava %v", caso.nome, texto(got), texto(caso.quer))
		}
		if !slices.Equal(texto(caso.in), antes) {
			t.Errorf("%s: a lista recebida mudou", caso.nome)
		}
	}
}
