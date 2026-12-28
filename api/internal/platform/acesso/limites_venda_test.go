package acesso

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/authctx"
)

// contaConsultas é um banco falso: conta as consultas e responde vazio. Serve para provar o custo de ler os limites (PERM-09 não pode
// deixar a gravação mais lenta: nada em compat, duas consultas com o módulo ligado, qualquer que seja o número de chaves).
type contaConsultas struct{ n int }

type linhasVazias struct{ pgx.Rows }

func (linhasVazias) Next() bool { return false }
func (linhasVazias) Err() error { return nil }
func (linhasVazias) Close()     {}

type linhaCamadas struct{}

func (linhaCamadas) Scan(dest ...any) error { *dest[0].(*[]byte) = []byte("{}"); return nil }

func (c *contaConsultas) Query(context.Context, string, ...any) (pgx.Rows, error) {
	c.n++
	return linhasVazias{}, nil
}

func (c *contaConsultas) QueryRow(context.Context, string, ...any) pgx.Row {
	c.n++
	return linhaCamadas{}
}

func TestAcessoPERM09CustoEmConsultas(t *testing.T) {
	p := authctx.Principal{TenantID: uuid.New(), UserID: uuid.New(), Tipo: "usuario"}
	var chaves []string
	for _, c := range CatalogoLimites() {
		chaves = append(chaves, c.Chave)
	}
	for _, caso := range []struct {
		modos    map[string]string
		consulta int
	}{{nil, 0}, {map[string]string{"financeiro": "ativo"}, 0}, {map[string]string{"vendas": "ativo"}, 2}, {map[string]string{"vendas": "sombra"}, 2}} {
		q := &contaConsultas{}
		p.AcessoModos = caso.modos
		k := chaves
		if caso.modos["financeiro"] != "" { // chaves de venda não leem nada quando só o financeiro está ligado
			k = []string{LimiteDescontoItem, LimiteFormas, LimitePedidoMinimo}
		}
		if _, err := CarregarLimites(context.Background(), q, p, uuid.Nil, k, time.Now()); err != nil {
			t.Fatal(err)
		}
		if q.n != caso.consulta {
			t.Errorf("modos %v: %d consultas, quer %d", caso.modos, q.n, caso.consulta)
		}
	}
}

func dec9(s string) decimal.Decimal { return decimal.RequireFromString(s) }
func ptr9(s string) *decimal.Decimal {
	d := dec9(s)
	return &d
}

func lim9(chave, livre, teto string) *LimitesDoDocumento {
	info, _ := InfoLimite(chave)
	n := LimiteEfetivo{Chave: chave, Direcao: info.Direcao}
	if livre != "" {
		n.Livre = ptr9(livre)
	}
	if teto != "" {
		n.Teto = ptr9(teto)
	}
	return &LimitesDoDocumento{num: map[string]LimiteEfetivo{chave: n}}
}

func doc9(desc string, dias ...int) DocVenda {
	d := DocVenda{Total: dec9("100"), Linhas: []LinhaDoc{{Qtd: dec9("10"), Preco: dec9("10"), Lista: dec9("10"), Desconto: dec9(desc), Fator: dec9("1"), Custo: dec9("5")}}}
	for i, n := range dias {
		d.Parcelas = append(d.Parcelas, ParcelaDoc{Indice: i, Dias: n, Valor: dec9("50")})
	}
	return d
}

