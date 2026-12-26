package perms

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
)

// ComoPessoa devolve o contexto com o acesso ATUAL de uma pessoa, para o que roda em nome dela sem ela estar na tela (relatório agendado,
// resumos, avisos por e-mail, sincronização de agenda): as permissões com as camadas e negações, as restrições de campo, a rede de
// segurança e a loja ativa de hoje, como no login (sem conferir horário, IP nem aparelho). Do contexto ficam só a empresa e o canal: nada
// da sessão de quem disparou passa para a pessoa. tx é uma transação da empresa. ok=false: a pessoa não existe ou está inativa.
func ComoPessoa(ctx context.Context, tx pgx.Tx, uid uuid.UUID) (context.Context, bool, error) {
	atual := authctx.Atual(ctx)
	p, ok, err := acesso.PrincipalDaPessoa(ctx, tx, atual.TenantID, uid)
	if err != nil || !ok {
		return ctx, false, err
	}
	if p.Campos, err = acesso.CamposDaPessoa(ctx, tx, p, uid, time.Now()); err != nil {
		return ctx, false, err
	}
	if err = tx.QueryRow(ctx, `SELECT coalesce((SELECT rede_rls FROM acesso_config), false)`).Scan(&p.AcessoRedeRLS); err != nil {
		return ctx, false, err
	}
	lojas, err := LojasAtivasDoUsuario(ctx, tx, uid)
	if err != nil {
		return ctx, false, err
	}
	if len(lojas) > 0 {
		p.LojaID = lojas[0]
	}
	p.Tipo, p.Canal = "sistema", atual.Canal
	p = acesso.Anexar(p)
	p.TodasLojas = p.Can("*")
	return authctx.With(ctx, p), true, nil
}

// SemLoja diz se a pessoa é restrita por loja e não tem nenhuma ativa: tudo o que é filtrado por loja viria vazio para ela.
func SemLoja(p authctx.Principal) bool { return !todasAsLojas(p) && p.LojaID == uuid.Nil }
