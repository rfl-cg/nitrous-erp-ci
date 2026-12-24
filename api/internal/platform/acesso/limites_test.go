package acesso

import (
	"math/rand"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// PERM-08: resolução dos limites (permissoes-v2.md §5.4 «Limite»), a direção das chaves e a propriedade P5 («o efetivo nunca passa do teto»).

func dec(s string) *decimal.Decimal { d := decimal.RequireFromString(s); return &d }

var (
	empresa8 = uuid.NewSHA1(uuid.NameSpaceOID, []byte("empresa8"))
	loja8    = uuid.NewSHA1(uuid.NameSpaceOID, []byte("loja8"))
	pessoa8  = uuid.NewSHA1(uuid.NameSpaceOID, []byte("pessoa8"))
)

func g8(nome string, tipo TipoGrupo) GrupoCamada {
	return GrupoCamada{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(nome)), Nome: nome, Tipo: tipo}
}

func l8(chave, sujeito string, id uuid.UUID, papel string, livre, teto *decimal.Decimal) LinhaLimite {
	return LinhaLimite{SujeitoTipo: sujeito, SujeitoID: id, Chave: chave, Papel: papel, Livre: livre, Teto: teto}
}

func entrada8(grupos []GrupoCamada, linhas ...LinhaLimite) EntradaLimite {
	return EntradaLimite{Usuario: pessoa8, Empresa: empresa8, Loja: loja8, Grupos: grupos, Linhas: linhas}
}

func texto8(d *decimal.Decimal) string {
	if d == nil {
		return "sem limite"
	}
	return d.String()
}

const desc8 = LimiteDescontoPedido

func TestAcessoPERM08Resolucao(t *testing.T) {
	info, _ := InfoLimite(desc8)
	vend, gerente, restr := g8("Vendedor", TipoPapel), g8("Gerente", TipoComplemento), g8("Estagiário", TipoRestricao)
	casos := []struct {
		nome         string
		e            EntradaLimite
		livre, teto  string
		fonte, corte string
	}{
		{"nada definido: sem limite", entrada8([]GrupoCamada{vend}), "sem limite", "sem limite", "nenhuma", ""},
		{"padrão da empresa", entrada8([]GrupoCamada{vend}, l8(desc8, SujeitoEmpresa, empresa8, PapelPadrao, dec("5"), nil)), "5", "sem limite", "empresa", ""},
		{"o padrão da loja vale mais que o da empresa, mesmo mais folgado", entrada8([]GrupoCamada{vend},
			l8(desc8, SujeitoEmpresa, empresa8, PapelPadrao, dec("5"), nil), l8(desc8, SujeitoLoja, loja8, PapelPadrao, dec("8"), nil)), "8", "sem limite", "loja", ""},
		{"o padrão só vale quando nenhum grupo define", entrada8([]GrupoCamada{vend},
			l8(desc8, SujeitoEmpresa, empresa8, PapelPadrao, dec("5"), nil), l8(desc8, SujeitoGrupo, vend.ID, PapelValor, dec("10"), nil)), "10", "sem limite", "grupo", ""},
		{"o grupo mais generoso, componente a componente", entrada8([]GrupoCamada{vend, gerente},
			l8(desc8, SujeitoGrupo, vend.ID, PapelValor, dec("10"), dec("15")), l8(desc8, SujeitoGrupo, gerente.ID, PapelValor, dec("8"), dec("20"))), "10", "20", "grupo", ""},
		{"o ajuste da pessoa substitui o grupo, e pode ser menor", entrada8([]GrupoCamada{vend},
			l8(desc8, SujeitoGrupo, vend.ID, PapelValor, dec("10"), nil), l8(desc8, SujeitoUsuario, pessoa8, PapelValor, dec("3"), nil)), "3", "sem limite", "usuario", ""},
		{"o teto da empresa corta o grupo", entrada8([]GrupoCamada{vend},
			l8(desc8, SujeitoGrupo, vend.ID, PapelValor, dec("10"), dec("40")), l8(desc8, SujeitoEmpresa, empresa8, PapelTeto, nil, dec("30"))), "10", "30", "grupo", "empresa"},
		{"o teto da loja corta o ajuste da pessoa", entrada8([]GrupoCamada{vend},
			l8(desc8, SujeitoUsuario, pessoa8, PapelValor, dec("25"), nil), l8(desc8, SujeitoLoja, loja8, PapelTeto, dec("20"), nil)), "20", "sem limite", "loja", "loja"},
		{"o grupo de restrição corta; o de papel com linha de teto é ignorado", entrada8([]GrupoCamada{vend, restr},
			l8(desc8, SujeitoGrupo, vend.ID, PapelValor, dec("12"), nil), l8(desc8, SujeitoGrupo, restr.ID, PapelTeto, dec("6"), nil), l8(desc8, SujeitoGrupo, vend.ID, PapelTeto, dec("1"), nil)), "6", "sem limite", "grupo", "grupo"},
		{"linha «valor» de grupo de restrição não conta", entrada8([]GrupoCamada{restr}, l8(desc8, SujeitoGrupo, restr.ID, PapelValor, dec("1"), nil)), "sem limite", "sem limite", "nenhuma", ""},
		{"o padrão de outra loja não vale", entrada8(nil, l8(desc8, SujeitoLoja, uuid.New(), PapelPadrao, dec("2"), nil)), "sem limite", "sem limite", "nenhuma", ""},
		{"teto menor que o livre: o livre vira o teto", entrada8([]GrupoCamada{vend}, l8(desc8, SujeitoGrupo, vend.ID, PapelValor, dec("10"), dec("4"))), "4", "4", "grupo", ""},
		{"linha de outra chave não entra", entrada8([]GrupoCamada{vend}, l8("vendas.parcelas_max", SujeitoGrupo, vend.ID, PapelValor, dec("3"), nil)), "sem limite", "sem limite", "nenhuma", ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ef := ResolverLimite(c.e, info)
			if texto8(ef.Livre) != c.livre || texto8(ef.Teto) != c.teto {
				t.Fatalf("livre=%s teto=%s, esperava %s e %s", texto8(ef.Livre), texto8(ef.Teto), c.livre, c.teto)
			}
			if ef.FonteLivre.Tipo != c.fonte {
				t.Fatalf("fonte do livre %q, esperava %q", ef.FonteLivre.Tipo, c.fonte)
			}
			corte := ""
			if ef.CortadoPor != nil {
				corte = ef.CortadoPor.Tipo
			}
			if corte != c.corte {
				t.Fatalf("cortado por %q, esperava %q", corte, c.corte)
			}
		})
	}
}

