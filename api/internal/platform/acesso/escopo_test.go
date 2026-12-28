package acesso

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
)

func TestResolverNivelAlgebra(t *testing.T) {
	r := func(suj, op string, n Nivel, papel string) RegraEscopo { return RegraEscopo{suj, op, n, papel} }
	casos := []struct {
		nome    string
		regras  []RegraEscopo
		op      Operacao
		padrao  Nivel
		esperar Nivel
	}{
		{"sem regra vale o padrão compat", nil, OpVer, NivelLoja, NivelLoja},
		{"grupo concede proprio", []RegraEscopo{r("grupo", "*", NivelProprio, "concede")}, OpVer, NivelLoja, NivelProprio},
		{"grupo e pessoa somam: o mais amplo", []RegraEscopo{r("grupo", "*", NivelProprio, "concede"), r("usuario", "*", NivelEquipe, "concede")}, OpVer, NivelLoja, NivelEquipe},
		{"padrão da empresa só vale sem grupo nem pessoa", []RegraEscopo{r("empresa", "*", NivelProprio, "concede")}, OpVer, NivelLoja, NivelProprio},
		{"grupo vence o padrão da empresa", []RegraEscopo{r("empresa", "*", NivelProprio, "concede"), r("grupo", "*", NivelEmpresa, "concede")}, OpVer, NivelLoja, NivelEmpresa},
		{"teto da empresa corta o grupo", []RegraEscopo{r("grupo", "*", NivelEmpresa, "concede"), r("empresa", "*", NivelEquipe, "teto")}, OpVer, NivelLoja, NivelEquipe},
		{"teto da pessoa baixa mesmo sem concessão", []RegraEscopo{r("usuario", "*", NivelProprio, "teto")}, OpVer, NivelLoja, NivelProprio},
		{"vários tetos: o mais estreito", []RegraEscopo{r("empresa", "*", NivelEquipe, "teto"), r("grupo", "*", NivelProprio, "teto")}, OpVer, NivelLoja, NivelProprio},
		{"teto acima do concedido não sobe", []RegraEscopo{r("grupo", "*", NivelProprio, "concede"), r("empresa", "*", NivelEmpresa, "teto")}, OpVer, NivelLoja, NivelProprio},
		{"editar herda ver", []RegraEscopo{r("grupo", "ver", NivelProprio, "concede")}, OpEditar, NivelLoja, NivelProprio},
		{"editar mais estreito que ver", []RegraEscopo{r("grupo", "ver", NivelEquipe, "concede"), r("grupo", "editar", NivelProprio, "concede")}, OpEditar, NivelLoja, NivelProprio},
		{"editar nunca passa de ver", []RegraEscopo{r("grupo", "ver", NivelProprio, "concede"), r("grupo", "editar", NivelEmpresa, "concede")}, OpEditar, NivelLoja, NivelProprio},
		{"a linha da operação vence o coringa", []RegraEscopo{r("grupo", "*", NivelProprio, "concede"), r("grupo", "excluir", NivelNada, "concede")}, OpExcluir, NivelLoja, NivelNada},
		{"operar vale como editar", []RegraEscopo{r("grupo", "editar", NivelProprio, "concede"), r("grupo", "ver", NivelLoja, "concede")}, OpOperar, NivelLoja, NivelProprio},
		{"ver ignora a linha de editar", []RegraEscopo{r("grupo", "editar", NivelProprio, "concede")}, OpVer, NivelLoja, NivelLoja},
		{"nada concedido fecha tudo", []RegraEscopo{r("grupo", "*", NivelNada, "concede")}, OpVer, NivelLoja, NivelNada},
	}
	for _, c := range casos {
		if got := ResolverNivel(c.regras, c.op, c.padrao); got != c.esperar {
			t.Errorf("%s: nível %s, esperava %s", c.nome, got, c.esperar)
		}
	}
}

// O resultado não depende da ordem em que o banco devolve as linhas.
func TestResolverNivelIndependeDaOrdem(t *testing.T) {
	regras := []RegraEscopo{
		{"grupo", "*", NivelProprio, "concede"}, {"usuario", "ver", NivelEquipe, "concede"}, {"empresa", "*", NivelEquipe, "teto"}, {"grupo", "editar", NivelProprio, "concede"},
	}
	want := ResolverNivel(regras, OpVer, NivelLoja)
	for i := 0; i < len(regras); i++ {
		girado := append(append([]RegraEscopo(nil), regras[i:]...), regras[:i]...)
		if got := ResolverNivel(girado, OpVer, NivelLoja); got != want {
			t.Fatalf("rotação %d: %s, esperava %s", i, got, want)
		}
	}
}