func TestAcessoPERM09IgualdadeEFaixas(t *testing.T) {
	for _, c := range []struct {
		nome  string
		l     *LimitesDoDocumento
		d     DocVenda
		faixa FaixaLimite
	}{
		{"desconto igual ao livre", lim9(LimiteDescontoItem, "5", "10"), doc9("5"), ""},
		{"desconto um centavo acima", lim9(LimiteDescontoItem, "5", "10"), doc9("5.01"), FaixaAprovacao},
		{"desconto acima do teto", lim9(LimiteDescontoItem, "5", "10"), doc9("10.01"), FaixaNegado},
		{"preço custo mais 100% igual", lim9(LimitePrecoMinCusto, "100", ""), doc9("0"), ""},
		{"preço abaixo do custo mais 100%", lim9(LimitePrecoMinCusto, "100", ""), doc9("1"), FaixaAprovacao},
		{"tabela menos 10% igual", lim9(LimitePrecoMinTabelaPct, "10", ""), doc9("10"), ""},
		{"prazo igual", lim9(LimitePrazoMax, "30", ""), doc9("0", 0, 30), ""},
		{"prazo um dia a mais", lim9(LimitePrazoMax, "30", ""), doc9("0", 0, 31), FaixaAprovacao},
		{"prazo médio igual", lim9(LimitePrazoMedio, "15", ""), doc9("0", 0, 30), ""},
		{"entrada igual", lim9(LimiteEntradaMin, "50", ""), doc9("0", 0, 30), ""},
		{"entrada menor", lim9(LimiteEntradaMin, "60", ""), doc9("0", 0, 30), FaixaAprovacao},
		{"entrada não vale à vista", lim9(LimiteEntradaMin, "60", ""), doc9("0", 0), ""},
		{"parcelas iguais", lim9(LimiteParcelasMax, "2", ""), doc9("0", 30, 60), ""},
		{"pedido mínimo igual", lim9(LimitePedidoMinimo, "100", ""), doc9("0"), ""},
		{"pedido abaixo do mínimo", lim9(LimitePedidoMinimo, "100.01", ""), doc9("0"), FaixaAprovacao},
		{"máximo igual", lim9(LimiteValorMaxPedido, "100", ""), doc9("0"), ""},
		{"não pode editar", lim9(LimiteEditarPreco, "0", "0"), DocVenda{Linhas: []LinhaDoc{{Qtd: dec9("1"), Preco: dec9("9"), Lista: dec9("10"), PrecoEditado: true}}}, FaixaNegado},
	} {
		got := c.l.Avaliar(c.d)
		switch {
		case c.faixa == "" && len(got) != 0:
			t.Errorf("%s: não devia exceder, veio %+v", c.nome, got)
		case c.faixa != "" && (len(got) != 1 || got[0].Faixa != c.faixa):
			t.Errorf("%s: quer %s, veio %+v", c.nome, c.faixa, got)
		}
	}
}

// O custo não aparece na mensagem de quem não pode vê-lo.
func TestAcessoPERM09CustoEscondido(t *testing.T) {
	l := lim9(LimitePrecoMinCusto, "200", "")
	d := doc9("0")
	if m := l.Avaliar(d)[0].Msg; m != "Preço abaixo do mínimo permitido para você." {
		t.Errorf("sem ver custo: %q", m)
	}
	d.VeCusto = true
	if m := l.Avaliar(d)[0].Msg; m == "Preço abaixo do mínimo permitido para você." {
		t.Errorf("quem vê custo recebe o piso: %q", m)
	}
}

// Só o que piorou volta numa edição.
func TestAcessoPERM09Piora(t *testing.T) {
	l := lim9(LimiteDescontoItem, "5", "")
	antes := l.Avaliar(doc9("8"))
	if len(Piora(antes, l.Avaliar(doc9("8")))) != 0 || len(Piora(antes, l.Avaliar(doc9("7")))) != 0 {
		t.Error("igual ou melhor não volta")
	}
	if len(Piora(antes, l.Avaliar(doc9("9")))) != 1 {
		t.Error("pior volta")
	}
}

func TestAcessoPERM09Conjuntos(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	empresa, pessoa := uuid.New(), uuid.New()
	g1, g2 := uuid.New(), uuid.New()
	linha := func(sujeito string, id uuid.UUID, papel string, livre, aprov []uuid.UUID) LinhaLimite {
		return LinhaLimite{Chave: LimiteFormas, SujeitoTipo: sujeito, SujeitoID: id, Papel: papel, ListaLivre: livre, ListaAprovacao: aprov}
	}
	e := EntradaLimite{Usuario: pessoa, Empresa: empresa, Grupos: []GrupoCamada{{ID: g1, Nome: "a"}, {ID: g2, Nome: "b"}},
		Linhas: []LinhaLimite{
			linha(SujeitoGrupo, g1, PapelValor, []uuid.UUID{a}, nil),
			linha(SujeitoGrupo, g2, PapelValor, []uuid.UUID{b}, []uuid.UUID{c}),
		}}
	r := ResolverConjunto(e, LimiteFormas)
	for id, faixa := range map[uuid.UUID]FaixaLimite{a: FaixaLivre, b: FaixaLivre, c: FaixaAprovacao, uuid.New(): FaixaNegado} {
		if r.Classificar(id) != faixa {
			t.Errorf("união dos grupos: %s = %s, quer %s", id, r.Classificar(id), faixa)
		}
	}
	e.Linhas = append(e.Linhas, linha(SujeitoEmpresa, empresa, PapelTeto, []uuid.UUID{a}, nil))
	r = ResolverConjunto(e, LimiteFormas)
	if r.Classificar(a) != FaixaLivre || r.Classificar(b) != FaixaNegado || r.Classificar(c) != FaixaNegado {
		t.Errorf("o teto só corta: %+v", r)
	}
	if !ResolverConjunto(EntradaLimite{}, LimiteFormas).SemLimite() {
		t.Error("sem linha, tudo livre")
	}
}
