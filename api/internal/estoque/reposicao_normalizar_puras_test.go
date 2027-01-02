package estoque

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// TEST-115: os padrões da sugestão de reposição (dias de média, segurança e prazo).

func intPtr(n int) *int { return &n }

func TestNormalizarReposPadroes(t *testing.T) {
	casos := []struct {
		nome  string
		media int
		seg   *int
		prazo int
		quer  paramsRepos
	}{
		{"tudo informado", 60, intPtr(5), 10, paramsRepos{60, 5, 10}},
		{"média zero vira o padrão", 0, intPtr(5), 10, paramsRepos{reposDiasMediaPadrao, 5, 10}},
		{"segurança nil vira o padrão", 60, nil, 10, paramsRepos{60, ReposDiasSegurancaPadrao, 10}},
		{"segurança zero explícito fica zero", 60, intPtr(0), 10, paramsRepos{60, 0, 10}},
		{"prazo zero vira o padrão", 60, intPtr(5), 0, paramsRepos{60, 5, reposPrazoPadrao}},
		{"nada informado", 0, nil, 0, paramsRepos{reposDiasMediaPadrao, ReposDiasSegurancaPadrao, reposPrazoPadrao}},
	}
	for _, c := range casos {
		got, err := normalizarRepos(c.media, c.seg, c.prazo)
		if err != nil {
			t.Errorf("%s: erro inesperado: %v", c.nome, err)
			continue
		}
		if got != c.quer {
			t.Errorf("%s: %+v, queria %+v", c.nome, got, c.quer)
		}
	}
}

// Os valores dos padrões estão no código e na tela; se mudarem, este teste avisa (média 30, segurança 3, prazo 7 dias).
func TestNormalizarReposValoresDosPadroes(t *testing.T) {
	if p, _ := normalizarRepos(0, nil, 0); p.diasMedia != 30 || p.diasSeg != 3 || p.prazoPadrao != 7 {
		t.Fatalf("padrões: %+v, queria média 30, segurança 3, prazo 7", p)
	}
}

// ROB-124: segurança fora de 0 a 365 é recusada (os limites do GET), pelo service: HTTP e MCP caem aqui. Antes a negativa
// passava e encolhia o horizonte (prazo + folga), e a sugestão comprava a menos, sem erro.
func TestNormalizarReposRecusaSegurancaForaDoIntervalo(t *testing.T) {
	for _, n := range []int{-1, -4, 366, 1000} {
		_, err := normalizarRepos(30, intPtr(n), 7)
		e, ok := apperr.As(err)
		if !ok || e.Kind != apperr.KindInvalid {
			t.Fatalf("segurança %d: %v, queria erro de validação", n, err)
		}
		if !strings.Contains(e.Error(), "0 a 365") {
			t.Errorf("segurança %d: mensagem %q não cita o intervalo", n, e.Error())
		}
	}
	for _, n := range []int{0, 1, 365} {
		if p, err := normalizarRepos(30, intPtr(n), 7); err != nil || p.diasSeg != n {
			t.Errorf("segurança %d: %+v, %v; queria aceitar", n, p, err)
		}
	}
}

// SEG-50: média e prazo seguem a mesma faixa (0 = padrão); antes o negativo virava o padrão e o enorme passava.
func TestNormalizarReposRecusaMediaEPrazoForaDoIntervalo(t *testing.T) {
	for _, n := range []int{-7, -1, 366, 1_000_000_000} {
		for campo, params := range map[string][2]int{"dias_media": {n, 7}, "prazo_padrao": {30, n}} {
			_, err := normalizarRepos(params[0], nil, params[1])
			if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindInvalid || e.Fields[campo] == "" || len(e.Fields) != 1 {
				t.Errorf("%s %d: %v, queria erro de validação só nesse campo", campo, n, err)
			}
		}
	}
	for _, n := range []int{1, 365} {
		if p, err := normalizarRepos(n, nil, n); err != nil || p.diasMedia != n || p.prazoPadrao != n {
			t.Errorf("média e prazo %d: %+v, %v; queria aceitar", n, p, err)
		}
	}
}

// As portas do service recusam antes de abrir transação: a recusa não depende de banco.
func TestReposicaoServiceRecusaSegurancaNegativaSemBanco(t *testing.T) {
	ctx := authctx.With(context.Background(), authctx.Principal{Perms: []string{"*"}})
	s := &Service{}
	if _, err := s.SugestaoReposicao(ctx, FiltroReposicao{DiasSeguranca: -1}); err == nil || !strings.Contains(err.Error(), "0 a 365") {
		t.Errorf("SugestaoReposicao: %v, queria recusa da segurança negativa", err)
	}
	if _, err := s.GerarComprasReposicao(ctx, GerarComprasReposicaoInput{DiasSeguranca: intPtr(-4)}); err == nil || !strings.Contains(err.Error(), "0 a 365") {
		t.Errorf("GerarComprasReposicao: %v, queria recusa da segurança negativa", err)
	}
}

// O ponteiro de entrada não é guardado: mudar o valor depois não muda o resultado.
func TestNormalizarReposCopiaASeguranca(t *testing.T) {
	seg := 5
	p, _ := normalizarRepos(30, &seg, 7)
	seg = 99
	if p.diasSeg != 5 {
		t.Fatalf("diasSeg = %d, queria 5", p.diasSeg)
	}
}
