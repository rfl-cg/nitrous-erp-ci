package acesso

import (
	"math/rand"
	"slices"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

// PERM-22: álgebra das camadas (permissoes-v2.md §5.4) e as propriedades P2, P3 e P4 do §4.6.

var acoes22 = []string{"vendas.vendas.ver", "vendas.vendas.criar", "vendas.vendas.excluir", "vendas.orcamentos.ver", "financeiro.pagar.ver", "financeiro.pagar.criar", "config.grupos", "config.equipes.ver", "cadastros.clientes.ver"}

func grupo22(nome string, tipo TipoGrupo, principal bool, concede, nega []string) GrupoCamada {
	return GrupoCamada{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(nome)), Nome: nome, Tipo: tipo, Principal: principal, Concede: concede, Nega: nega}
}

func catalogo22(t *testing.T) {
	t.Helper()
	antes := Catalogo()
	var acoes []AcaoInfo
	for _, a := range acoes22 {
		acoes = append(acoes, NovaAcao(a, a, "Teste"))
	}
	DefinirCatalogo([]Modulo{{Nome: "Teste", Acoes: acoes}})
	t.Cleanup(func() { DefinirCatalogo(antes) })
}

func TestAcessoPERM22Algebra(t *testing.T) {
	vendedor := grupo22("Vendedor", TipoPapel, true, []string{"vendas.*", "cadastros.clientes.ver"}, nil)
	casos := []struct {
		nome    string
		cam     Camadas
		acao    string
		permite bool
		codigo  string
		origem  string
	}{
		{"só o principal", Camadas{Grupos: []GrupoCamada{vendedor}}, "vendas.vendas.ver", true, MotivoConcedida, "Vendedor"},
		{"nada concede", Camadas{Grupos: []GrupoCamada{vendedor}}, "financeiro.pagar.ver", false, MotivoAusente, ""},
		{"complemento soma", Camadas{Grupos: []GrupoCamada{vendedor, grupo22("Financeiro leitura", TipoComplemento, false, []string{"financeiro.pagar.ver"}, nil)}}, "financeiro.pagar.ver", true, MotivoConcedida, "Financeiro leitura"},
		{"negação de papel vence concessão de outro grupo", Camadas{Grupos: []GrupoCamada{vendedor, grupo22("Sem excluir", TipoPapel, false, nil, []string{"vendas.vendas.excluir"})}}, "vendas.vendas.excluir", false, MotivoNegadaGrupo, "Sem excluir"},
		{"negação com curinga de módulo", Camadas{Grupos: []GrupoCamada{vendedor, grupo22("Sem vendas", TipoPapel, false, nil, []string{"vendas.*"})}}, "vendas.orcamentos.ver", false, MotivoNegadaGrupo, "Sem vendas"},
		{"negação de um módulo não toca em outro", Camadas{Grupos: []GrupoCamada{vendedor, grupo22("Sem financeiro", TipoPapel, false, nil, []string{"financeiro.*"})}}, "vendas.vendas.ver", true, MotivoConcedida, "Vendedor"},
		{"restrição vence", Camadas{Grupos: []GrupoCamada{vendedor, grupo22("Sem excluir", TipoRestricao, false, nil, []string{"vendas.vendas.excluir"})}}, "vendas.vendas.excluir", false, MotivoNegadaRestricao, "Sem excluir"},
		{"restrição ignora as próprias concessões", Camadas{Grupos: []GrupoCamada{vendedor, grupo22("Restr", TipoRestricao, false, []string{"financeiro.pagar.ver"}, nil)}}, "financeiro.pagar.ver", false, MotivoAusente, ""},
		{"ajuste liga concede", Camadas{Grupos: []GrupoCamada{vendedor}, Ajustes: []AjusteCamada{{Acao: "financeiro.pagar.ver", Efeito: AjusteLiga}}}, "financeiro.pagar.ver", true, MotivoAjusteLiga, "Ajuste da pessoa"},
		{"ajuste liga desfaz negação de papel", Camadas{Grupos: []GrupoCamada{vendedor, grupo22("Sem excluir", TipoPapel, false, nil, []string{"vendas.vendas.excluir"})}, Ajustes: []AjusteCamada{{Acao: "vendas.vendas.excluir", Efeito: AjusteLiga}}}, "vendas.vendas.excluir", true, MotivoAjusteLiga, "Ajuste da pessoa"},
		{"ajuste liga não desfaz restrição", Camadas{Grupos: []GrupoCamada{vendedor, grupo22("Sem excluir", TipoRestricao, false, nil, []string{"vendas.vendas.excluir"})}, Ajustes: []AjusteCamada{{Acao: "vendas.vendas.excluir", Efeito: AjusteLiga}}}, "vendas.vendas.excluir", false, MotivoNegadaRestricao, "Sem excluir"},
		{"ajuste desliga nega", Camadas{Grupos: []GrupoCamada{vendedor}, Ajustes: []AjusteCamada{{Acao: "vendas.vendas.ver", Efeito: AjusteDesliga}}}, "vendas.vendas.ver", false, MotivoAjusteDesliga, "Ajuste da pessoa"},
		{"herda: sem ajuste vale o grupo", Camadas{Grupos: []GrupoCamada{vendedor}, Ajustes: []AjusteCamada{{Acao: "vendas.vendas.criar", Efeito: AjusteDesliga}}}, "vendas.vendas.ver", true, MotivoConcedida, "Vendedor"},
		{"«*» nunca é negação", Camadas{Grupos: []GrupoCamada{vendedor, grupo22("Tudo", TipoRestricao, false, nil, []string{"*"})}}, "vendas.vendas.ver", true, MotivoConcedida, "Vendedor"},
		{"«*» como ajuste é ignorado", Camadas{Grupos: []GrupoCamada{vendedor}, Ajustes: []AjusteCamada{{Acao: "*", Efeito: AjusteDesliga}}}, "vendas.vendas.ver", true, MotivoConcedida, "Vendedor"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			v := CompilarCamadas(c.cam).Decidir(c.acao)
			if v.Permitido != c.permite || v.Codigo != c.codigo || v.Origem.Nome != c.origem {
				t.Fatalf("Decidir(%q) = %+v, esperava permitido=%v codigo=%s origem=%q", c.acao, v, c.permite, c.codigo, c.origem)
			}
		})
	}
}

