package canais

import (
	"reflect"
	"testing"
	"time"
)

// TEST-103: Config.comPadroes preenche só o que está zerado (ou negativo); o que a empresa já definiu fica como está.
func TestConfigComPadroesPreencheOsZeros(t *testing.T) {
	c := Config{}.comPadroes()
	if c.EsperaNota != 20*time.Second || c.LoteJobs != 20 || c.LoteAvisos != 50 || c.MaxTentativas != 8 ||
		c.Reserva != 5*time.Minute || c.MargemRenovacao != 10*time.Minute || c.Intervalo != 2*time.Second || c.Paralelo != 4 ||
		c.RetencaoDias != 30 || c.AvisosPorMin != 600 || c.MaxAvisosFila != 500 || c.LimiteChamada != 30*time.Second {
		t.Fatalf("padrões = %+v", c)
	}
	if c.JanelaEstoque != 0 {
		t.Fatalf("JanelaEstoque zero fica zero (envio na hora), veio %v", c.JanelaEstoque)
	}
	if c.Espera == nil {
		t.Fatal("sem Espera, o padrão é a espera crescente")
	}
	// 30 s na primeira tentativa, com até 20% de variação.
	if d := c.Espera(1); d < 30*time.Second || d > 36*time.Second {
		t.Fatalf("Espera(1) = %v, quero entre 30 s e 36 s", d)
	}
	if c.RetornoBase != "" || c.AppURL != "" {
		t.Fatalf("endereços não têm padrão: %+v", c)
	}
}

func TestConfigComPadroesMantemOQueAEmpresaDefiniu(t *testing.T) {
	chamou := 0
	c := Config{
		RetornoBase: "https://api.nitrous.test", AppURL: "https://app.nitrous.test",
		LoteJobs: 3, LoteAvisos: 4, MaxTentativas: 5, Reserva: time.Second, MargemRenovacao: 2 * time.Second,
		JanelaEstoque: 7 * time.Second, Intervalo: 9 * time.Second, Paralelo: 2, RetencaoDias: 11, AvisosPorMin: 13,
		MaxAvisosFila: 17, LimiteChamada: 19 * time.Second, EsperaNota: 23 * time.Second,
		Espera: func(int) time.Duration { chamou++; return 42 * time.Hour },
	}.comPadroes()
	if c.RetornoBase != "https://api.nitrous.test" || c.AppURL != "https://app.nitrous.test" {
		t.Fatalf("endereços mudaram: %+v", c)
	}
	if c.LoteJobs != 3 || c.LoteAvisos != 4 || c.MaxTentativas != 5 || c.Reserva != time.Second || c.MargemRenovacao != 2*time.Second ||
		c.JanelaEstoque != 7*time.Second || c.Intervalo != 9*time.Second || c.Paralelo != 2 || c.RetencaoDias != 11 ||
		c.AvisosPorMin != 13 || c.MaxAvisosFila != 17 || c.LimiteChamada != 19*time.Second || c.EsperaNota != 23*time.Second {
		t.Fatalf("o valor da empresa foi trocado: %+v", c)
	}
	if got := c.Espera(1); got != 42*time.Hour || chamou != 1 {
		t.Fatalf("a Espera da empresa foi trocada: %v (chamadas %d)", got, chamou)
	}
}

// Valor negativo conta como «não informado» (volta ao padrão), exceto a janela de estoque, onde negativo vira zero (sem janela).
func TestConfigComPadroesNegativoVoltaAoPadrao(t *testing.T) {
	c := Config{
		LoteJobs: -1, LoteAvisos: -1, MaxTentativas: -1, Reserva: -time.Second, MargemRenovacao: -time.Second, Intervalo: -time.Second,
		Paralelo: -1, RetencaoDias: -1, AvisosPorMin: -1, MaxAvisosFila: -1, LimiteChamada: -time.Second, EsperaNota: -time.Second,
		JanelaEstoque: -5 * time.Second,
	}.comPadroes()
	padrao := Config{}.comPadroes()
	if c.Espera == nil {
		t.Fatal("Espera negativa não existe, mas a ausente vira o padrão")
	}
	padrao.Espera, c.Espera = nil, nil // funções não se comparam
	if !reflect.DeepEqual(c, padrao) {
		t.Fatalf("negativos = %+v, quero os padrões %+v", c, padrao)
	}
}

func TestEsperaCrescenteDobraEParaEmSeisHoras(t *testing.T) {
	casos := []struct {
		n    int
		base time.Duration
	}{
		{0, 30 * time.Second}, {1, 30 * time.Second}, {2, time.Minute}, {3, 2 * time.Minute}, {4, 4 * time.Minute},
		{20, 6 * time.Hour}, {1000, 6 * time.Hour},
	}
	for _, c := range casos {
		// o sorteio entra por cima (0% a 20%): confere a faixa, em vários sorteios
		for range 20 {
			d := EsperaCrescente(c.n)
			if d < c.base || d > c.base+c.base/5 {
				t.Fatalf("EsperaCrescente(%d) = %v, quero entre %v e %v", c.n, d, c.base, c.base+c.base/5)
			}
		}
	}
}
