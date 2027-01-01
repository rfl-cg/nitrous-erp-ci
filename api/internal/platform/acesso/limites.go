package acesso

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Resolução dos limites de valor (PERM-08, docs/modulos/permissoes-v2.md §5.4 «Limite» e §10). Função pura: recebe as linhas da tabela
// `limites`, os grupos da pessoa e a loja e devolve o limite efetivo com a origem. Nada de banco aqui (limites_leitura.go lê e chama).
//
//	limite_pessoa(k)  = o ajuste da pessoa, se tem (substitui; pode ser menor que o do grupo)
//	                  = o grupo mais generoso entre os grupos papel e complemento que definem k
//	                  = o padrão da loja, senão o da empresa, se nenhum grupo define
//	                  = sem limite, se nada define
//	limite_efetivo(k) = o mais restritivo entre limite_pessoa e os tetos da loja, da empresa e dos grupos de restrição
//
// «Mais generoso» e «mais restritivo» dependem da direção da chave: em `max` (desconto, valor, prazo) o maior é mais permissivo; em `min`
// (preço mínimo, entrada mínima) o menor é. Tudo é calculado num «espaço de permissividade» onde maior é sempre mais permissivo (o valor
// de uma chave `min` entra com o sinal trocado) e «sem limite» é infinito: o `max` e o `min` ficam iguais para as duas direções, e a
// propriedade P5 («o efetivo nunca passa do teto») vale por construção.
//
// Cada limite tem duas faixas: «livre até L» e «com aprovação até T»; acima de T é negado. Os dois lados combinam componente a componente.

// Papéis de uma linha de limite (limites.papel_regra).
const (
	PapelValor  = "valor"  // o limite de quem o recebe (pessoa, grupo papel ou complemento)
	PapelPadrao = "padrao" // vale quando nenhum grupo da pessoa define a chave (empresa, loja)
	PapelTeto   = "teto"   // corta tudo que vem de baixo (empresa, loja, grupo de restrição)
)

// Sujeitos de uma linha de limite (limites.sujeito_tipo).
const (
	SujeitoEmpresa = "empresa"
	SujeitoLoja    = "loja"
	SujeitoGrupo   = "grupo"
	SujeitoUsuario = "usuario"
)

// LinhaLimite é uma linha da tabela `limites`.
type LinhaLimite struct {
	ID          uuid.UUID
	SujeitoTipo string
	SujeitoID   uuid.UUID
	Chave       string
	Papel       string
	Livre, Teto *decimal.Decimal
	Niveis      json.RawMessage
	Legado      bool // origem «legado»: o espelho do cadastro antigo
	// Chaves de conjunto (tabelas, formas): o que é permitido livre e o que é permitido com aprovação. ListaLivre nula = tudo livre.
	ListaLivre, ListaAprovacao []uuid.UUID
}

// FonteLimite diz de onde veio um número do limite efetivo.
type FonteLimite struct {
	Tipo   string    `json:"tipo" enum:"usuario,grupo,loja,empresa,compat,nenhuma" doc:"Quem definiu: a pessoa, um grupo, a loja, a empresa, a regra atual (compat) ou nenhuma origem (sem limite)"`
	Papel  string    `json:"papel,omitempty" enum:"valor,padrao,teto" doc:"valor (do próprio sujeito), padrao (vale quando ninguém abaixo define) ou teto (corta)"`
	ID     uuid.UUID `json:"id,omitempty"`
	Nome   string    `json:"nome,omitempty"`
	Legado bool      `json:"legado,omitempty" doc:"A linha é o espelho do cadastro antigo (desconto máximo do funcionário, alçada)"`
}

// LimiteEfetivo é o limite que vale para uma pessoa numa chave.
type LimiteEfetivo struct {
	Chave      string           `json:"chave"`
	Direcao    DirecaoLimite    `json:"direcao" enum:"max,min"`
	Livre      *decimal.Decimal `json:"-"`
	Teto       *decimal.Decimal `json:"-"`
	FonteLivre FonteLimite      `json:"fonte_livre"`
	FonteTeto  FonteLimite      `json:"fonte_teto"`
	// CortadoPor é o teto (loja, empresa ou grupo de restrição) que baixou o valor da pessoa; nulo quando nenhum teto cortou.
	CortadoPor *FonteLimite    `json:"cortado_por,omitempty"`
	Niveis     json.RawMessage `json:"niveis,omitempty"`
}

