package agenda

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/mensageria"
)

// AG-13: o lembrete do sino também vai ao WhatsApp da própria pessoa, só se ela ligou em Agenda › Configurações e confirmou o celular.
// O envio passa pela fila da mensageria (canal de WhatsApp da empresa, limites, tentativas e, no WhatsApp oficial, a janela de 24 h:
// fora dela a fila retém a mensagem). O sino não depende de nada disto.

// ComMensageria liga a fila de WhatsApp aos lembretes.
func (s *Service) ComMensageria(m *mensageria.Service) *Service { s.mensagens = m; return s }

type avisoWhatsApp struct {
	numero, texto, chave string
	item, user           uuid.UUID
}

// chaveWhatsApp identifica o aviso pela ocorrência e pela antecedência: repetir a rotina, ou regravar os lembretes do item sem mudar a
// hora, não manda de novo; mudar a hora é um aviso novo.
func chaveWhatsApp(item, user uuid.UUID, inicio time.Time, antes int) string {
	return fmt.Sprintf("agenda-lembrete:%s:%s:%d:%d", item, user, inicio.Unix(), antes)
}

// enviarWhatsApp enfileira os avisos. Falha só vai para o log: o sino já saiu.
func (s *Service) enviarWhatsApp(ctx context.Context, avisos []avisoWhatsApp) {
	if s.mensagens == nil || len(avisos) == 0 {
		return
	}
	// Horário de silêncio do canal: o aviso atrasado não serve, então não sai (fica o sino).
	silencio, err := s.mensagens.CanalEmSilencio(ctx, mensageria.CanalWhatsApp)
	if err != nil {
		slog.Warn("agenda: lembrete por WhatsApp", "err", err)
		return
	}
	if silencio {
		return
	}
	for _, a := range avisos {
		if err := s.enfileirarWhatsApp(ctx, a); err != nil && !errors.Is(err, mensageria.ErroCanalInativo) {
			slog.Warn("agenda: não enfileirei o lembrete por WhatsApp", "item", a.item, "err", err)
		}
	}
}

func (s *Service) enfileirarWhatsApp(ctx context.Context, a avisoWhatsApp) error {
	contato, err := mensageria.NormalizarContato(mensageria.CanalWhatsApp, a.numero)
	if err != nil {
		return err
	}
	// Quem respondeu SAIR não recebe. A fila não confere isto nas mensagens à equipe.
	var saiu bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT coalesce((SELECT situacao = $3 FROM msg_consentimentos WHERE canal_tipo = $1 AND contato = $2 ORDER BY registrado_em DESC, id DESC LIMIT 1), false)`,
			mensageria.CanalWhatsApp, contato, mensageria.ConsentimentoRevogado).Scan(&saiu)
	}); err != nil || saiu {
		return err
	}
	item := a.item
	_, err = s.mensagens.Enfileirar(ctx, mensageria.Entrada{Canal: mensageria.CanalWhatsApp, Finalidade: mensageria.FinalidadeEquipe, Tipo: mensageria.TipoTexto,
		Destino: contato, Texto: a.texto, Chave: a.chave, Origem: "agenda", OrigemID: &item})
	return err
}