// A direção inverte max e min: em «min» (preço mínimo, entrada mínima) o menor é o mais permissivo.
func TestAcessoPERM08Direcao(t *testing.T) {
	info, ok := InfoLimite("vendas.entrada_min_pct")
	if !ok || info.Direcao != DirecaoMin {
		t.Fatalf("vendas.entrada_min_pct deveria ser de direção min: %+v", info)
	}
	a, b := g8("A", TipoPapel), g8("B", TipoPapel)
	const k = "vendas.entrada_min_pct"
	// o grupo mais generoso é o que exige menos entrada
	ef := ResolverLimite(entrada8([]GrupoCamada{a, b}, l8(k, SujeitoGrupo, a.ID, PapelValor, dec("30"), dec("10")), l8(k, SujeitoGrupo, b.ID, PapelValor, dec("20"), dec("15"))), info)
	if texto8(ef.Livre) != "20" || texto8(ef.Teto) != "10" {
		t.Fatalf("grupo mais generoso em min: livre=%s teto=%s", texto8(ef.Livre), texto8(ef.Teto))
	}
	// o teto da empresa corta para o lado restritivo: entrada mínima de 25% não pode ser exigida de menos
	ef = ResolverLimite(entrada8([]GrupoCamada{a}, l8(k, SujeitoGrupo, a.ID, PapelValor, dec("10"), dec("5")), l8(k, SujeitoEmpresa, empresa8, PapelTeto, dec("25"), dec("20"))), info)
	if texto8(ef.Livre) != "25" || texto8(ef.Teto) != "20" {
		t.Fatalf("o teto da empresa em min deveria subir a exigência: livre=%s teto=%s", texto8(ef.Livre), texto8(ef.Teto))
	}
	if ef.CortadoPor == nil || ef.CortadoPor.Tipo != "empresa" {
		t.Fatalf("o corte deveria vir da empresa: %+v", ef.CortadoPor)
	}
	// faixas: entrada livre a partir de 25%, com aprovação a partir de 20%, negada abaixo
	for valor, esperado := range map[string]FaixaLimite{"30": FaixaLivre, "25": FaixaLivre, "22": FaixaAprovacao, "20": FaixaAprovacao, "19.99": FaixaNegado} {
		if f := ef.Classificar(decimal.RequireFromString(valor)); f != esperado {
			t.Errorf("entrada de %s%%: %s, esperava %s", valor, f, esperado)
		}
	}
}

