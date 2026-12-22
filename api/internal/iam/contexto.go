package iam

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// A projeção é compartilhada pelo cache. Só a cópia da requisição recebe as negações de contexto.
func (s *Service) conferirContextoDosGrupos(ctx context.Context, c acesso.ContextoCompilado, u *usuarioSessao, loja uuid.UUID, canal string) error {
	modo := acesso.ModoSessoes(u.acessoModos)
	if modo == acesso.ModoCompat {
		return nil
	}
	d, nega := c.Avaliar(acesso.Requisicao{Quando: s.Now().In(s.loc), IP: authctx.IP(ctx), Canal: canal, GradePropria: u.grade != "" && u.grade != GradeSempre, Integracao: authctx.EhChave(ctx)}, loja)
	if modo == acesso.ModoSombra {
		if d.Negado || len(nega) > 0 || c.Campo {
			acesso.RegistrarSombraSessao(u.tenantID, u.id, "sombra.contexto")
		}
		return nil
	}
	if d.Negado {
		return apperr.ForbiddenCode("contexto_negado", d.Texto)
	}
	u.campo = c.Campo
	if len(nega) > 0 {
		u.contextoNega = nega
		todas := append(slices.Clone(u.permsNega), nega...)
		slices.Sort(todas)
		u.permsNega = slices.Compact(todas)
	}
	return nil
}

// Na emissão e durante a edição, lê dentro da transação, inclusive as alterações ainda sem commit.
func (s *Service) contextoAtual(ctx context.Context, q consultador, u *usuarioSessao, loja uuid.UUID, canal string) error {
	if acesso.ModoSessoes(u.acessoModos) == acesso.ModoCompat || ehDono(u.perms) {
		return nil
	}
	cam, _, err := acesso.LerCamadas(ctx, q, u.id, s.Now())
	if err != nil {
		return err
	}
	c, err := cam.Contexto(ctx, q, u.tenantID)
	if err != nil {
		return err
	}
	return s.conferirContextoDosGrupos(ctx, c, u, loja, canal)
}
