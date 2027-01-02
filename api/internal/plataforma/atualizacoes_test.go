package plataforma

import (
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestComparacaoDeVersoes(t *testing.T) {
	novas := [][2]string{{"v1.2.4", "v1.2.3"}, {"v1.3.0", "v1.2.9"}, {"2.0.0", "1.99.99"}, {"19.0.10", "19.0.9"}, {"v1.2.3", "v1.2.3-rc.1"},
		{"1.28.0", "1.27.5"}, {"v5.0.1+incompatible", "v5.0.0+incompatible"}, {"v0.1.0", "v0.0.0-20240101000000-abcdefabcdef"}, {"18.4", "18.1"}}
	for _, c := range novas {
		if !maisNova(c[0], c[1]) {
			t.Errorf("%s deveria ser mais nova que %s", c[0], c[1])
		}
	}
	// prévia nunca é oferecida; igual e anterior também não
	for _, c := range [][2]string{{"v1.3.0-rc.1", "v1.2.0"}, {"20.0.0-canary.1", "19.0.0"}, {"go1.28rc1", "1.27.5"}, {"19beta1", "18.1"},
		{"v0.0.0-20260101000000-abcdefabcdef", "v0.0.0-20240101000000-abcdefabcdef"}, {"1.2.3", "1.2.3"}, {"1.2.2", "1.2.3"}, {"", "1.0.0"}, {"abc", "1.0.0"}} {
		if maisNova(c[0], c[1]) {
			t.Errorf("%s não deveria ser oferecida sobre %s", c[0], c[1])
		}
	}
	for _, c := range []struct{ eco, atual, nova, risco, motivo string }{
		{"npm", "1.2.3", "1.2.4", "baixo", "correcoes"}, {"go", "v1.2.3", "v1.3.0", "medio", "recursos"}, {"npm", "1.9.0", "2.0.0", "alto", "maior"},
		{"postgres", "18.1", "18.4", "baixo", "correcoes"}, {"postgres", "18.4", "19.1", "alto", "maior"},
	} {
		if r, m := riscoDaTroca(c.eco, c.atual, c.nova); r != c.risco || m != c.motivo {
			t.Errorf("%s %s→%s: %s/%s", c.eco, c.atual, c.nova, r, m)
		}
	}
}

func TestCaminhoDoModuloEFalhasRepetidas(t *testing.T) {
	if got := caminhoDoModulo("github.com/BurntSushi/toml"); got != "github.com/!burnt!sushi/toml" {
		t.Fatal(got)
	}
	alta := detalheDeFalha{ID: "GHSA-a", Aliases: []string{"CVE-1", "GO-1"}}
	alta.DatabaseSpecific.Severity = "HIGH"
	f := agruparFalhas([]string{"GO-1", "GHSA-a", "GHSA-velha", "GO-2"}, map[string]detalheDeFalha{
		"GHSA-a": alta, "GO-1": {ID: "GO-1", Aliases: []string{"CVE-1", "GHSA-a"}}, "GHSA-velha": {ID: "GHSA-velha", Withdrawn: "2026-01-01T00:00:00Z"},
	})
	if !slices.Equal(f.ids, []string{"GHSA-a", "GO-2"}) || f.gravidade != "alta" {
		t.Fatalf("%+v", f)
	}
}

func TestEsperaPedidaPelaFonte(t *testing.T) {
	agora := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	res := func(codigo int, v string) *http.Response {
		h := http.Header{}
		if v != "" {
			h.Set("Retry-After", v)
		}
		return &http.Response{StatusCode: codigo, Header: h}
	}
	for _, c := range []struct {
		codigo int
		v      string
		quer   time.Duration
	}{
		{429, "90", 90 * time.Second}, {503, agora.Add(2 * time.Minute).Format(http.TimeFormat), 2 * time.Minute}, {429, "", time.Hour},
		{500, "", 0}, {429, "99999999999", maxEsperaFonte},
	} {
		if got := esperaPedida(res(c.codigo, c.v), agora); got != c.quer {
			t.Errorf("%d %q: %v", c.codigo, c.v, got)
		}
	}
}

func TestProximaConferenciaDeVersoes(t *testing.T) {
	// a virada do ano no meio das esperas
	agora := time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)
	r, sim := estadoRodada{}.proxima(agora, "a")
	if !sim {
		t.Fatal("sem conferência anterior, confere")
	}
	passo := func(depois time.Duration, componentes string, quer bool) {
		t.Helper()
		n, sim := r.proxima(r.Iniciada.Add(depois), componentes)
		if sim != quer {
			t.Fatalf("%v %s: %v (%+v)", depois, componentes, sim, r)
		}
		if sim {
			r = n
		}
	}
	// incompleta (falhou ou foi interrompida): três novas tentativas, com espera crescente, e nunca em sequência
	passo(time.Minute, "a", false)
	passo(50*time.Minute, "a", true)
	passo(time.Hour, "a", false)
	passo(100*time.Minute, "a", true)
	passo(200*time.Minute, "a", true)
	passo(22*time.Hour, "a", false)
	passo(23*time.Hour, "a", true)
	// completa: só no dia seguinte
	r.Completa = true
	passo(22*time.Hour, "a", false)
	// publicação com outros componentes
	passo(time.Minute, "b", true)
	// outra réplica, ainda com os componentes anteriores, não começa enquanto esta confere; passado o prazo, sim
	passo(time.Minute, "a", false)
	passo(prazoConferencia, "a", true)
}

func TestPseudoversaoNaoContaComoEmDia(t *testing.T) {
	quando := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	linha := func(nome, atual string) linhaVersao {
		return linhaVersao{eco: "go", nome: nome, area: "servidor", atual: atual, conferidoEm: &quando, falhasEm: &quando}
	}
	r := montarAtualizacoes([]linhaVersao{linha("a", "v1.2.3"), linha("b", "v0.0.0-20240101000000-0123456789ab"),
		linha("c", "v1.2.4-0.20240101000000-0123456789ab")}, quando, "", 1, 25).Resumo
	if r.EmDia != 1 || r.SemComparacao != 2 {
		t.Fatalf("em dia %d, sem comparação %d", r.EmDia, r.SemComparacao)
	}
}
