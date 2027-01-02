package registros

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/seguranca"
)

// PermVer abre a central da empresa junto com config.seguranca (a lista) e, sozinha, o detalhe de um registro (antes e depois).
const PermVer = "config.registros.ver"

// permLista são as permissões que abrem a lista.
const permLista = seguranca.PermVer + "|" + PermVer

// Listar são os registros da própria empresa (RLS), para a tela e o MCP: exige a permissão de segurança ou a da central e, para quem não vê todas
// as lojas, deixa só as dele e o que não tem loja. Nunca traz o valor de antes e de depois.
func (s *Service) Listar(ctx context.Context, f FiltroRegistros) (PaginaRegistros, error) {
	if err := perms.Require(ctx, permLista); err != nil {
		return PaginaRegistros{}, err
	}
	f.Empresa = ""
	c, err := s.conferir(f, false)
	if err != nil {
		return PaginaRegistros{}, err
	}
	if err := s.soAsLojas(ctx, c.base); err != nil {
		return PaginaRegistros{}, err
	}
	out, linhas, err := s.pagina(ctx, porta{}, c)
	if err != nil {
		return out, err
	}
	itens, err := s.comQuem(ctx, linhas)
	out.Items = append(out.Items, itens...)
	return out, err
}

// soAsLojas põe no filtro as lojas da pessoa, quando ela não vê todas.
func (s *Service) soAsLojas(ctx context.Context, filtro map[string]any) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, todas, err := perms.Lojas(ctx, tx)
		if err == nil && !todas {
			filtro["lojas"] = append([]uuid.UUID{}, lojas...)
		}
		return err
	})
}

// comQuem converte as linhas do banco no registro da empresa, com o nome da pessoa ou o rótulo de quem agiu.
func (s *Service) comQuem(ctx context.Context, linhas []linha) ([]RegistroCentral, error) {
	nomes := map[uuid.UUID]string{}
	var ids []uuid.UUID
	for _, l := range linhas {
		if l.atorID != nil && l.atorTipo == "usuario" {
			ids = append(ids, *l.atorID)
		}
	}
	if len(ids) > 0 {
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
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
			return nil, err
		}
	}
	out := make([]RegistroCentral, 0, len(linhas))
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
		out = append(out, r)
	}
	return out, nil
}

// final são os 4 últimos caracteres do id (o começo de um UUIDv7 é a data e se repete).
func final(id uuid.UUID) string { s := id.String(); return s[len(s)-4:] }
