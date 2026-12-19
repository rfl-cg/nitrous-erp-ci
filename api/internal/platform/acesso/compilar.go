package acesso

import (
	"slices"
	"strings"

	"nitrous/api/internal/platform/acesso/casar"
)

// Compilada é a política pronta para decidir: consulta O(1) para a concessão exata, lista curta para os curingas.
// É imutável depois de criada e pode ser compartilhada entre requisições.
type Compilada struct {
	tudo     bool                // concessão «*»
	exatas   map[string]struct{} // concessões sem curinga
	prefixos []string            // «cadastros.*» → «cadastros.» (concede qualquer ação que comece por ele)
	origem   string
	fonte    []string // a lista que originou a compilação (confere se o principal ainda é o mesmo)
	pv, av   int64
	modos    map[string]Modo // só os módulos fora do compat; nil na empresa que nunca mexeu (caminho quente: um teste de nil)
}

// Compilar transforma a política crua na compilada. Mesma regra do authctx.Principal.Can: «*» concede tudo,
// «x.*» concede o que começa por «x.», o resto só a chave exata.
func Compilar(p Politica) *Compilada {
	c := &Compilada{origem: p.origem(), fonte: slices.Clip(p.Concessoes), pv: p.PoliticaVersao, av: p.AcessoVersao, modos: p.Modos,
		exatas: make(map[string]struct{}, len(p.Concessoes))}
	for _, g := range p.Concessoes {
		if g == "*" {
			c.tudo = true
		}
		c.exatas[g] = struct{}{}
		if pre, ok := casar.Prefixo(g); ok {
			c.prefixos = append(c.prefixos, pre)
		}
	}
	return c
}

// concede devolve a concessão que cobre a ação, ou vazio.
func (c *Compilada) concede(acao string) string {
	if c.tudo {
		return "*"
	}
	if _, ok := c.exatas[acao]; ok {
		return acao
	}
	for _, pre := range c.prefixos {
		if strings.HasPrefix(acao, pre) {
			return pre + "*"
		}
	}
	return ""
}

// pode é concede sem montar o texto da regra (caminho quente, sem alocação).
func (c *Compilada) pode(acao string) bool {
	if c.tudo {
		return true
	}
	if _, ok := c.exatas[acao]; ok {
		return true
	}
	for _, pre := range c.prefixos {
		if strings.HasPrefix(acao, pre) {
			return true
		}
	}
	return false
}

// Concessoes devolve a lista original (a projeção «ações concedidas» de authctx.Principal.Perms). Não altere o resultado.
func (c *Compilada) Concessoes() []string { return c.fonte }

// Versoes devolve as versões de política com que foi compilada.
func (c *Compilada) Versoes() (politica, acesso int64) { return c.pv, c.av }