// SemLimite diz se nenhuma faixa limita (livre e teto vazios): qualquer valor é livre.
func (e LimiteEfetivo) SemLimite() bool { return e.Livre == nil && e.Teto == nil }

// EntradaLimite é o que a resolução precisa saber da pessoa.
type EntradaLimite struct {
	Usuario uuid.UUID
	Empresa uuid.UUID
	Loja    uuid.UUID // uuid.Nil = sem loja (só valem os níveis de empresa, grupo e pessoa)
	Grupos  []GrupoCamada
	Linhas  []LinhaLimite
}

// ---- espaço de permissividade ----

type perm struct {
	inf bool // sem limite
	v   decimal.Decimal
}

func emPerm(d DirecaoLimite, v *decimal.Decimal) perm {
	if v == nil {
		return perm{inf: true}
	}
	if d == DirecaoMin {
		return perm{v: v.Neg()}
	}
	return perm{v: *v}
}

func (p perm) valor(d DirecaoLimite) *decimal.Decimal {
	if p.inf {
		return nil
	}
	v := p.v
	if d == DirecaoMin {
		v = v.Neg()
	}
	return &v
}

// comparar: <0 se p é mais restritivo que q, 0 se iguais, >0 se p é mais permissivo.
func (p perm) comparar(q perm) int {
	switch {
	case p.inf && q.inf:
		return 0
	case p.inf:
		return 1
	case q.inf:
		return -1
	}
	return p.v.Cmp(q.v)
}

// ---- resolução ----

type candidato struct {
	l, t   perm
	fl, ft FonteLimite
	niveis json.RawMessage
}

func fonteDe(tipo, papel string, id uuid.UUID, nome string, legado bool) FonteLimite {
	return FonteLimite{Tipo: tipo, Papel: papel, ID: id, Nome: nome, Legado: legado}
}

