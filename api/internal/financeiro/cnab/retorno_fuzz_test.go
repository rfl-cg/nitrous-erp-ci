package cnab

import (
	"sort"
	"strings"
	"testing"
	"time"
)

// layoutsRetorno devolve todos os layouts registrados, em ordem estável (o índice do fuzz escolhe um).
func layoutsRetorno() []Layout {
	chaves := make([]string, 0, len(layouts))
	for k := range layouts {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	out := make([]Layout, len(chaves))
	for i, k := range chaves {
		out[i] = layouts[k]
	}
	return out
}

func conferirRetorno(t *testing.T, l Layout, ret Retorno, b []byte) {
	t.Helper()
	nome := l.Banco().Codigo + "/" + l.Formato()
	linhas := strings.Count(string(b), "\n") + 1
	for i, r := range ret.Registros {
		if r.Linha < 1 || r.Linha > linhas {
			t.Fatalf("%s: registro %d aponta a linha %d (o arquivo tem %d)", nome, i, r.Linha, linhas)
		}
		for campo, v := range map[string]string{"valor do título": r.ValorTitulo.String(), "valor pago": r.ValorPago.String(), "juros": r.Juros.String(),
			"desconto": r.Desconto.String(), "abatimento": r.Abatimento.String(), "tarifa": r.Tarifa.String()} {
			if strings.HasPrefix(v, "-") {
				t.Fatalf("%s: registro %d com %s negativo: %s", nome, i, campo, v)
			}
		}
		if r.Tipo == "" {
			t.Fatalf("%s: registro %d sem tipo de ocorrência", nome, i)
		}
	}
}

// FuzzLerRetorno passa o mesmo arquivo por todos os layouts registrados (CNAB 240 e 400): nunca pânico e nenhum
// valor em dinheiro negativo (o retorno só traz valores sem sinal).
func FuzzLerRetorno(f *testing.F) {
	for i := range layoutsRetorno() {
		f.Add(uint8(i), retorno240("001", [2]string{"06", "12345670000000001"}, [2]string{"02", "12345670000000002"}))
		f.Add(uint8(i), retorno240("748", [2]string{"06", "1"}))
		f.Add(uint8(i), retorno400arq("237", "BRADESCO", [2]int{71, 81}, [2]string{"06", "00000000001"}, [2]string{"03", "3"}))
		f.Add(uint8(i), retorno400arq("341", "BANCO ITAU SA", [2]int{63, 70}, [2]string{"06", "00000001"}))
	}
	f.Add(uint8(0), []byte(strings.Repeat("9", 400)+"\r\n"+strings.Repeat("9", 240)))
	f.Fuzz(func(t *testing.T, idx uint8, b []byte) {
		if len(b) > 256<<10 {
			return
		}
		ls := layoutsRetorno()
		l := ls[int(idx)%len(ls)]
		ret, err := l.LerRetorno(b)
		if err != nil {
			return
		}
		conferirRetorno(t, l, ret, b)
	})
}

// TestLerRetornoGrandeTerminaRapido: arquivo de 50 MB de zeros e de 10 MB de quebras de linha ou de linhas de 240 e 400 posições
// termina em tempo limitado em todos os layouts.
func TestLerRetornoGrandeTerminaRapido(t *testing.T) {
	if testing.Short() {
		t.Skip("arquivo grande")
	}
	linha240 := strings.Repeat("0", 240) + "\n"
	casos := map[string][]byte{
		"zeros":    []byte(strings.Repeat("0", 50<<20)),
		"quebras":  []byte(strings.Repeat("\n", 10<<20)),
		"240":      []byte(strings.Repeat(linha240, (10<<20)/241)),
		"cr e lf":  []byte(strings.Repeat("0\r\n", (10<<20)/3)),
		"nove 400": []byte(strings.Repeat(strings.Repeat("9", 400)+"\n", (10<<20)/401)),
	}
	for nome, b := range casos {
		for _, l := range layoutsRetorno() {
			ini := time.Now()
			_, _ = l.LerRetorno(b)
			if d := time.Since(ini); d > 20*time.Second {
				t.Errorf("%s %s/%s: %s", nome, l.Banco().Codigo, l.Formato(), d)
			}
		}
	}
}
