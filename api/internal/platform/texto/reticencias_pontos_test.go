package texto

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// pontoReticencias é um dos 11 cortes com «…» que eram escritos à mão (DUP-81): a conta antiga, copiada como estava, e a
// chamada de Reticencias que a substituiu. n é o limite que o ponto usava (o do `len(r) > n`).
type pontoReticencias struct {
	nome        string
	n           int
	antiga      func(string) string
	nova        func(string) string
	preprocesso string // texto que o ponto recebe em volta do miolo (espaços, quebra) para provar o que vinha antes do corte
	// formaN marca os pontos que mostravam n runas e o «…» (`r[:n] + "…"`, n+1 runas no fim) e agora chamam
	// Reticencias(s, n+1). Única diferença: o texto (já limpo) com exatamente n+1 runas cabe e volta inteiro, onde a conta
	// antiga trocava a última letra por «…» (mesmo tamanho, nada escondido).
	formaN bool
}

// pontosReticencias guarda as contas antigas: cada uma é o corpo que o ponto tinha antes do DUP-81.
var pontosReticencias = []pontoReticencias{
	{nome: "iaresumo/dados.go limpa (60)", n: 60,
		antiga: func(s string) string {
			s = UmaLinha(s)
			if r := []rune(s); len(r) > 60 {
				return string(r[:60-1]) + "…"
			}
			return s
		},
		nova: func(s string) string { return Reticencias(UmaLinha(s), 60) }, preprocesso: "quebra"},
	{nome: "iaresumo/dados.go limpa (10)", n: 10,
		antiga: func(s string) string {
			s = UmaLinha(s)
			if r := []rune(s); len(r) > 10 {
				return string(r[:10-1]) + "…"
			}
			return s
		},
		nova: func(s string) string { return Reticencias(UmaLinha(s), 10) }, preprocesso: "quebra"},
	{nome: "fiscal/pacote/pacotes.go limitar (300)", n: 300,
		antiga: func(s string) string {
			r := []rune(strings.TrimSpace(s))
			if len(r) > 300 {
				return string(r[:300-1]) + "…"
			}
			return string(r)
		},
		nova: func(s string) string { return Reticencias(strings.TrimSpace(s), 300) }, preprocesso: "espacos"},
	{nome: "fiscal/pacote/pacotes.go limitar (200)", n: 200,
		antiga: func(s string) string {
			r := []rune(strings.TrimSpace(s))
			if len(r) > 200 {
				return string(r[:200-1]) + "…"
			}
			return string(r)
		},
		nova: func(s string) string { return Reticencias(strings.TrimSpace(s), 200) }, preprocesso: "espacos"},
	{nome: "melhoria/melhoria.go recortar (80)", n: 80,
		antiga: func(s string) string {
			if utf8.RuneCountInString(s) <= 80 {
				return s
			}
			return string([]rune(s)[:80-1]) + "…"
		},
		nova: func(s string) string { return Reticencias(s, 80) }},
	{nome: "melhoria/melhoria.go recortar (4000)", n: 4000,
		antiga: func(s string) string {
			if utf8.RuneCountInString(s) <= 4000 {
				return s
			}
			return string([]rune(s)[:4000-1]) + "…"
		},
		nova: func(s string) string { return Reticencias(s, 4000) }},
	{nome: "plataforma/suporte.go assuntoDe (80)", n: 80,
		antiga: func(msg string) string {
			l := strings.TrimSpace(strings.SplitN(strings.TrimSpace(msg), "\n", 2)[0])
			if r := []rune(l); len(r) > 80 {
				l = string(r[:79]) + "…"
			}
			return l
		},
		nova: func(msg string) string {
			return Reticencias(strings.TrimSpace(strings.SplitN(strings.TrimSpace(msg), "\n", 2)[0]), 80)
		}, preprocesso: "assunto"},
	{nome: "aprovacaomcp/diff.go texto (maxValor 300)", n: 300, formaN: true,
		antiga: func(s string) string {
			if r := []rune(s); len(r) > 300 {
				s = string(r[:300]) + "…"
			}
			return s
		},
		nova: func(s string) string { return Reticencias(s, 300+1) }},
	{nome: "aprovacaomcp/diff.go resumo (220)", n: 220, formaN: true,
		antiga: func(r string) string {
			if rr := []rune(r); len(rr) > 220 {
				r = string(rr[:220]) + "…"
			}
			return r
		},
		nova: func(s string) string { return Reticencias(s, 221) }},
	{nome: "atendente/formato.go limpa (200)", n: 200, formaN: true,
		antiga: func(s string) string {
			s = UmaLinha(s)
			if utf8.RuneCountInString(s) > 200 {
				r := []rune(s)
				s = string(r[:200]) + "…"
			}
			return s
		},
		nova: func(s string) string { return Reticencias(UmaLinha(s), 201) }, preprocesso: "quebra"},
	{nome: "fiscal/notas/adocao.go valorCurto (60)", n: 60, formaN: true,
		antiga: func(s string) string {
			s = strings.TrimSpace(s)
			if r := []rune(s); len(r) > 60 {
				s = string(r[:60]) + "…"
			}
			return "«" + s + "»"
		},
		nova: func(s string) string { return "«" + Reticencias(strings.TrimSpace(s), 61) + "»" }, preprocesso: "espacos"},
	{nome: "fiscal/notas/distribuicao_agendada.go textoErro (200)", n: 200, formaN: true,
		antiga: func(msg string) string {
			if r := []rune(msg); len(r) > 200 {
				msg = string(r[:200]) + "…"
			}
			return msg
		},
		nova: func(msg string) string { return Reticencias(msg, 201) }},
	{nome: "plataforma/fiscal.go Motivo (140)", n: 140, formaN: true,
		antiga: func(m string) string {
			if len([]rune(m)) > 140 {
				m = string([]rune(m)[:140]) + "…"
			}
			return m
		},
		nova: func(m string) string { return Reticencias(m, 141) }},
	{nome: "relatorios/formula.go abreviar (12)", n: 12, formaN: true,
		antiga: func(s string) string {
			r := []rune(s)
			if len(r) > 12 {
				return string(r[:12]) + "…"
			}
			return s
		},
		nova: func(s string) string { return Reticencias(s, 13) }},
}

