package acesso

import (
	"context"
	"testing"

	"nitrous/api/internal/platform/authctx"
)

// Combinações de permissões que as seis áreas consultavam; cada expressão antiga é reproduzida literalmente (o `!Has(...)` de
// cada tela), e o catálogo de domínios precisa dar a mesma resposta.
func TestEscoposLegadosIdenticos(t *testing.T) {
	todas := []string{"vendas.comissoes.todos", "vendas.metas.editar", "agenda.equipe.ver", "vendas.entregas.excluir", "rotas.ver", "rotas.editar", "rotas.visitar", "vendas.entregas.ver"}
	casos := []struct {
		dom       Dominio
		op        Operacao
		soProprio func(can func(string) bool) bool // a expressão que a tela escrevia antes
	}{
		{DomComissoes, OpVer, func(can func(string) bool) bool { return !can("vendas.comissoes.todos") }},
		{DomMetas, OpVer, func(can func(string) bool) bool { return !can("vendas.comissoes.todos") && !can("vendas.metas.editar") }},
		{DomAgenda, OpVer, func(can func(string) bool) bool { return !can("agenda.equipe.ver") }},
		{DomEntregas, OpOperar, func(can func(string) bool) bool { return !can("vendas.entregas.excluir") }},
		{DomEntregas, OpVer, func(func(string) bool) bool { return false }},
		{DomVisitas, OpVer, func(can func(string) bool) bool { return !can("rotas.ver") }},
		{DomCarteiraCRM, OpVer, func(can func(string) bool) bool { return !(can("rotas.ver") || can("rotas.editar")) }},
	}
	// todos os subconjuntos das permissões consultadas, mais os curingas e o vazio
	var conjuntos [][]string
	for m := 0; m < 1<<len(todas); m++ {
		var c []string
		for i, a := range todas {
			if m&(1<<i) != 0 {
				c = append(c, a)
			}
		}
		conjuntos = append(conjuntos, c)
	}
	conjuntos = append(conjuntos, []string{"*"}, []string{"vendas.*"}, []string{"rotas.*"}, []string{"agenda.*"}, nil)
	for _, perms := range conjuntos {
		p := authctx.Principal{Perms: perms, Tipo: "usuario"}
		for _, c := range casos {
			want := c.soProprio(p.Can)
			ctx := authctx.With(context.Background(), p)
			got := SoProprio(ctx, c.dom, c.op)
			if got != want {
				t.Fatalf("%s/%s perms=%v: catálogo soProprio=%v, tela antiga=%v", c.dom, c.op, perms, got, want)
			}
			if n := NivelLegado(p, c.dom, c.op); (n < NivelLoja) != want {
				t.Fatalf("%s/%s perms=%v: NivelLegado=%s", c.dom, c.op, perms, n)
			}
		}
	}
}

// Sem principal ninguém enxerga nada (nível nada), e o legado `!Has` dava «só próprio»; domínio fora do catálogo também é nada.
func TestEscoposLegadosSemPrincipalEDesconhecido(t *testing.T) {
	if n := NivelDe(context.Background(), DomComissoes, OpVer); n != NivelNada {
		t.Fatalf("sem principal: %s", n)
	}
	if !SoProprio(context.Background(), DomComissoes, OpVer) {
		t.Fatal("sem principal tem de valer «só próprio» (o !Has de antes)")
	}
	p := authctx.Principal{Perms: []string{"*"}, Tipo: "usuario"}
	if n := NivelLegado(p, Dominio("inexistente"), OpVer); n != NivelNada {
		t.Fatalf("domínio fora do catálogo: %s", n)
	}
	if n := NivelLegado(p, DomEntregas, OpVer); n != NivelLoja {
		t.Fatalf("lista de entregas não é restrita: %s", n)
	}
}

// Toda permissão ampla do catálogo existe no catálogo de permissões do projeto (o init do perms registra; aqui só confere o formato).
func TestRegrasLegadasBemFormadas(t *testing.T) {
	vistos := map[string]bool{}
	for _, r := range RegrasLegadas() {
		k := string(r.Dominio) + "/" + string(r.Op)
		if vistos[k] {
			t.Errorf("regra repetida %s", k)
		}
		vistos[k] = true
		if r.Texto == "" || r.Padrao > r.Amplo {
			t.Errorf("regra incompleta ou incoerente: %+v", r)
		}
	}
}
