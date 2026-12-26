package avisos

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/ordem"
)

func ler(ctx context.Context, tx pgx.Tx) (ConfigAvisos, error) {
	out := ConfigAvisos{Avisos: []AvisoEmail{}, Usuarios: []UsuarioAviso{}}
	for _, tipo := range tipos {
		a := AvisoEmail{Tipo: tipo, Antecedencia: 7, Destinatarios: []uuid.UUID{}}
		if tipo == TipoEstoque {
			a.Antecedencia = 0
		}
		err := tx.QueryRow(ctx, `SELECT ativo, antecedencia FROM avisos_email WHERE tipo = $1`, tipo).Scan(&a.Ativo, &a.Antecedencia)
		if err != nil && err != pgx.ErrNoRows {
			return out, err
		}
		rows, err := tx.Query(ctx, `SELECT user_id FROM aviso_destinatarios WHERE tipo = $1 ORDER BY user_id`, tipo)
		if err != nil {
			return out, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return out, err
		}
		a.Destinatarios = append(a.Destinatarios, ids...)
		out.Avisos = append(out.Avisos, a)
	}
	rows, err := tx.Query(ctx, `SELECT id, nome, email FROM users WHERE ativo ORDER BY lower(nome), id`)
	if err != nil {
		return out, err
	}
	usuarios, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (UsuarioAviso, error) {
		u := UsuarioAviso{Tipos: []string{}}
		return u, row.Scan(&u.ID, &u.Nome, &u.Email)
	})
	if err != nil {
		return out, err
	}
	ids := make([]uuid.UUID, len(usuarios))
	for i, u := range usuarios {
		ids[i] = u.ID
	}
	// o que cada um pode receber sai do acesso de hoje (camadas e negações), numa consulta só para todos
	ps, err := acesso.PrincipaisDasPessoas(ctx, tx, authctx.Atual(ctx).TenantID, ids)
	if err != nil {
		return out, err
	}
	doUsuario := make(map[uuid.UUID]authctx.Principal, len(ps))
	for _, p := range ps {
		doUsuario[p.UserID] = p
	}
	for _, u := range usuarios {
		p, ok := doUsuario[u.ID]
		if !ok {
			continue
		}
		for _, tipo := range tipos {
			if principalPodeReceber(p, tipo) {
				u.Tipos = append(u.Tipos, tipo)
			}
		}
		out.Usuarios = append(out.Usuarios, u)
	}
	return out, nil
}

// confere garante que todos os destinatários são usuários ativos da empresa (o RLS esconde os de outra).
func confere(ctx context.Context, tx pgx.Tx, tipo string, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	unicos := map[uuid.UUID]bool{}
	for _, id := range ids {
		unicos[id] = true
	}
	cfg, err := ler(ctx, tx)
	if err != nil {
		return err
	}
	for _, id := range ordem.UUIDs(unicos) { // ordem fixa: o erro é sempre o do menor destinatário (ROB-79)
		valido := false
		for _, u := range cfg.Usuarios {
			if u.ID == id && slices.Contains(u.Tipos, tipo) {
				valido = true
			}
		}
		if !valido {
			return apperr.InvalidMsg("Destinatário inválido, inativo ou sem permissão para este aviso.")
		}
	}

	return nil
}

func salvar(ctx context.Context, tx pgx.Tx, a AvisoEmail) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO avisos_email (tenant_id, tipo, ativo, antecedencia) VALUES (app_tenant(), $1, $2, $3)
		ON CONFLICT (tenant_id, tipo) DO UPDATE SET ativo = $2, antecedencia = $3`, a.Tipo, a.Ativo, a.Antecedencia); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM aviso_destinatarios WHERE tipo = $1`, a.Tipo); err != nil {
		return err
	}
	for _, id := range a.Destinatarios {
		if _, err := tx.Exec(ctx, `INSERT INTO aviso_destinatarios (tenant_id, tipo, user_id) VALUES (app_tenant(), $1, $2) ON CONFLICT DO NOTHING`, a.Tipo, id); err != nil {
			return err
		}
	}
	return nil
}