func camadasAleatorias(r *rand.Rand, n int) Camadas {
	pick := func() []string {
		var out []string
		for _, a := range acoes22 {
			if r.Intn(3) == 0 {
				out = append(out, a)
			}
		}
		if r.Intn(5) == 0 {
			out = append(out, "vendas.*")
		}
		return out
	}
	tipos := []TipoGrupo{TipoPapel, TipoComplemento, TipoRestricao}
	var c Camadas
	for i := 0; i < n; i++ {
		tipo := tipos[r.Intn(3)]
		g := grupo22("G"+string(rune('A'+i)), tipo, i == 0 && tipo == TipoPapel, pick(), nil)
		if r.Intn(2) == 0 {
			g.Nega = pick()
		}
		c.Grupos = append(c.Grupos, g)
	}
	for _, a := range acoes22 {
		switch r.Intn(6) {
		case 0:
			c.Ajustes = append(c.Ajustes, AjusteCamada{Acao: a, Efeito: AjusteLiga})
		case 1:
			c.Ajustes = append(c.Ajustes, AjusteCamada{Acao: a, Efeito: AjusteDesliga})
		}
	}
	return c
}

func veredictos(c Camadas) map[string]Veredito {
	e := CompilarCamadas(c)
	out := map[string]Veredito{}
	for _, a := range acoes22 {
		out[a] = e.Decidir(a)
	}
	return out
}

