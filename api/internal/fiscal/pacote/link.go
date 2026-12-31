package pacote

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/perms"
)

// LINK-01: o link do pacote do contador mora nas colunas do próprio pacote (link_expira e a versão que vai assinada no
// endereço). Aqui só o prazo configurável, o «cancelar» e o «gerar novo» sem mandar e-mail.

// reservarLink dá a esta tentativa uma versão só dela (atômico no banco) e a data até quando o link vai valer.
func (s *Service) reservarLink(ctx context.Context, tx pgx.Tx, id uuid.UUID) (versao int, validade time.Time, err error) {
	dias, err := linkpublico.Dias(ctx, tx, linkpublico.Pacote)
	if err != nil {
		return 0, validade, err
	}
	err = tx.QueryRow(ctx, `UPDATE pacotes_contador SET link_versao_reservada = link_versao_reservada + 1 WHERE id = $1 RETURNING link_versao_reservada`, id).Scan(&versao)
	return versao, br.FimDoDia(s.agora().AddDate(0, 0, dias)), err
}

type linkPacote struct{ s *Service }

func (l linkPacote) Estado(ctx context.Context, tx pgx.Tx, id uuid.UUID) (linkpublico.Estado, error) {
	var expira *time.Time
	var versao int
	if err := tx.QueryRow(ctx, `SELECT link_expira, link_versao FROM pacotes_contador WHERE id = $1`, id).Scan(&expira, &versao); err != nil {
		return linkpublico.Estado{}, err
	}
	e := linkpublico.Estado{Vence: expira, Cancelado: expira == nil && versao > 0}
	e.Vencido = expira != nil && !expira.After(l.s.agora())
	return e, nil
}

func (l linkPacote) Gerar(ctx context.Context, tx pgx.Tx, id uuid.UUID) (linkpublico.Estado, error) {
	var pronto bool
	if err := tx.QueryRow(ctx, `SELECT status = $2 AND arquivo <> '' FROM pacotes_contador WHERE id = $1`, id, StatusPronto).Scan(&pronto); err != nil {
		return linkpublico.Estado{}, err
	}
	if !pronto {
		return linkpublico.Estado{}, apperr.Conflict("Este pacote não tem arquivo para baixar. Gere o pacote novamente.")
	}
	versao, validade, err := l.s.reservarLink(ctx, tx, id)
	if err != nil {
		return linkpublico.Estado{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE pacotes_contador SET link_expira = $2, link_versao = $3, updated_at = now() WHERE id = $1`, id, validade, versao); err != nil {
		return linkpublico.Estado{}, err
	}
	return linkpublico.Estado{Token: l.s.assinar(authctx.Atual(ctx).TenantID, id, validade, versao), Vence: &validade}, nil
}

func (l linkPacote) Cancelar(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE pacotes_contador SET link_versao_reservada = link_versao_reservada + 1, link_versao = link_versao_reservada + 1,
		link_expira = NULL, updated_at = now() WHERE id = $1`, id)
	return err
}

// AlvoLink é o link de download de um pacote: quem gera e envia o pacote, nas lojas dele.
func (s *Service) AlvoLink() linkpublico.Alvo {
	return linkpublico.Alvo{Nome: "pacote_contador", Caminho: "/fiscal/pacote-contador/{id}", Rotulo: "pacote do contador", Tipo: linkpublico.Pacote,
		Conferir: func(ctx context.Context, tx pgx.Tx, id, _ uuid.UUID, escrita bool) (linkpublico.Conferido, error) {
			exige := permVer
			if escrita {
				exige = Permissao
			}
			if err := perms.Require(ctx, exige); err != nil {
				return linkpublico.Conferido{}, err
			}
			c := db.NovasCondicoes().ComArgs(id)
			filtro, err := acesso(ctx, tx, c)
			if err != nil {
				return linkpublico.Conferido{}, err
			}
			var achado uuid.UUID
			err = tx.QueryRow(ctx, `SELECT id FROM pacotes_contador WHERE id = $1`+filtro, c.Args...).Scan(&achado)
			if errors.Is(err, pgx.ErrNoRows) {
				return linkpublico.Conferido{}, apperr.NotFound("Pacote")
			}
			if err != nil {
				return linkpublico.Conferido{}, err
			}
			return linkpublico.Conferido{ID: id, Entidade: "pacote_contador", EntidadeID: id, Proprio: linkPacote{s},
				URL: func(tok string) string { return s.publicURL + "/v1/publico/pacote-contador/" + tok }}, nil
		}}
}
