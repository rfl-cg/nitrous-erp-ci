package iagasto

import "testing"

// Testes puros (sem banco) do cálculo de custo e da formatação do razão de gasto de IA.

func TestPrecosCusto(t *testing.T) {
	p := precos{entrada: 300_000, cache: 6_000, saida: 1_200_000}
	casos := []struct {
		nome                 string
		entrada, cache, said int
		quer                 int64
	}{
		{"zero", 0, 0, 0, 0},
		{"um token de entrada arredonda para 1", 1, 0, 0, 1},
		{"um token de saida arredonda para 2", 0, 0, 1, 2},
		{"milhao exato de entrada, sem arredondar", 1_000_000, 0, 0, 300_000},
		{"milhao de entrada + milhao de saida", 1_000_000, 0, 1_000_000, 1_500_000},
		{"cache abate a entrada cheia", 1_000_000, 400_000, 0, 180_000 + 2_400},
		{"cache maior que a entrada e limitado a ela", 1_000, 5_000, 0, 6}, // 1000 * 6000 / 1e6 = 6
		{"so cache total", 1_000_000, 1_000_000, 0, 6_000},
		{"soma fracionada sobe para o proximo inteiro", 3, 0, 3, 5}, // 0,9 + 3,6 = 4,5 -> 5
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := p.custo(c.entrada, c.cache, 0, c.said); got != c.quer {
				t.Fatalf("custo(%d,%d,%d) = %d, esperava %d", c.entrada, c.cache, c.said, got, c.quer)
			}
		})
	}
}

func TestFormatarUSD(t *testing.T) {
	casos := map[int64]string{
		0:          "0,00",
		4_999:      "0,00",
		5_000:      "0,01", // meio centavo sobe
		12_000:     "0,01",
		120_000:    "0,12",
		124_999:    "0,12",
		125_000:    "0,13",
		1_000_000:  "1,00",
		1_005_000:  "1,01",
		12_345_678: "12,35",
	}
	for micro, quer := range casos {
		if got := FormatarUSD(micro); got != quer {
			t.Errorf("FormatarUSD(%d) = %q, esperava %q", micro, got, quer)
		}
	}
}

// IA-V2-11: preços da Anthropic no código (sem migration): Sonnet 5.5 US$ 2/0,10/10 e Haiku 5.5 US$ 0,10/0,01/0,50 por milhão de tokens.
func TestPrecosPadraoAnthropic(t *testing.T) {
	s, ok := precoPadrao("claude-sonnet-5-5")
	if !ok || s != (precos{2_000_000, 100_000, 10_000_000}) {
		t.Fatalf("sonnet: %+v %v", s, ok)
	}
	h, ok := precoPadrao("claude-haiku-5-5-20261201") // o provedor pode devolver o nome com data
	if !ok || h != (precos{100_000, 10_000, 500_000}) {
		t.Fatalf("haiku: %+v %v", h, ok)
	}
	if _, ok := precoPadrao("claude-sonnet-5-50"); ok {
		t.Fatal("prefixo sem hífen não é o mesmo modelo")
	}
	if _, ok := precoPadrao("deepseek-flash"); ok {
		t.Fatal("a DeepSeek vem da tabela ia_precos")
	}
	// 1 milhão de entrada (400 mil do cache) + 100 mil de saída no Sonnet: 600 mil × 2 + 400 mil × 0,10 + 100 mil × 10 = US$ 2,24
	if got := s.custo(1_000_000, 400_000, 0, 100_000); got != 2_240_000 {
		t.Fatalf("custo sonnet: %d", got)
	}
}

// IA-V2-02: gravar no cache custa 1,25 vez a entrada e ler custa o preço de cache; sem escrita (DeepSeek) a conta não muda.
func TestIAV202CustoComEscritaNoCache(t *testing.T) {
	s, _ := precoPadrao("claude-sonnet-5-5")
	// 1 milhão de entrada: 400 mil lidos, 200 mil gravados, 400 mil comuns; 100 mil de saída.
	// 400 mil × 2 + 400 mil × 0,10 + 200 mil × 2,50 + 100 mil × 10 = US$ 2,34
	if got := s.custo(1_000_000, 400_000, 200_000, 100_000); got != 2_340_000 {
		t.Fatalf("custo com escrita: %d", got)
	}
	if got := s.custo(1, 0, 1, 0); got != 3 { // 2,5 micro-dólares arredondam para cima
		t.Fatalf("arredondamento: %d", got)
	}
	if got := s.custo(100, 60, 500, 0); got != 106 { // a escrita não passa do que sobrou da entrada: 60 lidos (6) + 40 gravados (100)
		t.Fatalf("escrita limitada à entrada: %d", got)
	}
}
