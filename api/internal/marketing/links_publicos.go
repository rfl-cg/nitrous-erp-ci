package marketing

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/perms"
)

// linkCampanha é o LINK-01 da mídia das promoções: os links vão dentro das mensagens, então só há o que cancelar. A validade é a
// do último envio; o cancelamento alcança o que foi enviado até ali (um envio novo sai com links novos).
type linkCampanha struct{ motor *linkpublico.Motor }

func (l linkCampanha) Estado(ctx context.Context, tx pgx.Tx, id uuid.UUID) (linkpublico.Estado, error) {
	var enviado, revogado *time.Time
	var dias int
	if err := tx.QueryRow(ctx, `SELECT (SELECT max(enviado_em) FROM mk_envios WHERE campanha_id = $1),
		(SELECT revogado_em FROM links_publicos WHERE campanha_id = $1), app_link_dias(app_tenant(), 'promocao')`, id).Scan(&enviado, &revogado, &dias); err != nil {
		return linkpublico.Estado{}, err
	}
	var e linkpublico.Estado
	switch {
	case revogado != nil && (enviado == nil || !enviado.After(*revogado)):
		e.Cancelado = true
	case enviado != nil:
		vence := br.FimDoDia(enviado.AddDate(0, 0, dias))
		e.Vence, e.Vencido = &vence, !vence.After(time.Now())
	}
	return e, nil
}

func (l linkCampanha) Gerar(context.Context, pgx.Tx, uuid.UUID) (linkpublico.Estado, error) {
	return linkpublico.Estado{}, linkpublico.Indisponivel()
}

func (l linkCampanha) Cancelar(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	return l.motor.Cancelar(ctx, tx, linkpublico.Promocao, id)
}

// PermLinkCampanha é quem cancela os links de uma promoção: quem pode enviá-la.
const PermLinkCampanha = enviarPromocao

// AlvoLink é o «cancelar links» de uma promoção: quem pode enviá-la, na loja dela.
func (s *Service) AlvoLink(m *linkpublico.Motor) linkpublico.Alvo {
	return linkpublico.Alvo{Nome: "campanha", Caminho: "/marketing/campanhas/{id}", Rotulo: "promoção", Tipo: linkpublico.Promocao, SemGerar: true,
		Conferir: func(ctx context.Context, tx pgx.Tx, id, _ uuid.UUID, escrita bool) (linkpublico.Conferido, error) {
			exige := verPublico + "|" + enviarPromocao
			if escrita {
				exige = enviarPromocao
			}
			if err := perms.Require(ctx, exige); err != nil {
				return linkpublico.Conferido{}, err
			}
			c, err := campanhaPorID(ctx, tx, id)
			if err != nil {
				return linkpublico.Conferido{}, err
			}
			if c.LojaID != nil {
				if err := perms.RequireLoja(ctx, tx, *c.LojaID); err != nil {
					return linkpublico.Conferido{}, err
				}
			}
			return linkpublico.Conferido{ID: id, Entidade: "campanha", EntidadeID: id, Proprio: linkCampanha{m}}, nil
		}}
}
