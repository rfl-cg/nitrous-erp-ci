package acesso

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Contexto por grupo (PERM-21, permissoes-v2.md §15): horário, rede e canal avaliados a cada requisição, depois do horário e dos IPs que a
// pessoa já tem no cadastro (esses cortes continuam valendo, por cima). Aqui só a decisão, sem banco: o iam lê os grupos e as redes e pergunta.
// Só vale com o módulo «config» em «ativo» (ModoSessoes); em outro modo nada é lido nem aplicado.

// Códigos de recusa do contexto (a recusa usa `contexto_negado` com o motivo; o horário mantém a mensagem de hoje).
const (
	ContextoHorario = "contexto.horario"
	ContextoRede    = "contexto.rede"
	ContextoCanal   = "contexto.canal"
)

// CanalMCP é o canal dos agentes de IA (chave de API, OAuth); CanalWeb é todo o resto.
const (
	CanalMCP = "mcp"
	CanalWeb = "web"
)

// ContextoGrupo é o contexto configurado num grupo. O zero não restringe nada.
type ContextoGrupo struct {
	Apps              []string `json:"apps,omitempty" maxItems:"1" doc:"Somente o Modo vendedor (campo), ou vazio para todos os aplicativos"`
	Acoes             []string `json:"acoes,omitempty" maxItems:"100" doc:"Restringir horário, rede e canal apenas nestas ações. Vazio: aplica-se a toda a sessão."`
	SoRedeLoja        bool     `json:"so_rede_loja,omitempty"`
	Grade             string   `json:"grade,omitempty" doc:"Grade 7×48 (336 caracteres 0/1) em que o grupo pode acessar; vazio: sem restrição de horário"`
	SoRedesConhecidas bool     `json:"so_redes_conhecidas,omitempty" doc:"Acesso apenas a partir de uma rede conhecida da empresa"`
	NegaCanais        []string `json:"nega_canais,omitempty" maxItems:"4" doc:"Canais negados ao grupo: «mcp» (sem agentes de IA)"`
}

// Vazio diz se o contexto não restringe nada.
func (c ContextoGrupo) Vazio() bool {
	return len(c.Apps) == 0 && !c.SoRedeLoja && c.Grade == "" && !c.SoRedesConhecidas && len(c.NegaCanais) == 0
}

// Requisicao é o que se sabe da requisição.
type Requisicao struct {
	GradePropria bool
	RedeLoja     bool
	Quando       time.Time // no fuso da empresa
	IP           string
	Canal        string
	// Integracao é a chave de API (PERM-30, §23.1): servidor que roda 24 h, sem o horário nem a rede da pessoa; só o canal e o modo vendedor valem.
	Integracao bool
}

// DecisaoContexto é a resposta: Negado vem com o código e o texto para a pessoa.
type DecisaoContexto struct {
	Negado bool
	Codigo string
	Texto  string
}

const (
	faixasGrade = 48
	totalGrade  = 7 * faixasGrade
)

func GradePermite(g string, t time.Time) bool {
	if len(g) != totalGrade {
		return false
	}
	return g[int(t.Weekday())*faixasGrade+(t.Hour()*60+t.Minute())/30] == '1'
}

// DecidirContexto aplica os contextos de todos os grupos da pessoa: o mais restritivo vence (cada grade tem de permitir; qualquer grupo que
// exige rede conhecida exige; qualquer grupo que nega o canal nega). Quem tem acesso total (dono) nunca é cortado pelo contexto de grupo.
func DecidirContexto(grupos []ContextoGrupo, redes []netip.Prefix, r Requisicao, dono bool) DecisaoContexto {
	if dono {
		return DecisaoContexto{}
	}
	exigeRede := false
	for _, g := range grupos {
		if r.Integracao {
			if slices.Contains(g.NegaCanais, r.Canal) {
				return DecisaoContexto{true, ContextoCanal, "Este canal não está liberado para o seu grupo de acesso."}
			}
			continue
		}
		if g.SoRedeLoja && !r.RedeLoja {
			return DecisaoContexto{true, ContextoRede, "Seu grupo permite acesso apenas pela rede da loja atual."}
		}
		if g.Grade != "" && !GradePermite(g.Grade, r.Quando) {
			return DecisaoContexto{true, ContextoHorario, "Seu acesso não é permitido neste dia ou horário."}
		}
		if slices.Contains(g.NegaCanais, r.Canal) {
			return DecisaoContexto{true, ContextoCanal, "Este canal não está liberado para o seu grupo de acesso."}
		}
		exigeRede = exigeRede || g.SoRedesConhecidas
	}
	if exigeRede && !IPEmRedes(redes, r.IP) {
		return DecisaoContexto{true, ContextoRede, "Seu grupo permite acesso apenas por uma rede conhecida da empresa."}
	}
	return DecisaoContexto{}
}

