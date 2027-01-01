package registros

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/seguranca"
)

// Listar são os registros da própria empresa (RLS), para a tela e o MCP: exige a permissão de segurança e, para quem não vê todas
// as lojas, deixa só as dele e o que não tem loja. Nunca traz o valor de antes e de depois.
func (s *Service) Listar(ctx context.Context, f FiltroRegistros) (PaginaRegistros, error) {
	if err := perms.Require(ctx, seguranca.PermVer); err != nil {
		return PaginaRegistros{}, err
	}
	f.Empresa = ""
	c, err := s.conferir(f, false)
	if err != nil {
		return PaginaRegistros{}, err
	}
	var lojas []uuid.UUID
	var todas bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { lojas, todas, e = perms.Lojas(ctx, tx); return e }); err != nil {
		return PaginaRegistros{}, err
	}
	if !todas {
		c.base["lojas"] = append([]uuid.UUID{}, lojas...)
	}
	out, linhas, err := s.pagina(ctx, porta{}, c)
	if err != nil {
		return out, err
	}
	nomes := map[uuid.UUID]string{}
	var ids []uuid.UUID
	for _, l := range linhas {
		if l.atorID != nil && l.atorTipo == "usuario" {
			ids = append(ids, *l.atorID)
		}
	}
	if len(ids) > 0 {
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT id, nome FROM users WHERE id = ANY($1)`, ids)
			if err != nil {
				return err
			}
			var id uuid.UUID
			var nome string
			_, err = pgx.ForEachRow(rows, []any{&id, &nome}, func() error { nomes[id] = nome; return nil })
			return err
		})
		if err != nil {
			return out, err
		}
	}
	for _, l := range linhas {
		r := registro(l)
		sufixo := ""
		if l.atorID != nil {
			sufixo = final(*l.atorID)
		}
		switch {
		case l.atorTipo != "usuario":
			r.Agente = rotuloAtor(l.atorTipo, sufixo)
		case l.atorID != nil && nomes[*l.atorID] != "":
			r.Usuario = nomes[*l.atorID]
		default:
			r.Usuario = rotuloAtor(l.atorTipo, sufixo)
		}
		out.Items = append(out.Items, r)
	}
	return out, nil
}

// final são os 4 últimos caracteres do id (o começo de um UUIDv7 é a data e se repete).
func final(id uuid.UUID) string { s := id.String(); return s[len(s)-4:] }
