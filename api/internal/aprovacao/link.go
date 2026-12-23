package aprovacao

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"log/slog"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
	"strings"
)

// Simulador é restrito à pilha de teste. A URL usa fragmento para não aparecer no log HTTP.
type Simulador func(canal string, destinatario uuid.UUID, mensagem string) error

// ComEntregas isola os links de uma transação. O chamador só dispara a entrega após o commit.
// O token em claro nunca passa pela fila persistente de mensagens.
func (s Service) ComEntregas() (*Service, func()) {
	var fila []func()
	s.entregas = &fila
	return &s, func() {
		for _, enviar := range fila {
			enviar()
		}
	}
}

func (s *Service) txComLinks(ctx context.Context, fn func(*Service, pgx.Tx) error) error {
	svc, enviar := s.ComEntregas()
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error { return fn(svc, tx) }); err != nil {
		return err
	}
	enviar()
	return nil
}

func (s *Service) prepararLinks(ctx context.Context, tx pgx.Tx, a Aprovacao) error {
	if !a.v2 || s.entregas == nil {
		return nil
	}
	var canal string
	err := tx.QueryRow(ctx, `SELECT coalesce(fluxo->>'canal','app') FROM aprovacoes WHERE id=$1 AND ($2 OR EXISTS(SELECT FROM acesso_config WHERE aprovacao_links))`, a.ID, s.Simular != nil).Scan(&canal)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if canal == "app" {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT u.id,CASE WHEN u.email_confirmado THEN u.email ELSE '' END,g.permissoes,
 EXISTS(SELECT FROM user_lojas WHERE user_id=u.id AND loja_id=$2)
 FROM users u JOIN grupos_acesso g ON g.id=u.grupo_id WHERE u.ativo AND app_aprovacao_elegivel($1,u.id)`, a.ID, a.LojaID)
	if err != nil {
		return err
	}
	type receptor struct {
		ID     uuid.UUID
		Email  string
		Perms  []string
		NaLoja bool
	}
	lista, err := pgx.CollectRows(rows, pgx.RowToStructByPos[receptor])
	if err != nil {
		return err
	}
	for _, r := range lista {
		p := authctx.Principal{Perms: r.Perms}
		if !acesso.TemPerm(p, PermAprovar) || (!r.NaLoja && !acesso.TemPerm(p, "*")) {
			continue
		}
		segredo := token.URL(16)
		_, err = tx.Exec(ctx, `INSERT INTO aprovacao_links(aprovacao_id,usuario_id,nivel,token_hash,expira_em) VALUES($1,$2,$3,$4,least(now()+interval '15 minutes',$5))`, a.ID, r.ID, a.Nivel, token.Hash(segredo), a.ExpiraEm)
		if err != nil {
			return err
		}
		*s.entregas = append(*s.entregas, func() {
			caminho := "/a#" + segredo
			msg := "Há um pedido de aprovação esperando por você. O link vale por até 15 minutos, serve uma vez e só abre na sua conta.\n\nAbra " + strings.TrimRight(s.AppURL, "/") + caminho
			if s.Simular != nil {
				if s.Simular(canal, r.ID, msg) == nil {
					return
				}
				if canal != "email" && s.Simular("email", r.ID, msg) == nil {
					return
				}
			} else {
				if canal == "push" && s.Push != nil && s.Push(ctx, r.ID, caminho) {
					return
				}
				if r.Email != "" && s.Mail != nil && mail.AtivoPara(ctx, s.Mail) && mail.EnviarAviso(ctx, s.Mail, mail.Msg{LojaID: a.LojaID, Para: r.Email, Assunto: "Pedido de aprovação no Nitrous", Corpo: msg}) == nil {
					return
				}
			}
			slog.Warn("aprovações: link não entregue", "aprovacao", a.ID)
		})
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
