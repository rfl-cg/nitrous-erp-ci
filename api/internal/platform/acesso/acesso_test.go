package acesso

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

func grupoGrande(n int) []string {
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, fmt.Sprintf("modulo%d.recurso%d.acao", i%12, i))
	}
	return out
}

// O motor responde exatamente o que o Principal.Can respondia, inclusive nos curingas.
func TestDecidirEquivaleAoLegado(t *testing.T) {
	grupos := [][]string{nil, {}, {"*"}, {"cadastros.*"}, {"cadastros.clientes.ver", "vendas.*", "x.y"}, {"*.*"}, {"."}, {".*"}, {"a.b.*", "a.b.c"}, grupoGrande(60)}
	acoes := []string{"*", "cadastros.*", "cadastros.", "cadastros", "cadastros.clientes.ver", "cadastros.clientes.criar", "vendas.vendas.ver", "vendas.", "x.y", "x.y.z", "a.b", "a.b.c", "a.b.c.d", "", ".", ".x", "modulo1.recurso1.acao", "outro"}
	for _, perms := range grupos {
		p := authctx.Principal{Perms: perms, Tipo: "usuario"}
		c := Compilar(PoliticaDe(p))
		for _, a := range acoes {
			if got, want := c.Pode(a), p.Can(a); got != want {
				t.Errorf("perms=%v acao=%q: motor=%v legado=%v", perms, a, got, want)
			}
			if d := c.Decidir(Pergunta{Acao: Acao(a)}); (d.Efeito == Permitir) != p.Can(a) || len(d.Motivos) != 1 {
				t.Errorf("perms=%v acao=%q: decisão %+v", perms, a, d)
			}
		}
	}
}

func ctxCom(p authctx.Principal) context.Context { return authctx.With(context.Background(), p) }

func TestExigirMensagensDoLegado(t *testing.T) {
	if err := ExigirQualquer(context.Background(), "a"); err == nil || err.Error() != MsgSemLogin {
		t.Fatalf("sem login: %v", err)
	}
	ctx := ctxCom(authctx.Principal{Perms: []string{"b.*"}})
	if err := ExigirQualquer(ctx, "a|b.x"); err != nil {
		t.Fatalf("alternativa: %v", err)
	}
	if err := ExigirQualquer(ctx, "a|c"); err == nil || err.Error() != MsgSemPermissao {
		t.Fatalf("sem permissão: %v", err)
	}
	if _, err := Exigir(ctx, nil, "b.x", Recurso{}); err != nil {
		t.Fatalf("Exigir: %v", err)
	}
	d, err := Exigir(ctx, nil, "c", Recurso{})
	if err == nil || d.Efeito != Negar {
		t.Fatalf("Exigir negado: %v %v", d, err)
	}
	if !TemTodas(ctx, []string{"b.x", "b.y"}) || TemTodas(ctx, []string{"b.x", "c"}) {
		t.Fatal("TemTodas")
	}
}

func TestLegadoForcado(t *testing.T) {
	ctx := ctxCom(authctx.Principal{Perms: []string{"a"}})
	ForcarLegado(true)
	defer ForcarLegado(false)
	if !Pode(ctx, "a") || Pode(ctx, "b") {
		t.Fatal("modo legado")
	}
}

func TestAnexarCompartilhaECache(t *testing.T) {
	LimparCache()
	mk := func() authctx.Principal {
		return authctx.Principal{TenantID: uuid.New(), UserID: uuid.New(), Tipo: "usuario", Perms: []string{"a.*", "b"}, PoliticaVersao: 1, AcessoVersao: 1}
	}
	p := mk()
	q := p
	q.Perms = []string{"a.*", "b"} // outro array, mesmo conteúdo (outra requisição)
	a, b := Anexar(p), Anexar(q)
	if a.Politica != b.Politica {
		t.Fatal("mesma versão deveria reaproveitar a compilada")
	}
	if !TemPerm(b, "a.x") || TemPerm(b, "c") {
		t.Fatal("decisão")
	}
	// lista diferente com as mesmas versões nunca serve a antiga
	r := p
	r.Perms = []string{"c"}
	if !TemPerm(Anexar(r), "c") || TemPerm(Anexar(r), "a.x") {
		t.Fatal("cache serviu lista velha")
	}
	// principal que trocou Perms depois de anexar não usa a compilada antiga
	a.Perms = []string{"z"}
	if TemPerm(a, "a.x") || !TemPerm(a, "z") {
		t.Fatal("compilada de outra lista")
	}
}

func TestLRUExpulsa(t *testing.T) {
	l := novoLRU(3)
	for i := 0; i < 10; i++ {
		l.obter(authctx.Principal{UserID: uuid.New(), Tipo: "usuario", Perms: []string{"a"}})
	}
	if l.ll.Len() != 3 || len(l.m) != 3 {
		t.Fatalf("len=%d m=%d", l.ll.Len(), len(l.m))
	}
}

func TestExplicar(t *testing.T) {
	c := Compilar(Politica{Tipo: "chave_api", Concessoes: []string{"vendas.*"}})
	e := Explicar(context.Background(), c.Decidir(Pergunta{Acao: "vendas.vendas.ver"}))
	if e.DecisaoID == uuid.Nil || e.Efeito != "permitir" || e.Motivos[0].Regra != "vendas.*" || e.Texto == "" {
		t.Fatalf("%+v", e)
	}
	e = Explicar(context.Background(), c.Decidir(Pergunta{Acao: "x.y"}))
	if e.Efeito != "negar" || e.Motivos[0].Codigo != MotivoAusente {
		t.Fatalf("%+v", e)
	}
}

func BenchmarkDecidir(b *testing.B) {
	c := Compilar(Politica{Concessoes: grupoGrande(250)})
	q := Pergunta{Acao: "modulo3.recurso99.acao"}
	b.ReportAllocs()
	for b.Loop() {
		c.Decidir(q)
	}
}

func BenchmarkPodeCuringa(b *testing.B) {
	c := Compilar(Politica{Concessoes: []string{"cadastros.*", "vendas.*", "estoque.*"}})
	b.ReportAllocs()
	for b.Loop() {
		c.Pode("vendas.vendas.criar")
	}
}

func BenchmarkLegadoCan(b *testing.B) {
	p := authctx.Principal{Perms: grupoGrande(250)}
	b.ReportAllocs()
	for b.Loop() {
		p.Can("modulo3.recurso99.acao")
	}
}

func BenchmarkCompilar(b *testing.B) {
	p := Politica{Concessoes: grupoGrande(250)}
	b.ReportAllocs()
	for b.Loop() {
		Compilar(p)
	}
}

// Caminho quente de uma requisição: anexar (cache) + 5 decisões pelo ctx.
func BenchmarkRequisicaoComCache(b *testing.B) {
	LimparCache()
	base := authctx.Principal{TenantID: uuid.New(), UserID: uuid.New(), Tipo: "usuario", PoliticaVersao: 3, AcessoVersao: 2}
	perms := grupoGrande(120)
	b.ReportAllocs()
	for b.Loop() {
		p := base
		p.Perms = append([]string(nil), perms...) // a consulta de sessão devolve um slice novo a cada requisição
		ctx := authctx.With(context.Background(), Anexar(p))
		for range 5 {
			_ = ExigirQualquer(ctx, "modulo1.recurso1.acao")
		}
	}
}

func BenchmarkPrincipalMontadoAMao(b *testing.B) {
	ctx := ctxCom(authctx.Principal{Perms: grupoGrande(25)})
	b.ReportAllocs()
	for b.Loop() {
		_ = ExigirQualquer(ctx, "modulo1.recurso1.acao")
	}
}
