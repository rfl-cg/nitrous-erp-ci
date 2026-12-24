package notificacoes

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/mensageria"
)

// PERM-13b: quem aprova pode pedir o aviso de «Aprovação pedida» também no WhatsApp do próprio celular confirmado (desligado por padrão,
// uma chave por pessoa). Segue o aviso do sino: só vai a quem o recebeu no sino, pela fila da mensageria (canal da empresa, limites,
// silêncio — o aviso espera o fim dele, APROV-01 —, SAIR) e, no WhatsApp oficial, só dentro da janela de 24 h: fora dela precisaria de um modelo aprovado pela Meta, que não há.
// O texto leva só o título do aviso (o que é), sem valor nem nome: o resto se vê no sistema.

// ComMensageria liga a fila de WhatsApp aos avisos.
func (s *Service) ComMensageria(m *mensageria.Service) *Service { s.mensagens = m; return s }

// avisoTemWhatsApp: os tipos de aviso que oferecem o WhatsApp.
func avisoTemWhatsApp(chave string) bool { return chave == AprovacaoPedida }

// prazoWhatsApp é até quando o aviso ainda serve na fila, a contar de agora ou do fim do silêncio: depois disso vale o sino.
const prazoWhatsApp = 4 * time.Hour

// espelharWhatsApp enfileira o aviso a quem o pediu no WhatsApp. Falha só vai para o log: o sino já saiu.
func (s *Service) espelharWhatsApp(ctx context.Context, p pronto, gerados []AvisoGerado) {
	if s.mensagens == nil || !avisoTemWhatsApp(p.aviso) || len(gerados) == 0 {
		return
	}
	ids := make([]uuid.UUID, 0, len(gerados))
	for _, g := range gerados {
		ids = append(ids, g.UserID)
	}
	type destino struct {
		user   uuid.UUID
		numero string
	}
	var destinos []destino
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT c.user_id, c.numero FROM usuario_celular c JOIN notificacao_preferencias n ON n.user_id = c.user_id AND n.aviso = $2 AND n.whatsapp
			WHERE c.user_id = ANY($1) AND c.verificado_em IS NOT NULL ORDER BY c.user_id`, ids, p.aviso)
		if err != nil {
			return err
		}
		destinos, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (destino, error) {
			var d destino
			return d, r.Scan(&d.user, &d.numero)
		})
		return err
	})
	if err != nil || len(destinos) == 0 {
		if err != nil {
			slog.Warn("notificacoes: aviso por WhatsApp", "erro", err.Error())
		}
		return
	}
	// No horário de silêncio do canal o aviso espera o fim na fila, que só o manda se o pedido continuar pendente (ConferirNoEnvio):
	// o prazo dele passa a contar do fim do silêncio.
	fim, err := s.mensagens.FimDoSilencio(ctx, mensageria.CanalWhatsApp)
	if err != nil {
		slog.Warn("notificacoes: aviso por WhatsApp", "erro", err.Error())
		return
	}
	texto := p.titulo + "\n\nAbra o Nitrous para ver e decidir."
	if s.appURL != "" {
		texto += "\n" + strings.TrimRight(s.appURL, "/") + p.link
	}
	expira := time.Now()
	if fim.After(expira) {
		expira = fim
	}
	expira = expira.Add(prazoWhatsApp)
	for _, d := range destinos {
		if err := s.enfileirarWhatsApp(ctx, d.numero, texto, "aviso-zap:"+gerados[0].EventoID.String()+":"+d.user.String(), gerados[0].Alvo, expira); err != nil && !errors.Is(err, mensageria.ErroCanalInativo) {
			slog.Warn("notificacoes: não enfileirei o aviso por WhatsApp", "erro", err.Error())
		}
	}
}

func (s *Service) enfileirarWhatsApp(ctx context.Context, numero, texto, chave string, alvo uuid.UUID, expira time.Time) error {
	// Sem canal, ou WhatsApp oficial fora da janela de 24 h: não enfileira (nada de mensagem retida na fila).
	motivo, err := s.mensagens.SituacaoTextoLivre(ctx, mensageria.CanalWhatsApp, numero)
	if err != nil || motivo != "" {
		return err
	}
	// Quem pediu para sair não recebe. A fila não confere isto nas mensagens à equipe.
	var saiu bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		saiu, e = mensageria.ContatoRevogado(ctx, tx, mensageria.CanalWhatsApp, numero)
		return e
	}); err != nil || saiu {
		return err
	}
	_, err = s.mensagens.Enfileirar(ctx, mensageria.Entrada{Canal: mensageria.CanalWhatsApp, Finalidade: mensageria.FinalidadeEquipe, Tipo: mensageria.TipoTexto,
		Destino: numero, Texto: texto, Chave: chave, Origem: "aprovacao", OrigemID: &alvo, ExpiraEm: &expira, MaxTentativas: 1})
	return err
}
