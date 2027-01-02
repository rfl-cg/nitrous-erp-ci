package rotas

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
)

// CRM-G04: a rotina das cadências. Roda no agendador de sempre (jobs.Periodica) e é idempotente: repetir a rodada não muda nada que a
// anterior já resolveu. Ela (1) para as inscrições cujo motivo apareceu (pedido, resposta do cliente, oportunidade ganha ou perdida,
// prospecção encerrada) e (2) pula o passo que ficou mais de toleranciaPasso dias parado, levando a inscrição ao seguinte. Não envia
// nada: o passo de mensagem só espera a confirmação do vendedor.

const (
	intervaloCadencias = 15 * time.Minute
	toleranciaPasso    = 3 // dias de atraso depois dos quais o passo é pulado
)

// IniciarCadencias liga a rotina: a primeira rodada sai pouco depois da subida e as seguintes, a cada 15 minutos.
func (s *Service) IniciarCadencias(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "crm: cadências", Monitor: observ.MonitorIntervalo("crm-cadencias", intervaloCadencias, 3, 10), AtrasoInicial: 2 * time.Minute, Intervalo: intervaloCadencias}, func(ctx context.Context) error {
		_, err := s.RodarCadencias(ctx)
		return err
	})
}

// regrasDeParada: cada regra é um UPDATE que leva à «parada» as inscrições ativas em que o fato aconteceu depois da inscrição. A ordem
// importa: a oportunidade fechada ganha do pedido (a cadência da oportunidade segue o funil, não o orçamento que nasce dentro dele).
// A hora da mensagem recebida vem do provedor em segundos inteiros: a resposta do mesmo segundo da inscrição conta (comparar com `>` perdia a
// resposta que chegava na mesma fração de segundo).
var regrasDeParada = []struct{ motivo, sql string }{
	{ParadaGanha, `FROM crm_oportunidades o JOIN crm_oport_etapas e ON e.id = o.etapa_id WHERE o.id = i.oportunidade_id AND o.deleted_at IS NULL AND e.tipo = 'ganha'`},
	{ParadaPerdida, `FROM crm_oportunidades o JOIN crm_oport_etapas e ON e.id = o.etapa_id WHERE o.id = i.oportunidade_id AND o.deleted_at IS NULL AND e.tipo = 'perdida'`},
	{ParadaEncerrada, `FROM crm_oportunidades o WHERE o.id = i.oportunidade_id AND o.deleted_at IS NOT NULL`},
	{ParadaEncerrada, `FROM prospeccoes pr WHERE pr.id = i.prospeccao_id AND (pr.cliente_id IS NOT NULL OR pr.sem_interesse)`},
	{ParadaPedido, `FROM pessoas pe WHERE pe.id = i.pessoa_id AND i.oportunidade_id IS NULL
		AND EXISTS (SELECT 1 FROM pedidos p WHERE p.cliente_id = i.pessoa_id AND p.etapa = 'venda' AND p.deleted_at IS NULL
			AND coalesce(p.convertido_em, p.created_at) > i.criada_em)`},
	{ParadaResposta, `FROM pessoas pe WHERE pe.id = i.pessoa_id
		AND EXISTS (SELECT 1 FROM msg_conversas c JOIN msg_conversa_msgs m ON m.conversa_id = c.id
			WHERE c.pessoa_id = i.pessoa_id AND m.direcao = 'entrada' AND m.criado_em >= date_trunc('second', i.criada_em))`},
	{ParadaResposta, `FROM prospeccoes pr WHERE pr.id = i.prospeccao_id AND length(regexp_replace(pr.telefone, '\D', '', 'g')) >= 8
		AND EXISTS (SELECT 1 FROM msg_conversas c JOIN msg_conversa_msgs m ON m.conversa_id = c.id
			WHERE right(c.contato, 8) = right(regexp_replace(pr.telefone, '\D', '', 'g'), 8) AND m.direcao = 'entrada' AND m.criado_em >= date_trunc('second', i.criada_em))`},
}

// RodarCadencias faz uma rodada em todas as empresas com inscrição ativa. Devolve o que mudou. Um erro numa empresa não impede as outras.
func (s *Service) RodarCadencias(ctx context.Context) (CadenciasRodada, error) {
	rows, err := s.db.Sys.Query(ctx, `SELECT DISTINCT tenant_id FROM crm_cadencia_inscricoes WHERE situacao = 'ativa'`)
	if err != nil {
		return CadenciasRodada{}, err
	}
	empresas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return CadenciasRodada{}, err
	}
	var total CadenciasRodada
	var primeiro error
	for _, id := range empresas {
		c := authctx.With(ctx, authctx.Principal{TenantID: id, Nome: "Cadências (rotina)", Tipo: "sistema", Canal: "agendador", TodasLojas: true, Perms: []string{PermEditar}})
		var r CadenciasRodada
		if err := s.db.Tx(c, func(tx pgx.Tx) error {
			var e error
			r, e = s.rodarCadenciasDaEmpresa(c, tx)
			return e
		}); err != nil {
			slog.ErrorContext(ctx, "crm: cadências da empresa", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
			continue
		}
		total.Paradas += r.Paradas
		total.Puladas += r.Puladas
	}
	return total, primeiro
}

func (s *Service) rodarCadenciasDaEmpresa(ctx context.Context, tx pgx.Tx) (CadenciasRodada, error) {
	var out CadenciasRodada
	hoje := s.hoje()
	for _, r := range regrasDeParada {
		rows, err := tx.Query(ctx, `UPDATE crm_cadencia_inscricoes i SET situacao = 'parada', motivo_parada = $1, proximo_em = NULL, encerrada_em = now()
			`+r.sql+` AND i.situacao = 'ativa' RETURNING i.id`, r.motivo)
		if err != nil {
			return out, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return out, err
		}
		for _, id := range ids {
			if err := audit.Log(ctx, tx, "crm_cadencia_inscricoes", id, "parada_automatica", map[string]any{"motivo": r.motivo}); err != nil {
				return out, err
			}
		}
		out.Paradas += len(ids)
	}
	// o passo parado há mais de toleranciaPasso dias é pulado; o seguinte nunca fica antes de hoje, então uma rodada resolve tudo
	// «passo» é o que a rodada viu pendente: se o vendedor (ou outra rodada) já o resolveu, avancarInscricao não faz nada e o passo seguinte não é pulado
	rows, err := tx.Query(ctx, `SELECT i.id, coalesce((SELECT min(x.ordem) FROM crm_cadencia_passos x WHERE x.cadencia_id = i.cadencia_id AND x.ordem >= i.passo_atual), 0)::int
		FROM crm_cadencia_inscricoes i WHERE i.situacao = 'ativa' AND i.proximo_em < $1::date - $2::int ORDER BY i.proximo_em, i.id`, hoje, toleranciaPasso)
	if err != nil {
		return out, err
	}
	type atrasada struct {
		id    uuid.UUID
		passo int
	}
	atrasadas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (a atrasada, err error) { err = r.Scan(&a.id, &a.passo); return })
	if err != nil {
		return out, err
	}
	for _, a := range atrasadas {
		id := a.id
		agiu, err := avancarInscricao(ctx, tx, id, false, hoje, a.passo)
		if err != nil {
			return out, err
		}
		if !agiu {
			continue
		}
		if err := audit.Log(ctx, tx, "crm_cadencia_inscricoes", id, "passo_pulado_automatico", map[string]any{"tolerancia_dias": toleranciaPasso}); err != nil {
			return out, err
		}
		out.Puladas++
	}
	return out, nil
}
