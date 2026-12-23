package num

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/arqtest"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/numtest"
)

// DUP-155 (regra 11): as cópias antigas de fiscal/notas.parseEmissao e fiscal/notasservico.parseData (o mesmo corpo) e de
// decCampo (a de notasservico é a de notas com negativo=false), mantidas só aqui para provar que a função comum responde igual.
func dataHoraAntiga(f apperr.Fields, campo, s string, padrao time.Time) time.Time {
	brt := br.Local()
	s = strings.TrimSpace(s)
	if s == "" {
		return padrao
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, brt); err == nil {
			return t
		}
	}
	f.Add(campo, "Data inválida (use AAAA-MM-DDTHH:MM).")
	return padrao
}

func decCampoAntigo(f apperr.Fields, campo, s string, negativo bool) decimal.Decimal {
	if strings.TrimSpace(s) == "" {
		return decimal.Zero
	}
	d, ok := Texto(s)
	if !ok {
		f.Add(campo, "Número inválido.")
		return decimal.Zero
	}
	if d.IsNegative() && !negativo {
		f.Add(campo, "Não pode ser negativo.")
	}
	return d
}

var datasDigitadas = []string{
	"2026-12-09T10:00:00-03:00", "2026-12-09T10:00:00Z", "2026-12-09T10:00:00+05:30", "2026-12-09T23:30:00.123-03:00",
	"2026-12-09T10:00:00", "2026-12-09T23:30", "2026-12-09 23:30", "2026-12-09", " 2026-12-09 ", "",
	"   ", "09/12/2026", "2026-13-01", "2026-12-32", "2026-12-09T25:00", "abc", "2026-12-09T10", "2026-12-09T10:00:00-0300",
}

func TestDataHora_AntigoXNovo(t *testing.T) {
	padrao := time.Date(2026, 1, 2, 3, 4, 0, 0, br.Local())
	for _, in := range datasDigitadas {
		fa, fn := apperr.Fields{}, apperr.Fields{}
		va, vn := dataHoraAntiga(fa, "emissao", in, padrao), DataHora(fn, "emissao", in, padrao)
		if !va.Equal(vn) || va.Location().String() != vn.Location().String() || fa["emissao"] != fn["emissao"] || len(fa) != len(fn) {
			t.Errorf("%q: antigo=%v %v, novo=%v %v", in, va, fa, vn, fn)
		}
	}
}