// P2: permutar os grupos e os ajustes não muda a decisão, nem o motivo, nem a origem citada.
func TestAcessoPERM22OrdemDosGruposNaoImporta(t *testing.T) {
	r := rand.New(rand.NewSource(22))
	for i := 0; i < 300; i++ {
		c := camadasAleatorias(r, 2+r.Intn(4))
		base := veredictos(c)
		for j := 0; j < 5; j++ {
			p := Camadas{Grupos: slices.Clone(c.Grupos), Ajustes: slices.Clone(c.Ajustes)}
			r.Shuffle(len(p.Grupos), func(a, b int) { p.Grupos[a], p.Grupos[b] = p.Grupos[b], p.Grupos[a] })
			r.Shuffle(len(p.Ajustes), func(a, b int) { p.Ajustes[a], p.Ajustes[b] = p.Ajustes[b], p.Ajustes[a] })
			for a, v := range veredictos(p) {
				if v != base[a] {
					t.Fatalf("caso %d: a ordem mudou a decisão de %s: %+v × %+v", i, a, v, base[a])
				}
			}
		}
	}
}

// P3: acrescentar uma concessão (grupo complemento só com concessões, ou ajuste «liga») nunca torna uma ação permitida em negada.
func TestAcessoPERM22ConcessaoNuncaRestringe(t *testing.T) {
	r := rand.New(rand.NewSource(23))
	for i := 0; i < 300; i++ {
		c := camadasAleatorias(r, 1+r.Intn(4))
		antes := veredictos(c)
		mais := Camadas{Grupos: append(slices.Clone(c.Grupos), grupo22("Extra", TipoComplemento, false, []string{acoes22[r.Intn(len(acoes22))], "cadastros.clientes.ver"}, nil)), Ajustes: slices.Clone(c.Ajustes)}
		depois := veredictos(mais)
		for a, v := range antes {
			if v.Permitido && !depois[a].Permitido {
				t.Fatalf("caso %d: conceder tirou %s: %+v → %+v", i, a, v, depois[a])
			}
		}
		for _, aj := range []string{acoes22[r.Intn(len(acoes22))]} {
			ligado := Camadas{Grupos: c.Grupos, Ajustes: append(slices.DeleteFunc(slices.Clone(c.Ajustes), func(x AjusteCamada) bool { return x.Acao == aj }), AjusteCamada{Acao: aj, Efeito: AjusteLiga})}
			for a, v := range antes {
				if v.Permitido && !veredictos(ligado)[a].Permitido && a != aj {
					t.Fatalf("caso %d: ligar %s tirou %s", i, aj, a)
				}
			}
		}
	}
}

// P4: a negação de um grupo de restrição vence qualquer concessão e qualquer ajuste; a negação de um papel vence toda concessão (só o ajuste liga a desfaz).
func TestAcessoPERM22NegacaoVence(t *testing.T) {
	r := rand.New(rand.NewSource(24))
	for i := 0; i < 300; i++ {
		c := camadasAleatorias(r, 2+r.Intn(4))
		alvo := acoes22[r.Intn(len(acoes22))]
		restr := grupo22("Restricao final", TipoRestricao, false, nil, []string{alvo})
		com := Camadas{Grupos: append(slices.Clone(c.Grupos), restr, grupo22("Tudo", TipoComplemento, false, []string{"*"}, nil)), Ajustes: append(slices.Clone(c.Ajustes), AjusteCamada{Acao: alvo, Efeito: AjusteLiga})}
		// o ajuste da mesma ação foi duplicado de propósito: o último vence na compilação, e a restrição vence os dois
		if v := CompilarCamadas(com).Decidir(alvo); v.Permitido || v.Codigo != MotivoNegadaRestricao {
			t.Fatalf("caso %d: a restrição deveria vencer %s: %+v", i, alvo, v)
		}
		papel := Camadas{Grupos: append(slices.DeleteFunc(slices.Clone(c.Grupos), func(g GrupoCamada) bool { return g.Tipo == TipoRestricao && slices.Contains(g.Nega, alvo) }), grupo22("Papel que nega", TipoPapel, false, nil, []string{alvo}), grupo22("Tudo", TipoComplemento, false, []string{"*"}, nil))}
		if v := CompilarCamadas(papel).Decidir(alvo); v.Permitido {
			t.Fatalf("caso %d: a negação do papel deveria vencer a concessão de %s: %+v", i, alvo, v)
		}
	}
}

