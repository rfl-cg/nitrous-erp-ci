package notificacoes

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/mensageria"
)

// PERM-13b: quem aprova pode pedir o aviso de «Aprovação pedida» também no WhatsApp do próprio celular confirmado (desligado por padrão,
// uma chave por pessoa). Segue o aviso do sino: só vai a quem o recebeu no sino, pela fila da mensageria (canal da empresa, limites,
// silêncio — o aviso espera o fim dele, APROV-01 —, SAIR; na hora de sair, conferirAvisoDeAprovacao) e, no WhatsApp oficial, só dentro da janela de 24 h: fora dela precisaria de um modelo aprovado pela Meta, que não há.
// O texto leva só o título do aviso (o que é), sem valor nem nome: o resto se vê no sistema.

// ComMensageria liga a fila de WhatsApp aos avisos.
func (s *Service) ComMensageria(m *mensageria.Service) *Service {
	s.mensagens = m
	m.ConferirNoEnvio(origemAprovacao, conferirAvisoDeAprovacao)
	m.EsperarFimDoSilencio(origemAprovacao)
	return s
}

const (
	origemAprovacao  = "aprovacao"
	prefixoChaveZap  = "aviso-zap:"
	motivoNaoRecebe  = "A pessoa não recebe mais este aviso neste número."
	sqlDestinosDoZap = `SELECT c.user_id, c.numero FROM usuario_celular c JOIN notificacao_preferencias n ON n.user_id = c.user_id AND n.aviso = $2 AND n.whatsapp
		WHERE c.user_id = ANY($1) AND c.verificado_em IS NOT NULL ORDER BY c.user_id`
)

type destinoZap struct {
	user   uuid.UUID
	numero string
}

// destinosDoZap são as pessoas que pediram o aviso no WhatsApp e têm o celular confirmado.
func destinosDoZap(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, aviso string) ([]destinoZap, error) {
	rows, err := tx.Query(ctx, sqlDestinosDoZap, ids, aviso)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (destinoZap, error) {
		var d destinoZap
		return d, r.Scan(&d.user, &d.numero)
	})
}

// conferirAvisoDeAprovacao roda na hora do envio (APROV-01): o pedido ainda espera a decisão da pessoa, e ela ainda recebe este aviso
// (ativa, com a permissão e a loja, com o sino e o WhatsApp ligados) no mesmo número confirmado.
func conferirAvisoDeAprovacao(ctx context.Context, tx pgx.Tx, chave, destino string) (string, error) {
	resto, ok := strings.CutPrefix(chave, prefixoChaveZap)
	_, quem, tem := strings.Cut(resto, ":")
	user, err := uuid.Parse(quem)
	if !ok || !tem || err != nil {
		return "", nil
	}
	var pedido uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT origem_id FROM msg_outbox WHERE chave_idempotencia = $1`, chave).Scan(&pedido); err != nil {
		return "", err
	}
	loja, espera, err := aprovacao.AindaEsperaDe(ctx, tx, pedido, user)
	if err != nil {
		return "", err
	}
	if !espera {
		return mensageria.MotivoSemPendencia, nil
	}
	if loja != uuid.Nil {
		return "", nil
	}
	recebe, err := PodeReceberTx(ctx, tx, user, AprovacaoPedida, &loja)
	if err != nil {
		return "", err
	}
	destinos, err := destinosDoZap(ctx, tx, []uuid.UUID{user}, AprovacaoPedida)
	if err != nil {
		return "", err
	}
	if !recebe || len(destinos) == 0 {
		return motivoNaoRecebe, nil
	}
	if n, err := mensageria.NormalizarContato(mensageria.CanalWhatsApp, destinos[0].numero); err != nil || n != destino {
		return motivoNaoRecebe, nil
	}
	return "", nil
}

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
	var destinos []destinoZap
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		destinos, e = destinosDoZap(ctx, tx, ids, p.aviso)
		return e
	})
	if err != nil || len(destinos) == 0 {
		if err != nil {
			slog.Warn("notificacoes: aviso por WhatsApp", "erro", err.Error())
		}
		return
	}
	// No horário de silêncio do canal o aviso espera o fim na fila, que confere de novo na hora de sair (conferirAvisoDeAprovacao):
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
		if err := s.enfileirarWhatsApp(ctx, d.numero, texto, prefixoChaveZap+gerados[0].EventoID.String()+":"+d.user.String(), gerados[0].Alvo, expira); err != nil && !errors.Is(err, mensageria.ErroCanalInativo) {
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
		Destino: numero, Texto: texto, Chave: chave, Origem: origemAprovacao, OrigemID: &alvo, ExpiraEm: &expira, MaxTentativas: 1})
	return err
}
