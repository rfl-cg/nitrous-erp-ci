package mensalidades

// Conciliação (R24): consulta o provedor e corrige o que um aviso perdido deixou para trás. De hora em hora, o que venceu ou vence hoje; uma
// vez por dia, tudo o que está aberto e os pagamentos dos últimos sete dias. As consultas saem uma de cada vez.

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/integracoes/asaas"
)

// dias para trás na busca dos pagamentos e na repetição dos avisos com erro
const diasDaConciliacao = 7

// Conciliar confere as faturas de uma empresa (uuid.Nil: todas). Para ao atingir o limite de requisições do provedor.
func (s *Service) Conciliar(ctx context.Context, empresa uuid.UUID, completa bool) (ConferenciaCobranca, error) {
	var o ConferenciaCobranca
	if !s.Ligada() {
		return o, nil
	}
	s.enviarPendentes(ctx, empresa)
	hoje := s.hoje()
	var l, excluir []*fatura
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) (err error) {
		if l, err = faturas(ctx, tx, `estado IN ('aberta', 'vencida') AND ($1::uuid IS NULL OR empresa_id = $1) AND ($2 OR vencimento <= $3)`,
			uuidOpc(empresa), completa, hoje); err != nil {
			return err
		}
		excluir, err = faturas(ctx, tx, `estado = 'cancelada' AND divergencia = 'exclusao_pendente' AND ($1::uuid IS NULL OR empresa_id = $1)`, uuidOpc(empresa))
		return err
	}); err != nil {
		return o, err
	}
	for _, f := range l {
		mudou, err := s.conferir(ctx, f)
		o.Conferidas++
		if err != nil {
			o.SemResposta++
			s.marcarSemResposta(ctx, f.ID)
			if errors.Is(err, asaas.ErrLimite) {
				return o, err
			}
			continue
		}
		if mudou {
			o.Corrigidas++
		}
	}
	for _, f := range excluir {
		if err := s.asaas.ExcluirCobranca(ctx, f.Externo); err != nil {
			slog.ErrorContext(ctx, "cobrança: cobrança não excluída no provedor", "fatura", f.ID, "err", err)
			if errors.Is(err, asaas.ErrLimite) {
				return o, err
			}
			continue
		}
		f.Divergencia = ""
		if err := s.db.SysTx(ctx, func(tx pgx.Tx) error { return gravarFatura(ctx, tx, f) }); err != nil {
			return o, err
		}
		o.Corrigidas++
	}
	if empresa == uuid.Nil {
		if err := s.repetirAvisos(ctx); err != nil {
			return o, err
		}
	}
	if !completa {
		return o, nil
	}
	return s.conferirPagamentos(ctx, empresa, o)
}

// repetirAvisos processa de novo os avisos recentes que ficaram sem conclusão.
func (s *Service) repetirAvisos(ctx context.Context) error {
	type pendente struct{ ID, Cobranca string }
	var l []pendente
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, cobranca FROM plataforma_cobranca_eventos
			WHERE estado IN ('recebido', 'erro') AND recebido_em > now() - make_interval(days => $1) ORDER BY recebido_em LIMIT 200`, diasDaConciliacao)
		if err != nil {
			return err
		}
		l, err = pgx.CollectRows(rows, pgx.RowToStructByPos[pendente])
		return err
	}); err != nil {
		return err
	}
	for _, e := range l {
		if err := s.processarEvento(ctx, e.ID, e.Cobranca); err != nil {
			return err
		}
	}
	return nil
}

// conferirPagamentos procura no provedor o que foi pago nos últimos dias e ainda não consta aqui.
func (s *Service) conferirPagamentos(ctx context.Context, empresa uuid.UUID, o ConferenciaCobranca) (ConferenciaCobranca, error) {
	desde := data(s.hoje().AddDate(0, 0, -diasDaConciliacao))
	for pular, mais := 0, true; mais; pular += 100 {
		pagas, ha, err := s.asaas.ListarCobrancas(ctx, asaas.Filtro{PagasDesde: desde, Deslocamento: pular})
		if err != nil {
			return o, err
		}
		mais = ha
		for _, c := range pagas {
			id, err := uuid.Parse(c.ReferenciaExterna)
			if err != nil {
				continue
			}
			var f *fatura
			if err := s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { f, e = umaFatura(ctx, tx, id); return }); err != nil {
				return o, err
			}
			if f == nil || (empresa != uuid.Nil && f.Empresa != empresa) || (f.Externo != "" && f.Externo != c.ID) {
				continue
			}
			mudou, err := s.aplicar(ctx, id, c)
			if err != nil {
				return o, err
			}
			if mudou {
				o.Corrigidas++
			}
		}
	}
	return o, nil
}
