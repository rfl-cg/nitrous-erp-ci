package acesso

import (
	"slices"

	"github.com/google/uuid"
)

// Avaliação sem efeito (PERM-24 e PERM-29, docs/modulos/permissoes-v2.md §22 e §24.1): o mesmo motor das camadas, aplicado a um estado
// que ainda não vale (um rascunho de política, ou outra pessoa). Tudo aqui é puro: não grava, não consome limite, não cria aprovação.
// O impacto de um rascunho, o simulador e o «comparar» chamam estas funções, então «o simulador disse sim» e «a prévia da publicação disse
// sim» nunca divergem (P8).

// EstadoGrupo é a parte de um grupo que a política publica: o que o motor lê, mais o nome e a descrição que a tela mostra.
type EstadoGrupo struct {
	ID         uuid.UUID `json:"id"`
	Nome       string    `json:"nome"`
	Tipo       TipoGrupo `json:"tipo"`
	Permissoes []string  `json:"permissoes"`
	Negadas    []string  `json:"negadas"`
}

// ComEstados devolve as camadas com os grupos do mapa trocados pelo estado dado (os demais ficam como estão). O grupo principal continua
// principal; a pessoa continua tendo só os grupos que já tinha.
func (c Camadas) ComEstados(estados map[uuid.UUID]EstadoGrupo) Camadas {
	out := Camadas{Ajustes: c.Ajustes, Grupos: make([]GrupoCamada, len(c.Grupos))}
	for i, g := range c.Grupos {
		if e, ok := estados[g.ID]; ok {
			g.Nome, g.Tipo, g.Concede, g.Nega = e.Nome, e.Tipo, e.Permissoes, e.Negadas
		}
		out.Grupos[i] = g
	}
	return out
}

// TemGrupo diz se algum dos grupos da pessoa está no conjunto.
func (c Camadas) TemGrupo(ids map[uuid.UUID]EstadoGrupo) bool {
	for _, g := range c.Grupos {
		if _, ok := ids[g.ID]; ok {
			return true
		}
	}
	return false
}

// Diferenca é o que muda para uma pessoa entre duas configurações: as ações que ela passa a ter e as que perde, pela regra em vigor.
type Diferenca struct {
	Ganha []string `json:"ganha"`
	Perde []string `json:"perde"`
}

// Vazia diz se nada muda.
func (d Diferenca) Vazia() bool { return len(d.Ganha) == 0 && len(d.Perde) == 0 }

// Diferenciar compara duas configurações da mesma pessoa (ou de duas pessoas) ação por ação, pela regra em vigor nos módulos da empresa
// (nova nos «ativo», compat nos demais). Percorre o catálogo e as ações de ajuste de qualquer um dos lados; ordenada e sem repetição.
func Diferenciar(a, b *Efetivas, modos map[string]string) Diferenca {
	universo := append(a.UniversoDeAcoes(), b.UniversoDeAcoes()...)
	slices.Sort(universo)
	universo = slices.Compact(universo)
	d := Diferenca{Ganha: []string{}, Perde: []string{}}
	for _, k := range universo {
		antes, depois := a.EmVigor(k, modos), b.EmVigor(k, modos)
		switch {
		case !antes && depois:
			d.Ganha = append(d.Ganha, k)
		case antes && !depois:
			d.Perde = append(d.Perde, k)
		}
	}
	return d
}

// TextoVeredito explica em pt-BR o veredito das camadas para uma ação (o mesmo texto serve ao «por que fui barrado?» e ao simulador).
func TextoVeredito(acao string, v Veredito) string {
	nome := acao
	if i, ok := Info(Acao(acao)); ok && i.Nome != "" {
		nome = i.Nome + " (" + acao + ")"
	}
	grupo := ""
	if v.Origem.Nome != "" {
		grupo = " «" + v.Origem.Nome + "»"
	}
	switch v.Codigo {
	case MotivoConcedida:
		return "Permitido: " + nome + " vem do grupo" + grupo + " (regra «" + v.Origem.Regra + "»)."
	case MotivoAjusteLiga:
		return "Permitido: " + nome + " foi ativada em um ajuste individual da pessoa."
	case MotivoAjusteDesliga:
		return "Negado: " + nome + " foi desativada em um ajuste individual da pessoa."
	case MotivoNegadaRestricao:
		return "Negado: o grupo de restrição" + grupo + " nega " + nome + " (regra «" + v.Origem.Regra + "»); a restrição vale sobre qualquer concessão."
	case MotivoNegadaGrupo:
		return "Negado: o grupo" + grupo + " nega " + nome + " (regra «" + v.Origem.Regra + "»); apenas um ajuste individual «Ativa» a reverte."
	}
	return "Negado: nenhum grupo da pessoa concede " + nome + "."
}
