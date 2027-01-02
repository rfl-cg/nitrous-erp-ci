package cobranca

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mensageria"
)

// CH: lembrete de pagamento por WhatsApp. A mesma régua (os mesmos passos, dias e condições do e-mail) também enfileira um WhatsApp ao
// cliente, pela fila da mensageria (V-04): consentimento do contato (opt-in), horário de silêncio, limites e tentativas valem lá.
// Só roda com o canal de WhatsApp ligado E «Lembretes de cobrança» marcado no canal (desligado por padrão). O texto vem do modelo
// «cobranca» da empresa. Falha aqui só vai para o log: nunca atrapalha o e-mail da régua.

// ComMensageria liga a fila de WhatsApp à régua.
func (s *Service) ComMensageria(m *mensageria.Service) *Service {
	s.mensagens = m
	m.ConferirNoEnvio(origemCobranca, conferirLembrete)
	return s
}

const (
	origemCobranca  = "cobranca"
	prefixoChaveZap = "cobranca:"
	motivoExcluida  = "a conta foi excluída depois que o lembrete entrou na fila"
	motivoCancelada = "a conta foi cancelada depois que o lembrete entrou na fila"
	motivoPaga      = "a conta já foi paga"
	motivoAlterada  = "a conta foi alterada depois que o lembrete entrou na fila"
)

// conferirLembrete roda na hora do envio (CD-36): o lembrete esperou na fila (pausa, silêncio, limites, novas tentativas) e o
// texto leva o valor e o vencimento de quando entrou. Conta excluída, cancelada, paga ou alterada desde então não é cobrada por
// ele; o próximo passo da régua volta com os dados atuais. A chave é «cobranca:<conta>:<vencimento>:<passo>:whatsapp».
func conferirLembrete(ctx context.Context, tx pgx.Tx, chave, _ string) (string, error) {
	resto, ok := strings.CutPrefix(chave, prefixoChaveZap)
	conta, _, tem := strings.Cut(resto, ":")
	id, err := uuid.Parse(conta)
	if !ok || !tem || err != nil {
		return "", nil
	}
	c, err := lerConta(ctx, tx, id)
	if ae, ok := apperr.As(err); ok && ae.Kind == apperr.KindNotFound {
		return motivoExcluida, nil
	}
	switch {
	case err != nil:
		return "", err
	case c.cancelada:
		return motivoCancelada, nil
	case c.saldo.Sign() <= 0:
		return motivoPaga, nil
	}
	// pagamento parcial, novo valor ou novo vencimento (renegociação): qualquer um grava updated_at na conta
	var alterada bool
	if err := tx.QueryRow(ctx, `SELECT l.updated_at > o.criado_em FROM lancamentos l, msg_outbox o WHERE l.id = $1 AND o.chave_idempotencia = $2`, id, chave).Scan(&alterada); err != nil {
		return "", err
	}
	if alterada {
		return motivoAlterada, nil
	}
	return "", nil
}

func (s *Service) enfileirarWhatsApp(ctx context.Context, e eventos.EventoSistema, dias int) {
	if s.mensagens == nil {
		return
	}
	ligado, err := s.mensagens.CobrancaAtiva(ctx)
	if err != nil || !ligado {
		return
	}
	var ent *mensageria.Entrada
	var d DadosMensagem
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := lerConta(ctx, tx, e.AgregadoID)
		if ae, ok := apperr.As(err); ok && ae.Kind == apperr.KindNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		if !c.cobravel() || c.cancelada || c.saldo.Sign() <= 0 || c.pessoa == nil {
			return nil
		}
		pol, err := lerPolitica(ctx, tx, c.loja)
		if err != nil || !pol.Regua {
			return err
		}
		var ativo bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cobranca_passos WHERE dias = $1 AND ativo)`, dias).Scan(&ativo); err != nil || !ativo {
			return err
		}
		pe, err := lerPessoa(ctx, tx, *c.pessoa)
		if err != nil {
			return err
		}
		if pe.excluida || pe.inativa || pe.saiu || pe.fone == "" {
			return nil
		}
		if d, err = dadosDoLembrete(ctx, tx, c, pol, pe, e.OcorridoEm); err != nil {
			return err
		}
		id := e.AgregadoID
		ent = &mensageria.Entrada{Canal: mensageria.CanalWhatsApp, Finalidade: mensageria.FinalidadeCliente, Tipo: mensageria.TipoTexto, Destino: pe.fone,
			Origem: origemCobranca, OrigemID: &id, Nome: pe.nome, PessoaID: c.pessoa,
			Chave: fmt.Sprintf(prefixoChaveZap+"%s:%s:%d:whatsapp", e.AgregadoID, c.vencimento.Format(time.DateOnly), dias)}
		return nil
	})
	if err != nil || ent == nil {
		if err != nil {
			slog.WarnContext(ctx, "cobrança: não montei o lembrete de WhatsApp", "err", err)
		}
		return
	}
	modelo, err := s.mensagens.TextoDoModelo(ctx, "cobranca")
	if err != nil {
		return
	}
	atraso := max(d.Atraso, 0)
	ent.Texto = mensageria.Renderizar(modelo, map[string]string{"cliente": d.Cliente, "empresa": d.Loja, "numero": d.Numero, "valor": brl(d.Valor),
		"vencimento": br.DataBR(d.Vencimento), "atraso": strconv.Itoa(atraso), "total": brl(d.Valor.Add(d.Multa).Add(d.Juros))})
	if _, err := s.mensagens.Enfileirar(ctx, *ent); err != nil && !errors.Is(err, mensageria.ErroCanalInativo) {
		slog.WarnContext(ctx, "cobrança: não enfileirei o lembrete de WhatsApp", "conta", e.AgregadoID, "err", err)
	}
}