func TestAcessoPERM22ProjecaoPorModo(t *testing.T) {
	catalogo22(t)
	admin := grupo22("Administração", TipoPapel, true, []string{"*"}, nil)
	restr := grupo22("Sem excluir", TipoRestricao, false, nil, []string{"vendas.vendas.excluir"})
	e := CompilarCamadas(Camadas{Grupos: []GrupoCamada{admin, restr}})
	compat := []string{"*"}

	// compat (ou sem modos): nada muda, nada é lido
	if p := e.Projetar(compat, nil); !slices.Equal(p.Perms, compat) || p.Nega != nil || p.Novas != nil {
		t.Fatalf("compat deveria devolver a lista de hoje: %+v", p)
	}
	if p := e.Projetar(compat, map[string]string{"vendas": "compat"}); p.Nega != nil || p.Novas != nil {
		t.Fatalf("módulo em compat: %+v", p)
	}
	// ativo no módulo vendas: o «*» fica (as regras de loja e de dono que olham «*» seguem iguais) e a negação vem como chave exata
	p := e.Projetar(compat, map[string]string{"vendas": "ativo"})
	if !slices.Contains(p.Perms, "*") || !slices.Equal(p.Nega, []string{"vendas.vendas.excluir"}) || p.Novas != nil {
		t.Fatalf("ativo em vendas: %+v", p)
	}
	// ativo só em vendas: a negação não vale em outro módulo (financeiro segue compat)
	e2 := CompilarCamadas(Camadas{Grupos: []GrupoCamada{admin, grupo22("Sem pagar", TipoRestricao, false, nil, []string{"financeiro.pagar.criar", "vendas.vendas.excluir"})}})
	if p := e2.Projetar(compat, map[string]string{"vendas": "ativo"}); !slices.Equal(p.Nega, []string{"vendas.vendas.excluir"}) {
		t.Fatalf("a negação de financeiro não vale com só vendas ativo: %+v", p.Nega)
	}
	// coringa «*» ativo vale em todos os módulos
	if p := e2.Projetar(compat, map[string]string{"*": "ativo"}); !slices.Equal(p.Nega, []string{"financeiro.pagar.criar", "vendas.vendas.excluir"}) {
		t.Fatalf("ativo em todos: %+v", p.Nega)
	}
	// sombra: a decisão em vigor é a compat; Novas leva o que a configuração nova daria
	p = e.Projetar(compat, map[string]string{"*": "sombra"})
	if !slices.Equal(p.Perms, compat) || p.Nega != nil || p.Novas == nil || !slices.Equal(p.Novas.Nega, []string{"vendas.vendas.excluir"}) {
		t.Fatalf("sombra: %+v %+v", p, p.Novas)
	}
}

// Quem só tem o grupo principal não ganha nada pelas camadas novas num módulo ativo; o que o complemento dá entra, e só nele.
func TestAcessoPERM22ProjecaoComplemento(t *testing.T) {
	catalogo22(t)
	vend := grupo22("Vendedor", TipoPapel, true, []string{"vendas.vendas.ver"}, nil)
	comp := grupo22("Pagar", TipoComplemento, false, []string{"financeiro.pagar.ver"}, nil)
	e := CompilarCamadas(Camadas{Grupos: []GrupoCamada{vend, comp}})
	compat := []string{"vendas.vendas.ver"}
	p := e.Projetar(compat, map[string]string{"financeiro": "ativo"})
	pr := authctx.Principal{Perms: p.Perms, PermsNega: p.Nega}
	if !pr.Can("financeiro.pagar.ver") || !pr.Can("vendas.vendas.ver") {
		t.Fatalf("financeiro ativo deveria dar o complemento: %+v", p)
	}
	// vendas em compat e financeiro ativo: o complemento de vendas (se houvesse) não valeria; aqui o que não é do principal e é de vendas fica negado
	e3 := CompilarCamadas(Camadas{Grupos: []GrupoCamada{vend, grupo22("Criar", TipoComplemento, false, []string{"vendas.vendas.criar"}, nil)}})
	p = e3.Projetar(compat, map[string]string{"financeiro": "ativo"})
	pr = authctx.Principal{Perms: p.Perms, PermsNega: p.Nega}
	if pr.Can("vendas.vendas.criar") {
		t.Fatalf("vendas está em compat: o complemento não vale lá: %+v", p)
	}
}