// IPEmRedes diz se o IP cai em alguma das redes (IP sem endereço válido nunca cai).
func IPEmRedes(redes []netip.Prefix, remoto string) bool {
	if h, _, err := net.SplitHostPort(remoto); err == nil {
		remoto = h
	}
	ip, err := netip.ParseAddr(remoto)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	for _, p := range redes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// ParseRedes converte CIDRs e IPs soltos em prefixos; o segundo valor lista os textos inválidos.
func ParseRedes(textos []string) (ok []netip.Prefix, invalidos []string) {
	for _, t := range textos {
		if p, err := netip.ParsePrefix(t); err == nil {
			ok = append(ok, p.Masked())
		} else if a, err := netip.ParseAddr(t); err == nil {
			a = a.Unmap()
			ok = append(ok, netip.PrefixFrom(a, a.BitLen()))
		} else {
			invalidos = append(invalidos, t)
		}
	}
	return ok, invalidos
}

// ContextoCompilado integra a projeção versionada. Apenas a decisão depende de IP, loja, horário e canal de cada requisição.
type ContextoCompilado struct {
	grupos []GrupoCamada
	redes  []netip.Prefix
	lojas  map[uuid.UUID][]netip.Prefix
	Campo  bool
}

func (cam Camadas) Contexto(ctx context.Context, q consultaUma, tenant uuid.UUID) (ContextoCompilado, error) {
	var c ContextoCompilado
	lerRedes := false
	for _, g := range cam.Grupos {
		if g.Principal && slices.Contains(g.Concede, "*") {
			return ContextoCompilado{}, nil
		}
		if g.Contexto.Vazio() {
			continue
		}
		c.grupos = append(c.grupos, g)
		c.Campo = c.Campo || slices.Contains(g.Contexto.Apps, "campo")
		lerRedes = lerRedes || g.Contexto.SoRedesConhecidas || g.Contexto.SoRedeLoja
	}
	if lerRedes {
		// A consulta da sessão também roda como nitrous_sys, sem a RLS do aplicativo.
		var redes []struct {
			Loja  uuid.UUID `json:"loja_id"`
			CIDRs []string  `json:"cidrs"`
		}
		if err := q.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('loja_id',loja_id,'cidrs',cidrs)), '[]'::jsonb)
            FROM redes_conhecidas WHERE tenant_id=$1`, tenant).Scan(&redes); err != nil {
			return c, err
		}
		c.lojas = map[uuid.UUID][]netip.Prefix{}
		for _, rede := range redes {
			ps, _ := ParseRedes(rede.CIDRs)
			if rede.Loja != uuid.Nil { // a rede de uma loja só vale como «rede da loja», nunca como rede da empresa toda
				c.lojas[rede.Loja] = append(c.lojas[rede.Loja], ps...)
			} else {
				c.redes = append(c.redes, ps...)
			}
		}
	}
	return c, nil
}

// ComCanalNegado devolve uma cópia do contexto com o canal negado na sessão toda (PERM-37: canal MCP do perfil de IA unificado com o §15).
func (c ContextoCompilado) ComCanalNegado(canal string) ContextoCompilado {
	cp := c
	cp.grupos = append(slices.Clone(c.grupos), GrupoCamada{
		Tipo:     TipoRestricao,
		Contexto: ContextoGrupo{NegaCanais: []string{canal}},
	})
	return cp
}

// Avaliar separa o veto da sessão dos vetos por ação. A grade pessoal substitui a do papel, nunca a da restrição.
func (c ContextoCompilado) Avaliar(r Requisicao, loja uuid.UUID) (DecisaoContexto, []string) {
	if c.Campo && r.Canal != CanalWeb {
		return DecisaoContexto{true, ContextoCanal, "Este grupo só pode usar o Modo vendedor."}, nil
	}
	var nega []string
	if len(c.lojas) > 0 {
		r.RedeLoja = IPEmRedes(c.lojas[loja], r.IP)
	}
	for _, g := range c.grupos {
		regra := g.Contexto
		if r.GradePropria && g.Tipo == TipoPapel {
			regra.Grade = ""
		}
		d := DecidirContexto([]ContextoGrupo{regra}, c.redes, r, false)
		if !d.Negado {
			continue
		}
		if len(regra.Acoes) == 0 {
			return d, nil
		}
		nega = append(nega, regra.Acoes...)
	}
	slices.Sort(nega)
	return DecisaoContexto{}, slices.Compact(nega)
}
