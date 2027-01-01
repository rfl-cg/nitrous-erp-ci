package aprovacao

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"log/slog"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
	"strings"
	"time"
)

const validadeDoLink = 15 * time.Minute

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
	if !a.v2 || s.entregas == nil || s.autor != nil {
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
 EXISTS(SELECT FROM user_lojas WHERE user_id=u.id AND loja_id=$2),
 coalesce((SELECT c.numero FROM usuario_celular c WHERE c.user_id=u.id AND c.verificado_em IS NOT NULL),'')
 FROM users u JOIN grupos_acesso g ON g.id=u.grupo_id WHERE u.ativo AND app_aprovacao_elegivel($1,u.id)`, a.ID, a.LojaID)
	if err != nil {
		return err
	}
	type receptor struct {
		ID     uuid.UUID
		Email  string
		Perms  []string
		NaLoja bool
		Numero string // celular confirmado: só a ele vai o link pelo WhatsApp
	}
	lista, err := pgx.CollectRows(rows, pgx.RowToStructByPos[receptor])
	if err != nil {
		return err
	}
	var semCusto map[uuid.UUID]bool // custo-58: o resumo do teto cita o total da compra
	if a.deCompra && a.TetoResumo != "" {
		ids := make([]uuid.UUID, len(lista))
		for i, r := range lista {
			ids[i] = r.ID
		}
		if semCusto, err = acesso.SemCusto(ctx, tx, authctx.Atual(ctx).TenantID, ids); err != nil {
			return err
		}
	}
	for _, r := range lista {
		p := authctx.Principal{Perms: r.Perms}
		if !acesso.TemPerm(p, PermAprovar) || (!r.NaLoja && !acesso.TemPerm(p, "*")) {
			continue
		}
		segredo := token.URL(16)
		_, err = tx.Exec(ctx, `INSERT INTO aprovacao_links(aprovacao_id,usuario_id,nivel,token_hash,expira_em) VALUES($1,$2,$3,$4,least(now()+make_interval(mins => $6),$5))`, a.ID, r.ID, a.Nivel, token.Hash(segredo), a.ExpiraEm, int(validadeDoLink/time.Minute))
		if err != nil {
			return err
		}
		// o WhatsApp espera o provedor: sai do pedido de quem solicitou (o segredo não vai à fila, então não há retomada)
		enviar := func(ctx context.Context) {
			caminho := "/a#" + segredo
			msg := "Há um pedido de aprovação aguardando a sua decisão. O link vale por até 15 minutos, serve uma vez e só abre na sua conta."
			if resumo := a.TetoResumo; resumo != "" { // o que aprovar libera
				if semCusto[r.ID] {
					resumo = acesso.TextoSemQuantias(resumo)
				}
				msg += "\n\n" + resumo
			}
			msg += "\n\nAbra " + strings.TrimRight(s.AppURL, "/") + caminho
			if s.Simular != nil {
				if s.Simular(canal, r.ID, msg) == nil {
					return
				}
				if canal != "email" && s.Simular("email", r.ID, avisoDeReserva(canal, "o envio falhou")+msg) == nil {
					return
				}
			} else {
				if canal == "push" && s.Push != nil && s.Push(ctx, r.ID, caminho) {
					return
				}
				if canal == "whatsapp" {
					err := s.enviarPorWhatsApp(ctx, a, r.Numero, msg)
					if err == nil {
						return
					}
					msg = avisoDeReserva(canal, motivoDaReserva(ctx, err)) + msg
				}
				if r.Email != "" && s.Mail != nil && mail.AtivoPara(ctx, s.Mail) && mail.EnviarAviso(ctx, s.Mail, mail.Msg{LojaID: a.LojaID, Para: r.Email, Assunto: "Pedido de aprovação no Nitrous", Corpo: msg}) == nil {
					return
				}
			}
			slog.WarnContext(ctx, "aprovações: link não entregue", "aprovacao", a.ID)
		}
		*s.entregas = append(*s.entregas, func() {
			if canal != "whatsapp" || s.Simular != nil {
				enviar(ctx)
				return
			}
			fundo := context.WithoutCancel(ctx)
			s.envios.Add(1)
			jobs.Go(fundo, "aprovacao-link-whatsapp", func() {
				defer s.envios.Done()
				enviar(fundo)
			}, "aprovacao", a.ID)
		})
	}
	return nil
}

// avisoDeReserva é a nota do e-mail que sai no lugar do WhatsApp; nos outros canais o e-mail vai como sempre.
func avisoDeReserva(canal, motivo string) string {
	if canal != "whatsapp" {
		return ""
	}
	return "O aviso por WhatsApp não foi enviado (" + motivo + "), por isso o link foi enviado por e-mail.\n\n"
}

// AguardarEnvios espera, até o prazo de ctx, os links que estão saindo: o desligamento não corta o envio nem o e-mail de reserva.
func (s *Service) AguardarEnvios(ctx context.Context) {
	fim := make(chan struct{})
	jobs.Go(ctx, "aprovacao-envios", func() {
		s.envios.Wait()
		close(fim)
	})
	select {
	case <-fim:
	case <-ctx.Done():
		slog.WarnContext(ctx, "desligamento: link de aprovação ainda saindo")
	}
}

// motivoDaReserva é a frase do e-mail: a recusa conhecida do canal ou do produto; o resto (banco, rede) não vai para a mensagem.
func motivoDaReserva(ctx context.Context, err error) string {
	var recusa mensageria.Recusa
	var ae *apperr.Error
	switch {
	case errors.As(err, &recusa):
		return recusa.Error()
	case errors.As(err, &ae):
		return strings.TrimSuffix(ae.Msg, ".")
	}
	slog.WarnContext(ctx, "aprovações: WhatsApp falhou", "erro", err)
	return "o envio falhou"
}

// enviarPorWhatsApp manda o link pelo canal da empresa sem o guardar: a fila, o histórico e o suporte veem só o aviso sem link.
func (s *Service) enviarPorWhatsApp(ctx context.Context, a Aprovacao, numero, msg string) error {
	if s.Mensagens == nil {
		return mensageria.Recusa("o WhatsApp não está disponível")
	}
	if numero == "" {
		return mensageria.Recusa("você não tem um celular confirmado no Nitrous")
	}
	return s.Mensagens.EnviarSigiloso(ctx, mensageria.Entrada{Canal: mensageria.CanalWhatsApp, Destino: numero, Chave: "aprovacao-link:" + token.URL(16),
		Texto: "Há um pedido de aprovação aguardando a sua decisão. Abra o Nitrous para ver e decidir.", Origem: "aprovacao", OrigemID: &a.ID}, msg, validadeDoLink)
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
		esconderValor(ctx, &a)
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
