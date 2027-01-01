package marketing

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

type BloqueioMarketing struct {
	ID       uuid.UUID `json:"id"`
	Email    string    `json:"email" sensivel:"contato"`
	Promocao string    `json:"promocao,omitempty"`
	Cliente  string    `json:"cliente,omitempty"`
	Motivo   string    `json:"motivo"`
	CriadoEm time.Time `json:"criado_em"`
}

type CriarBloqueiosMarketing struct {
	Emails []string `json:"emails" minItems:"1" maxItems:"100" jsonschema:"e-mails a bloquear para as promoções (até 100)"`
}

// LinhasBloqueiosMarketing é um apelido para embutir a página: embutida como httpapi.Page, o campo chama-se «Page» e esconde o
// número «page» do gerador de esquema do MCP, que então recusa a própria saída.
type LinhasBloqueiosMarketing = httpapi.Page[BloqueioMarketing]

type PaginaBloqueiosMarketing struct {
	LinhasBloqueiosMarketing
	TotaisPorMotivo map[string]int `json:"totais_por_motivo"`
}

func (s *Service) Bloqueios(ctx context.Context, f httpapi.ListParams, motivo string) (out PaginaBloqueiosMarketing, err error) {
	if err = perms.Require(ctx, verBloqueios); err != nil {
		return
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 50, 100)
	out.Page, out.PerPage = jan.Page, jan.Per
	coluna := map[string]string{"email": "email_normalizado", "motivo": "motivo", "criado_em": "criado_em"}[f.Sort]
	if coluna == "" {
		coluna = "criado_em"
	}
	direcao := " " + db.Direcao(f.Order != "asc")
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		const base = ` FROM mk_bloqueios b LEFT JOIN pessoas c ON c.id=b.cliente_id AND c.deleted_at IS NULL
			LEFT JOIN mk_campanhas camp ON camp.id=b.campanha_id
			WHERE ($1='' OR strpos(b.email_normalizado,$1)>0 OR strpos(lower(c.nome),$1)>0)`
		rows, err := tx.Query(ctx, "SELECT b.motivo,count(*)"+base+" GROUP BY b.motivo", texto.NormalizarEmail(f.Q))
		if err != nil {
			return err
		}
		out.TotaisPorMotivo = make(map[string]int)
		var razao string
		var total int
		if _, err := pgx.ForEachRow(rows, []any{&razao, &total}, func() error {
			out.TotaisPorMotivo[razao] = total
			out.TotaisPorMotivo["todos"] += total
			return nil
		}); err != nil {
			return err
		}
		out.TotaisPorMotivo["manual_pedido"] = out.TotaisPorMotivo["manual"] + out.TotaisPorMotivo["pedido"]
		if motivo == "" {
			out.Total = out.TotaisPorMotivo["todos"]
		} else {
			out.Total = out.TotaisPorMotivo[motivo]
			if motivo == "todos" {
				out.Total = 0
			}
		}
		limite, argsJ := jan.SQLParam(3)
		rows, err = tx.Query(ctx, `SELECT b.id,b.email_normalizado,coalesce(camp.nome,''),coalesce(c.nome,''),b.motivo,b.criado_em`+base+
			` AND ($2='' OR b.motivo=$2 OR ($2='manual_pedido' AND b.motivo IN ('manual','pedido')))`+
			" ORDER BY "+coluna+direcao+", b.id"+limite, append([]any{texto.NormalizarEmail(f.Q), motivo}, argsJ...)...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[BloqueioMarketing])
		return err
	})
	return
}

func (s *Service) Bloquear(ctx context.Context, in CriarBloqueiosMarketing) error {
	if err := perms.Require(ctx, editarBloqueios); err != nil {
		return err
	}
	if len(in.Emails) == 0 || len(in.Emails) > 100 {
		return apperr.Invalid(map[string]string{"emails": "Informe entre 1 e 100 endereços."})
	}
	emails := make([]string, len(in.Emails))
	for i, email := range in.Emails {
		emails[i] = texto.NormalizarEmail(email)
		if !texto.EmailValido(emails[i]) {
			return apperr.Invalid(map[string]string{"emails": "Há um endereço de e-mail inválido."})
		}
	}
	p := authctx.Atual(ctx)
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO mk_bloqueios (email_normalizado,motivo,criado_por)
			SELECT email,'manual',NULLIF($2::uuid,'00000000-0000-0000-0000-000000000000') FROM unnest($1::text[]) email
			ON CONFLICT (tenant_id,email_normalizado) DO NOTHING`, emails, p.UserID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		// uma linha pela operação, só com a quantidade: o endereço não entra no registro
		return audit.Log(ctx, tx, "mk_bloqueio", uuid.Must(uuid.NewV7()), "adicionados", map[string]any{"quantidade": tag.RowsAffected()})
	})
}

func (s *Service) LiberarBloqueio(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, editarBloqueios); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var motivo string
		if err := tx.QueryRow(ctx, `SELECT motivo FROM mk_bloqueios WHERE id=$1 FOR UPDATE`, id).Scan(&motivo); err != nil {
			return err
		}
		if motivo != "manual" && motivo != "devolvido" {
			return apperr.Conflict("A liberação depende de um novo consentimento do cliente.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM mk_bloqueios WHERE id=$1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "mk_bloqueio", id, "liberado", nil)
	})
}
