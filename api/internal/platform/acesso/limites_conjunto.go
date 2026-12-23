package acesso

import (
	"cmp"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// Limites de conjunto (PERM-09: tabelas de preço e formas de pagamento permitidas). A precedência é a dos limites numéricos (limites.go):
// a pessoa substitui; senão os grupos se somam (união: o mais generoso); senão o padrão da loja, senão o da empresa; senão tudo é livre.
// Os tetos (loja, empresa e grupos de restrição) só cortam (interseção). Cada linha tem duas listas: o que é livre (lista_livre nula =
// tudo) e o que passa só com aprovação (lista_aprovacao). Função pura.

// ConjuntoEfetivo é o que vale para a pessoa numa chave de conjunto.
type ConjuntoEfetivo struct {
	Chave     string
	TudoLivre bool        // sem restrição: qualquer id é livre
	Livre     []uuid.UUID // ids livres (quando TudoLivre é falso)
	TudoAprov bool        // o que não é livre pede aprovação
	Aprovacao []uuid.UUID // ids com aprovação (quando TudoAprov é falso)
}

// SemLimite diz se nada restringe.
func (c ConjuntoEfetivo) SemLimite() bool { return c.TudoLivre }

// Classificar diz em que faixa cai o id.
func (c ConjuntoEfetivo) Classificar(id uuid.UUID) FaixaLimite {
	switch {
	case c.TudoLivre || slices.Contains(c.Livre, id):
		return FaixaLivre
	case c.TudoAprov || slices.Contains(c.Aprovacao, id):
		return FaixaAprovacao
	}
	return FaixaNegado
}

// listas é o par de listas com «tudo» explícito, para a união e a interseção.
type listas struct {
	tudoLivre, tudoTotal bool
	livre, total         map[uuid.UUID]bool
}

func listasDaLinha(r LinhaLimite) listas {
	c := listas{livre: map[uuid.UUID]bool{}, total: map[uuid.UUID]bool{}}
	if r.ListaLivre == nil {
		c.tudoLivre, c.tudoTotal = true, true
		return c
	}
	for _, id := range r.ListaLivre {
		c.livre[id], c.total[id] = true, true
	}
	for _, id := range r.ListaAprovacao {
		c.total[id] = true
	}
	return c
}

func (c *listas) unir(o listas) {
	c.tudoLivre, c.tudoTotal = c.tudoLivre || o.tudoLivre, c.tudoTotal || o.tudoTotal
	for id := range o.livre {
		c.livre[id] = true
	}
	for id := range o.total {
		c.total[id] = true
	}
}

func intersecao(a map[uuid.UUID]bool, tudoA bool, b map[uuid.UUID]bool, tudoB bool) (map[uuid.UUID]bool, bool) {
	switch {
	case tudoA && tudoB:
		return a, true
	case tudoA:
		return b, false
	case tudoB:
		return a, false
	}
	out := map[uuid.UUID]bool{}
	for id := range a {
		if b[id] {
			out[id] = true
		}
	}
	return out, false
}

func (c *listas) cortar(o listas) {
	c.livre, c.tudoLivre = intersecao(c.livre, c.tudoLivre, o.livre, o.tudoLivre)
	c.total, c.tudoTotal = intersecao(c.total, c.tudoTotal, o.total, o.tudoTotal)
}

func ordenados(m map[uuid.UUID]bool) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	slices.SortFunc(out, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	return out
}

// linhasDaPessoa escolhe as linhas «valor»/«padrao» que valem para a pessoa (na precedência dos limites) e as de teto que cortam.
func linhasDaPessoa(e EntradaLimite, chave string) (base, tetos []LinhaLimite) {
	grupos := slices.Clone(e.Grupos)
	slices.SortFunc(grupos, func(a, b GrupoCamada) int {
		return cmp.Or(strings.Compare(a.Nome, b.Nome), strings.Compare(a.ID.String(), b.ID.String()))
	})
	achar := func(sujeito string, id uuid.UUID, papel string) (LinhaLimite, bool) {
		for _, r := range e.Linhas {
			if r.Chave == chave && r.SujeitoTipo == sujeito && r.SujeitoID == id && r.Papel == papel {
				return r, true
			}
		}
		return LinhaLimite{}, false
	}
	if r, ok := achar(SujeitoUsuario, e.Usuario, PapelValor); ok {
		base = []LinhaLimite{r}
	} else {
		for _, g := range grupos {
			if g.Tipo == TipoRestricao {
				continue
			}
			if r, ok := achar(SujeitoGrupo, g.ID, PapelValor); ok {
				base = append(base, r)
			}
		}
	}
	if len(base) == 0 && e.Loja != uuid.Nil {
		if r, ok := achar(SujeitoLoja, e.Loja, PapelPadrao); ok {
			base = []LinhaLimite{r}
		}
	}
	if len(base) == 0 {
		if r, ok := achar(SujeitoEmpresa, e.Empresa, PapelPadrao); ok {
			base = []LinhaLimite{r}
		}
	}
	if e.Loja != uuid.Nil {
		if r, ok := achar(SujeitoLoja, e.Loja, PapelTeto); ok {
			tetos = append(tetos, r)
		}
	}
	if r, ok := achar(SujeitoEmpresa, e.Empresa, PapelTeto); ok {
		tetos = append(tetos, r)
	}
	for _, g := range grupos {
		if g.Tipo != TipoRestricao {
			continue
		}
		if r, ok := achar(SujeitoGrupo, g.ID, PapelTeto); ok {
			tetos = append(tetos, r)
		}
	}
	return base, tetos
}

// ResolverConjunto resolve uma chave de conjunto para a pessoa (não depende da ordem das linhas).
func ResolverConjunto(e EntradaLimite, chave string) ConjuntoEfetivo {
	base, tetos := linhasDaPessoa(e, chave)
	c := listas{tudoLivre: true, tudoTotal: true, livre: map[uuid.UUID]bool{}, total: map[uuid.UUID]bool{}}
	if len(base) > 0 {
		c = listasDaLinha(base[0])
		for _, r := range base[1:] {
			c.unir(listasDaLinha(r))
		}
	}
	for _, r := range tetos {
		c.cortar(listasDaLinha(r))
	}
	return paraConjunto(chave, c)
}

// paraConjunto fecha o resultado: as listas viram o ConjuntoEfetivo (ids livres e, à parte, os que passam só com aprovação).
func paraConjunto(chave string, c listas) ConjuntoEfetivo {
	out := ConjuntoEfetivo{Chave: chave, TudoLivre: c.tudoLivre, TudoAprov: c.tudoTotal && !c.tudoLivre}
	if !c.tudoLivre {
		out.Livre = ordenados(c.livre)
	}
	if !c.tudoLivre && !c.tudoTotal {
		for id := range c.livre {
			delete(c.total, id)
		}
		out.Aprovacao = ordenados(c.total)
	}
	return out
}

// Cortar é a interseção: o que passa pelos dois conjuntos, na pior faixa de cada id (a delegação nunca dá mais do que o delegante tem, PERM-25).
func (c ConjuntoEfetivo) Cortar(o ConjuntoEfetivo) ConjuntoEfetivo {
	a, b := c.listas(), o.listas()
	a.cortar(b)
	return paraConjunto(c.Chave, a)
}

func (c ConjuntoEfetivo) listas() listas {
	l := listas{tudoLivre: c.TudoLivre, tudoTotal: c.TudoLivre || c.TudoAprov, livre: map[uuid.UUID]bool{}, total: map[uuid.UUID]bool{}}
	for _, id := range c.Livre {
		l.livre[id], l.total[id] = true, true
	}
	for _, id := range c.Aprovacao {
		l.total[id] = true
	}
	return l
}

// PisoTabelas são as tabelas que formam o piso «não abaixo da tabela» (vendas.preco_minimo_tabela). Da pessoa vale a mais barata das
// escolhidas (o grupo mais generoso); dos tetos vale a mais cara (o que só corta). Sem linha = sem piso.
type PisoTabelas struct{ Base, Tetos []uuid.UUID }

// ResolverPisoTabelas lê as tabelas do piso para a pessoa.
func ResolverPisoTabelas(e EntradaLimite) PisoTabelas {
	base, tetos := linhasDaPessoa(e, LimitePrecoMinTabela)
	var p PisoTabelas
	ids := func(rs []LinhaLimite) []uuid.UUID {
		m := map[uuid.UUID]bool{}
		for _, r := range rs {
			for _, id := range r.ListaLivre {
				m[id] = true
			}
		}
		return ordenados(m)
	}
	p.Base, p.Tetos = ids(base), ids(tetos)
	return p
}

// Mais junta o piso do delegante ao da pessoa (PERM-25). As tabelas do delegante entram como tetos: o piso fica pelo menos tão alto quanto o
// dele. É conservador (usa a mais cara das tabelas dele, não a mais barata), nunca dá preço menor do que o delegante poderia.
func (p PisoTabelas) Mais(o PisoTabelas) PisoTabelas {
	m := map[uuid.UUID]bool{}
	for _, id := range slices.Concat(p.Tetos, o.Tetos, o.Base) {
		m[id] = true
	}
	p.Tetos = ordenados(m)
	return p
}
