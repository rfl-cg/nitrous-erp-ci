package agenda

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/mensageria"
)

// AG-13: o lembrete do sino também vai ao WhatsApp da própria pessoa, só se ela ligou em Agenda › Configurações e confirmou o celular.
// O envio passa pela fila da mensageria (canal de WhatsApp da empresa, limites, tentativas e, no WhatsApp oficial, a janela de 24 h:
// fora dela a fila retém a mensagem). O sino não depende de nada disto.

// ComMensageria liga a fila de WhatsApp aos lembretes.
func (s *Service) ComMensageria(m *mensageria.Service) *Service {
	s.mensagens = m
	m.ConferirNoEnvio(origemAgenda, conferirLembrete)
	return s
}

const (
	origemAgenda         = "agenda"
	prefixoChaveZap      = "agenda-lembrete:"
	motivoDesativada     = "A pessoa foi desativada depois que o lembrete entrou na fila."
	motivoNumeroMudou    = "O número de WhatsApp confirmado da pessoa mudou depois que o lembrete entrou na fila."
	sqlCelularConfirmado = `coalesce((SELECT numero FROM usuario_celular WHERE user_id = $1 AND verificado_em IS NOT NULL), '')`
)

// conferirLembrete roda na hora do envio (AG-13b): a pessoa continua ativa e o número confirmado dela ainda é o do destino.
func conferirLembrete(ctx context.Context, tx pgx.Tx, chave, destino string) (string, error) {
	resto, ok := strings.CutPrefix(chave, prefixoChaveZap)
	partes := strings.Split(resto, ":")
	if !ok || len(partes) < 2 {
		return "", nil
	}
	user, err := uuid.Parse(partes[1])
	if err != nil {
		return "", nil
	}
	var ativo bool
	var numero string
	switch err := tx.QueryRow(ctx, `SELECT ativo, `+sqlCelularConfirmado+` FROM users WHERE id = $1`, user).Scan(&ativo, &numero); {
	case errors.Is(err, pgx.ErrNoRows), err == nil && !ativo:
		return motivoDesativada, nil
	case err != nil:
		return "", err
	}
	if n, err := mensageria.NormalizarContato(mensageria.CanalWhatsApp, numero); err != nil || n != destino {
		return motivoNumeroMudou, nil
	}
	return "", nil
}

type avisoWhatsApp struct {
	numero, texto, chave string
	item, user           uuid.UUID
	expira               time.Time
}

// chaveWhatsApp identifica o aviso pela ocorrência e pela antecedência: repetir a rotina, ou regravar os lembretes do item sem mudar a
// hora, não manda de novo; mudar a hora é um aviso novo.
func chaveWhatsApp(item, user uuid.UUID, inicio time.Time, antes int) string {
	return fmt.Sprintf(prefixoChaveZap+"%s:%s:%d:%d", item, user, inicio.Unix(), antes)
}

// toleranciaNaHora: o aviso «na hora» sai no tick seguinte ao início; depois disso o item já começou.
const toleranciaNaHora = 5 * time.Minute

// prazoDoAviso é até quando o aviso ainda serve fora do ERP: o início do item. Vale para decidir se entra na fila e como prazo nela.
func prazoDoAviso(inicio time.Time, diaTodo bool, antes int) time.Time {
	limite := horaDoAviso(inicio, diaTodo)
	if antes == 0 {
		limite = limite.Add(toleranciaNaHora)
	}
	return limite
}

// enviarWhatsApp enfileira os avisos. Falha só vai para o log: o sino já saiu.
func (s *Service) enviarWhatsApp(ctx context.Context, avisos []avisoWhatsApp) {
	if s.mensagens == nil || len(avisos) == 0 {
		return
	}
	// Horário de silêncio do canal: o aviso atrasado não serve, então não sai (fica o sino).
	silencio, err := s.mensagens.CanalEmSilencio(ctx, mensageria.CanalWhatsApp)
	if err != nil {
		slog.WarnContext(ctx, "agenda: lembrete por WhatsApp", "err", err)
		return
	}
	if silencio {
		return
	}
	for _, a := range avisos {
		if err := s.enfileirarWhatsApp(ctx, a); err != nil && !errors.Is(err, mensageria.ErroCanalInativo) {
			slog.WarnContext(ctx, "agenda: não enfileirei o lembrete por WhatsApp", "item", a.item, "err", err)
		}
	}
}

func (s *Service) enfileirarWhatsApp(ctx context.Context, a avisoWhatsApp) error {
	// Sem canal, ou WhatsApp oficial fora da janela de 24 h: não enfileira (nada de mensagem retida na fila).
	motivo, err := s.mensagens.SituacaoTextoLivre(ctx, mensageria.CanalWhatsApp, a.numero)
	if err != nil || motivo != "" {
		return err
	}
	// Quem pediu para sair não recebe. A fila não confere isto nas mensagens à equipe.
	var saiu bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		saiu, e = mensageria.ContatoRevogado(ctx, tx, mensageria.CanalWhatsApp, a.numero)
		return e
	}); err != nil || saiu {
		return err
	}
	item := a.item
	_, err = s.mensagens.Enfileirar(ctx, mensageria.Entrada{Canal: mensageria.CanalWhatsApp, Finalidade: mensageria.FinalidadeEquipe, Tipo: mensageria.TipoTexto,
		Destino: a.numero, Texto: a.texto, Chave: a.chave, Origem: origemAgenda, OrigemID: &item, ExpiraEm: &a.expira, MaxTentativas: 1})
	return err
}

// Motivos pelos quais o WhatsApp não chegaria, além dos da mensageria.
const (
	impedeSino    = "sino_desligado"
	impedeCelular = "sem_celular"
	impedeSaiu    = "saiu"
)

// impedimentoWhatsApp diz à própria pessoa por que o lembrete não chegaria no WhatsApp dela (vazio: chega).
func (s *Service) impedimentoWhatsApp(ctx context.Context, user uuid.UUID) (string, error) {
	if s.mensagens == nil {
		return mensageria.ImpedeSemCanal, nil
	}
	motivo, err := s.mensagens.SituacaoTextoLivre(ctx, mensageria.CanalWhatsApp, "")
	if err != nil || motivo != "" {
		return motivo, err
	}
	var numero string
	var saiu, sino bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if sino, err = notificacoes.PodeReceberTx(ctx, tx, user, notificacoes.AgendaLembrete, nil); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT `+sqlCelularConfirmado, user).Scan(&numero); err != nil || numero == "" {
			return err
		}
		saiu, err = mensageria.ContatoRevogado(ctx, tx, mensageria.CanalWhatsApp, numero)
		return err
	}); err != nil {
		return "", err
	}
	switch {
	case numero == "":
		return impedeCelular, nil
	case saiu:
		return impedeSaiu, nil
	case !sino:
		return impedeSino, nil
	}
	return s.mensagens.SituacaoTextoLivre(ctx, mensageria.CanalWhatsApp, numero)
}