// ResolverLimite resolve a chave para a pessoa (função pura, determinística: não depende da ordem das linhas nem dos grupos, P2).
func ResolverLimite(e EntradaLimite, info ChaveLimite) LimiteEfetivo {
	d := info.Direcao
	if d == "" {
		d = DirecaoMax
	}
	grupos := slices.Clone(e.Grupos)
	slices.SortFunc(grupos, func(a, b GrupoCamada) int {
		return cmp.Or(strings.Compare(a.Nome, b.Nome), strings.Compare(a.ID.String(), b.ID.String()))
	})
	var linhas []LinhaLimite
	for _, r := range e.Linhas {
		if r.Chave == info.Chave {
			linhas = append(linhas, r)
		}
	}
	slices.SortFunc(linhas, func(a, b LinhaLimite) int { // a escolha em empate não depende da ordem de leitura
		return cmp.Or(strings.Compare(a.SujeitoTipo, b.SujeitoTipo), strings.Compare(a.SujeitoID.String(), b.SujeitoID.String()), strings.Compare(a.Papel, b.Papel))
	})
	de := func(r LinhaLimite, f func(string) FonteLimite) candidato {
		return candidato{l: emPerm(d, r.Livre), t: emPerm(d, r.Teto), fl: f(r.Papel), ft: f(r.Papel), niveis: r.Niveis}
	}
	achar := func(sujeito string, id uuid.UUID, papel string) (LinhaLimite, bool) {
		for _, r := range linhas {
			if r.SujeitoTipo == sujeito && r.SujeitoID == id && r.Papel == papel {
				return r, true
			}
		}
		return LinhaLimite{}, false
	}

	// 1. o limite da pessoa
	var ef candidato
	achou := false
	if r, ok := achar(SujeitoUsuario, e.Usuario, PapelValor); ok {
		ef, achou = de(r, func(p string) FonteLimite { return fonteDe("usuario", p, e.Usuario, "", r.Legado) }), true
	}
	if !achou { // o grupo mais generoso, componente a componente
		for _, g := range grupos {
			if g.Tipo == TipoRestricao {
				continue
			}
			r, ok := achar(SujeitoGrupo, g.ID, PapelValor)
			if !ok {
				continue
			}
			c := de(r, func(p string) FonteLimite { return fonteDe("grupo", p, g.ID, g.Nome, r.Legado) })
			if !achou {
				ef, achou = c, true
				continue
			}
			if c.l.comparar(ef.l) > 0 {
				ef.l, ef.fl, ef.niveis = c.l, c.fl, c.niveis
			}
			if c.t.comparar(ef.t) > 0 {
				ef.t, ef.ft = c.t, c.ft
			}
		}
	}
	if !achou && e.Loja != uuid.Nil { // o padrão da loja vale mais que o da empresa
		if r, ok := achar(SujeitoLoja, e.Loja, PapelPadrao); ok {
			ef, achou = de(r, func(p string) FonteLimite { return fonteDe("loja", p, e.Loja, "", r.Legado) }), true
		}
	}
	if !achou {
		if r, ok := achar(SujeitoEmpresa, e.Empresa, PapelPadrao); ok {
			ef, achou = de(r, func(p string) FonteLimite { return fonteDe("empresa", p, e.Empresa, "", r.Legado) }), true
		}
	}
	if !achou {
		sem := FonteLimite{Tipo: "nenhuma"}
		ef = candidato{l: perm{inf: true}, t: perm{inf: true}, fl: sem, ft: sem}
	}

	// 2. os tetos: cada um só pode baixar
	var cortado *FonteLimite
	cortar := func(r LinhaLimite, f FonteLimite) {
		c := candidato{l: emPerm(d, r.Livre), t: emPerm(d, r.Teto)}
		if c.l.comparar(ef.l) < 0 {
			ef.l, ef.fl = c.l, f
			cortado = &f
		}
		if c.t.comparar(ef.t) < 0 {
			ef.t, ef.ft = c.t, f
			cortado = &f
		}
	}
	if e.Loja != uuid.Nil {
		if r, ok := achar(SujeitoLoja, e.Loja, PapelTeto); ok {
			cortar(r, fonteDe("loja", PapelTeto, e.Loja, "", r.Legado))
		}
	}
	if r, ok := achar(SujeitoEmpresa, e.Empresa, PapelTeto); ok {
		cortar(r, fonteDe("empresa", PapelTeto, e.Empresa, "", r.Legado))
	}
	for _, g := range grupos {
		if g.Tipo != TipoRestricao {
			continue
		}
		if r, ok := achar(SujeitoGrupo, g.ID, PapelTeto); ok {
			cortar(r, fonteDe("grupo", PapelTeto, g.ID, g.Nome, r.Legado))
		}
	}
	// 3. o livre nunca passa do teto (faixas invertidas na entrada viram o teto)
	if ef.t.comparar(ef.l) < 0 {
		ef.l, ef.fl = ef.t, ef.ft
	}
	return LimiteEfetivo{Chave: info.Chave, Direcao: d, Livre: ef.l.valor(d), Teto: ef.t.valor(d), FonteLivre: ef.fl, FonteTeto: ef.ft, CortadoPor: cortado, Niveis: ef.niveis}
}

// LimiteLegado monta o limite efetivo «de hoje» a partir de um valor das colunas antigas (desconto máximo do funcionário, alçada): é o que
// vale em compat. livre nulo = sem limite. A direção e o resto vêm do catálogo.
func LimiteLegado(chave string, livre, teto *decimal.Decimal) LimiteEfetivo {
	d := DirecaoMax
	if info, ok := InfoLimite(chave); ok && info.Direcao != "" {
		d = info.Direcao
	}
	f := FonteLimite{Tipo: "compat", Nome: "Regra atual"}
	if livre == nil && teto == nil {
		f = FonteLimite{Tipo: "nenhuma"}
	}
	return LimiteEfetivo{Chave: chave, Direcao: d, Livre: livre, Teto: teto, FonteLivre: f, FonteTeto: f}
}

