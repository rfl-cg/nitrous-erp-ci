package acesso

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
)

// PrincipalDaPessoa monta o acesso ATUAL de outro usuário da empresa (grupo de acesso e camadas da pessoa), para conferir o que ELE
// enxerga, por exemplo antes de avisar quem foi citado numa anotação. Não é uma sessão: não confere horário, IP nem bloqueios de entrada.
// q é uma transação da empresa (RLS). ok=false: o usuário não existe nesta empresa ou está inativo.
func PrincipalDaPessoa(ctx context.Context, q consultaUma, tenant, uid uuid.UUID) (p authctx.Principal, ok bool, err error) {
	var nome string
	var perms []string
	var modo []byte
	var politica, versao int64
	err = q.QueryRow(ctx, `SELECT u.nome, g.permissoes, coalesce((SELECT modo FROM acesso_config), '{}'::jsonb),
		coalesce((SELECT politica_versao FROM tenant_config), 0), u.acesso_versao
		FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.id = $1 AND u.ativo`, uid).Scan(&nome, &perms, &modo, &politica, &versao)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, false, nil
	}
	if err != nil {
		return p, false, err
	}
	p, err = principalDe(ctx, q, tenant, uid, nome, perms, modo, politica, versao)
	return p, err == nil, err
}

// PrincipaisDasPessoas é o PrincipalDaPessoa de várias pessoas com uma consulta só ao cadastro (as camadas, quando a empresa as liga,
// seguem pelo cache por pessoa). Devolve na ordem pedida; quem não existe nesta empresa ou está inativo fica de fora.
func PrincipaisDasPessoas(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, uids []uuid.UUID) ([]authctx.Principal, error) {
	rows, err := tx.Query(ctx, `SELECT u.id, u.nome, g.permissoes, coalesce((SELECT modo FROM acesso_config), '{}'::jsonb),
		coalesce((SELECT politica_versao FROM tenant_config), 0), u.acesso_versao
		FROM unnest($1::uuid[]) WITH ORDINALITY AS x(id, ordem) JOIN users u ON u.id = x.id JOIN grupos_acesso g ON g.id = u.grupo_id
		WHERE u.ativo ORDER BY x.ordem`, uids)
	if err != nil {
		return nil, err
	}
	type linha struct {
		uid              uuid.UUID
		nome             string
		perms            []string
		modo             []byte
		politica, versao int64
	}
	linhas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l linha, err error) {
		return l, r.Scan(&l.uid, &l.nome, &l.perms, &l.modo, &l.politica, &l.versao)
	})
	if err != nil {
		return nil, err
	}
	out := make([]authctx.Principal, 0, len(linhas))
	for _, l := range linhas {
		p, err := principalDe(ctx, tx, tenant, l.uid, l.nome, l.perms, l.modo, l.politica, l.versao)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func principalDe(ctx context.Context, q consultaUma, tenant, uid uuid.UUID, nome string, perms []string, modo []byte, politica, versao int64) (authctx.Principal, error) {
	modos := LerModos(modo)
	proj, err := ProjecaoDaPessoa(ctx, q, tenant, uid, politica, versao, modos, perms, time.Now())
	if err != nil {
		return authctx.Principal{}, err
	}
	return authctx.Principal{TenantID: tenant, UserID: uid, LojasDe: uid, Nome: nome, Tipo: "usuario", Perms: proj.Perms, PermsNega: proj.Nega,
		PermsNovas: proj.Novas, AcessoModos: modos, PoliticaVersao: politica, AcessoVersao: versao}, nil
}

// CandidatosComPermissao devolve os usuários ativos, por nome, que podem ter a permissão: quem não a tem já fica de fora aqui, numa
// consulta só. Sem camadas novas ligadas na empresa quem decide é o grupo de acesso. Com camadas, entra quem a recebe de algum grupo
// (o principal ou um adicional, em qualquer vigência) ou de um ajuste «liga»: é um superconjunto, e PrincipalDaPessoa decide cada um.
// Não confere loja nem escopo do registro.
func CandidatosComPermissao(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, perm string) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `WITH c AS (SELECT coalesce((SELECT modo FROM acesso_config), '{}'::jsonb) AS modo)
		SELECT u.id, g.permissoes, c.modo, CASE WHEN c.modo = '{}'::jsonb THEN '{}'::text[] ELSE ARRAY(
			SELECT unnest(ga.permissoes) FROM usuario_grupos ug JOIN grupos_acesso ga ON ga.id = ug.grupo_id WHERE ug.usuario_id = u.id
			UNION SELECT a.acao FROM usuario_ajustes a WHERE a.usuario_id = u.id AND a.efeito = $1) END
		FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id CROSS JOIN c WHERE u.ativo ORDER BY lower(u.nome), u.id`, AjusteLiga)
	if err != nil {
		return nil, err
	}
	out := []uuid.UUID{}
	var uid uuid.UUID
	var perms, camadas []string
	var modo []byte
	_, err = pgx.ForEachRow(rows, []any{&uid, &perms, &modo, &camadas}, func() error {
		if len(LerModos(modo)) > 0 {
			perms = append(perms, camadas...)
		}
		if TemPerm(authctx.Principal{TenantID: tenant, UserID: uid, Perms: perms}, perm) {
			out = append(out, uid)
		}
		return nil
	})
	return out, err
}