func TestNivelDoTexto(t *testing.T) {
	for _, n := range []Nivel{NivelNada, NivelProprio, NivelEquipe, NivelLoja, NivelEmpresa} {
		if got, ok := NivelDoTexto(n.String()); !ok || got != n {
			t.Errorf("%s: %v %v", n, got, ok)
		}
	}
	if _, ok := NivelDoTexto("tudo"); ok {
		t.Error("texto desconhecido não pode virar nível")
	}
}

func TestPredicadoNeutroNaoGeraSQL(t *testing.T) {
	c := db.NovasCondicoes("a.deleted_at IS NULL")
	Neutro(DomVendas).Aplicar(c, "p")
	if len(c.Onde) != 1 || len(c.Args) != 0 {
		t.Fatalf("neutro acrescentou condição: %v %v", c.Onde, c.Args)
	}
}

func TestPredicadoSQLPorDominio(t *testing.T) {
	f, u := uuid.New(), uuid.New()
	for _, d := range DominiosComEscopo() {
		pr := Predicado{dom: d, nivel: NivelProprio, restrito: true, funcs: []uuid.UUID{f}, users: []uuid.UUID{u}}
		c := db.NovasCondicoes("1=1")
		pr.Aplicar(c, "x")
		// só o que o domínio usa vira argumento (um `$n` sem uso faz o Postgres recusar a consulta)
		dono, _ := DonoDe(d)
		esperados := 2
		if dono.usa == usaFuncs || dono.usa == usaUsers {
			esperados = 1
		}
		if len(c.Args) != esperados {
			t.Fatalf("%s: esperava %d argumento(s), veio %d", d, esperados, len(c.Args))
		}
		sql := c.Onde[len(c.Onde)-1]
		for i := 1; i <= esperados; i++ {
			if !strings.Contains(sql, "$"+strconv.Itoa(i)) {
				t.Fatalf("%s: o argumento $%d não entrou no SQL: %s", d, i, sql)
			}
		}
		if strings.Contains(sql, "%!") || strings.Contains(sql, "$"+strconv.Itoa(esperados+1)) {
			t.Fatalf("%s: SQL mal montado: %s", d, sql)
		}
		if !strings.Contains(sql, "x.") {
			t.Fatalf("%s: o alias não entrou: %s", d, sql)
		}
	}
	// o dono do cliente e do pedido é o vendedor (índice (tenant_id, vendedor_id)); a devolução e a conta a receber herdam do pedido
	pr := Predicado{dom: DomDevolucoes, restrito: true, funcs: []uuid.UUID{f}, users: []uuid.UUID{u}}
	if s := pr.SQL("d", func(any) string { return "$9" }); !strings.Contains(s, "pedidos esc_o") || !strings.Contains(s, "d.pedido_id") {
		t.Fatalf("devolução não herda o dono do pedido: %s", s)
	}
	pr.dom = DomReceber
	if s := pr.SQL("l", func(any) string { return "$9" }); !strings.Contains(s, "l.origem_id") || !strings.Contains(s, "esc_c.vendedor_id") {
		t.Fatalf("conta a receber sem as duas origens: %s", s)
	}
}

func TestPredicadoNadaEPessoaSemDono(t *testing.T) {
	pr := Predicado{dom: DomClientes, nivel: NivelNada, restrito: true}
	if s := pr.SQL("p", func(any) string { return "$1" }); s != "FALSE" {
		t.Fatalf("nada: %q", s)
	}
	// pessoa sem funcionário e sem usuário alcançável: nada passa
	pr = Predicado{dom: DomVendas, nivel: NivelProprio, restrito: true, funcs: []uuid.UUID{}, users: []uuid.UUID{}}
	if s := pr.SQL("p", func(any) string { return "$1" }); s != "FALSE" {
		t.Fatalf("sem dono: %q", s)
	}
}