// miolo devolve k runas com acento (ç, ã, é e o próprio «…» no meio), para o corte por runa ser posto à prova.
func miolo(k int) string {
	base := []rune("açãoéÊ…ü")
	r := make([]rune, k)
	for i := range r {
		r[i] = base[i%len(base)]
	}
	return string(r)
}

// TestReticenciasMesmaSaidaNosPontos prova a regra 11 do DUP-81: em cada um dos 11 pontos, para textos de n−1, n, n+1 e
// n+5 runas com acento (e com o que vinha em volta: espaços nas pontas, quebra de linha), a conta nova devolve exatamente o
// que a antiga devolvia. A única exceção é a da formaN com o texto de exatamente n+1 runas: mesmo tamanho, e a nova mostra
// a última letra onde a antiga punha «…» (a prova confere que é só essa posição, e que o caso foi exercitado).
func TestReticenciasMesmaSaidaNosPontos(t *testing.T) {
	for _, p := range pontosReticencias {
		exato := 0
		for _, k := range []int{0, 1, p.n - 1, p.n, p.n + 1, p.n + 5} {
			m := miolo(k)
			entradas := []string{m}
			switch p.preprocesso {
			case "espacos":
				entradas = append(entradas, "  "+m+" \t", " "+m+strings.Repeat(" ", 10))
			case "quebra":
				entradas = append(entradas, m+"\nlinha 2", "a\x00\r\n"+m)
			case "assunto":
				entradas = append(entradas, "  "+m+"  \nsegunda linha", "\n"+m)
			}
			for _, e := range entradas {
				antiga, nova := p.antiga(e), p.nova(e)
				if antiga == nova {
					continue
				}
				if p.formaN && soAUltimaVirouReticencias(antiga, nova) {
					exato++
					continue
				}
				t.Errorf("%s com %d runas (%q): antiga %q, nova %q", p.nome, k, e, antiga, nova)
			}
		}
		if p.formaN && exato == 0 {
			t.Errorf("%s: o caso de exatamente n+1 runas não foi exercitado", p.nome)
		}
	}
}

// soAUltimaVirouReticencias diz se a e b têm o mesmo número de runas e diferem numa posição só, onde a tem «…» e b não:
// o texto de n+1 runas que a conta antiga cortava (n runas e o «…») e a nova devolve inteiro.
func soAUltimaVirouReticencias(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	if len(ra) != len(rb) {
		return false
	}
	difs := 0
	for i := range ra {
		if ra[i] != rb[i] {
			if ra[i] != '…' || rb[i] == '…' {
				return false
			}
			difs++
		}
	}
	return difs == 1
}

// TestReticenciasNoValorDoOFX cobre o 12º ponto, que a lista do DUP-81 não trazia (`financeiro/ofx/ofx.go`, `s[:20]+"…"`,
// corte por byte): com o valor em ASCII (dígitos, sinais e separadores, o que um extrato traz) a saída é a mesma; com
// acento, a conta antiga partia a letra no meio (UTF-8 inválido na mensagem) e a nova corta pela runa.
func TestReticenciasNoValorDoOFX(t *testing.T) {
	antiga := func(s string) string { return s[:20] + "…" } // só era chamada com len(s) > 40
	nova := func(s string) string { return Reticencias(s, 21) }
	for _, s := range []string{strings.Repeat("9", 41), "-1.234.567.890,12345678901234567890123", strings.Repeat("1,0.", 30)} {
		if a, n := antiga(s), nova(s); a != n {
			t.Errorf("%q: antiga %q, nova %q", s, a, n)
		}
	}
	s := "1234567890123456789é" + strings.Repeat("9", 30)
	if utf8.ValidString(antiga(s)) {
		t.Fatalf("o caso deveria partir a runa na conta antiga")
	}
	if got := nova(s); !utf8.ValidString(got) || got != "1234567890123456789é…" {
		t.Errorf("nova = %q, queria 20 runas e o «…»", got)
	}
}
