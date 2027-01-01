package cobranca

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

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
func (s *Service) ComMensageria(m *mensageria.Service) *Service { s.mensagens = m; return s }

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
			Origem: "cobranca", OrigemID: &id, Nome: pe.nome, PessoaID: c.pessoa,
			Chave: fmt.Sprintf("cobranca:%s:%s:%d:whatsapp", e.AgregadoID, c.vencimento.Format(time.DateOnly), dias)}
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