func TestAcessoPERM08Faixas(t *testing.T) {
	desc := LimiteEfetivo{Chave: desc8, Direcao: DirecaoMax, Livre: dec("10"), Teto: dec("20")}
	for valor, esperado := range map[string]FaixaLimite{"0": FaixaLivre, "10": FaixaLivre, "10.01": FaixaAprovacao, "20": FaixaAprovacao, "20.01": FaixaNegado} {
		if f := desc.Classificar(decimal.RequireFromString(valor)); f != esperado {
			t.Errorf("desconto de %s%%: %s, esperava %s", valor, f, esperado)
		}
	}
	// sem teto (o código de gerente de hoje): acima do livre é sempre aprovação, nunca negado
	hoje := LimiteLegado(desc8, dec("10"), nil)
	if f := hoje.Classificar(decimal.RequireFromString("99")); f != FaixaAprovacao {
		t.Errorf("sem teto, 99%% deveria pedir aprovação, deu %s", f)
	}
	if f := LimiteLegado(desc8, nil, nil).Classificar(decimal.RequireFromString("100")); f != FaixaLivre {
		t.Errorf("sem limite, tudo é livre, deu %s", f)
	}
	// alçada: a aprovação começa NO valor do limite (a partir de R$ 5.000, inclusive)
	alcada := LimiteLegado(LimiteAlcadaCompra, dec("5000"), nil)
	for valor, esperado := range map[string]FaixaLimite{"4999.99": FaixaLivre, "5000": FaixaAprovacao, "9000": FaixaAprovacao} {
		if f := alcada.Classificar(decimal.RequireFromString(valor)); f != esperado {
			t.Errorf("compra de R$ %s: %s, esperava %s", valor, f, esperado)
		}
	}
}

// Faixas invertidas são recusadas no cadastro (max: teto >= livre; min: teto <= livre); percentual acima de 100 e negativo também.
func TestAcessoPERM08FaixasInvertidas(t *testing.T) {
	max, _ := InfoLimite(desc8)
	min, _ := InfoLimite("vendas.entrada_min_pct")
	micro, _ := InfoLimite("ia.gasto_dia")
	casos := []struct {
		nome        string
		info        ChaveLimite
		livre, teto *decimal.Decimal
		campo       string
	}{
		{"max invertida", max, dec("20"), dec("10"), "teto"},
		{"min invertida", min, dec("10"), dec("20"), "teto"},
		{"max ok", max, dec("10"), dec("20"), ""},
		{"min ok", min, dec("20"), dec("10"), ""},
		{"iguais valem", max, dec("10"), dec("10"), ""},
		{"só um lado vale", max, nil, dec("10"), ""},
		{"percentual acima de 100", max, dec("101"), nil, "livre_ate"},
		{"negativo", max, nil, dec("-1"), "teto"},
		{"grande demais para a coluna", max, dec("1000000000000"), nil, "livre_ate"},
		{"micro-dólar: um valor só", micro, dec("5000000"), dec("5000000"), ""},
		{"micro-dólar: sem faixa de aprovação", micro, dec("1"), dec("2"), "teto"},
		{"micro-dólar: inteiro", micro, dec("1.5"), nil, "livre_ate"},
	}
	for _, c := range casos {
		if campo, _ := ValidarFaixa(c.info, c.livre, c.teto); campo != c.campo {
			t.Errorf("%s: campo %q, esperava %q", c.nome, campo, c.campo)
		}
	}
}

