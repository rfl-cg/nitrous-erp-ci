package entradaxml

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/retencao"
)

// Retenção: o e-mail que espera conferência por mais de DiasPendente dias é descartado e os anexos saem do banco. Segue o padrão
// de rotinas do projeto (rotas/retencao.go), agendada pelo registro único platform/retencao (DB-01).
const intervaloRotina = 6 * time.Hour

// RotinaRetencao é a rotina das mensagens paradas no registro único (platform/retencao): a primeira rodada sai pouco depois da
// subida e as seguintes, a cada 6 horas.
func (s *Service) RotinaRetencao() retencao.Rotina {
	return retencao.Rotina{
		Nome: "entrada-xml", Tabelas: []string{"entrada_xml_mensagens", "entrada_xml_anexos"}, Intervalo: intervaloRotina, Atraso: 2 * time.Minute,
		Regra: "e-mails de XML que aguardam conferência há mais de DiasPendente dias são descartados e os anexos saem do banco",
		Executar: func(ctx context.Context) (int64, error) {
			n, err := s.Purgar(ctx)
			return int64(n), err
		},
	}
}

// Purgar descarta as mensagens que esperam conferência há mais de DiasPendente dias, empresa por empresa (sob RLS), e apaga os anexos.
// Devolve quantas mensagens foram descartadas.
func (s *Service) Purgar(ctx context.Context) (int, error) {
	corte := s.agora().AddDate(0, 0, -DiasPendente)
	var empresas []uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT tenant_id FROM entrada_xml_mensagens WHERE estado = 'aguardando_confirmacao' AND recebida_em < $1`, corte)
		if err != nil {
			return err
		}
		empresas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	if err != nil {
		return 0, err
	}
	total := 0
	var primeiro error
	for _, id := range empresas {
		c := authctx.With(ctx, authctx.Principal{TenantID: id, Nome: "Entrada de XML (retenção)", Tipo: "sistema", Canal: "agendador", TodasLojas: true})
		err := s.db.Tx(c, func(tx pgx.Tx) error {
			if _, err := tx.Exec(c, `DELETE FROM entrada_xml_anexos WHERE mensagem_id IN (SELECT id FROM entrada_xml_mensagens WHERE estado = 'aguardando_confirmacao' AND recebida_em < $1)`, corte); err != nil {
				return err
			}
			tag, err := tx.Exec(c, `UPDATE entrada_xml_mensagens SET estado = 'descartada', decidida_em = now() WHERE estado = 'aguardando_confirmacao' AND recebida_em < $1`, corte)
			total += int(tag.RowsAffected())
			return err
		})
		if err != nil {
			slog.ErrorContext(ctx, "entrada de xml: retenção da empresa", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	return total, primeiro
}
