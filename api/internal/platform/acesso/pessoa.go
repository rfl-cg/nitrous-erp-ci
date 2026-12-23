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
	modos := LerModos(modo)
	proj, err := ProjecaoDaPessoa(ctx, q, tenant, uid, politica, versao, modos, perms, time.Now())
	if err != nil {
		return p, false, err
	}
	return authctx.Principal{TenantID: tenant, UserID: uid, LojasDe: uid, Nome: nome, Tipo: "usuario", Perms: proj.Perms, PermsNega: proj.Nega,
		PermsNovas: proj.Novas, AcessoModos: modos, PoliticaVersao: politica, AcessoVersao: versao}, true, nil
}

// CandidatosComPermissao devolve os usuários ativos, por nome, que podem ter a permissão. Sem camadas novas ligadas na empresa quem
// decide é o grupo de acesso, e quem não a tem já fica de fora aqui (uma consulta só); com camadas, voltam todos e
// PrincipalDaPessoa decide um a um. Não confere loja nem escopo do registro.
func CandidatosComPermissao(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, perm string) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT u.id, g.permissoes, coalesce((SELECT modo FROM acesso_config), '{}'::jsonb)
		FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.ativo ORDER BY lower(u.nome), u.id`)
	if err != nil {
		return nil, err
	}
	out := []uuid.UUID{}
	var uid uuid.UUID
	var perms []string
	var modo []byte
	_, err = pgx.ForEachRow(rows, []any{&uid, &perms, &modo}, func() error {
		if len(LerModos(modo)) > 0 || TemPerm(authctx.Principal{TenantID: tenant, UserID: uid, Perms: perms}, perm) {
			out = append(out, uid)
		}
		return nil
	})
	return out, err
}