// P5 (teto vence) e P2 (ordem): para linhas e grupos aleatórios, o efetivo nunca passa de nenhum teto e embaralhar não muda o resultado.
func TestAcessoPERM08PropriedadesP5eP2(t *testing.T) {
	rng := rand.New(rand.NewSource(8))
	valor := func() *decimal.Decimal {
		if rng.Intn(5) == 0 {
			return nil
		}
		d := decimal.NewFromInt(int64(rng.Intn(60)))
		return &d
	}
	for _, chave := range []string{desc8, "vendas.entrada_min_pct", LimiteAlcadaCompra} {
		info, _ := InfoLimite(chave)
		for i := 0; i < 400; i++ {
			grupos := []GrupoCamada{g8("A", TipoPapel), g8("B", TipoComplemento), g8("C", TipoRestricao), g8("D", TipoRestricao)}
			var linhas []LinhaLimite
			for _, g := range grupos {
				p := PapelValor
				if g.Tipo == TipoRestricao {
					p = PapelTeto
				}
				if rng.Intn(2) == 0 {
					linhas = append(linhas, l8(chave, SujeitoGrupo, g.ID, p, valor(), valor()))
				}
			}
			for _, r := range []LinhaLimite{
				l8(chave, SujeitoEmpresa, empresa8, PapelPadrao, valor(), valor()), l8(chave, SujeitoEmpresa, empresa8, PapelTeto, valor(), valor()),
				l8(chave, SujeitoLoja, loja8, PapelPadrao, valor(), valor()), l8(chave, SujeitoLoja, loja8, PapelTeto, valor(), valor()),
				l8(chave, SujeitoUsuario, pessoa8, PapelValor, valor(), valor()),
			} {
				if rng.Intn(2) == 0 {
					linhas = append(linhas, r)
				}
			}
			ef := ResolverLimite(entrada8(grupos, linhas...), info)
			// P5: nenhum teto (linha «teto» aplicável) é ultrapassado, em nenhum dos dois lados
			for _, r := range linhas {
				aplicavel := r.Papel == PapelTeto && (r.SujeitoTipo == SujeitoEmpresa || r.SujeitoTipo == SujeitoLoja ||
					r.SujeitoTipo == SujeitoGrupo && (r.SujeitoID == grupos[2].ID || r.SujeitoID == grupos[3].ID))
				if !aplicavel {
					continue
				}
				for _, par := range [][2]*decimal.Decimal{{ef.Livre, r.Livre}, {ef.Teto, r.Teto}} {
					if emPerm(info.Direcao, par[0]).comparar(emPerm(info.Direcao, par[1])) > 0 {
						t.Fatalf("%s: o efetivo %s passou do teto %s", chave, texto8(par[0]), texto8(par[1]))
					}
				}
			}
			// o livre nunca é mais permissivo que o teto
			if emPerm(info.Direcao, ef.Livre).comparar(emPerm(info.Direcao, ef.Teto)) > 0 {
				t.Fatalf("%s: livre %s mais permissivo que o teto %s", chave, texto8(ef.Livre), texto8(ef.Teto))
			}
			// P2: embaralhar grupos e linhas não muda o número
			rng.Shuffle(len(grupos), func(a, b int) { grupos[a], grupos[b] = grupos[b], grupos[a] })
			rng.Shuffle(len(linhas), func(a, b int) { linhas[a], linhas[b] = linhas[b], linhas[a] })
			outro := ResolverLimite(entrada8(grupos, linhas...), info)
			if texto8(outro.Livre) != texto8(ef.Livre) || texto8(outro.Teto) != texto8(ef.Teto) {
				t.Fatalf("%s: a ordem mudou o resultado: %s/%s contra %s/%s", chave, texto8(ef.Livre), texto8(ef.Teto), texto8(outro.Livre), texto8(outro.Teto))
			}
		}
	}
}

func TestAcessoPERM08Catalogo(t *testing.T) {
	vistas := map[string]bool{}
	for _, c := range CatalogoLimites() {
		if vistas[c.Chave] {
			t.Errorf("chave repetida: %s", c.Chave)
		}
		vistas[c.Chave] = true
		if c.Direcao != DirecaoMax && c.Direcao != DirecaoMin {
			t.Errorf("%s sem direção", c.Chave)
		}
		if c.Aplicada != c.Editavel {
			t.Errorf("%s: toda chave conferida é gravável pelo editor", c.Chave)
		}
		if c.Legado != "" && !c.Aplicada {
			t.Errorf("%s: espelho legado exige chave aplicada", c.Chave)
		}
	}
	for _, k := range []string{LimiteDescontoPedido, LimiteAlcadaVenda, LimiteAlcadaDesconto, LimiteAlcadaCompra, LimiteAlcadaPagamento} {
		if c, ok := InfoLimite(k); !ok || !c.Editavel {
			t.Errorf("%s deveria estar no catálogo e ser editável", k)
		}
	}
	for _, k := range []string{LimitePrecoMinCusto, LimitePrecoMinTabelaPct, LimitePrecoMinTabela} {
		if c, ok := InfoLimite(k); !ok || !c.Editavel {
			t.Errorf("%s: os três pisos de preço (PERM-09) são editáveis", k)
		}
	}
}
