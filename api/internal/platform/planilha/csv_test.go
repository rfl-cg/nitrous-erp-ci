package planilha

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"nitrous/api/internal/platform/texto"
)

func TestLerCSVSeparadorEOpcoes(t *testing.T) {
	for _, c := range []struct {
		nome  string
		csv   string
		opc   OpcoesCSV
		quero [][]string
		erro  error
	}{
		{"; com BOM", texto.BOM + "a;b\n1;2\n", OpcoesCSV{}, [][]string{{"a", "b"}, {"1", "2"}}, nil},
		{"vírgula", "a,b\n1,2\n", OpcoesCSV{}, [][]string{{"a", "b"}, {"1", "2"}}, nil},
		{"tabulação só se pedida", "a\tb\n", OpcoesCSV{Tabulacao: true}, [][]string{{"a", "b"}}, nil},
		{"tabulação não pedida", "a\tb\n", OpcoesCSV{}, [][]string{{"a\tb"}}, nil},
		{"empate usa o padrão", "a;b,c\n", OpcoesCSV{SepPadrao: ','}, [][]string{{"a;b", "c"}}, nil},
		{"empate sem padrão vale ;", "a;b,c\n", OpcoesCSV{}, [][]string{{"a", "b,c"}}, nil},
		{"; primeiro", "a,b;c\n", OpcoesCSV{PontoVirgulaPrimeiro: true}, [][]string{{"a,b", "c"}}, nil},
		{"; não primeiro: vence a maioria", "a,b,d;c\n", OpcoesCSV{}, [][]string{{"a", "b", "d;c"}}, nil},
		{"latin1", "a;\xe7\n", OpcoesCSV{Latin1: true}, [][]string{{"a", "ç"}}, nil},
		{"binário", "a;\x00\n", OpcoesCSV{RecusarBinario: true}, nil, ErrCSVBinario},
		{"registro longo", "a;" + strings.Repeat("x", 100) + "\n", OpcoesCSV{MaxRegistroBytes: 50}, nil, ErrCSVRegistroLongo},
		{"separadores demais", "a" + strings.Repeat(";", 20) + "\n", OpcoesCSV{MaxSeparadores: 10}, nil, ErrCSVRegistroLongo},
		{"registros demais", "a\nb\nc\n", OpcoesCSV{MaxRegistros: 2}, nil, ErrCSVMuitosRegistro},
		{"Registro pula vazios", "a\n\n;\nb\n", OpcoesCSV{Registro: func(r []string) ([]string, error) {
			if strings.TrimSpace(strings.Join(r, "")) == "" {
				return nil, nil
			}
			return r, nil
		}}, [][]string{{"a"}, {"b"}}, nil},
	} {
		t.Run(c.nome, func(t *testing.T) {
			got, err := LerCSV([]byte(c.csv), c.opc)
			if !errors.Is(err, c.erro) || !reflect.DeepEqual(got, c.quero) {
				t.Fatalf("got %q (%v); quero %q (%v)", got, err, c.quero, c.erro)
			}
		})
	}
}

func TestLerCSVErroDoRegistroPassaComoVeio(t *testing.T) {
	boom := errors.New("boom")
	if _, err := LerCSV([]byte("a\n"), OpcoesCSV{Registro: func([]string) ([]string, error) { return nil, boom }}); err != boom {
		t.Fatalf("err = %v", err)
	}
}

// O que ToCSV escreve volta igual por LerCSV + DesfazerSeguroCSV (os valores que SeguroCSV não protege voltam como estão).
func TestToCSVVoltaPorLerCSV(t *testing.T) {
	linhas := [][]string{{"=1+1", "a;b", "TV 50\" LED"}, {"x\ny", "-12,50", ""}}
	b, err := ToCSV([]string{"c1", "c2", "c3"}, linhas)
	if err != nil {
		t.Fatal(err)
	}
	got, err := LerCSV(b, OpcoesCSV{})
	if err != nil || len(got) != 3 {
		t.Fatalf("%q %v", got, err)
	}
	for i, l := range linhas {
		for j, c := range l {
			if v := DesfazerSeguroCSV(got[i+1][j]); v != c {
				t.Errorf("linha %d coluna %d: %q; quero %q", i, j, v, c)
			}
		}
	}
}

func TestSeguroTextoEDesfazer(t *testing.T) {
	// DUP-77: o gatilho depois de espaços (inclusive U+FEFF e \v) e depois de apóstrofos, como no SeguroCSV.
	for _, s := range []string{"=1+1", "+cmd", "-2", "@SUM(A1)", "\tx", "\rx", " =x", "\ufeff=1", "\v=1", "\u00a0@x", "'=x", "'' -2"} {
		if SeguroTexto(s) != "'"+s || DesfazerSeguroCSV(SeguroTexto(s)) != s {
			t.Errorf("%q", s)
		}
	}
	for _, s := range []string{"", "4.1.02", "1-2", "'texto", "'", "' Aluguel", "  4.1"} {
		if SeguroTexto(s) != s || DesfazerSeguroCSV(s) != s {
			t.Errorf("%q mudou", s)
		}
	}
}

func FuzzLerCSV(f *testing.F) {
	f.Add([]byte(texto.BOM + "Nome;Obs\r\n\"TV 50\"\" LED\";\"l1\nl2\"\n"))
	f.Add([]byte("a,b\n1,2\n"))
	f.Add([]byte("a\tb\n\"\n"))
	f.Add([]byte("a;\xe7\x93\n"))
	opc := OpcoesCSV{Tabulacao: true, Latin1: true, RecusarBinario: true, MaxRegistroBytes: 1 << 10, MaxSeparadores: 64, MaxRegistros: 100}
	f.Fuzz(func(t *testing.T, data []byte) {
		rows, err := LerCSV(data, opc)
		if err != nil {
			return
		}
		if len(rows) > opc.MaxRegistros {
			t.Fatalf("registros acima do teto: %d", len(rows))
		}
		for _, r := range rows {
			if len(r) > opc.MaxSeparadores+1 {
				t.Fatalf("campos acima do teto: %d", len(r))
			}
		}
	})
}

func TestEscritorCSVComecaComBOM(t *testing.T) {
	var buf bytes.Buffer
	w := EscritorCSV(&buf)
	_ = w.Write([]string{"a", "b;c"})
	w.Flush()
	if got := buf.String(); got != texto.BOM+"a;\"b;c\"\n" {
		t.Fatalf("EscritorCSV: %q", got)
	}
	// o que sai volta pelo leitor, com e sem BOM
	for _, in := range []string{buf.String(), strings.TrimPrefix(buf.String(), texto.BOM)} {
		recs, err := LerCSV([]byte(in), OpcoesCSV{})
		if err != nil || !reflect.DeepEqual(recs, [][]string{{"a", "b;c"}}) {
			t.Fatalf("LerCSV(%q): %v %v", in, recs, err)
		}
	}
	for _, in := range []string{"", texto.BOM} {
		if recs, err := LerCSV([]byte(in), OpcoesCSV{}); err != nil || len(recs) != 0 {
			t.Fatalf("LerCSV(%q): %v %v", in, recs, err)
		}
	}
}