// Sem principal, contador, modo compatível ou domínio sem dono: neutro, sem tocar o banco (tx nil não pode ser usado).
func TestEscopoNeutroSemBanco(t *testing.T) {
	user := uuid.New()
	base := authctx.Principal{TenantID: uuid.New(), UserID: user, Tipo: "usuario", Perms: []string{"*"}}
	casos := map[string]context.Context{
		"sem principal": context.Background(),
		"modo compat":   authctx.With(context.Background(), base),
		"contador":      authctx.With(context.Background(), authctx.Principal{TenantID: uuid.New(), ContadorID: uuid.New(), Tipo: "contador", AcessoModos: map[string]string{"*": "ativo"}}),
		"sem dono":      authctx.With(context.Background(), authctx.Principal{TenantID: uuid.New(), Tipo: "usuario", AcessoModos: map[string]string{"*": "ativo"}}),
		"módulo em compat": authctx.With(context.Background(), func() authctx.Principal {
			p := base
			p.AcessoModos = map[string]string{"vendas": "compat", "financeiro": "ativo"}
			return p
		}()),
		"modo ativo, outro módulo": authctx.With(context.Background(), func() authctx.Principal {
			p := base
			p.AcessoModos = map[string]string{"financeiro": "ativo"}
			return p
		}()),
	}
	for nome, ctx := range casos {
		pr, err := Escopo(ctx, nil, DomVendas, OpVer)
		if err != nil || pr.Restrito() {
			t.Errorf("%s: restrito=%v err=%v", nome, pr.Restrito(), err)
		}
	}
	if pr, err := Escopo(authctx.With(context.Background(), base), nil, Dominio("sem_dono"), OpVer); err != nil || pr.Restrito() {
		t.Errorf("domínio sem dono: %v %v", pr.Restrito(), err)
	}
	ForcarCompat(true)
	defer ForcarCompat(false)
	p := base
	p.AcessoModos = map[string]string{"*": "ativo"}
	if pr, err := Escopo(authctx.With(context.Background(), p), nil, DomVendas, OpVer); err != nil || pr.Restrito() {
		t.Errorf("forçar compat: %v %v", pr.Restrito(), err)
	}
}

func TestDonosCobremOsDominiosDoSpec(t *testing.T) {
	for _, d := range DominiosComEscopo() {
		x, ok := DonoDe(d)
		if !ok || x.Tabela == "" || x.Rotulo == "" || x.Modulo == "" || x.sql == nil {
			t.Errorf("%s: dono incompleto: %+v", d, x)
		}
		// §9.2: o padrão compat é o que a tela fazia. Os domínios que já eram «só os meus» sem a permissão ampla (regra 11) não mudam.
		r, ok := regraLegada(d, OpVer)
		if !ok {
			t.Errorf("%s: sem regra legada", d)
			continue
		}
		quer := NivelLoja
		switch d {
		case DomComissoes, DomMetas, DomAgenda, DomVisitas, DomCarteiraCRM:
			quer = NivelProprio
		}
		if r.Padrao != quer {
			t.Errorf("%s: o padrão compat é %s, esperava %s (regra 11)", d, r.Padrao, quer)
		}
	}
}

func TestPredicadoAnexarANumeraDepoisDosArgumentos(t *testing.T) {
	p := Predicado{restrito: true, dom: DomClientes, funcs: []uuid.UUID{uuid.New()}, users: []uuid.UUID{uuid.New()}}
	sql, args := p.AnexarA([]any{"a", "b"}, "p")
	if len(args) != 4 || !strings.Contains(sql, "$3") || !strings.Contains(sql, "$4") || strings.Contains(sql, "$1") {
		t.Fatalf("o predicado deveria usar $3 e $4: %q %v", sql, args)
	}
	if sql, args := (Predicado{}).AnexarA([]any{"a"}, "p"); sql != "" || len(args) != 1 {
		t.Fatalf("o neutro não muda nada: %q %v", sql, args)
	}
}

