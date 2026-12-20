package aprovacao

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
	"strings"
)

// Simulador é restrito à pilha de teste. A URL usa fragmento para não aparecer no log HTTP.
type Simulador func(canal string, destinatario uuid.UUID, mensagem string) error

func (s *Service) simularLinks(ctx context.Context, tx pgx.Tx, a Aprovacao) error {
	if s.Simular == nil || !a.v2 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT u.id,a.fluxo->>'canal' FROM aprovacoes a JOIN users u ON u.ativo AND u.id IS DISTINCT FROM a.solicitante_usuario_id AND u.id IS DISTINCT FROM a.beneficiario_id
 WHERE a.id=$1 AND a.fluxo->>'canal' IN ('whatsapp','email','push')
 AND u.id::text=a.fluxo->'niveis'->(a.nivel-1)->>'pessoa'
 AND EXISTS(SELECT FROM user_lojas WHERE user_id=u.id AND loja_id=a.loja_id)`, a.ID)
	if err != nil {
		return err
	}
	type receptor struct {
		ID    uuid.UUID
		Canal string
	}
	lista, err := pgx.CollectRows(rows, pgx.RowToStructByPos[receptor])
	if err != nil {
		return err
	}
	for _, r := range lista {
		segredo := token.URL(16)
		_, err = tx.Exec(ctx, `INSERT INTO aprovacao_links(aprovacao_id,usuario_id,nivel,token_hash,expira_em) VALUES($1,$2,$3,$4,now()+interval '15 minutes')`, a.ID, r.ID, a.Nivel, token.Hash(segredo))
		if err != nil {
			return err
		}
		msg := "Há um pedido de aprovação. Abra /a#" + segredo
		err = s.Simular(r.Canal, r.ID, msg)
		if err != nil && r.Canal == "whatsapp" {
			err = s.Simular("email", r.ID, msg)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

type PedidoLinkAprovacao struct {
	Token  string `json:"token" minLength:"22" maxLength:"22"`
	Acao   string `json:"acao" enum:"consultar,aprovar,rejeitar"`
	Codigo string `json:"codigo,omitempty" required:"false" maxLength:"6"`
	Motivo string `json:"motivo,omitempty" required:"false" maxLength:"300"`
}

func (s *Service) PeloLink(ctx context.Context, in PedidoLinkAprovacao) (Aprovacao, error) {
	if err := perms.RequireHumano(ctx, PermAprovar, "Entre na conta de quem aprova."); err != nil {
		return Aprovacao{}, err
	}
	p := authctx.Atual(ctx)
	var id uuid.UUID
	hash := token.Hash(in.Token)
	indisponivel := apperr.NotFound("Link de aprovação")
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT pedido FROM app_aprovacao_link($1) WHERE empresa=$2 AND pessoa=$3`, hash, p.TenantID, p.UserID).Scan(&id)
		if err == pgx.ErrNoRows {
			return indisponivel
		}
		return err
	})
	if err != nil {
		return Aprovacao{}, err
	}
	if in.Acao == "consultar" {
		var a Aprovacao
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			var e error
			a, e = obter(ctx, tx, id, false)
			if e != nil {
				return e
			}
			if a.Estado != "pendente" || !Ativa(ctx, Tipo(a.Tipo)) {
				return indisponivel
			}
			return perms.RequireLoja(ctx, tx, a.LojaID)
		})
		return a, err
	}
	if in.Acao != "aprovar" && in.Acao != "rejeitar" {
		return Aprovacao{}, indisponivel
	}
	return s.decidir(ctx, id, strings.TrimSpace(in.Motivo), in.Acao == "aprovar", in.Codigo, func(tx pgx.Tx) error {
		r, err := tx.Exec(ctx, `UPDATE aprovacao_links l SET usado_em=clock_timestamp() FROM aprovacoes a WHERE l.token_hash=$1 AND l.usuario_id=$2 AND l.aprovacao_id=$3 AND a.id=l.aprovacao_id AND a.nivel=l.nivel AND l.usado_em IS NULL AND l.revogado_em IS NULL AND l.expira_em>clock_timestamp()`, hash, p.UserID, id)
		if err != nil {
			return err
		}
		if r.RowsAffected() != 1 {
			return indisponivel
		}
		return nil
	})
}