// Faixa onde um valor cai no limite.
type FaixaLimite string

const (
	FaixaLivre     FaixaLimite = "livre"
	FaixaAprovacao FaixaLimite = "aprovacao" // passou do livre e não do teto: precisa de aprovação (hoje, o código de gerente)
	FaixaNegado    FaixaLimite = "negado"    // passou do teto
)

// Classificar diz em que faixa cai o valor. Nas chaves «exclusivas» (alçada) o valor igual ao limite já pede aprovação.
func (e LimiteEfetivo) Classificar(v decimal.Decimal) FaixaLimite {
	d := e.Direcao
	if d == "" {
		d = DirecaoMax
	}
	exclusivo := false
	if info, ok := InfoLimite(e.Chave); ok {
		exclusivo = info.Exclusivo
	}
	s := emPerm(d, &v)
	if t := emPerm(d, e.Teto); !t.inf && s.comparar(t) > 0 {
		return FaixaNegado
	}
	l := emPerm(d, e.Livre)
	if l.inf {
		return FaixaLivre
	}
	if c := s.comparar(l); c < 0 || c == 0 && !exclusivo {
		return FaixaLivre
	}
	return FaixaAprovacao
}

// MaisRestritivoQue diz se este limite é mais restritivo que o outro em algum lado (livre ou teto) e, de outro lado, se é mais permissivo
// em algum: o modo sombra compara o novo com a regra atual por aqui.
func (e LimiteEfetivo) MaisRestritivoQue(o LimiteEfetivo) (restritivo, permissivo bool) {
	d := e.Direcao
	if d == "" {
		d = DirecaoMax
	}
	for _, par := range [][2]*decimal.Decimal{{e.Livre, o.Livre}, {e.Teto, o.Teto}} {
		switch c := emPerm(d, par[0]).comparar(emPerm(d, par[1])); {
		case c < 0:
			restritivo = true
		case c > 0:
			permissivo = true
		}
	}
	return restritivo, permissivo
}

// ValidarFaixa confere os números de uma linha de limite contra a chave: negativo, percentual acima de 100 e faixas invertidas (o teto
// precisa ser pelo menos tão permissivo quanto o livre: maior em `max`, menor em `min`). Os de micro-dólares (gasto de IA) são inteiros e
// sem faixa de aprovação (§23.13). Devolve a mensagem do campo, ou vazio se serve.
func ValidarFaixa(info ChaveLimite, livre, teto *decimal.Decimal) (campo, msg string) {
	for _, p := range []struct {
		campo string
		v     *decimal.Decimal
	}{{"livre_ate", livre}, {"teto", teto}} {
		switch {
		case p.v == nil:
		case p.v.IsNegative():
			return p.campo, "Informe um valor maior ou igual a zero."
		case info.Unidade == "%" && p.v.GreaterThan(decimal.NewFromInt(100)):
			return p.campo, "Informe um percentual entre 0 e 100."
		case p.v.GreaterThanOrEqual(decimal.New(1, 12)): // numeric(16,4)
			return p.campo, "Valor grande demais."
		case info.Unidade == UnidadeMicroUSD && !p.v.IsInteger():
			return p.campo, "Informe micro-dólares inteiros."
		}
	}
	if info.Unidade == UnidadeMicroUSD && livre != nil && teto != nil && !livre.Equal(*teto) {
		return "teto", "Este limite não tem faixa de aprovação: informe um único valor."
	}
	if livre == nil || teto == nil {
		return "", ""
	}
	if info.Direcao == DirecaoMin && teto.GreaterThan(*livre) {
		return "teto", "O teto precisa ser menor ou igual ao valor livre (nesta regra, quanto menor, mais permissivo)."
	}
	if info.Direcao != DirecaoMin && teto.LessThan(*livre) {
		return "teto", "O teto precisa ser maior ou igual ao valor livre."
	}
	return "", ""
}
