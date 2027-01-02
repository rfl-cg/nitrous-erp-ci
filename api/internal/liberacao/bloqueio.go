package liberacao

import (
	"context"
	"log/slog"
	"slices"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

// SAAS-03: quem o bloqueio alcança. Bloqueado = bloqueio ativado E empresa «ativa», sem isenção de limites, sem liberação manual de todos os
// serviços E o serviço fora do plano ou contrato, sem adicional e sem cupom. Cobrança em atraso não bloqueia (regra fora deste pacote).
// Qualquer falha, dado ausente ou serviço desconhecido = liberado.

// servicoCatalogo é um serviço ativo do catálogo, como app_liberacao_empresa() o devolve.
type servicoCatalogo struct {
	Codigo      string  `json:"codigo"`
	Nome        string  `json:"nome"`
	Descricao   string  `json:"descricao"`
	PrecoMensal *string `json:"preco_mensal"`
}

// Motivos pelos quais uma empresa nunca é bloqueada (prévia do console).
const (
	IsentaTeste      = "teste"
	IsentaSituacao   = "situacao"
	IsentaSemLimites = "sem_limites"
	IsentaLiberacao  = "liberacao_manual"
)

// isenta devolve por que a empresa nunca é bloqueada; vazio = as regras de serviço valem para ela.
func (s *Service) isenta(e estado) string {
	switch {
	case e.situacao == "teste":
		return IsentaTeste
	case e.situacao != "ativa":
		return IsentaSituacao
	case e.semLimites:
		return IsentaSemLimites
	case valeLiberacao(e, Todos, "manual", s.Agora()):
		return IsentaLiberacao
	}
	return ""
}

// foraDoPlano são os serviços que o bloqueio recusa para a empresa, na ordem do catálogo: só os que têm alguma ação bloqueável.
func (s *Service) foraDoPlano(ctx context.Context, e estado) []servicoCatalogo {
	if s.isenta(e) != "" {
		return nil
	}
	var out []servicoCatalogo
	for _, c := range e.catalogo {
		if len(doCatalogo.bloqueaveis[c.Codigo]) == 0 {
			continue
		}
		// a cobrança atrasada fica de fora: o que o plano cobre continua coberto
		semAtraso := e
		semAtraso.cobranca = ""
		if ok, motivo := s.decidir(ctx, semAtraso, c.Codigo); !ok && motivo == MotivoForaDoPlano {
			out = append(out, c)
		}
	}
	return out
}

// alcanca diz se o bloqueio vale para este tipo de acesso: pessoa, chave de API e agente. Rotina, contador, suporte e acesso sem empresa não.
func alcanca(p authctx.Principal) bool {
	if p.TenantID == uuid.Nil || p.Suporte != nil {
		return false
	}
	return slices.Contains([]string{"usuario", "chave_api", "oauth"}, p.Tipo)
}

// estadoLigado é o estado da empresa do principal, só quando o bloqueio está ativado; falso também em qualquer falha.
func (s *Service) estadoLigado(ctx context.Context, p authctx.Principal) (estado, bool) {
	s.mu.Lock()
	desligado := s.Agora().Before(s.desligadoAte) || s.Agora().Before(s.falhou[p.TenantID])
	s.mu.Unlock()
	if desligado || !alcanca(p) {
		return estado{}, false
	}
	e, err := s.estado(authctx.With(ctx, authctx.Principal{TenantID: p.TenantID, Nome: "Liberação de serviços", Tipo: tipoSistema, Canal: canalAgendador}))
	if err != nil {
		s.mu.Lock()
		s.falhou[p.TenantID] = s.Agora().Add(validadeCache)
		s.mu.Unlock()
		slog.WarnContext(ctx, "liberacao: estado indisponível, nada é bloqueado", "err", err)
		return estado{}, false
	}
	return e, e.ligado
}

// Aplicar anexa ao principal as permissões que o plano da empresa não cobre. Roda uma vez, na autenticação (HTTP e MCP), fora de transação,
// com o cache de 60 s; o perms.Require só consulta o mapa.
func (s *Service) Aplicar(ctx context.Context, p authctx.Principal) authctx.Principal {
	p.ForaDoPlano = nil
	e, ok := s.estadoLigado(ctx, p)
	if !ok {
		return p
	}
	for _, c := range s.foraDoPlano(ctx, e) {
		if p.ForaDoPlano == nil {
			p.ForaDoPlano = map[string]string{}
		}
		for _, perm := range doCatalogo.bloqueaveis[c.Codigo] {
			p.ForaDoPlano[perm] = c.Nome
		}
	}
	return p
}