// PERM-06: o predicado de cada domínio novo usa a coluna certa do §9.1 e só os arrays que o domínio usa.
func TestPredicadoDominiosRestantes(t *testing.T) {
	f, u := uuid.New(), uuid.New()
	casos := []struct {
		dom   Dominio
		alias string
		tem   []string
		nao   []string
	}{
		{DomComissoes, "p", []string{"p.vendedor_id = ANY($1::uuid[])"}, []string{"created_by"}},
		{DomMetas, "m", []string{"m.vendedor_id = ANY($1::uuid[])"}, nil},
		{DomAgenda, "i", []string{"i.dono_id = ANY($1::uuid[])"}, []string{"vendedor_id"}},
		{DomEntregas, "e", []string{"e.entregador_id = ANY($1::uuid[])"}, nil},
		{DomVisitas, "r", []string{"r.vendedor_id = ANY($1::uuid[])"}, nil},
		{DomProspeccao, "x", []string{"x.vendedor_id = ANY($1::uuid[])", "x.criado_por = ANY($2::uuid[])"}, nil},
		{DomCarteiraCRM, "p", []string{"p.vendedor_id = ANY($1::uuid[])", "rotas_visita_paradas", "esc_r.cancelada_em IS NULL"}, []string{"$2"}},
		{DomCompras, "c", []string{"c.created_by = ANY($1::uuid[])"}, []string{"vendedor_id"}},
		{DomCotacoes, "c", []string{"c.created_by = ANY($1::uuid[])"}, nil},
	}
	for _, c := range casos {
		pr := Predicado{dom: c.dom, nivel: NivelProprio, restrito: true, funcs: []uuid.UUID{f}, users: []uuid.UUID{u}}
		cond := db.NovasCondicoes()
		pr.Aplicar(cond, c.alias)
		sql := strings.Join(cond.Onde, " ")
		for _, quer := range c.tem {
			if !strings.Contains(sql, quer) {
				t.Errorf("%s: faltou %q em %s", c.dom, quer, sql)
			}
		}
		for _, nao := range c.nao {
			if strings.Contains(sql, nao) {
				t.Errorf("%s: não devia ter %q em %s", c.dom, nao, sql)
			}
		}
	}
}

// Fora do modo ativo, os domínios que já eram «só os meus» continuam cortando exatamente como o `SoProprio` de antes; sem corte, neutro.
func TestEscopoCompatDosDominiosLegados(t *testing.T) {
	user := uuid.New()
	semAmplas := authctx.Principal{TenantID: uuid.New(), UserID: user, Tipo: "usuario", Perms: []string{"vendas.comissoes.ver"}}
	comAmplas := semAmplas
	comAmplas.Perms = []string{"vendas.comissoes.ver", "vendas.comissoes.todos", "agenda.equipe.ver", "rotas.ver", "vendas.entregas.excluir"}
	for _, d := range []Dominio{DomComissoes, DomMetas, DomAgenda, DomVisitas, DomCarteiraCRM} {
		if pr, err := Escopo(authctx.With(context.Background(), comAmplas), nil, d, OpVer); err != nil || pr.Restrito() {
			t.Errorf("%s com a permissão ampla: restrito=%v err=%v", d, pr.Restrito(), err)
		}
	}
	if pr, err := Escopo(authctx.With(context.Background(), comAmplas), nil, DomEntregas, OpOperar); err != nil || pr.Restrito() {
		t.Errorf("entregas/operar com vendas.entregas.excluir: restrito=%v err=%v", pr.Restrito(), err)
	}
	// a lista de entregas nunca foi restrita
	if pr, err := Escopo(authctx.With(context.Background(), semAmplas), nil, DomEntregas, OpVer); err != nil || pr.Restrito() {
		t.Errorf("entregas/ver: restrito=%v err=%v", pr.Restrito(), err)
	}
	for _, d := range []Dominio{DomProspeccao, DomCompras, DomCotacoes} {
		if pr, err := Escopo(authctx.With(context.Background(), semAmplas), nil, d, OpVer); err != nil || pr.Restrito() {
			t.Errorf("%s coletivo hoje: restrito=%v err=%v", d, pr.Restrito(), err)
		}
	}
}

func TestPredicadoPermiteDono(t *testing.T) {
	f, u, outro := uuid.New(), uuid.New(), uuid.New()
	pr := Predicado{dom: DomEntregas, nivel: NivelProprio, restrito: true, funcs: []uuid.UUID{f}, users: []uuid.UUID{u}}
	if !pr.PermiteFuncionario(f) || pr.PermiteFuncionario(outro) || !pr.PermiteUsuario(u) || pr.PermiteUsuario(outro) {
		t.Fatal("o predicado restrito só deixa passar os donos que alcança")
	}
	if !Neutro(DomEntregas).PermiteFuncionario(outro) || !Neutro(DomEntregas).PermiteUsuario(outro) {
		t.Fatal("o neutro deixa passar todos")
	}
}
