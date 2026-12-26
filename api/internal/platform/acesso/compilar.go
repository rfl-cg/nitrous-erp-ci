package acesso

import (
	"slices"
	"strings"

	"nitrous/api/internal/platform/acesso/casar"
)

// conjunto é uma lista de concessões (ou de negações) compilada: consulta O(1) para a chave exata, lista curta para os curingas.
// A mesma regra do authctx.Principal.Can: «*» cobre tudo, «x.*» cobre o que começa por «x.», o resto só a chave igual.
type conjunto struct {
	tudo     bool                // «*»
	exatas   map[string]struct{} // sem curinga
	prefixos []string            // «cadastros.*» → «cadastros.»
}

func novoConjunto(chaves []string) conjunto {
	s := conjunto{exatas: make(map[string]struct{}, len(chaves))}
	for _, g := range chaves {
		if g == "*" {
			s.tudo = true
		}
		s.exatas[g] = struct{}{}
		if pre, ok := casar.Prefixo(g); ok {
			s.prefixos = append(s.prefixos, pre)
		}
	}
	return s
}

// cobre devolve a regra do conjunto que cobre a ação, ou vazio.
func (s conjunto) cobre(acao string) string {
	if s.tudo {
		return "*"
	}
	if _, ok := s.exatas[acao]; ok {
		return acao
	}
	for _, pre := range s.prefixos {
		if strings.HasPrefix(acao, pre) {
			return pre + "*"
		}
	}
	return ""
}

// tem é cobre sem montar o texto da regra (caminho quente, sem alocação).
func (s conjunto) tem(acao string) bool {
	if s.tudo {
		return true
	}
	if _, ok := s.exatas[acao]; ok {
		return true
	}
	for _, pre := range s.prefixos {
		if strings.HasPrefix(acao, pre) {
			return true
		}
	}
	return false
}

// Compilada é a política pronta para decidir. É imutável depois de criada e pode ser compartilhada entre requisições.
type Compilada struct {
	PerfilIA *PerfilIA
	conjunto // as concessões
	// nega são as chaves exatas que as camadas novas negam apesar da concessão (PERM-22); nil na empresa em compat, que paga só um teste de nil.
	nega      map[string]struct{}
	negaFonte []string // a lista que originou nega (confere se o principal ainda é o mesmo)
	origem    string
	fonte     []string // a lista que originou a compilação (confere se o principal ainda é o mesmo)
	pv, av    int64
	modos     map[string]Modo // só os módulos fora do compat; nil na empresa que nunca mexeu (caminho quente: um teste de nil)
}

// Compilar transforma a política crua na compilada: «*» concede tudo, «x.*» concede o que começa por «x.», o resto só a chave exata.
func Compilar(p Politica) *Compilada {
	c := &Compilada{conjunto: novoConjunto(p.Concessoes), origem: p.origem(), fonte: slices.Clip(p.Concessoes), pv: p.PoliticaVersao, av: p.AcessoVersao, modos: p.Modos}
	if len(p.Nega) > 0 {
		c.negaFonte = slices.Clip(p.Nega)
		c.nega = make(map[string]struct{}, len(p.Nega))
		for _, k := range p.Nega {
			c.nega[k] = struct{}{}
		}
	}
	return c
}

// negada diz se uma camada nova nega a ação por cima da concessão.
func (c *Compilada) negada(acao string) bool {
	if c.nega == nil {
		return false
	}
	_, n := c.nega[acao]
	return n
}

// concede devolve a concessão que cobre a ação (e não foi negada pelas camadas novas), ou vazio.
func (c *Compilada) concede(acao string) string {
	if c.negada(acao) {
		return ""
	}
	return c.cobre(acao)
}

// pode é concede sem montar o texto da regra (caminho quente, sem alocação).
func (c *Compilada) pode(acao string) bool {
	return c.tem(acao) && !c.negada(acao)
}

// Concessoes devolve a lista original (a projeção «ações concedidas» de authctx.Principal.Perms). Não altere o resultado.
func (c *Compilada) Concessoes() []string { return c.fonte }

// Versoes devolve as versões de política com que foi compilada.
func (c *Compilada) Versoes() (politica, acesso int64) { return c.pv, c.av }
