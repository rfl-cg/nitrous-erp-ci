package acesso

import (
	"slices"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

// PERM-20 (permissoes-v2.md §16): regras de sessão por grupo (limite de sessões simultâneas e aparelho confiável). Aqui fica só a decisão,
// sem banco: o iam lê as linhas, pergunta e aplica. Como o resto da v2, a regra só vale com o módulo «config» em «ativo»; em «sombra»
// calcula e registra a diferença sem aplicar; em «compat» (o padrão) nada é lido.

// moduloSessoes é o módulo de acesso_config que liga as regras de sessão.
const moduloSessoes = "config"

// AcaoSessoes é a ação sob a qual a sombra registra as divergências de sessão.
const AcaoSessoes Acao = "config.sessoes"

// Motivos das divergências de sessão na sombra.
const (
	MotivoSombraLimiteSessoes = "sombra.limite_de_sessoes"
	MotivoSombraAparelho      = "sombra.aparelho_nao_confiavel"
)

// PoliticaSessao é a regra de sessão de um grupo (ou a combinação delas). O zero não limita nada.
type PoliticaSessao struct {
	Max            int  // sessões simultâneas; 0 = sem limite
	Recusar        bool // no limite, recusar a entrada nova em vez de encerrar a sessão mais parada
	ExigeConfiavel bool // aparelho não confiável entra em somente leitura
	ConfiarCom2FA  bool // a própria pessoa pode confiar no aparelho com o código da verificação em duas etapas
}

// Restringe diz se a regra muda alguma coisa.
func (p PoliticaSessao) Restringe() bool { return p.Max > 0 || p.ExigeConfiavel }

// CombinarSessoes junta as regras dos grupos da pessoa na mais dura: o menor limite (recusar vence entre os empatados), aparelho confiável
// se algum grupo exige, e a confirmação pela própria pessoa só se todos os que exigem a permitem.
func CombinarSessoes(ps []PoliticaSessao) PoliticaSessao {
	var out PoliticaSessao
	proibiu := false
	for _, p := range ps {
		switch {
		case p.Max <= 0:
		case out.Max == 0 || p.Max < out.Max:
			out.Max, out.Recusar = p.Max, p.Recusar
		case p.Max == out.Max:
			out.Recusar = out.Recusar || p.Recusar
		}
		if p.ExigeConfiavel {
			out.ExigeConfiavel = true
			proibiu = proibiu || !p.ConfiarCom2FA
		}
	}
	out.ConfiarCom2FA = out.ExigeConfiavel && !proibiu
	return out
}

// ModoSessoes é o modo das regras de sessão na empresa, a partir de acesso_config.modo.
func ModoSessoes(modos map[string]string) Modo {
	return modoDoPrincipal(authctx.Principal{AcessoModos: modos}, moduloSessoes)
}

// SessaoAberta é uma sessão que já existe na hora de uma entrada nova.
type SessaoAberta struct {
	Familia       uuid.UUID
	MesmoAparelho bool // nasceu no aparelho que está entrando: é substituída antes das outras
}

// DecisaoEntrada é o que fazer com uma entrada nova.
type DecisaoEntrada struct {
	Recusar  bool
	Encerrar []uuid.UUID // sessões a encerrar para a nova caber
	Restrita bool        // a sessão nasce em somente leitura
}

// DecidirEntrada aplica a regra a uma entrada. abertas vem da mais parada para a mais recente. O administrador total (dono) nunca é recusado
// nem fica em somente leitura: nenhuma regra de sessão pode trancar a conta que a desfaz; no limite dele, a sessão mais parada sai.
func DecidirEntrada(p PoliticaSessao, dono, confiavel bool, abertas []SessaoAberta) DecisaoEntrada {
	d := DecisaoEntrada{Restrita: SessaoRestrita(p, dono, confiavel)}
	excesso := len(abertas) - p.Max + 1
	if p.Max <= 0 || excesso <= 0 {
		return d
	}
	ordem := slices.Clone(abertas)
	slices.SortStableFunc(ordem, func(a, b SessaoAberta) int {
		switch {
		case a.MesmoAparelho == b.MesmoAparelho:
			return 0
		case a.MesmoAparelho:
			return -1
		}
		return 1
	})
	for _, s := range ordem[:excesso] {
		if !s.MesmoAparelho && p.Recusar && !dono {
			return DecisaoEntrada{Recusar: true}
		}
		d.Encerrar = append(d.Encerrar, s.Familia)
	}
	return d
}

// SessaoRestrita diz se a sessão (na entrada ou na renovação) fica em somente leitura.
func SessaoRestrita(p PoliticaSessao, dono, confiavel bool) bool {
	return p.ExigeConfiavel && !dono && !confiavel
}

// RegistrarSombraSessao guarda na sombra que a configuração nova teria feito diferente da compat numa entrada.
func RegistrarSombraSessao(tenant, usuario uuid.UUID, motivo string) {
	registrarDivergencia(authctx.Principal{TenantID: tenant, UserID: usuario, Tipo: "usuario"}, moduloSessoes, AcaoSessoes, true, false, motivo)
}