func TestDataHora_Formatos(t *testing.T) {
	padrao := time.Date(2026, 1, 2, 3, 4, 0, 0, br.Local())
	casos := []struct {
		in, quer string // quer: instante em RFC 3339 com o deslocamento de Brasília; «padrao» e «erro» à parte
	}{
		{"2026-12-09T10:00:00-03:00", "2026-12-09T10:00:00-03:00"},
		{"2026-12-09T13:00:00Z", "2026-12-09T10:00:00-03:00"},
		{"2026-12-09T10:00:00+05:30", "2026-12-09T01:30:00-03:00"},
		{"2026-12-09T10:00:00", "2026-12-09T10:00:00-03:00"},
		{"2026-12-09T23:30", "2026-12-09T23:30:00-03:00"}, // fuso de Brasília, não UTC
		{"2026-12-09 23:30", "2026-12-09T23:30:00-03:00"},
		{"2026-12-09", "2026-12-09T00:00:00-03:00"},
		{"  2026-12-09T08:15  ", "2026-12-09T08:15:00-03:00"},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		got := DataHora(f, "emissao", c.in, padrao)
		if len(f) != 0 || !got.Equal(mustTime(t, c.quer)) {
			t.Errorf("%q = %v %v, queria %s", c.in, got, f, c.quer)
		}
	}
	if got := DataHora(apperr.Fields{}, "x", "2026-12-09T23:30", padrao); got.Hour() != 23 || got.Minute() != 30 || got.Location() != br.Local() {
		t.Errorf("sem fuso no texto: %v (queria 23:30 de Brasília)", got)
	}
	for _, in := range []string{"", "   "} {
		f := apperr.Fields{}
		if got := DataHora(f, "emissao", in, padrao); !got.Equal(padrao) || len(f) != 0 {
			t.Errorf("vazio %q = %v %v, queria o padrão sem erro", in, got, f)
		}
	}
	for _, in := range []string{"abc", "09/12/2026", "2026-13-01", "2026-12-09T25:00"} {
		f := apperr.Fields{}
		if got := DataHora(f, "emissao", in, padrao); !got.Equal(padrao) || f["emissao"] != "Data inválida (use AAAA-MM-DDTHH:MM)." {
			t.Errorf("inválido %q = %v %v", in, got, f)
		}
	}
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDecCampo_AntigoXNovo(t *testing.T) {
	entradas := append([]string{"99999999999", "999999999999,99", "-0", "-0,01", "1e1", "0,1234567891"}, numtest.Entradas...)
	for _, negativo := range []bool{false, true} {
		for _, in := range entradas {
			fa, fn := apperr.Fields{}, apperr.Fields{}
			va, vn := decCampoAntigo(fa, "x", in, negativo), DecCampo(fn, "x", in, negativo)
			if va.String() != vn.String() || fa["x"] != fn["x"] || len(fa) != len(fn) {
				t.Errorf("negativo=%v %q: antigo=%s %v, novo=%s %v", negativo, in, va, fa, vn, fn)
			}
		}
	}
}

func TestDecCampo_Casos(t *testing.T) {
	casos := []struct {
		in       string
		negativo bool
		valor    string
		erro     string
	}{
		{"", false, "0", ""},
		{"   ", false, "0", ""},
		{"1.234,56", false, "1234.56", ""},
		{"1234.56", false, "1234.56", ""},
		{"5,5", false, "5.5", ""},
		{"-5", false, "-5", "Não pode ser negativo."},
		{"-5", true, "-5", ""},
		{"abc", false, "0", "Número inválido."},
		{"abc", true, "0", "Número inválido."},
		{"1,234.56", false, "0", "Número inválido."},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		if v := DecCampo(f, "x", c.in, c.negativo); v.String() != c.valor || f["x"] != c.erro {
			t.Errorf("DecCampo(%q, negativo=%v) = %s %v, queria %s %q", c.in, c.negativo, v, f, c.valor, c.erro)
		}
	}
}

// DUP-155: a leitura de data e de decimal digitados da nota fiscal tem dono único em num (DataHora e DecCampo). Redefinir
// parseEmissao, parseData ou decCampo sob fiscal/ reprova. Os parseData de painel, financeiro e estoque leem só o dia, sem
// erro de campo (outra assinatura e outro uso) e ficam fora da guarda.
var reDup155 = regexp.MustCompile(`(?m)^func (parseEmissao|parseData|decCampo)\(f apperr\.Fields,`)

func leituraFiscalRepetida(f arqtest.Fonte) []string {
	if !strings.HasPrefix(f.Rel, "fiscal/") {
		return nil
	}
	var out []string
	for _, m := range reDup155.FindAll(arqtest.SemComentarios(f.Texto), -1) {
		out = append(out, f.Rel+" redefine "+strconv.Quote(strings.TrimSpace(string(m)))+": use num.DataHora ou num.DecCampo")
	}
	return out
}

func TestArquitetura_LeituraFiscalSoPorNum(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{SemParse: true}) {
		for _, a := range leituraFiscalRepetida(src) {
			t.Error(a)
		}
	}
}

func TestGuardaLeituraFiscalPlantada(t *testing.T) {
	casos := []struct {
		nome, rel, src string
		acha           int
	}{
		{"parseEmissao", "fiscal/notas/x.go", "func parseEmissao(f apperr.Fields, campo, s string, padrao time.Time) time.Time { return padrao }", 1},
		{"parseData", "fiscal/notasservico/x.go", "func parseData(f apperr.Fields, campo, s string, padrao time.Time) time.Time { return padrao }", 1},
		{"decCampo", "fiscal/notas/x.go", "func decCampo(f apperr.Fields, campo, s string, negativo bool) decimal.Decimal { return decimal.Zero }", 1},
		{"os três juntos", "fiscal/nfe/x.go", "func parseEmissao(f apperr.Fields, c, s string) {}\nfunc parseData(f apperr.Fields, c, s string) {}\nfunc decCampo(f apperr.Fields, c, s string) {}", 3},
		{"parseData de painel (só o dia) fica", "painel/x.go", "func parseData(f apperr.Fields, s string) {}", 0},
		{"parseData de outra assinatura fora do fiscal", "financeiro/x.go", "func parseData(s string) (time.Time, bool) { return time.Time{}, false }", 0},
		{"outra assinatura no fiscal", "fiscal/notas/x.go", "func parseData(s string) (time.Time, bool) { return time.Time{}, false }", 0},
		{"método com o nome", "fiscal/notas/x.go", "func (s *Service) decCampo(f apperr.Fields, c, v string) {}", 0},
		{"nome que só começa igual", "fiscal/notas/x.go", "func decCampoRTC(f apperr.Fields, c, v string) {}", 0},
		{"comentário", "fiscal/notas/x.go", "// func decCampo(f apperr.Fields, c, s string)\nfunc g() {}", 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := arqtest.Plantada(t, c.rel, "package x\n\n"+c.src+"\n")
			if got := leituraFiscalRepetida(f); len(got) != c.acha {
				t.Errorf("achou %v, queria %d", got, c.acha)
			}
		})
	}
}