func TestAcessoPERM22CompiladaNegaPorCimaDaConcessao(t *testing.T) {
	p := authctx.Principal{Perms: []string{"*"}, PermsNega: []string{"vendas.vendas.excluir"}, Tipo: "usuario"}
	c := Compilar(PoliticaDe(p))
	if c.Pode("vendas.vendas.excluir") || !c.Pode("vendas.vendas.ver") || !c.Pode("*") {
		t.Fatal("a negação exata vale só para a ação negada; «*» segue")
	}
	if d := c.Decidir(Pergunta{Acao: "vendas.vendas.excluir"}); d.Efeito != Negar || d.Motivos[0].Codigo != MotivoNegada {
		t.Fatalf("decisão: %+v", d)
	}
	if p.Can("vendas.vendas.excluir") || !p.Can("vendas.vendas.ver") {
		t.Fatal("o Can legado também respeita as negações")
	}
	// anti-escalada: quem não tem uma ação não concede o curinga que a cobre, nem ela
	ctx := ctxCom(p)
	if !TemTodas(ctx, []string{"vendas.vendas.ver"}) || TemTodas(ctx, []string{"vendas.vendas.excluir"}) || TemTodas(ctx, []string{"vendas.*"}) || TemTodas(ctx, []string{"*"}) {
		t.Fatal("PodeConceder precisa respeitar as negações, inclusive dentro de curingas")
	}
	// a mesma lista sem negação compila a mesma coisa que antes (o cache não mistura as duas)
	LimparCache()
	sem := authctx.Principal{Perms: []string{"*"}, Tipo: "usuario"}
	if !Compilar(PoliticaDe(sem)).Pode("vendas.vendas.excluir") {
		t.Fatal("sem negação a ação vale")
	}
}

func TestAcessoPERM22VisaoEfetiva(t *testing.T) {
	catalogo22(t)
	vend := grupo22("Vendedor", TipoPapel, true, []string{"vendas.*"}, nil)
	restr := grupo22("Sem excluir", TipoRestricao, false, nil, []string{"vendas.vendas.excluir"})
	e := CompilarCamadas(Camadas{Grupos: []GrupoCamada{vend, restr}, Ajustes: []AjusteCamada{{Acao: "financeiro.pagar.ver", Efeito: AjusteLiga}}})
	linhas := map[string]AcessoLinhaEfetiva{}
	for _, l := range e.Visao(map[string]string{"vendas": "ativo"}) {
		linhas[l.Chave] = l
	}
	if l := linhas["vendas.vendas.excluir"]; !l.Compat || l.Novo || l.EmVigor || l.Codigo != MotivoNegadaRestricao || l.Origem.Nome != "Sem excluir" {
		t.Fatalf("excluir: %+v", l)
	}
	// financeiro está em compat: o ajuste aparece como o que seria (novo) mas não vale ainda
	if l := linhas["financeiro.pagar.ver"]; l.Compat || !l.Novo || l.EmVigor || l.Efeito != AjusteLiga || l.Modo != ModoCompat {
		t.Fatalf("financeiro: %+v", l)
	}
	if l := linhas["vendas.vendas.ver"]; !l.EmVigor || l.Origem.Nome != "Vendedor" {
		t.Fatalf("ver: %+v", l)
	}
}
